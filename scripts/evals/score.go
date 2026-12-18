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
	Severity  report.Severity `json:"severity,omitempty"`
	Alternate int             `json:"opposite_line,omitempty"`
	Removed   bool            `json:"removed,omitempty"`
	Support   report.Citation `json:"support,omitzero"`
	Path      string          `json:"path"`
	Line      int             `json:"line"`
}

// Case describes a labelled change. An empty Expected list marks a clean change.
type Case struct {
	Name      string     `json:"name"`
	Language  string     `json:"language,omitempty"`
	Base      string     `json:"base,omitempty"`
	Working   bool       `json:"working,omitempty"`
	Tolerance int        `json:"tolerance,omitempty"`
	Expected  []Expected `json:"expected"`
	Verify    bool       `json:"-"`
	Dir       string     `json:"-"`
}

func (c Case) Repo() string { return filepath.Join(c.Dir, "repo") }

// Open uses the case repository or builds one from the base and head trees. Call cleanup when done.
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

// Load accepts a single case or a directory of cases grouped by name.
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
		if e.Alternate < 0 || e.Severity != "" && e.Severity.Rank() > 2 {
			return Case{}, fmt.Errorf("%s: invalid opposite line or severity", c.Name)
		}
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

// Diagnostics separates recognition and prioritization from the original location score.
type Diagnostics struct {
	Detected  int `json:"detected"`
	Exact     int `json:"exact_anchors"`
	Opposite  int `json:"opposite_anchors"`
	Callers   int `json:"callers_expected"`
	Cited     int `json:"callers_correct"`
	Rated     int `json:"severity_expected"`
	Correct   int `json:"severity_correct"`
	Overrated int `json:"severity_too_high"`
}

func (d *Diagnostics) record(e Expected, f report.Finding) {
	d.Detected++
	if e.Removed != f.Removed {
		d.Opposite++
	} else if e.Line == f.Line {
		d.Exact++
	}
	if e.Support.Path != "" {
		d.Callers++
		if e.Support == f.Support {
			d.Cited++
		}
	}
	if e.Severity != "" {
		d.Rated++
		if e.Severity == f.Severity {
			d.Correct++
		} else if f.Severity.Rank() < e.Severity.Rank() {
			d.Overrated++
		}
	}
}

// Score includes unpaired findings and labels for manual review.
type Score struct {
	Diagnostics
	Findings  int      `json:"findings"`
	Matched   int      `json:"matched"`
	Unmatched int      `json:"unmatched"`
	Missed    int      `json:"missed"`
	Noise     []string `json:"noise,omitempty"`
	Missing   []string `json:"missing,omitempty"`
}

// Match gives each label the closest eligible unclaimed finding. The side
// must match and a labelled caller must match exactly. Ties keep report order.
func Match(c Case, findings []report.Finding) Score {
	claimed := make([]bool, len(findings))
	var missed []Expected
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
			missed = append(missed, e)
			score.Missing = append(score.Missing, fmt.Sprintf("%s:%d%s", e.Path, e.Line, report.Finding{Removed: e.Removed}.SideLabel()))
			continue
		}
		claimed[best] = true
		score.record(e, findings[best])
		score.Matched++
	}
	for i, f := range findings {
		if !claimed[i] {
			score.Noise = append(score.Noise, fmt.Sprintf("%s:%d%s %s", f.Path, f.Line, f.SideLabel(), f.Title))
		}
	}
	for _, e := range missed {
		for i, f := range findings {
			if claimed[i] || f.Path != e.Path {
				continue
			}
			if (f.Removed == e.Removed && f.Line == e.Line) || (f.Removed != e.Removed && e.Alternate > 0 && f.Line == e.Alternate) {
				score.record(e, f)
				claimed[i] = true
				break
			}
		}
	}
	score.Missed = len(score.Missing)
	score.Unmatched = len(score.Noise)
	return score
}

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

	Log string `json:"-"`
}

// Summary aggregates runs. Precision and recall are omitted when undefined, never
// reported as zero. Labels are assumed complete, so Unmatched counts as noise.
type Summary struct {
	Diagnostics
	ToolCalls          int      `json:"tool_calls"`
	RepeatedCases      int      `json:"repeated_cases"`
	StableCases        int      `json:"stable_cases"`
	Runs               int      `json:"runs"`
	Incomplete         int      `json:"incomplete_runs"`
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

func Summarize(cases []Case, runs []Run) Summary {
	byName := map[string]Case{}
	for _, c := range cases {
		byName[c.Name] = c
	}
	s := Summary{Runs: len(runs), AllUsageKnown: true}
	type attempts struct {
		first    string
		count    int
		unstable bool
	}
	repeats := map[string]attempts{}
	expected := 0
	for _, r := range runs {
		a := repeats[r.Case]
		var signatures []string
		for _, f := range r.Findings {
			signatures = append(signatures, fmt.Sprintf("%s:%d:%t:%s:%s:%d", f.Path, f.Line, f.Removed, f.Severity, f.Support.Path, f.Support.Line))
		}
		sort.Strings(signatures)
		signature := strings.Join(signatures, "\n")
		if a.count == 0 {
			a.first = signature
		}
		a.count++
		a.unstable = a.unstable || r.Outcome != report.Completed || signature != a.first
		repeats[r.Case] = a
		s.ToolCalls += r.ToolCalls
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
		s.Detected += r.Score.Detected
		s.Exact += r.Score.Exact
		s.Opposite += r.Score.Opposite
		s.Callers += r.Score.Callers
		s.Cited += r.Score.Cited
		s.Rated += r.Score.Rated
		s.Correct += r.Score.Correct
		s.Overrated += r.Score.Overrated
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
	for _, a := range repeats {
		if a.count > 1 {
			s.RepeatedCases++
			if !a.unstable {
				s.StableCases++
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
