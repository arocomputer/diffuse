package records

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/arocomputer/diffuse/src/core"
	"github.com/arocomputer/diffuse/src/engine"
)

func store(t *testing.T) *Store {
	t.Helper()
	t.Setenv("DIFFUSE_HOME", t.TempDir())
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func result(outcome core.Outcome, findings int) engine.ReviewResult {
	var r engine.ReviewResult
	r.Report = core.ReviewReport{Outcome: outcome, Findings: make([]core.Finding, findings)}
	return r
}

func TestIDDependsOnInputAndProfile(t *testing.T) {
	identity := core.ChangeIdentity{HeadSHA: "a", BaseSHA: "b", WorkspaceDigest: "c", DiffDigest: "d", ContextDigest: "e"}
	first := ID(identity, "p1")
	if first != ID(identity, "p1") || first == ID(identity, "p2") || len(first) != 16 {
		t.Fatal("ID must be stable per profile and change with it")
	}
	identity.DiffDigest = "other"
	if first == ID(identity, "p1") {
		t.Fatal("ID ignored the diff")
	}
}

func TestBeginFinishRoundTripAndPrivatePermissions(t *testing.T) {
	s := store(t)
	id := "0123456789abcdef"
	now := time.Unix(1000, 0).UTC()
	if err := s.Begin(id, strings.Repeat("a", 40), now); err != nil {
		t.Fatal(err)
	}
	record, err := s.Get(id)
	if err != nil || record.State != Running || record.Effective() != Running {
		t.Fatalf("running record: %+v %v", record, err)
	}
	if err := s.Finish(id, result(core.Completed, 2), now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	record, err = s.Get(id[:6])
	if err != nil || record.State != Completed || len(record.Result.Report.Findings) != 2 || record.PID != 0 {
		t.Fatalf("finished record: %+v %v", record, err)
	}
	info, err := os.Stat(s.path(id))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v %v", info, err)
	}
}

func TestRunningRecordOfADeadProcessIsInterrupted(t *testing.T) {
	s := store(t)
	id := "aaaaaaaaaaaaaaaa"
	if err := s.Begin(id, strings.Repeat("a", 40), time.Now()); err != nil {
		t.Fatal(err)
	}
	record, _ := s.Get(id)
	record.PID = 1<<31 - 2 // no such process
	if record.Effective() != Interrupted {
		t.Fatal("dead process was reported as running")
	}
}

func TestGetPrefixLatestListAndPrune(t *testing.T) {
	s := store(t)
	head := strings.Repeat("b", 40)
	base := time.Unix(2000, 0).UTC()
	for i, id := range []string{"aaaa000000000001", "aaaa000000000002", "bbbb000000000003"} {
		if err := s.Begin(id, head, base.Add(time.Duration(i)*time.Second)); err != nil {
			t.Fatal(err)
		}
		if err := s.Finish(id, result(core.Completed, 0), base.Add(time.Duration(i)*time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Get("aaaa"); err != ErrAmbiguous {
		t.Fatalf("ambiguous prefix: %v", err)
	}
	if _, err := s.Get("zzzz"); err != ErrNotFound {
		t.Fatalf("missing: %v", err)
	}
	if _, err := s.Get("aa"); err != ErrNotFound {
		t.Fatalf("short prefix: %v", err)
	}
	if latest, err := s.Latest(head[:8]); err != nil || latest.ID != "bbbb000000000003" {
		t.Fatalf("latest: %+v %v", latest, err)
	}
	if _, err := s.Latest("ffff"); err != ErrNotFound {
		t.Fatal("latest matched the wrong head")
	}
	if list, _ := s.List(2); len(list) != 2 || list[0].ID != "bbbb000000000003" {
		t.Fatalf("list: %+v", list)
	}
	if removed, err := s.Prune(1); err != nil || removed != 2 {
		t.Fatalf("prune: %d %v", removed, err)
	}
	if list, _ := s.List(0); len(list) != 1 || list[0].ID != "bbbb000000000003" {
		t.Fatalf("after prune: %+v", list)
	}
}

func TestCorruptAndUnrelatedFilesAreSkipped(t *testing.T) {
	s := store(t)
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(s.dir, "cccccccccccccccc.json"), []byte("{not json"), 0o600)
	os.WriteFile(filepath.Join(s.dir, "notes.txt"), []byte("x"), 0o600)
	if list, err := s.List(0); err != nil || len(list) != 0 {
		t.Fatalf("list: %+v %v", list, err)
	}
	if _, err := s.Get("cccccccccccccccc"); err == nil || err == ErrNotFound {
		t.Fatalf("corrupt record error = %v", err)
	}
}
