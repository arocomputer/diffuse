package capture

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/arocomputer/diffuse/src/engine/report"
)

func fixtureGit(t *testing.T, dir string, args ...string) []byte {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + dir, "LC_ALL=C", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("fixture git %v: %v: %s", args, err, out)
	}
	return out
}

func fixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	fixtureGit(t, dir, "init", "-q")
	fixtureGit(t, dir, "config", "user.name", "Diffuse fixture")
	fixtureGit(t, dir, "config", "user.email", "fixture@example.invalid")
	write(t, dir, "code.txt", "old\n")
	write(t, dir, "deleted.txt", "remove me\n")
	write(t, dir, ".gitignore", "ignored.txt\n")
	fixtureGit(t, dir, "add", "code.txt", "deleted.txt", ".gitignore")
	fixtureGit(t, dir, "commit", "-qm", "fixture")
	return dir
}

func write(t *testing.T, dir, name, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestCaptureUsesWorkingBytesWithoutChangingIndex(t *testing.T) {
	dir := fixture(t)
	write(t, dir, "code.txt", "staged\n")
	write(t, dir, "added.txt", "addition\n")
	fixtureGit(t, dir, "add", "code.txt", "added.txt")
	write(t, dir, "code.txt", "final\n")
	if err := os.Remove(filepath.Join(dir, "deleted.txt")); err != nil {
		t.Fatal(err)
	}
	index := fixtureGit(t, dir, "ls-files", "--stage", "-z")
	snapshot, err := Capture(context.Background(), dir, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(snapshot.Request.ChangedFiles, []string{"added.txt", "code.txt", "deleted.txt"}) {
		t.Fatal(snapshot.Request.ChangedFiles)
	}
	if string(snapshot.Files["code.txt"].Content) != "final\n" {
		t.Fatal("captured staged bytes instead of working bytes")
	}
	if string(snapshot.BaseFiles["deleted.txt"].Content) != "remove me\n" {
		t.Fatal("lost deleted source context")
	}
	if _, exists := snapshot.Files["deleted.txt"]; exists {
		t.Fatal("deleted file is still in captured workspace")
	}
	if len(snapshot.Request.Lines) != 4 || snapshot.Request.Lines[2].Line != 1 || snapshot.Request.Lines[2].Text != "final" || !snapshot.Request.Lines[3].Removed {
		t.Fatal(snapshot.Request.Lines)
	}
	if !bytes.Equal(index, fixtureGit(t, dir, "ls-files", "--stage", "-z")) {
		t.Fatal("capture changed user's index")
	}
}

func TestUntrackedFilesAreOptInAndIgnoredFilesStayExcluded(t *testing.T) {
	dir := fixture(t)
	write(t, dir, "extra.txt", "include explicitly\n")
	write(t, dir, "ignored.txt", "do not include\n")
	for _, include := range []bool{false, true} {
		snapshot, err := Capture(context.Background(), dir, Options{IncludeUntracked: include})
		if err != nil {
			t.Fatal(err)
		}
		_, exists := snapshot.Files["extra.txt"]
		if exists != include {
			t.Fatal("incorrect untracked inclusion")
		}
		if _, exists := snapshot.Files["ignored.txt"]; exists {
			t.Fatal("included ignored file")
		}
	}
}

func TestDirtyEditsChangeIdentityWithoutChangingHead(t *testing.T) {
	dir := fixture(t)
	write(t, dir, "code.txt", "first\n")
	first, err := Capture(context.Background(), dir, Options{})
	if err != nil {
		t.Fatal(err)
	}
	write(t, dir, "code.txt", "second\n")
	second, err := Capture(context.Background(), dir, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if first.Request.Identity.HeadSHA != second.Request.Identity.HeadSHA {
		t.Fatal("fixture HEAD unexpectedly changed")
	}
	if first.Request.Identity.WorkspaceDigest == second.Request.Identity.WorkspaceDigest || first.Request.Identity.DiffDigest == second.Request.Identity.DiffDigest {
		t.Fatal("dirty edit did not change identity")
	}
	if string(first.Files["code.txt"].Content) != "first\n" {
		t.Fatal("captured bytes changed with live worktree")
	}
	again, err := Capture(context.Background(), dir, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if again.Request.Identity != second.Request.Identity {
		t.Fatal("identical inputs changed identity")
	}
}

func TestExplicitBaseIncludesCommittedChanges(t *testing.T) {
	dir := fixture(t)
	write(t, dir, "code.txt", "committed\n")
	fixtureGit(t, dir, "add", "code.txt")
	fixtureGit(t, dir, "commit", "-qm", "second fixture")
	snapshot, err := Capture(context.Background(), dir, Options{Base: "HEAD~1"})
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Request.ChangedFiles) != 1 || len(snapshot.Request.Lines) != 2 || snapshot.Request.Lines[1].Text != "committed" {
		t.Fatal(snapshot.Request)
	}
}

func TestCaptureDoesNotRunRepositoryExtensions(t *testing.T) {
	dir := fixture(t)
	marker := filepath.Join(dir, "EXECUTED")
	command := "touch " + marker
	fixtureGit(t, dir, "config", "core.fsmonitor", command)
	fixtureGit(t, dir, "config", "diff.external", command)
	fixtureGit(t, dir, "config", "filter.hostile.clean", command)
	write(t, dir, ".gitattributes", "*.txt filter=hostile diff=hostile\n")
	fixtureGit(t, dir, "config", "diff.hostile.textconv", command)
	write(t, dir, "code.txt", "changed\n")
	if _, err := Capture(context.Background(), dir, Options{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("repository extension executed")
	}
}

func TestSymlinkChangesAreIdentifiedAndWithheldOnBothSides(t *testing.T) {
	dir := fixture(t)
	path := filepath.Join(dir, "code.txt")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	link := func(target string) {
		t.Helper()
		if err := os.Symlink(target, path); err != nil {
			t.Fatal(err)
		}
	}
	link(filepath.Join(t.TempDir(), "missing"))
	working, err := Capture(t.Context(), dir, Options{})
	if err != nil {
		t.Fatal(err)
	}
	fixtureGit(t, dir, "add", "code.txt")
	fixtureGit(t, dir, "commit", "-qm", "link")
	committed, err := Capture(t.Context(), dir, Options{Committed: true, Base: "HEAD^"})
	if err != nil {
		t.Fatal(err)
	}
	if working.Request.Identity.WorkspaceDigest != committed.Request.Identity.WorkspaceDigest {
		t.Fatal("working and committed link identities differ")
	}
	for _, raw := range []Snapshot{working, committed} {
		admitted, excluded, err := Disclose(raw, Policy{Allow: []string{"code.txt"}})
		if err != nil || !reflect.DeepEqual(excluded, []Exclusion{{"code.txt", "symlink"}}) ||
			!reflect.DeepEqual(admitted.Request.ExcludedFiles, []string{"code.txt"}) || len(raw.Request.Lines) != 0 {
			t.Fatalf("link was not withheld: %v %v", excluded, err)
		}
		for _, side := range []string{"base", "head"} {
			if _, err := NewSource(admitted).Read(t.Context(), side, "code.txt", 1, 1); err == nil {
				t.Fatalf("link path admitted on %s", side)
			}
		}
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	link("deleted.txt")
	retargeted, err := Capture(t.Context(), dir, Options{})
	if err != nil || retargeted.Request.Identity.WorkspaceDigest == working.Request.Identity.WorkspaceDigest || len(retargeted.Request.ChangedFiles) != 1 {
		t.Fatalf("missed link target change: %v", err)
	}
}

func TestSymlinkCannotSupplyRepositoryGuidance(t *testing.T) {
	dir := fixture(t)
	if err := os.Mkdir(filepath.Join(dir, ".diffuse"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../code.txt", filepath.Join(dir, GuidancePath)); err != nil {
		t.Fatal(err)
	}
	fixtureGit(t, dir, "add", GuidancePath)
	fixtureGit(t, dir, "commit", "-qm", "link")
	write(t, dir, "code.txt", "changed")
	raw, err := Capture(t.Context(), dir, Options{})
	if err != nil {
		t.Fatal(err)
	}
	got, _, err := Disclose(raw, Policy{})
	if err != nil || got.Request.Guidance != "" || got.GuidanceIgnored != "symlink" || len(got.Request.ExcludedFiles) != 0 || len(got.Request.Lines) != 2 {
		t.Fatalf("unexpected review with unchanged link: %+v %v", got.Request, err)
	}
}

func TestWorkingCaptureRejectsSymlinkedParent(t *testing.T) {
	dir := fixture(t)
	if err := os.Symlink(".", filepath.Join(dir, "alias")); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if _, _, err := readFile(root, "alias/code.txt"); err == nil {
		t.Fatal("followed a parent link")
	}
}

func TestCaptureRejectsOversizedFiles(t *testing.T) {
	dir := fixture(t)
	f, err := os.OpenFile(filepath.Join(dir, "code.txt"), os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(maxFileBytes + 1); err != nil {
		t.Fatal(err)
	}
	f.Close()
	if _, err := Capture(context.Background(), dir, Options{}); err == nil {
		t.Fatal("accepted oversized file")
	}
}

func TestCancelledCaptureFails(t *testing.T) {
	dir := fixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Capture(ctx, dir, Options{}); err == nil {
		t.Fatal("ignored cancellation")
	}
}

func TestSkipWorktreeFilesAreNotMisreportedAsDeleted(t *testing.T) {
	dir := fixture(t)
	fixtureGit(t, dir, "update-index", "--skip-worktree", "code.txt")
	if err := os.Remove(filepath.Join(dir, "code.txt")); err != nil {
		t.Fatal(err)
	}
	if _, err := Capture(context.Background(), dir, Options{}); err == nil {
		t.Fatal("accepted an omitted index file as an ordinary deletion")
	}
}

func TestBinaryAndEmptyAdditionsRemainInCoverage(t *testing.T) {
	dir := fixture(t)
	write(t, dir, "binary.dat", "\x00\xffdata")
	write(t, dir, "empty.txt", "")
	snapshot, err := Capture(context.Background(), dir, Options{IncludeUntracked: true})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(snapshot.Request.ChangedFiles, []string{"binary.dat", "empty.txt"}) || len(snapshot.Request.Lines) != 0 {
		t.Fatal(snapshot.Request)
	}
	if !bytes.Equal(snapshot.Files["binary.dat"].Content, []byte("\x00\xffdata")) {
		t.Fatal("binary bytes were changed")
	}
}

func TestIndexRejectsConflictsAndGitlinks(t *testing.T) {
	for _, header := range []string{"M 100644 abc 1", "H 160000 abc 0", "S 100644 abc 0", "s 100644 abc 0"} {
		if _, err := indexPaths([]byte(header + "\tfile\x00")); err == nil {
			t.Fatalf("accepted unsupported entry %q", header)
		}
	}
}

func TestWorkingModeMatchesGitOwnerExecuteBit(t *testing.T) {
	dir := fixture(t)
	if err := os.Chmod(filepath.Join(dir, "code.txt"), 0611); err != nil {
		t.Fatal(err)
	}
	got, err := Capture(t.Context(), dir, Options{})
	if err != nil || len(got.Request.ChangedFiles) != 0 {
		t.Fatalf("unexpected mode change: %v %v", got.Request.ChangedFiles, err)
	}
}

func TestExecutableModeChangesArePartOfCapturedIdentity(t *testing.T) {
	dir := fixture(t)
	before, err := Capture(context.Background(), dir, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(dir, "code.txt"), 0700); err != nil {
		t.Fatal(err)
	}
	after, err := Capture(context.Background(), dir, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if after.Files["code.txt"].Mode != "100755" || before.Request.Identity.WorkspaceDigest == after.Request.Identity.WorkspaceDigest {
		t.Fatal("executable mode missing from identity")
	}
	if !reflect.DeepEqual(after.Request.ChangedFiles, []string{"code.txt"}) || len(after.Request.Lines) != 0 {
		t.Fatal("mode-only change must count without inventing source lines")
	}
	modes := map[string]string{}
	for _, entry := range NewSource(after).Manifest() {
		if entry.Path == "code.txt" {
			modes[entry.Side] = entry.Mode
		}
	}
	if modes["base"] != "100644" || modes["head"] != "100755" {
		t.Fatalf("reviewer cannot see the mode change: %v", modes)
	}
}

func TestCaptureKeepsTheUnifiedDiffOfEachChangedTextFile(t *testing.T) {
	dir := fixture(t)
	write(t, dir, "code.txt", "old\nnew\n")
	write(t, dir, "added.txt", "addition\n")
	write(t, dir, "binary.dat", "\x00\xff")
	fixtureGit(t, dir, "add", "added.txt", "binary.dat")
	if err := os.Remove(filepath.Join(dir, "deleted.txt")); err != nil {
		t.Fatal(err)
	}
	snapshot, err := Capture(context.Background(), dir, Options{})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"code.txt":    "--- a/code.txt\n+++ b/code.txt\n@@ -1 +1,2 @@\n old\n+new\n",
		"added.txt":   "--- /dev/null\n+++ b/added.txt\n@@ -0,0 +1 @@\n+addition\n",
		"deleted.txt": "--- a/deleted.txt\n+++ /dev/null\n@@ -1 +0,0 @@\n-remove me\n",
	}
	if !reflect.DeepEqual(snapshot.Diffs, want) {
		t.Fatalf("diffs = %q", snapshot.Diffs)
	}
	if len(snapshot.Request.Lines) != 3 || snapshot.Request.Lines[1] != (report.ChangedLine{Path: "code.txt", Line: 2, Text: "new"}) {
		t.Fatalf("lines = %+v", snapshot.Request.Lines)
	}
}

func TestGuidanceIsReadFromTheBaseRevisionWithinItsBounds(t *testing.T) {
	dir := fixture(t)
	if err := os.MkdirAll(filepath.Join(dir, ".diffuse"), 0o700); err != nil {
		t.Fatal(err)
	}
	write(t, dir, ".diffuse/rules.md", "Check error handling.\n")
	fixtureGit(t, dir, "add", ".diffuse/rules.md")
	fixtureGit(t, dir, "commit", "-qm", "guidance")
	write(t, dir, ".diffuse/rules.md", "Edited in the working tree.\n")
	snapshot, err := Capture(context.Background(), dir, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Request.Guidance != "Check error handling.\n" || snapshot.GuidanceIgnored != "" || !reflect.DeepEqual(snapshot.Request.ChangedFiles, []string{".diffuse/rules.md"}) {
		t.Fatalf("guidance = %q (%q), changed = %v", snapshot.Request.Guidance, snapshot.GuidanceIgnored, snapshot.Request.ChangedFiles)
	}
	for content, why := range map[string]string{strings.Repeat("x", MaxGuidanceBytes+1): "it is over 8 KiB", "bad \xff byte": "it is not valid UTF-8 text"} {
		write(t, dir, ".diffuse/rules.md", content)
		fixtureGit(t, dir, "add", ".diffuse/rules.md")
		fixtureGit(t, dir, "commit", "-qm", "unusable guidance")
		snapshot, err := Capture(context.Background(), dir, Options{})
		if err != nil {
			t.Fatal(err)
		}
		if snapshot.Request.Guidance != "" || snapshot.GuidanceIgnored != why {
			t.Fatalf("guidance = %q, ignored = %q, want %q", snapshot.Request.Guidance, snapshot.GuidanceIgnored, why)
		}
	}
}

func TestSensitiveGuidanceIsWithheldFromTheBrief(t *testing.T) {
	var snapshot Snapshot
	snapshot.Request.Guidance = "credential marker ghp_"
	snapshot.BaseFiles = map[string]File{GuidancePath: {Mode: "100644", Content: []byte(snapshot.Request.Guidance)}}
	admitted, _, err := Disclose(snapshot, Policy{})
	if err != nil || admitted.Request.Guidance != "" || admitted.GuidanceIgnored != "credential marker" {
		t.Fatalf("guidance not filtered: %v", err)
	}
}

func TestExcludedGuidanceNeverReachesTheRequest(t *testing.T) {
	dir := fixture(t)
	if err := os.MkdirAll(filepath.Join(dir, ".diffuse"), 0o700); err != nil {
		t.Fatal(err)
	}
	write(t, dir, GuidancePath, "Private conventions.\n")
	fixtureGit(t, dir, "add", GuidancePath)
	fixtureGit(t, dir, "commit", "-qm", "guidance")
	snapshot, err := Capture(context.Background(), dir, Options{})
	if err != nil {
		t.Fatal(err)
	}
	admitted, _, err := Disclose(snapshot, Policy{Deny: []string{GuidancePath}})
	if err != nil {
		t.Fatal(err)
	}
	if admitted.Request.Guidance != "" || admitted.GuidanceIgnored != "withheld by --exclude-path" {
		t.Fatalf("guidance = %q (%q)", admitted.Request.Guidance, admitted.GuidanceIgnored)
	}
}

func TestPatchesStayWithTheirFiles(t *testing.T) {
	dir := fixture(t)
	text := "diff --git a/x b/x\n@@ -1 +1 @@\n"
	names := []string{"B.txt", "a/z.txt", "a.txt", "code.txt"}
	if err := os.Mkdir(filepath.Join(dir, "a"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		write(t, dir, name, text+name+"\n")
	}
	got, err := Capture(t.Context(), dir, Options{IncludeUntracked: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		if !strings.HasPrefix(got.Diffs[name], "--- ") || strings.Count(got.Diffs[name], "\n+") != 4 || !strings.HasSuffix(got.Diffs[name], "\n+"+name+"\n") {
			t.Fatalf("wrong patch for %s:\n%s", name, got.Diffs[name])
		}
	}
	last := got.Request.Lines[len(got.Request.Lines)-1]
	if last.Path != "code.txt" || last.Text != "code.txt" || last.Line != 3 {
		t.Fatalf("wrong changed line: %+v", last)
	}
}
