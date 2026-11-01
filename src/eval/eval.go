// Package eval scores a review profile against changes whose real defects are
// known. Cases are operator-owned and live outside the repository; this package
// only loads them and counts matches, so it never needs a provider.
package eval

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

	"github.com/arocomputer/diffuse/src/core"
	"github.com/arocomputer/diffuse/src/engine"
)

const defaultTolerance = 3

// Expected is a true defect: a changed head-side line a good review reports.
type Expected struct {
	Path string `json:"path"`
	Line int    `json:"line"`
}

// Case is a labelled change. Its Git repository is the "repo" directory beside
// case.json. A case with no Expected defects is a clean change: any finding on it
// is noise.
type Case struct {
	Name      string     `json:"name"`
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

// Load reads every <root>/<case>/case.json, sorted by name.
func Load(root string) ([]Case, error) {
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
		data, err := os.ReadFile(filepath.Join(dir, "case.json"))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		c := Case{Dir: dir}
		decoder := json.NewDecoder(strings.NewReader(string(data)))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&c); err != nil {
			return nil, fmt.Errorf("%s: %v", dir, err)
		}
		if c.Name == "" {
			c.Name = entry.Name()
		}
		if c.Tolerance == 0 {
			c.Tolerance = defaultTolerance
		}
		if c.Tolerance < 0 || c.Tolerance > 20 {
			return nil, fmt.Errorf("%s: tolerance must be 0-20", c.Name)
		}
		for _, e := range c.Expected {
			if e.Line < 1 || e.Path == "" || path.Clean(e.Path) != e.Path || path.IsAbs(e.Path) || strings.HasPrefix(e.Path, "../") {
				return nil, fmt.Errorf("%s: invalid expected defect %+v", c.Name, e)
			}
		}
		isDir := func(sub string) bool {
			info, err := os.Stat(filepath.Join(dir, sub))
			return err == nil && info.IsDir()
		}
		if !isDir("repo") && !(isDir("base") && isDir("head")) {
			return nil, fmt.Errorf("%s: needs a repo directory, or base and head directories", c.Name)
		}
		cases = append(cases, c)
	}
	if len(cases) == 0 {
		return nil, fmt.Errorf("%s holds no cases (each needs case.json and a repo directory)", root)
	}
	sort.Slice(cases, func(i, j int) bool { return cases[i].Name < cases[j].Name })
	return cases, nil
}

// Score counts how a set of findings relates to a case's labels.
type Score struct {
	Findings  int `json:"findings"`
	Matched   int `json:"matched"`   // findings at an expected defect
	Unmatched int `json:"unmatched"` // findings at no expected defect: noise or unlabelled
	Missed    int `json:"missed"`    // expected defects nothing reported
}

// Match pairs each finding with at most one unclaimed expected defect in the same
// file within the case's line tolerance.
func Match(c Case, findings []core.Finding) Score {
	claimed := make([]bool, len(c.Expected))
	score := Score{Findings: len(findings)}
	for _, finding := range findings {
		hit := false
		for i, e := range c.Expected {
			if !claimed[i] && e.Path == finding.Path && finding.Line >= e.Line-c.Tolerance && finding.Line <= e.Line+c.Tolerance {
				claimed[i], hit = true, true
				break
			}
		}
		if hit {
			score.Matched++
		} else {
			score.Unmatched++
		}
	}
	score.Missed = len(c.Expected) - score.Matched
	return score
}

// Run is one attempt at one case.
type Run struct {
	Case             string               `json:"case"`
	Attempt          int                  `json:"attempt"`
	Outcome          core.Outcome         `json:"outcome"`
	Reason           string               `json:"reason,omitempty"`
	Score            Score                `json:"score"`
	ElapsedMillis    int64                `json:"elapsed_millis"`
	Requests         int                  `json:"requests"`
	ToolCalls        int                  `json:"tool_calls"`
	PromptTokens     int64                `json:"prompt_tokens"`
	CompletionTokens int64                `json:"completion_tokens"`
	UsageKnown       bool                 `json:"usage_known"`
	Dropped          int                  `json:"dropped_by_verification,omitempty"`
	Verification     *engine.Verification `json:"verification,omitempty"`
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
		expected += len(c.Expected)
		if r.Outcome != core.Completed {
			s.Incomplete++
		}
		s.Findings += r.Score.Findings
		s.Matched += r.Score.Matched
		s.Unmatched += r.Score.Unmatched
		s.Missed += r.Score.Missed
		if len(c.Expected) == 0 {
			s.CleanRuns++
			if r.Score.Findings > 0 {
				s.CleanRunsWithNoise++
			}
		}
		s.ElapsedMillis += r.ElapsedMillis
		s.Requests += r.Requests
		s.PromptTokens += r.PromptTokens
		s.CompletionTokens += r.CompletionTokens
		s.AllUsageKnown = s.AllUsageKnown && r.UsageKnown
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
