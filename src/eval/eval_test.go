package eval

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/arocomputer/diffuse/src/core"
)

func finding(path string, line int) core.Finding { return core.Finding{Path: path, Line: line} }

func TestMatchPairsEachFindingWithAtMostOneExpectedDefect(t *testing.T) {
	c := Case{Tolerance: 3, Expected: []Expected{{"a.go", 10}, {"b.go", 5}}}
	score := Match(c, []core.Finding{finding("a.go", 12), finding("a.go", 11), finding("c.go", 1)})
	if score != (Score{Findings: 3, Matched: 1, Unmatched: 2, Missed: 1}) {
		t.Fatalf("score = %+v", score)
	}
	if got := Match(c, []core.Finding{finding("a.go", 14)}); got.Matched != 0 || got.Missed != 2 {
		t.Fatalf("outside tolerance matched: %+v", got)
	}
	if got := Match(Case{}, []core.Finding{finding("a.go", 1)}); got != (Score{Findings: 1, Unmatched: 1}) {
		t.Fatalf("clean case: %+v", got)
	}
}

func TestSummarizeOmitsUndefinedRatesAndCountsNoiseOnCleanCases(t *testing.T) {
	cases := []Case{{Name: "bug", Expected: []Expected{{"a.go", 1}}}, {Name: "clean"}}
	runs := []Run{
		{Case: "bug", Outcome: core.Completed, Score: Score{Findings: 2, Matched: 1, Unmatched: 1}, UsageKnown: true},
		{Case: "clean", Outcome: core.Partial, Score: Score{Findings: 1, Unmatched: 1}, UsageKnown: false},
	}
	s := Summarize(cases, runs)
	if s.Incomplete != 1 || s.CleanRuns != 1 || s.CleanRunsWithNoise != 1 || s.AllUsageKnown || s.Precision == nil || *s.Precision != 1.0/3 || s.Recall == nil || *s.Recall != 1 {
		t.Fatalf("summary = %+v", s)
	}
	empty := Summarize(cases, []Run{{Case: "clean", Outcome: core.Completed, UsageKnown: true}})
	if empty.Precision != nil || empty.Recall != nil {
		t.Fatal("rates must be omitted when there is nothing to divide")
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
	if _, err := Load(t.TempDir()); err == nil {
		t.Error("an empty root was accepted")
	}
}
