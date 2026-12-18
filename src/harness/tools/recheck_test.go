package tools

import (
	"strings"
	"testing"

	"github.com/arocomputer/diffuse/src/engine/report"
)

func TestPriorIssueNeedsFreshHeadEvidence(t *testing.T) {
	req, source := toolsChange()
	req.ChangedFiles = []string{"code.go"}
	req.Reported = []string{"code.go:1 Bad sum"}
	s := NewSession(source, req, nil, nil)
	const check = `{"index":1,"status":"persists","path":"code.go","line":2,"evidence":"return a - b","reason":"The current implementation still subtracts."}`
	const finish = `{"new_findings":0,"outcome":"completed","title":"Update the example behavior","summary":"Arithmetic changed.","reason":""}`
	accept(t, s, "read", `{"side":"base","path":"code.go","start":1,"count":3}`)
	reject(t, s, "recheck", check, "inspect")
	accept(t, s, "read", `{"side":"head","path":"code.go","start":1,"count":3}`)
	reject(t, s, "finish", finish, "recheck earlier finding 1")
	reject(t, s, "recheck", strings.Replace(check, "a - b", "a + b", 1), "quote")
	if got := s.Report(); got.Rechecks[0].Status != "unverified" || report.Validate(req, got) != nil {
		t.Fatal(got)
	}
	accept(t, s, "recheck", check)
	accept(t, s, "finish", finish)
	r := s.Report()
	if r.IssueCount() != 1 || len(r.Findings) != 0 || report.Validate(req, r) != nil {
		t.Fatal(r)
	}
	r.Rechecks[0].Previous = "made up"
	if report.Validate(req, r) == nil {
		t.Fatal("accepted a different prior issue")
	}
}

func TestReintroducedIssueAtMovedLineCountsOnce(t *testing.T) {
	req, source := toolsChange()
	req.ChangedFiles = []string{"code.go"}
	req.Reported = []string{report.FixedPrefix + "code.go:8 Bad sum"}
	s := NewSession(source, req, nil, nil)
	accept(t, s, "read", `{"side":"head","path":"code.go","start":1,"count":3}`)
	accept(t, s, "recheck", `{"index":1,"status":"persists","path":"code.go","line":2,"evidence":"return a - b","reason":"Subtraction has returned."}`)
	accept(t, s, "finish", `{"new_findings":0,"outcome":"completed","title":"Change the operator","summary":"Arithmetic changed.","reason":""}`)
	r := s.Report()
	if r.IssueCount() != 1 || r.Rechecks[0].Status != "regressed" || report.Validate(req, r) != nil {
		t.Fatal(r)
	}
}
