package sessions

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/arocomputer/diffuse/src/engine"
	"github.com/arocomputer/diffuse/src/engine/report"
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

func result(outcome report.Outcome, findings int) engine.ReviewResult {
	var r engine.ReviewResult
	r.Report = report.Report{Outcome: outcome, Findings: make([]report.Finding, findings)}
	return r
}

func TestBeginFinishRoundTripAndPrivatePermissions(t *testing.T) {
	s := store(t)
	id := "0123456789abcdef"
	now := time.Unix(1000, 0).UTC()
	if err := s.Begin(id, strings.Repeat("a", 40), Scope{}, now); err != nil {
		t.Fatal(err)
	}
	record, err := s.Get(id)
	if err != nil || record.State != Running || record.Effective() != Running {
		t.Fatalf("running record: %+v %v", record, err)
	}
	if err := s.Finish(id, result(report.Completed, 2), "", now.Add(time.Minute)); err != nil {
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
	if err := s.Begin(id, strings.Repeat("a", 40), Scope{}, time.Now()); err != nil {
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
		if err := s.Begin(id, head, Scope{}, base.Add(time.Duration(i)*time.Second)); err != nil {
			t.Fatal(err)
		}
		if err := s.Finish(id, result(report.Completed, 0), "", base.Add(time.Duration(i)*time.Second)); err != nil {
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
}

func TestFinishKeepsOnlyTheNewestRecordsAutomatically(t *testing.T) {
	s := store(t)
	head := strings.Repeat("d", 40)
	base := time.Unix(5000, 0).UTC()
	running := "ffff000000000001"
	if err := s.Begin(running, head, Scope{}, base.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < retain+5; i++ {
		id := fmt.Sprintf("%016x", i+1)
		if err := s.Begin(id, head, Scope{}, base.Add(time.Duration(i)*time.Second)); err != nil {
			t.Fatal(err)
		}
		if err := s.Finish(id, result(report.Completed, 0), "", base.Add(time.Duration(i)*time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	list, err := s.List(0)
	if err != nil || len(list) != retain+1 {
		t.Fatalf("kept %d records, want %d finished plus the running one (%v)", len(list), retain, err)
	}
	if _, err := s.Get(running); err != nil {
		t.Fatalf("a running review must never be trimmed: %v", err)
	}
	if list[0].ID != fmt.Sprintf("%016x", retain+5) {
		t.Fatalf("the newest record must survive: %s", list[0].ID)
	}
	if _, err := s.Get(fmt.Sprintf("%016x", 1)); err != ErrNotFound {
		t.Fatalf("the oldest record must be gone: %v", err)
	}
}

func TestUnknownSavedSeverityReadsAsUnrated(t *testing.T) {
	s := store(t)
	id := "0123456789abcdef"
	saved := result(report.Completed, 2)
	saved.Report.Findings[0].Severity = "high" // a word records used before P0-P2
	saved.Report.Findings[1].Severity = report.P1
	if err := s.Begin(id, strings.Repeat("a", 40), Scope{}, time.Unix(1000, 0)); err != nil {
		t.Fatal(err)
	}
	if err := s.Finish(id, saved, "", time.Unix(1060, 0)); err != nil {
		t.Fatal(err)
	}
	record, err := s.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	if findings := record.Result.Report.Findings; findings[0].Severity != "" || findings[1].Severity != report.P1 {
		t.Fatalf("severities %q, %q", findings[0].Severity, findings[1].Severity)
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

func TestFinishKeepsTheLogBesideTheRecord(t *testing.T) {
	s := store(t)
	id := "0123456789abcdef"
	now := time.Unix(1000, 0).UTC()
	if err := s.Begin(id, strings.Repeat("a", 40), Scope{}, now); err != nil {
		t.Fatal(err)
	}
	r := result(report.Completed, 0)
	r.Log = "$ agent\nexit: 0\n"
	if err := s.Finish(id, r, "", now); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(s.LogPath(id))
	info, _ := os.Stat(s.LogPath(id))
	if err != nil || string(data) != r.Log || info.Mode().Perm() != 0o600 {
		t.Fatalf("log = %q %v %v", data, err, info)
	}
	if err := s.Begin(id, strings.Repeat("a", 40), Scope{}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(s.LogPath(id)); !os.IsNotExist(err) {
		t.Fatalf("stale log kept: %v", err)
	}
}

func TestConcurrentReviewsHaveOneHistoryWriter(t *testing.T) {
	s := store(t)
	const id = "1234567890abcdef"
	start := make(chan struct{})
	results := make(chan error, 2)
	for range 2 {
		go func() {
			<-start
			results <- s.Begin(id, "head", Scope{}, time.Now())
		}()
	}
	close(start)
	a, b := <-results, <-results
	if (a == nil) == (b == nil) {
		t.Fatalf("expected exactly one writer, got %v and %v", a, b)
	}
	saved := result(report.Completed, 1)
	saved.Log = "first log"
	if err := s.Finish(id, saved, "", time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := s.Finish(id, result(report.Failed, 0), "", time.Now()); err == nil {
		t.Fatal("a second finish replaced the saved result")
	}
	record, err := s.Get(id)
	if err != nil || record.State != Completed {
		t.Fatalf("saved record: %v, %v", record, err)
	}
	if log, err := os.ReadFile(s.LogPath(id)); err != nil || string(log) != saved.Log {
		t.Fatalf("saved log: %q, %v", log, err)
	}
}
