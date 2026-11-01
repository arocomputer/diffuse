package capture

import (
	"bytes"
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"
)

const maxToolBytes = 64 << 10

// clippedLineBytes bounds the prefix Search shows of a line too long to return whole.
const clippedLineBytes = 1 << 10

// Source is an owned, read-only capability over admitted bytes, with no host paths.
// Concurrent reads are safe; no filesystem, command or network tool is exposed.
type Source struct {
	base, head map[string]File
	diffs      map[string]string
}

// Entry describes captured context without disclosing its full content.
type Entry struct {
	Side  string `json:"side"`
	Path  string `json:"path"`
	Bytes int    `json:"bytes"`
	Text  bool   `json:"text"`
}

// SourceLine retains original one-based positions, including CR bytes in CRLF.
type SourceLine struct {
	Path string `json:"path"`
	Line int    `json:"line"`
	Text string `json:"text"`
}

// ReadResult never silently drops excess source; Truncated indicates unread data,
// including Search lines clipped because they exceed the tool byte limit.
type ReadResult struct {
	Lines     []SourceLine `json:"lines"`
	Truncated bool         `json:"truncated"`
}

// NewSource clones a trusted admitted snapshot so callers cannot mutate tool input.
func NewSource(snapshot Snapshot) *Source {
	clone := func(files map[string]File) map[string]File {
		out := make(map[string]File, len(files))
		for name, file := range files {
			file.Content = bytes.Clone(file.Content)
			out[name] = file
		}
		return out
	}
	return &Source{base: clone(snapshot.BaseFiles), head: clone(snapshot.Files), diffs: maps.Clone(snapshot.Diffs)}
}

// Diff returns the unified diff of the admitted changed text files in path order. A
// positive limit bounds it in bytes: each file's diff is included whole when it still
// fits, and the paths of the diffs that did not are returned instead. Withheld files
// were never admitted, so they never appear.
func (s *Source) Diff(limit int) (string, []string) {
	names := make([]string, 0, len(s.diffs))
	for name := range s.diffs {
		names = append(names, name)
	}
	sort.Strings(names)
	var text strings.Builder
	var omitted []string
	for _, name := range names {
		if limit > 0 && text.Len()+len(s.diffs[name]) > limit {
			omitted = append(omitted, name)
			continue
		}
		text.WriteString(s.diffs[name])
	}
	return text.String(), omitted
}

// Manifest returns deterministic admitted file metadata, not live checkout paths.
func (s *Source) Manifest() []Entry {
	var entries []Entry
	for _, side := range []string{"base", "head"} {
		files, _ := s.files(side)
		for name, file := range files {
			entries = append(entries, Entry{side, name, len(file.Content), textSource(file.Content)})
		}
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].Side != entries[j].Side {
			return entries[i].Side < entries[j].Side
		}
		return entries[i].Path < entries[j].Path
	})
	return entries
}

// Read returns up to 200 numbered lines and 64 KiB of text from one admitted file.
// A line over 64 KiB is never returned; the error names the start that skips it.
func (s *Source) Read(ctx context.Context, side, name string, start, count int) (ReadResult, error) {
	if err := ctx.Err(); err != nil {
		return ReadResult{}, err
	}
	if start < 1 || count < 1 || count > 200 {
		return ReadResult{}, fmt.Errorf("start must be positive and count between 1 and 200")
	}
	files, err := s.files(side)
	if err != nil {
		return ReadResult{}, err
	}
	file, ok := files[name]
	if !ok || !safePath(name) {
		return ReadResult{}, fmt.Errorf("path is not admitted on this side")
	}
	if !textSource(file.Content) {
		return ReadResult{}, fmt.Errorf("binary source is not readable as text")
	}
	lines := sourceLines(file.Content)
	if start > len(lines)+1 {
		return ReadResult{}, fmt.Errorf("start is beyond source")
	}
	result := ReadResult{Lines: []SourceLine{}}
	used := 0
	for i := start - 1; i < len(lines); i++ {
		if err := ctx.Err(); err != nil {
			return ReadResult{}, err
		}
		if len(result.Lines) == count || used+len(lines[i]) > maxToolBytes {
			if len(result.Lines) == 0 {
				return ReadResult{}, fmt.Errorf("source line %d exceeds tool byte limit; continue at start=%d", i+1, i+2)
			}
			result.Truncated = true
			break
		}
		result.Lines = append(result.Lines, SourceLine{name, i + 1, lines[i]})
		used += len(lines[i])
	}
	return result, nil
}

// Search performs literal, case-sensitive text search, with a path prefix filter.
// It returns at most 50 matches/64 KiB and explicit truncation. A matching line over
// 64 KiB is returned clipped to its first 1 KiB and marks the result truncated.
func (s *Source) Search(ctx context.Context, side, query, prefix string) (ReadResult, error) {
	if err := ctx.Err(); err != nil {
		return ReadResult{}, err
	}
	if query == "" || len(query) > 1024 || strings.ContainsAny(query, "\n\r\x00") {
		return ReadResult{}, fmt.Errorf("query must be a nonempty single-line literal of at most 1024 bytes")
	}
	if prefix != "" && !safePath(strings.TrimSuffix(prefix, "/")) {
		return ReadResult{}, fmt.Errorf("invalid path prefix")
	}
	files, err := s.files(side)
	if err != nil {
		return ReadResult{}, err
	}
	names := make([]string, 0, len(files))
	for name := range files {
		if strings.HasPrefix(name, prefix) {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	result := ReadResult{Lines: []SourceLine{}}
	used := 0
	for _, name := range names {
		if err := ctx.Err(); err != nil {
			return ReadResult{}, err
		}
		file := files[name]
		if !textSource(file.Content) {
			continue
		}
		for i, line := range sourceLines(file.Content) {
			if err := ctx.Err(); err != nil {
				return ReadResult{}, err
			}
			if !strings.Contains(line, query) {
				continue
			}
			if len(line) > maxToolBytes {
				line = clipLine(line)
				result.Truncated = true
			}
			if len(result.Lines) == 50 || used+len(line) > maxToolBytes {
				result.Truncated = true
				return result, nil
			}
			result.Lines = append(result.Lines, SourceLine{name, i + 1, line})
			used += len(line)
		}
	}
	return result, nil
}

// files only selects captured revisions; side is never interpreted as a path.
func (s *Source) files(side string) (map[string]File, error) {
	switch side {
	case "base":
		return s.base, nil
	case "head":
		return s.head, nil
	default:
		return nil, fmt.Errorf("side must be base or head")
	}
}

// textSource prevents lossy UTF-8 conversion or binary injection into tool output.
func textSource(content []byte) bool { return utf8.Valid(content) && !bytes.ContainsRune(content, 0) }

// sourceLines treats a terminal LF as a separator, not an additional empty line.
func sourceLines(content []byte) []string {
	if len(content) == 0 {
		return nil
	}
	return strings.Split(strings.TrimSuffix(string(content), "\n"), "\n")
}

// clipLine keeps a valid UTF-8 prefix of at most clippedLineBytes.
func clipLine(line string) string {
	n := clippedLineBytes
	for n > 0 && !utf8.RuneStart(line[n]) {
		n--
	}
	return line[:n]
}

// Materialize writes the admitted base and head files below dir/base and dir/head as
// read-only regular files, and their unified diff as dir/change.diff, for an external
// agent that can only browse a directory. Paths are canonical repository-relative
// names, checked again here so no entry can land outside dir. Excluded files are
// absent because they were never admitted.
func (s *Source) Materialize(dir string) error {
	diff, _ := s.Diff(0)
	if err := os.WriteFile(filepath.Join(dir, "change.diff"), []byte(diff), 0o400); err != nil {
		return err
	}
	for side, files := range map[string]map[string]File{"base": s.base, "head": s.head} {
		root := filepath.Join(dir, side)
		if err := os.MkdirAll(root, 0o700); err != nil {
			return err
		}
		for name, file := range files {
			target := filepath.Join(root, filepath.FromSlash(name))
			if relative, err := filepath.Rel(root, target); err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
				return fmt.Errorf("refusing to materialize an unsafe path")
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
				return err
			}
			if err := os.WriteFile(target, file.Content, 0o400); err != nil {
				return err
			}
		}
	}
	return nil
}
