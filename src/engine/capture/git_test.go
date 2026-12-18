package capture

import (
	"bufio"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestBatchReadsBinaryAndEmptyBlobsWithoutLosingFraming(t *testing.T) {
	dir := fixture(t)
	const binary = "\x00\nabc blob 0\n\nend"
	write(t, dir, "binary", binary)
	write(t, dir, "empty", "")
	fixtureGit(t, dir, "add", "binary", "empty")
	fixtureGit(t, dir, "commit", "-qm", "binary and empty blobs")
	snapshot, err := Capture(t.Context(), dir, Options{Committed: true, Base: "HEAD^"})
	if err != nil {
		t.Fatal(err)
	}
	empty, ok := snapshot.Files["empty"]
	if !ok || len(empty.Content) != 0 || string(snapshot.Files["binary"].Content) != binary || string(snapshot.Files["code.txt"].Content) != "old\n" {
		t.Fatal("batch lost a file boundary")
	}
}

func TestBatchRejectsMismatchedOrTruncatedBlobs(t *testing.T) {
	for _, response := range []string{"other blob 1\nx\n", "id missing\n", "id tree 1\nx\n", "id blob 4\nx\n", "id blob 1\nx!"} {
		if _, err := readBlob(bufio.NewReader(strings.NewReader(response)), "id", maxTotalBytes); err == nil {
			t.Fatalf("accepted %q", response)
		}
	}
}

func TestBatchChecksSizeBeforeReadingContent(t *testing.T) {
	for _, tc := range []struct {
		header    string
		remaining int
	}{
		{"id blob 4194305\n", maxTotalBytes},
		{"id blob 5\n", 4},
	} {
		r := bufio.NewReader(strings.NewReader(tc.header + "bytes\n"))
		if _, err := readBlob(r, "id", tc.remaining); err == nil {
			t.Fatal("accepted oversized blob")
		}
		if next, err := r.ReadByte(); err != nil || next != 'b' {
			t.Fatal("read the oversized blob body")
		}
	}
}

func TestOutputLimitCannotBeBypassedByIOCopy(t *testing.T) {
	output := &boundedOutput{remaining: 3}
	// Hide Reader's WriterTo so io.Copy exercises its destination selection.
	_, err := io.Copy(output, struct{ io.Reader }{strings.NewReader("too much output")})
	if err == nil || !output.exceeded || output.buffer.Len() != 0 {
		t.Fatal("accepted oversized output")
	}
}

func TestGitOutputLimitReturnsNoTruncatedResult(t *testing.T) {
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	reader := gitReader{ctx: context.Background(), executable: git, directory: dir, home: dir}
	data, err := reader.run(1, "--version")
	if err == nil || data != nil {
		t.Fatal("accepted truncated Git output")
	}
}

func TestCommittedCaptureNeverReadsDirtySourceOrIndex(t *testing.T) {
	dir := fixture(t)
	base := strings.TrimSpace(string(fixtureGit(t, dir, "rev-parse", "HEAD")))
	write(t, dir, "code.txt", "committed\n")
	fixtureGit(t, dir, "add", "code.txt")
	fixtureGit(t, dir, "commit", "-qm", "feature")
	first, err := Capture(context.Background(), dir, Options{Base: base, Committed: true})
	if err != nil {
		t.Fatal(err)
	}
	write(t, dir, "code.txt", "staged secret\n")
	fixtureGit(t, dir, "add", "code.txt")
	write(t, dir, "deleted.txt", "dirty surrounding context\n")
	if err := os.Remove(filepath.Join(dir, "code.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("missing", filepath.Join(dir, "code.txt")); err != nil {
		t.Fatal(err)
	}
	write(t, dir, "extra.txt", "untracked\n")
	index := fixtureGit(t, dir, "ls-files", "--stage", "-z")
	after, err := Capture(context.Background(), dir, Options{Base: base, Committed: true})
	if err != nil {
		t.Fatal(err)
	}
	if after.Request.Identity != first.Request.Identity || !reflect.DeepEqual(after.Files, first.Files) {
		t.Fatal("dirty source contaminated committed snapshot")
	}
	if !reflect.DeepEqual(index, fixtureGit(t, dir, "ls-files", "--stage", "-z")) {
		t.Fatal("committed capture modified the index")
	}
	if string(after.Files["code.txt"].Content) != "committed\n" || string(after.Files["deleted.txt"].Content) != "remove me\n" {
		t.Fatal("source was not read from committed blobs")
	}
}

func TestBranchUsesMergeBaseNotMovingBaseTip(t *testing.T) {
	dir := fixture(t)
	root := strings.TrimSpace(string(fixtureGit(t, dir, "rev-parse", "HEAD")))
	fixtureGit(t, dir, "checkout", "-qb", "base")
	write(t, dir, "base.txt", "base-only change\n")
	fixtureGit(t, dir, "add", "base.txt")
	fixtureGit(t, dir, "commit", "-qm", "base change")
	fixtureGit(t, dir, "checkout", "-qb", "feature", root)
	write(t, dir, "code.txt", "feature change\n")
	fixtureGit(t, dir, "add", "code.txt")
	fixtureGit(t, dir, "commit", "-qm", "feature change")
	snapshot, err := Capture(context.Background(), dir, Options{Base: "base", Committed: true})
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Request.Identity.BaseSHA != root || !reflect.DeepEqual(snapshot.Request.ChangedFiles, []string{"code.txt"}) {
		t.Fatal("base branch changes were attributed to feature", snapshot.Request)
	}
}

func TestDefaultBaseDiscoveryIsLocalAndRejectsAmbiguity(t *testing.T) {
	dir := fixture(t)
	if _, err := Capture(context.Background(), dir, Options{Committed: true}); err == nil {
		t.Fatal("guessed a default branch without metadata")
	}
	fixtureGit(t, dir, "update-ref", "refs/remotes/origin/main", "HEAD")
	fixtureGit(t, dir, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main")
	if _, err := Capture(context.Background(), dir, Options{Committed: true}); err != nil {
		t.Fatal(err)
	}
	fixtureGit(t, dir, "update-ref", "refs/remotes/other/main", "HEAD")
	fixtureGit(t, dir, "symbolic-ref", "refs/remotes/other/HEAD", "refs/remotes/other/main")
	if _, err := Capture(context.Background(), dir, Options{Committed: true}); err == nil {
		t.Fatal("guessed among multiple default branches")
	}
	if _, err := Capture(context.Background(), dir, Options{Base: "HEAD", Committed: true}); err != nil {
		t.Fatal("explicit base should work without a remote", err)
	}
}

func TestUnrelatedAndMultipleMergeBasesFail(t *testing.T) {
	dir := fixture(t)
	root := strings.TrimSpace(string(fixtureGit(t, dir, "rev-parse", "HEAD")))
	tree := strings.TrimSpace(string(fixtureGit(t, dir, "rev-parse", "HEAD^{tree}")))
	unrelated := strings.TrimSpace(string(fixtureGit(t, dir, "commit-tree", tree, "-m", "unrelated")))
	if _, err := Capture(context.Background(), dir, Options{Base: unrelated, Committed: true}); err == nil {
		t.Fatal("accepted unrelated histories")
	}
	left := strings.TrimSpace(string(fixtureGit(t, dir, "commit-tree", tree, "-p", root, "-m", "left")))
	right := strings.TrimSpace(string(fixtureGit(t, dir, "commit-tree", tree, "-p", root, "-m", "right")))
	first := strings.TrimSpace(string(fixtureGit(t, dir, "commit-tree", tree, "-p", left, "-p", right, "-m", "first merge")))
	second := strings.TrimSpace(string(fixtureGit(t, dir, "commit-tree", tree, "-p", right, "-p", left, "-m", "second merge")))
	fixtureGit(t, dir, "update-ref", "refs/heads/feature", first)
	fixtureGit(t, dir, "symbolic-ref", "HEAD", "refs/heads/feature")
	if _, err := Capture(context.Background(), dir, Options{Base: second, Committed: true}); err == nil {
		t.Fatal("arbitrarily chose among multiple merge bases")
	}
}

func TestCommittedCaptureRejectsUntrackedInclusion(t *testing.T) {
	if _, err := Capture(context.Background(), fixture(t), Options{Committed: true, IncludeUntracked: true}); err == nil {
		t.Fatal("accepted contradictory source modes")
	}
}
