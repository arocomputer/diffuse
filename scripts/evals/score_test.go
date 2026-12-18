package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/arocomputer/diffuse/src/engine"
	"github.com/arocomputer/diffuse/src/engine/capture"
	"github.com/arocomputer/diffuse/src/engine/report"
)

func finding(path string, line int) report.Finding {
	return report.Finding{Path: path, Line: line, Title: "t"}
}

func counts(s Score) [4]int { return [4]int{s.Findings, s.Matched, s.Unmatched, s.Missed} }

func TestMatchPairsEachFindingWithAtMostOneExpectedDefect(t *testing.T) {
	c := Case{Tolerance: 3, Expected: []Expected{{Path: "a.go", Line: 10}, {Path: "b.go", Line: 5}}}
	score := Match(c, []report.Finding{finding("a.go", 12), finding("a.go", 10), finding("c.go", 1)})
	if counts(score) != [4]int{3, 1, 2, 1} || strings.Join(score.Noise, ";") != "a.go:12 t;c.go:1 t" || strings.Join(score.Missing, ";") != "b.go:5" {
		t.Fatalf("score = %+v", score)
	}
	if got := Match(c, []report.Finding{finding("a.go", 14)}); got.Matched != 0 || got.Missed != 2 {
		t.Fatalf("outside tolerance matched: %+v", got)
	}
	if got := Match(Case{}, []report.Finding{finding("a.go", 1)}); counts(got) != [4]int{1, 0, 1, 0} {
		t.Fatalf("clean case: %+v", got)
	}
}

func TestMatchRequiresLabeledSideAndCaller(t *testing.T) {
	ref := report.Citation{Path: "caller.go", Line: 7}
	c := Case{Expected: []Expected{{Path: "a.go", Line: 3, Removed: true, Support: ref}}}
	f := finding("a.go", 3)
	f.Support = ref
	if Match(c, []report.Finding{f}).Matched != 0 {
		t.Fatal("head finding matched a removal")
	}
	f.Removed = true
	f.Support.Line++
	if Match(c, []report.Finding{f}).Matched != 0 {
		t.Fatal("wrong caller matched")
	}
}

func TestSummarizeOmitsUndefinedRatesAndCountsNoiseOnCleanCases(t *testing.T) {
	cases := []Case{{Name: "bug", Expected: []Expected{{Path: "a.go", Line: 1}}}, {Name: "clean"}}
	runs := []Run{
		{Case: "bug", Outcome: report.Completed, Score: Score{Findings: 2, Matched: 1, Unmatched: 1}, UsageKnown: true},
		{Case: "clean", Outcome: report.Partial, Score: Score{Findings: 1, Unmatched: 1}, UsageKnown: false},
	}
	s := Summarize(cases, runs)
	if s.Incomplete != 1 || s.CleanRuns != 1 || s.CleanRunsWithNoise != 1 || s.AllUsageKnown || s.Precision == nil || *s.Precision != 1.0/3 || s.Recall == nil || *s.Recall != 1 {
		t.Fatalf("summary = %+v", s)
	}
	empty := Summarize(cases, []Run{{Case: "clean", Outcome: report.Completed, UsageKnown: true}})
	if empty.Precision != nil || empty.Recall != nil {
		t.Fatal("rates must be omitted when there is nothing to divide")
	}
}

func TestCleanPassRequiresCompletionWithoutFindings(t *testing.T) {
	runs := []Run{
		{Case: "clean", Outcome: report.Completed},
		{Case: "clean", Outcome: report.Partial},
		{Case: "clean", Outcome: report.Completed, Score: Score{Findings: 1, Unmatched: 1}},
		{Case: "clean", Outcome: report.Failed},
	}
	s := Summarize([]Case{{Name: "clean"}}, runs)
	if s.CleanRuns != 3 || s.CleanPasses != 1 || s.CleanRunsWithNoise != 1 {
		t.Fatalf("clean cases = %+v", s)
	}
}

func writeCase(t *testing.T, root, name, body string, repo bool) {
	t.Helper()
	dir := filepath.Join(root, name)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "case.json"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if repo {
		if err := os.MkdirAll(filepath.Join(dir, "repo"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
}

func TestLoadValidatesCases(t *testing.T) {
	root := t.TempDir()
	writeCase(t, root, "b-case", `{"expected":[{"path":"a.go","line":3}]}`, true)
	writeCase(t, root, "a-case", `{"name":"first","base":"main","expected":[]}`, true)
	cases, err := Load(root)
	if err != nil || len(cases) != 2 || cases[0].Name != "b-case" || cases[1].Name != "first" || cases[0].Tolerance != defaultTolerance {
		t.Fatalf("cases = %+v err %v", cases, err)
	}
	for name, body := range map[string]string{
		"unknown": `{"expceted":[]}`, "line": `{"expected":[{"path":"a.go","line":0}]}`,
		"path": `{"expected":[{"path":"../x","line":1}]}`, "tolerance": `{"tolerance":99,"expected":[]}`,
	} {
		bad := t.TempDir()
		writeCase(t, bad, name, body, true)
		if _, err := Load(bad); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	norepo := t.TempDir()
	writeCase(t, norepo, "x", `{"expected":[]}`, false)
	if _, err := Load(norepo); err == nil {
		t.Error("a case without a repo was accepted")
	}
	grouped := t.TempDir()
	writeCase(t, grouped, filepath.Join("defects", "one"), `{"language":"go","expected":[]}`, true)
	writeCase(t, grouped, filepath.Join("clean", "two"), `{"expected":[]}`, true)
	if cases, err := Load(grouped); err != nil || len(cases) != 2 || cases[0].Name != "clean/two" || cases[1].Name != "defects/one" || cases[1].Language != "go" {
		t.Fatalf("grouped cases = %+v err %v", cases, err)
	}
	if _, err := Load(t.TempDir()); err == nil {
		t.Error("an empty root was accepted")
	}
}

func TestSharedCorpusLabelsPointAtRealChangedLines(t *testing.T) {
	cases, err := Load("../../evals")
	if err != nil {
		t.Fatal(err)
	}
	if len(cases) < 6 {
		t.Fatalf("expected the shared corpus, found %d cases", len(cases))
	}
	for _, c := range cases {
		dir, base, working, cleanup, err := c.Open(context.Background())
		if err != nil {
			t.Fatal(c.Name, err)
		}
		prepared, err := engine.Prepare(context.Background(), dir, engine.Preparation{Capture: capture.Options{Base: base, Committed: !working}})
		if err != nil {
			cleanup()
			t.Fatal(c.Name, err)
		}
		cleanup()
		request := prepared.Request()
		if len(request.ChangedFiles) == 0 {
			t.Errorf("%s: the change is empty", c.Name)
		}
		for _, e := range c.Expected {
			alternate := e.Alternate == 0
			found := false
			for _, line := range request.Lines {
				alternate = alternate || line.Path == e.Path && line.Line == e.Alternate && line.Removed != e.Removed
				found = found || (line.Path == e.Path && line.Line == e.Line && line.Removed == e.Removed)
			}
			if ref := e.Support; ref.Path != "" {
				read, err := prepared.Source().Read(t.Context(), "head", ref.Path, ref.Line, 1)
				if err != nil || len(read.Lines) != 1 {
					t.Errorf("%s: missing caller %+v", c.Name, ref)
				}
			}
			if !found || !alternate {
				t.Errorf("%s: expected defect %+v is not a changed line", c.Name, e)
			}
		}
	}
}

func TestDiagnosticsNeverRelaxThePrimaryMatch(t *testing.T) {
	ref := report.Citation{Path: "caller.go", Line: 2}
	c := Case{Expected: []Expected{{Path: "a.go", Line: 5, Alternate: 7, Severity: report.P1, Support: ref}}}
	score := Match(c, []report.Finding{{Path: "a.go", Line: 7, Removed: true, Severity: report.P0}})
	if score.Matched != 0 || score.Missed != 1 || score.Unmatched != 1 || score.Detected != 1 || score.Opposite != 1 || score.Cited != 0 || score.Callers != 1 || score.Overrated != 1 {
		t.Fatal(score)
	}
}

func TestStableCasesRequireCompletedReviewsAndConsistentPriorities(t *testing.T) {
	a := Run{Case: "one", Outcome: report.Completed, Findings: []report.Finding{{Line: 2, Severity: report.P1}}}
	b := Run{Case: "two", Outcome: report.Completed}
	c := Run{Case: "three", Outcome: report.Partial}
	changed := a
	changed.Findings = []report.Finding{{Line: 2, Severity: report.P0}}
	got := Summarize(nil, []Run{a, changed, b, b, c, c})
	if got.RepeatedCases != 3 || got.StableCases != 1 {
		t.Fatal(got)
	}
}
