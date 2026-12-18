// Loading and scoring of labelled evaluation cases. Cases are operator-owned; the
// shared corpus lives in ../../evals and private ones anywhere else.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/arocomputer/diffuse/src/engine/report"
)

const defaultTolerance = 3

// Expected describes an anchor and optionally the caller needed to establish impact.
type Expected struct {
	Removed bool            `json:"removed,omitempty"`
	Support report.Citation `json:"support,omitzero"`
	Path    string          `json:"path"`
	Line    int             `json:"line"`
}

// Case is a labelled change. Its Git repository is the "repo" directory beside
// case.json. A case with no Expected defects is a clean change: any finding on it
// is noise. Language names the language of the change, for people reading the
// results; nothing is scored by it.
type Case struct {
	Name      string     `json:"name"`
	Language  string     `json:"language,omitempty"`
	Base      string     `json:"base,omitempty"`
	Working   bool       `json:"working,omitempty"`
	Tolerance int        `json:"tolerance,omitempty"`
	Expected  []Expected `json:"expected"`
	Dir       string     `json:"-"`
}

// Repo is the directory holding the case's Git repository, if it ships one.
func (c Case) Repo() string { return filepath.Join(c.Dir, "repo") }

// Open returns the repository to review, the base revision and whether the change is
// the working tree. A case with a repo directory is used as is. A case with base and
// head trees (how the shared corpus ships, since a repository cannot be nested in a
// repository) is built into a temporary one: the base tree committed, then the head
// tree committed on top, reviewed as HEAD~1 against HEAD. Call cleanup when done.
func (c Case) Open(ctx context.Context) (dir, base string, working bool, cleanup func(), err error) {
	if info, statErr := os.Stat(c.Repo()); statErr == nil && info.IsDir() {
		return c.Repo(), c.Base, c.Working, func() {}, nil
	}
	temp, err := os.MkdirTemp("", "diffuse-eval-")
	if err != nil {
		return "", "", false, nil, err
	}
	cleanup = func() { os.RemoveAll(temp) }
	git := func(args ...string) error {
		cmd := exec.CommandContext(ctx, "git", append([]string{"-c", "init.templateDir=", "-c", "core.hooksPath=" + os.DevNull, "-c", "commit.gpgsign=false"}, args...)...)
		cmd.Dir = temp
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + temp, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_AUTHOR_NAME=Diffuse", "GIT_AUTHOR_EMAIL=eval@example.invalid", "GIT_COMMITTER_NAME=Diffuse", "GIT_COMMITTER_EMAIL=eval@example.invalid"}
		if out, runErr := cmd.CombinedOutput(); runErr != nil {
			return fmt.Errorf("git %s: %v: %s", args[0], runErr, strings.TrimSpace(string(out)))
		}
		return nil
	}
	fail := func(e error) (string, string, bool, func(), error) { cleanup(); return "", "", false, nil, e }
	if err := git("init", "-q"); err != nil {
		return fail(err)
	}
	for i, tree := range []string{"base", "head"} {
		if i == 1 {
			entries, _ := os.ReadDir(temp)
			for _, entry := range entries {
				if entry.Name() != ".git" {
					os.RemoveAll(filepath.Join(temp, entry.Name()))
				}
			}
		}
		if err := copyTree(filepath.Join(c.Dir, tree), temp); err != nil {
			return fail(err)
		}
		if err := git("add", "-A"); err != nil {
			return fail(err)
		}
		if err := git("commit", "-q", "--allow-empty", "-m", tree); err != nil {
			return fail(err)
		}
	}
	return temp, "HEAD~1", false, cleanup, nil
}

// copyTree copies regular files from src into dst, refusing symlinks and special files.
func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(src, name)
		if err != nil || relative == "." {
			return err
		}
		target := filepath.Join(dst, relative)
		switch {
		case entry.IsDir():
			return os.MkdirAll(target, 0o700)
		case entry.Type().IsRegular():
			data, err := os.ReadFile(name)
			if err != nil {
				return err
			}
			return os.WriteFile(target, data, 0o600)
		}
		return fmt.Errorf("%s: only regular files and directories are allowed in a case", relative)
	})
}

// Load reads every case under root, sorted by name, or root itself when it is one
// case. A directory holding case.json is a case; one without is a group of cases,
// named <group>/<case>, which is how the shared corpus is laid out (by kind: defects,
// clean, traps, ...).
func Load(root string) ([]Case, error) {
	if _, err := os.Stat(filepath.Join(root, "case.json")); err == nil {
		c, err := load(root, filepath.Base(root))
		if err != nil {
			return nil, err
		}
		return []Case{c}, nil
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}
	var cases []Case
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		dir := filepath.Join(root, entry.Name())
		if _, err := os.Stat(filepath.Join(dir, "case.json")); os.IsNotExist(err) {
			members, err := os.ReadDir(dir)
			if err != nil {
				return nil, err
			}
			for _, member := range members {
				if !member.IsDir() {
					continue
				}
				c, err := load(filepath.Join(dir, member.Name()), entry.Name()+"/"+member.Name())
				if os.IsNotExist(err) {
					continue
				}
				if err != nil {
					return nil, err
				}
				cases = append(cases, c)
			}
			continue
		}
		c, err := load(dir, entry.Name())
		if err != nil {
			return nil, err
		}
		cases = append(cases, c)
	}
	if len(cases) == 0 {
		return nil, fmt.Errorf("%s holds no cases (each needs case.json and a repo directory, or base and head directories)", root)
	}
	sort.Slice(cases, func(i, j int) bool { return cases[i].Name < cases[j].Name })
	return cases, nil
}

// load reads one case from dir/case.json, named name unless the file names it; a
// missing case.json is reported as os.ErrNotExist.
func load(dir, name string) (Case, error) {
	data, err := os.ReadFile(filepath.Join(dir, "case.json"))
	if err != nil {
		return Case{}, err
	}
	c := Case{Dir: dir}
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&c); err != nil {
		return Case{}, fmt.Errorf("%s: %v", dir, err)
	}
	if c.Name == "" {
		c.Name = name
	}
	if c.Tolerance == 0 {
		c.Tolerance = defaultTolerance
	}
	if c.Tolerance < 0 || c.Tolerance > 20 {
		return Case{}, fmt.Errorf("%s: tolerance must be 0-20", c.Name)
	}
	for _, e := range c.Expected {
		if ref := e.Support; ref != (report.Citation{}) && (ref.Line < 1 || ref.Path == "" || ref.Path == e.Path || path.Clean(ref.Path) != ref.Path || path.IsAbs(ref.Path) || strings.HasPrefix(ref.Path, "../")) {
			return Case{}, fmt.Errorf("%s: invalid expected caller", c.Name)
		}
		if e.Line < 1 || e.Path == "" || path.Clean(e.Path) != e.Path || path.IsAbs(e.Path) || strings.HasPrefix(e.Path, "../") {
			return Case{}, fmt.Errorf("%s: invalid expected defect %+v", c.Name, e)
		}
	}
	isDir := func(sub string) bool {
		info, err := os.Stat(filepath.Join(dir, sub))
		return err == nil && info.IsDir()
	}
	if !isDir("repo") && !(isDir("base") && isDir("head")) {
		return Case{}, fmt.Errorf("%s: needs a repo directory, or base and head directories", c.Name)
	}
	return c, nil
}

// Score counts how a set of findings relates to a case's labels, and names the
// findings and labels that did not pair up, so a run says what went wrong, not only
// how often.
type Score struct {
	Findings  int      `json:"findings"`
	Matched   int      `json:"matched"`           // findings at an expected defect
	Unmatched int      `json:"unmatched"`         // findings at no expected defect: noise or unlabelled
	Missed    int      `json:"missed"`            // expected defects nothing reported
	Noise     []string `json:"noise,omitempty"`   // each unmatched finding, "path:line title"
	Missing   []string `json:"missing,omitempty"` // each missed label, "path:line"
}

// Match gives each label the closest eligible unclaimed finding. The side
// must match and a labelled caller must match exactly. Ties keep report order.
func Match(c Case, findings []report.Finding) Score {
	claimed := make([]bool, len(findings))
	score := Score{Findings: len(findings)}
	for _, e := range c.Expected {
		best, distance := -1, c.Tolerance+1
		for i, f := range findings {
			if claimed[i] || f.Path != e.Path || f.Removed != e.Removed {
				continue
			}
			if e.Support != (report.Citation{}) && e.Support != f.Support {
				continue
			}
			delta := max(f.Line, e.Line) - min(f.Line, e.Line)
			if delta < distance {
				best, distance = i, delta
			}
		}
		if best < 0 {
			score.Missing = append(score.Missing, fmt.Sprintf("%s:%d%s", e.Path, e.Line, report.Finding{Removed: e.Removed}.SideLabel()))
			continue
		}
		claimed[best] = true
		score.Matched++
	}
	for i, f := range findings {
		if !claimed[i] {
			score.Noise = append(score.Noise, fmt.Sprintf("%s:%d%s %s", f.Path, f.Line, f.SideLabel(), f.Title))
		}
	}
	score.Missed = len(score.Missing)
	score.Unmatched = len(score.Noise)
	return score
}

// Run is one attempt at one case.
type Run struct {
	Case             string           `json:"case"`
	Attempt          int              `json:"attempt"`
	Outcome          report.Outcome   `json:"outcome"`
	Reason           string           `json:"reason,omitempty"`
	Title            string           `json:"title,omitempty"`
	Summary          string           `json:"summary,omitempty"`
	Score            Score            `json:"score"`
	Findings         []report.Finding `json:"findings,omitempty"`
	ElapsedMillis    int64            `json:"elapsed_millis"`
	Requests         int              `json:"requests"`
	ToolCalls        int              `json:"tool_calls"`
	PromptTokens     int64            `json:"prompt_tokens"`
	CompletionTokens int64            `json:"completion_tokens"`
	UsageKnown       bool             `json:"usage_known"`

	Log string `json:"-"` // the reviewer's own output, shown for a run that did not complete
}

// Summary aggregates runs. Precision and recall are omitted when undefined, never
// reported as zero. Labels are assumed complete, so Unmatched counts as noise.
type Summary struct {
	Runs               int      `json:"runs"`
	Incomplete         int      `json:"incomplete_runs"` // partial, failed or cancelled
	Findings           int      `json:"findings"`
	Matched            int      `json:"matched"`
	Unmatched          int      `json:"unmatched"`
	Missed             int      `json:"missed"`
	Precision          *float64 `json:"precision,omitempty"`
	Recall             *float64 `json:"recall,omitempty"`
	CleanRuns          int      `json:"clean_case_runs"`
	CleanRunsWithNoise int      `json:"clean_case_runs_with_findings"`
	CleanPasses        int      `json:"clean_case_passes"`
	ElapsedMillis      int64    `json:"elapsed_millis"`
	Requests           int      `json:"requests"`
	PromptTokens       int64    `json:"prompt_tokens"`
	CompletionTokens   int64    `json:"completion_tokens"`
	AllUsageKnown      bool     `json:"all_usage_known"`
}

// Summarize totals runs against their cases.
func Summarize(cases []Case, runs []Run) Summary {
	byName := map[string]Case{}
	for _, c := range cases {
		byName[c.Name] = c
	}
	s := Summary{Runs: len(runs), AllUsageKnown: true}
	expected := 0
	for _, r := range runs {
		c := byName[r.Case]
		if r.Outcome != report.Completed {
			s.Incomplete++
		}
		s.ElapsedMillis += r.ElapsedMillis
		s.Requests += r.Requests
		s.PromptTokens += r.PromptTokens
		s.CompletionTokens += r.CompletionTokens
		s.AllUsageKnown = s.AllUsageKnown && r.UsageKnown
		if r.Outcome == report.Failed || r.Outcome == report.Cancelled {
			continue
		}
		expected += len(c.Expected)
		s.Findings += r.Score.Findings
		s.Matched += r.Score.Matched
		s.Unmatched += r.Score.Unmatched
		s.Missed += r.Score.Missed
		if len(c.Expected) == 0 {
			s.CleanRuns++
			if r.Score.Findings > 0 {
				s.CleanRunsWithNoise++
			} else if r.Outcome == report.Completed {
				s.CleanPasses++
			}
		}
	}
	if s.Findings > 0 {
		p := float64(s.Matched) / float64(s.Findings)
		s.Precision = &p
	}
	if expected > 0 {
		r := float64(s.Matched) / float64(expected)
		s.Recall = &r
	}
	return s
}
