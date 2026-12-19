package capture

import (
	"strings"
	"testing"

	"github.com/arocomputer/diffuse/src/engine/report"
)

func TestGoLeadsFollowChangedInputsWithinThePackage(t *testing.T) {
	s := NewSource(Snapshot{Files: map[string]File{
		"pkg/write.go": {Content: []byte(`package output
//line alias.go:10
func write(kind string, opts Options) string {
 switch kind {
 case "plain":
    opts := "plain"
    return opts
 default:
    if opts.Wrap {return "wrapped"}
    return "normal"
 }
}
`)},
		"pkg/other.go":      {Content: []byte("package unrelated\nfunc wrong() { write(s,o) }")},
		"pkg/run.go":        {Content: []byte("package output\nfunc run() { o := Options{Wrap:true}; write(s,o) }")},
		"pkg/write_test.go": {Content: []byte("package output\nfunc TestWrite() { write(s,o) }")},
	}})
	leads := s.GoLeads(t.Context(), []report.ChangedLine{{Path: "pkg/write.go", Line: 7}, {Path: "pkg/write.go", Line: 3}, {Path: "pkg/run.go", Line: 2, Removed: true}})
	if len(leads) != 1 {
		t.Fatal(leads)
	}
	for _, want := range []string{"pkg/write.go:3-12 write signature", "returns[7]", "if[9]", `opts used [8], absent [5 case "plain"]`, "caller pkg/run.go:2", "test pkg/write_test.go:2"} {
		if !strings.Contains(leads[0], want) {
			t.Fatalf("missing %q in %s", want, leads[0])
		}
	}
}

func TestDeletedGuardPointsInsideTheSurvivingFunction(t *testing.T) {
	s := NewSource(Snapshot{Files: map[string]File{
		"list.go": {Content: []byte("package list\nfunc first(xs []int) int {\nreturn xs[0]\n}\nfunc last() {}\n")},
		"mail.go": {Content: []byte("package list\nfunc run() { first(nil) }")},
	}})
	leads := s.GoLeads(t.Context(), []report.ChangedLine{{Path: "list.go", Line: 3, Removed: true}, {Path: "list.go", Line: 4, Removed: true}, {Path: "list.go", Line: 5, Removed: true}})
	if len(leads) != 1 || leads[0] != "list.go:2-4 first caller mail.go:2" {
		t.Fatal(leads)
	}
}

func TestGoLeadsLinkAChangedWriteToAnUnchangedCondition(t *testing.T) {
	s := NewSource(Snapshot{Files: map[string]File{
		"load.go": {Content: []byte("package mail\nfunc load(m *Mail) {\nm.Attachments = files()\n}\n")},
		"send.go": {Content: []byte(`package mail
//line other.go:99
func send(m, other Mail) {
 if len(other.Attachments)>0 {return}
 if !preview && len(m.Attachments)>0 { sendFiles() }
}`)},
	}})
	edits := []report.ChangedLine{{Path: "load.go", Line: 3}}
	got := s.GoLeads(t.Context(), edits)
	if len(got) == 0 || got[0] != "write load.go:3 m.Attachments = files() → possible guard send.go:5 if !preview && len(m.Attachments)>0" {
		t.Fatal(got)
	}
}

func TestGoLeadsDistinguishLostErrorsFromExplicitFailures(t *testing.T) {
	s := NewSource(Snapshot{Files: map[string]File{
		"load.go": {Content: []byte(`package mail
func recipients() []string {
    list,err:=query()
    if err!=nil {
        log(err)
        return nil
    }
    return list
}
func checked() ([]string,error) {
    list,err:=query()
    if err!=nil {return nil,err}
    return list,nil
}`)},
		"run.go": {Content: []byte("package mail\nfunc send(){deliver(recipients())}")},
	}})
	leads := s.GoLeads(t.Context(), []report.ChangedLine{{Path: "load.go", Line: 6}, {Path: "load.go", Line: 12}})
	if len(leads) != 2 || !strings.Contains(leads[0], "error at 4 → return nil at 6 caller run.go:2") || strings.Contains(leads[1], "→") {
		t.Fatal(leads)
	}
}
