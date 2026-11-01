// Package capture reads a change from local Git without touching the user's index or
// running repository hooks, filters, text converters or external diff tools, and holds
// what a reviewer reads of it: the frozen Source, the withheld-file policy
// (disclosure.go) and change.json beside a materialized copy (load.go). It imports
// only package report.
package capture

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"unicode"
	"unicode/utf8"

	"github.com/arocomputer/diffuse/src/engine/report"
)

const maxFileBytes = 4 << 20
const maxTotalBytes = 64 << 20
const maxFiles = 2000

// File retains captured bytes and executable mode, not a live filesystem path.
type File struct {
	Mode    string
	Content []byte
}

// Snapshot owns in-memory source copies. Treat them as read-only; later edits to
// the original working directory cannot change these values. Nothing is uploaded.
// Diffs holds the unified diff of each changed text file by path, with three lines of
// context; mode-only and binary changes have none. GuidanceIgnored says why the base
// revision's GuidancePath was present but not used, or is empty. Author is the family
// hint (author.go) read from the reviewed commits; Unknown for working-tree input.
type Snapshot struct {
	Request         report.Request    `json:"request"`
	Files           map[string]File   `json:"-"`
	BaseFiles       map[string]File   `json:"-"`
	Diffs           map[string]string `json:"-"`
	GuidanceIgnored string            `json:"-"`
	Author          string            `json:"-"`
}

// GuidancePath is the optional file a repository commits to brief its reviewers:
// conventions, what to look at, what to leave alone. It is read from the base revision
// only, so the change under review cannot alter it, and it is at most MaxGuidanceBytes
// of valid UTF-8. It is advice to the reviewer, never configuration.
const GuidancePath = ".diffuse/review.md"

// MaxGuidanceBytes bounds the guidance file so it cannot crowd out the change.
const MaxGuidanceBytes = 8 << 10

// Options selects working-tree or committed-branch input. Working-tree capture
// defaults to HEAD as an exact base. Committed mode uses a unique merge-base,
// discovering a single local remote HEAD only when no explicit base is supplied.
type Options struct {
	Base             string
	IncludeUntracked bool
	Committed        bool
}

// Capture reads a bounded local snapshot. Unsupported objects fail explicitly;
// working-tree mode also rejects conflicted and sparse/skip-worktree indexes.
// Committed mode never reads live source. Working-tree capture is not an atomic
// filesystem transaction; detected concurrent edits fail.
func Capture(ctx context.Context, directory string, options Options) (Snapshot, error) {
	if options.Committed && options.IncludeUntracked {
		return Snapshot{}, fmt.Errorf("committed capture cannot include untracked files")
	}
	git, err := exec.LookPath("git")
	if err != nil {
		return Snapshot{}, fmt.Errorf("Git is required: %w", err)
	}
	temp, err := os.MkdirTemp("", "diffuse-capture-")
	if err != nil {
		return Snapshot{}, err
	}
	defer os.RemoveAll(temp)
	g := gitReader{ctx: ctx, executable: git, directory: directory, home: temp}
	rootBytes, err := g.run(4096, "rev-parse", "--show-toplevel")
	if err != nil {
		return Snapshot{}, err
	}
	g.directory = strings.TrimSuffix(string(rootBytes), "\n")
	head, err := g.revision("HEAD")
	if err != nil {
		return Snapshot{}, err
	}
	baseRef := options.Base
	if baseRef == "" {
		if options.Committed {
			baseRef, err = g.defaultBase()
			if err != nil {
				return Snapshot{}, err
			}
		} else {
			baseRef = "HEAD"
		}
	}
	base, err := g.revision(baseRef)
	if err != nil {
		return Snapshot{}, err
	}
	if options.Committed {
		base, err = g.mergeBase(base, head)
		if err != nil {
			return Snapshot{}, err
		}
	}
	total := 0
	var files map[string]File
	var listing []byte
	if options.Committed {
		files, err = g.tree(head, &total)
	} else {
		files, listing, err = g.working(options.IncludeUntracked, &total)
	}
	if err != nil {
		return Snapshot{}, err
	}
	before, err := g.tree(base, &total)
	if err != nil {
		return Snapshot{}, err
	}
	request := report.Request{ChangedFiles: []string{}, Lines: []report.ChangedLine{}}
	snapshot := Snapshot{Files: files, BaseFiles: before, Diffs: map[string]string{}, Author: Unknown}
	if options.Committed {
		snapshot.Author = g.author(base, head)
	}
	if file, ok := before[GuidancePath]; ok {
		if snapshot.GuidanceIgnored = guidanceProblem(file.Content); snapshot.GuidanceIgnored == "" {
			request.Guidance = string(file.Content)
		}
	}
	names := make(map[string]bool)
	for name := range before {
		names[name] = true
	}
	for name := range files {
		names[name] = true
	}
	ordered := make([]string, 0, len(names))
	for name := range names {
		ordered = append(ordered, name)
	}
	sort.Strings(ordered)
	for _, name := range ordered {
		a, aExists := before[name]
		b, bExists := files[name]
		if aExists == bExists && a.Mode == b.Mode && bytes.Equal(a.Content, b.Content) {
			continue
		}
		request.ChangedFiles = append(request.ChangedFiles, name)
		if !utf8.Valid(a.Content) || !utf8.Valid(b.Content) || bytes.ContainsRune(a.Content, 0) || bytes.ContainsRune(b.Content, 0) {
			continue
		}
		if bytes.Equal(a.Content, b.Content) {
			continue
		}
		if err := os.WriteFile(filepath.Join(temp, "before"), a.Content, 0600); err != nil {
			return Snapshot{}, err
		}
		if err := os.WriteFile(filepath.Join(temp, "after"), b.Content, 0600); err != nil {
			return Snapshot{}, err
		}
		differ := g
		differ.directory = temp // Outside the reviewed repository and its local config.
		differ.isolated = true
		patch, err := differ.diff()
		if err != nil {
			return Snapshot{}, err
		}
		lines, err := addedLines(name, patch)
		if err != nil {
			return Snapshot{}, err
		}
		request.Lines = append(request.Lines, lines...)
		snapshot.Diffs[name] = unifiedDiff(name, aExists, bExists, patch)
	}
	if !options.Committed {
		indexAfter, err := g.run(maxFileBytes, "ls-files", "--stage", "-v", "-z")
		if err != nil {
			return Snapshot{}, err
		}
		if !bytes.Equal(indexAfter, listing) {
			return Snapshot{}, fmt.Errorf("index changed during capture; retry")
		}
	}
	headAfter, err := g.revision("HEAD")
	if err != nil {
		return Snapshot{}, err
	}
	if headAfter != head {
		return Snapshot{}, fmt.Errorf("HEAD changed during capture; retry")
	}
	workspaceDigest := digest(files)
	change, err := json.Marshal(struct {
		Base, Workspace string
		Files           []string
		Lines           []report.ChangedLine
	}{digest(before), workspaceDigest, request.ChangedFiles, request.Lines})
	if err != nil {
		return Snapshot{}, err
	}
	changeHash := sha256.Sum256(change)
	request.Identity = report.ChangeIdentity{BaseSHA: base, HeadSHA: head, WorkspaceDigest: workspaceDigest, DiffDigest: hex.EncodeToString(changeHash[:]), ContextDigest: contextDigest(before, files, nil, nil)}
	snapshot.Request = request
	return snapshot, nil
}

// guidanceProblem says why a guidance file cannot be used, or "" when it can: it must
// be at most MaxGuidanceBytes of valid UTF-8 without NUL.
func guidanceProblem(content []byte) string {
	switch {
	case len(content) > MaxGuidanceBytes:
		return fmt.Sprintf("it is over %d KiB", MaxGuidanceBytes>>10)
	case !utf8.Valid(content) || bytes.ContainsRune(content, 0):
		return "it is not valid UTF-8 text"
	}
	return ""
}

// working copies index-selected source from the confined worktree. It is never
// called by committed mode, even for unchanged surrounding context files.
func (g gitReader) working(includeUntracked bool, total *int) (map[string]File, []byte, error) {
	listing, err := g.run(maxFileBytes, "ls-files", "--stage", "-v", "-z")
	if err != nil {
		return nil, nil, err
	}
	paths, err := indexPaths(listing)
	if err != nil {
		return nil, nil, err
	}
	if includeUntracked {
		other, err := g.run(maxFileBytes, "ls-files", "--others", "--exclude-standard", "-z")
		if err != nil {
			return nil, nil, err
		}
		for _, name := range bytes.Split(other, []byte{0}) {
			if len(name) != 0 {
				paths = append(paths, string(name))
			}
		}
	}
	if len(paths) > maxFiles {
		return nil, nil, fmt.Errorf("workspace exceeds %d files", maxFiles)
	}
	root, err := os.OpenRoot(g.directory)
	if err != nil {
		return nil, nil, err
	}
	defer root.Close()
	files := make(map[string]File)
	for _, name := range paths {
		if err := g.ctx.Err(); err != nil {
			return nil, nil, err
		}
		file, exists, err := readFile(root, name)
		if err != nil {
			return nil, nil, err
		}
		if exists {
			*total += len(file.Content)
			if *total > maxTotalBytes {
				return nil, nil, fmt.Errorf("captured source exceeds 64 MiB")
			}
			files[name] = file
		}
	}
	return files, listing, nil
}

// readFile confines reads to the root and refuses symlink components/special files.
func readFile(root *os.Root, name string) (File, bool, error) {
	if !safePath(name) {
		return File{}, false, fmt.Errorf("unsupported source path")
	}
	parts := strings.Split(name, "/")
	for i := range parts {
		info, err := root.Lstat(strings.Join(parts[:i+1], "/"))
		if os.IsNotExist(err) {
			return File{}, false, nil
		}
		if err != nil {
			return File{}, false, err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return File{}, false, fmt.Errorf("source symlinks are not supported")
		}
		if i == len(parts)-1 && !info.Mode().IsRegular() {
			return File{}, false, fmt.Errorf("source must be a regular file")
		}
	}
	f, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return File{}, false, err
	}
	defer f.Close()
	first, err := f.Stat()
	if err != nil {
		return File{}, false, err
	}
	if !first.Mode().IsRegular() || first.Size() > maxFileBytes {
		return File{}, false, fmt.Errorf("source must be a regular file of at most 4 MiB")
	}
	content, err := io.ReadAll(io.LimitReader(f, maxFileBytes+1))
	if err != nil {
		return File{}, false, err
	}
	last, err := f.Stat()
	if err != nil {
		return File{}, false, err
	}
	if len(content) > maxFileBytes || first.Size() != last.Size() || !first.ModTime().Equal(last.ModTime()) || first.Mode() != last.Mode() {
		return File{}, false, fmt.Errorf("source changed while being read; retry")
	}
	mode := "100644"
	if first.Mode()&0111 != 0 {
		mode = "100755"
	}
	return File{Mode: mode, Content: content}, true, nil
}

// safePath limits initial capture to portable repository-relative source paths.
func safePath(name string) bool {
	return utf8.ValidString(name) && fs.ValidPath(name) && name != "." && !strings.ContainsAny(name, "\\:") &&
		strings.IndexFunc(name, unicode.IsControl) < 0 && !strings.Contains("/"+name+"/", "/.git/")
}

// indexPaths reads ls-files --stage -v entries. Skip-worktree paths must fail:
// their absent working files are not evidence of an actual deletion.
func indexPaths(data []byte) ([]string, error) {
	var paths []string
	for _, entry := range bytes.Split(data, []byte{0}) {
		if len(entry) == 0 {
			continue
		}
		header, name, ok := strings.Cut(string(entry), "\t")
		fields := strings.Fields(header)
		if !ok || len(fields) != 4 || (fields[0] != "H" && fields[0] != "h") || fields[3] != "0" || (fields[1] != "100644" && fields[1] != "100755") || !safePath(name) {
			return nil, fmt.Errorf("unsupported index entry (skip-worktree, conflict, symlink, submodule or path)")
		}
		paths = append(paths, name)
	}
	return paths, nil
}

// digest frames sorted paths, modes and bytes so concatenation cannot be ambiguous.
func digest(files map[string]File) string {
	h := sha256.New()
	io.WriteString(h, "diffuse-workspace-v1\x00")
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		for _, value := range [][]byte{[]byte(name), []byte(files[name].Mode), files[name].Content} {
			binary.Write(h, binary.BigEndian, uint64(len(value)))
			h.Write(value)
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}
