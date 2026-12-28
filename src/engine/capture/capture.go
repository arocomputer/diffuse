// Package capture freezes local Git changes and filters source before review.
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
const symlinkMode = "120000"

func supportedMode(mode string) bool {
	return mode == "100644" || mode == "100755" || mode == symlinkMode
}

// File holds regular file bytes or the link text of a symlink, with its Git mode.
type File struct {
	Mode    string
	Content []byte
}

// Snapshot owns the captured bytes. Diffs omits symlinks, binary files and mode-only changes.
type Snapshot struct {
	Request         report.Request    `json:"request"`
	Files           map[string]File   `json:"-"`
	BaseFiles       map[string]File   `json:"-"`
	Diffs           map[string]string `json:"-"`
	GuidanceIgnored string            `json:"-"`
	SkippedGuides   []Exclusion       `json:"-"`
}

// GuidancePath is read from the base revision so a patch cannot change its own review rules.
const GuidancePath = ".diffuse/AGENTS.md"
const legacyGuide = ".diffuse/rules.md"

const MaxGuidanceBytes = 8 << 10

// Options selects an exact base for working changes or a unique merge base for commits.
type Options struct {
	Base             string
	IncludeUntracked bool
	Committed        bool
}

// Capture rejects unsupported or oversized input. Working-tree reads detect some concurrent edits but are not atomic.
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
	var committed []treeEntry
	if options.Committed {
		committed, err = g.list(head)
	} else {
		files, listing, err = g.working(options.IncludeUntracked, &total)
	}
	if err != nil {
		return Snapshot{}, err
	}
	baseline, err := g.list(base)
	if err != nil {
		return Snapshot{}, err
	}
	trees, err := g.read(&total, committed, baseline)
	if err != nil {
		return Snapshot{}, err
	}
	before := trees[1]
	if options.Committed {
		files = trees[0]
	}
	request := report.Request{ChangedFiles: []string{}, Lines: []report.ChangedLine{}}
	snapshot := Snapshot{Files: files, BaseFiles: before, Diffs: map[string]string{}}
	guide := GuidancePath
	if _, ok := before[guide]; !ok {
		guide = legacyGuide
	}
	if file, ok := before[guide]; ok {
		request.GuidancePath = guide
		if file.Mode == symlinkMode {
			snapshot.GuidanceIgnored = "symlink"
		} else if snapshot.GuidanceIgnored = guidanceProblem(file.Content); snapshot.GuidanceIgnored == "" {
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
	var diffed []string
	for _, name := range ordered {
		a, aExists := before[name]
		b, bExists := files[name]
		sameContent := bytes.Equal(a.Content, b.Content)
		if aExists == bExists && a.Mode == b.Mode && sameContent {
			continue
		}
		request.ChangedFiles = append(request.ChangedFiles, name)
		if sameContent || a.Mode == symlinkMode || b.Mode == symlinkMode || !textSource(a.Content) || !textSource(b.Content) {
			continue
		}
		diffed = append(diffed, name)
	}
	differ := g
	differ.directory = temp
	differ.isolated = true
	patches, err := differ.diff(before, files, diffed)
	if err != nil {
		return Snapshot{}, err
	}
	for i, name := range diffed {
		lines, err := changedLines(name, patches[i])
		if err != nil {
			return Snapshot{}, err
		}
		request.Lines = append(request.Lines, lines...)
		_, inBase := before[name]
		_, inHead := files[name]
		snapshot.Diffs[name] = unifiedDiff(name, inBase, inHead, patches[i])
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
	// Disclose adds the context digest, which covers only admitted bytes.
	request.Identity = report.ChangeIdentity{BaseSHA: base, HeadSHA: head, WorkspaceDigest: workspaceDigest, DiffDigest: hex.EncodeToString(changeHash[:])}
	snapshot.Request = request
	return snapshot, nil
}

func guidanceProblem(content []byte) string {
	switch {
	case len(content) > MaxGuidanceBytes:
		return fmt.Sprintf("it is over %d KiB", MaxGuidanceBytes>>10)
	case !utf8.Valid(content) || bytes.ContainsRune(content, 0):
		return "it is not valid UTF-8 text"
	}
	return ""
}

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
			if i != len(parts)-1 {
				return File{}, false, fmt.Errorf("source path traverses a symlink")
			}
			target, err := root.Readlink(name)
			if err != nil {
				return File{}, false, err
			}
			return File{Mode: symlinkMode, Content: []byte(target)}, true, nil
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
	// Git uses only the owner execute bit for regular files.
	if first.Mode()&0100 != 0 {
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
		if !ok || len(fields) != 4 || (fields[0] != "H" && fields[0] != "h") || fields[3] != "0" || !supportedMode(fields[1]) || !safePath(name) {
			return nil, fmt.Errorf("unsupported index entry (skip-worktree, conflict, submodule or path)")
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
