package capture

import (
	"bytes"
	"context"
	"fmt"
	"maps"
	"sort"
	"unicode/utf8"
)

// MaxToolBytes bounds source text returned by a single inspection.
const MaxToolBytes = 64 << 10

const clippedLineBytes = 1 << 10

// Source provides concurrent read-only access to admitted bytes without host paths.
type Source struct {
	base, head map[string]File
	diffs      map[string]string
	index      map[string][]Entry
}

// Entry describes captured context without disclosing its full content.
type Entry struct {
	Side  string `json:"side"`
	Path  string `json:"path"`
	Mode  string `json:"mode"`
	Bytes int    `json:"bytes"`
	Text  bool   `json:"text"`
}

// SourceLine retains original one-based positions, including CR bytes in CRLF.
type SourceLine struct {
	Path string `json:"path"`
	Line int    `json:"line"`
	Text string `json:"text"`
}

type ReadResult struct {
	Lines     []SourceLine `json:"lines"`
	Truncated bool         `json:"truncated"`
}

// NewSource freezes both revisions and indexes their text files. Identical
// head entries reuse the base copy and its text classification within this review.
func NewSource(snapshot Snapshot) *Source {
	s := &Source{base: make(map[string]File, len(snapshot.BaseFiles)), head: make(map[string]File, len(snapshot.Files)), diffs: maps.Clone(snapshot.Diffs), index: make(map[string][]Entry, 2)}
	base := make([]Entry, 0, len(snapshot.BaseFiles))
	head := make([]Entry, 0, len(snapshot.Files))
	for name, f := range snapshot.BaseFiles {
		f.Content = bytes.Clone(f.Content)
		s.base[name] = f
		entry := Entry{"base", name, f.Mode, len(f.Content), textSource(f.Content)}
		base = append(base, entry)
		if current, ok := snapshot.Files[name]; ok && bytes.Equal(f.Content, current.Content) {
			current.Content = f.Content
			s.head[name] = current
			entry.Side, entry.Mode = "head", current.Mode
			head = append(head, entry)
		}
	}
	for name, f := range snapshot.Files {
		if _, ok := s.head[name]; ok {
			continue
		}
		f.Content = bytes.Clone(f.Content)
		s.head[name] = f
		head = append(head, Entry{"head", name, f.Mode, len(f.Content), textSource(f.Content)})
	}
	s.index["base"], s.index["head"] = base, head
	for _, entries := range s.index {
		sort.Slice(entries, func(i, j int) bool { return entries[i].Path < entries[j].Path })
	}
	return s
}

// Manifest returns an owned copy of the snapshot's sorted path index.
func (s *Source) Manifest() []Entry {
	base, head := s.index["base"], s.index["head"]
	out := make([]Entry, 0, len(base)+len(head))
	return append(append(out, base...), head...)
}

// Line returns an exact one-based source line without allocating a full line table.
func (f File) Line(n int) (string, bool) {
	if n < 1 || !textSource(f.Content) {
		return "", false
	}
	data := f.Content
	for len(data) > 0 {
		line, rest, _ := bytes.Cut(data, []byte("\n"))
		n--
		if n == 0 {
			return string(line), true
		}
		data = rest
	}
	return "", false
}

// HasHead distinguishes a deletion from an empty or mode-only change.
func (s *Source) HasHead(path string) bool {
	_, ok := s.head[path]
	return ok
}

// HeadLine returns a captured head line. The caller checks whether it was inspected.
func (s *Source) HeadLine(path string, n int) (string, bool) { return s.head[path].Line(n) }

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
	result := ReadResult{Lines: []SourceLine{}}
	n, used := 0, 0
	for raw := range bytes.Lines(file.Content) {
		if err := ctx.Err(); err != nil {
			return ReadResult{}, err
		}
		n++
		if n < start {
			continue
		}
		line := bytes.TrimSuffix(raw, []byte("\n"))
		if len(result.Lines) == count || used+len(line) > MaxToolBytes {
			if len(result.Lines) == 0 {
				return ReadResult{}, fmt.Errorf("source line %d exceeds tool byte limit; continue at start=%d", n, n+1)
			}
			result.Truncated = true
			break
		}
		result.Lines = append(result.Lines, SourceLine{name, n, string(line)})
		used += len(line)
	}
	if start > n+1 {
		return ReadResult{}, fmt.Errorf("start is beyond source")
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

func clipLine(line []byte) []byte {
	n := clippedLineBytes
	for n > 0 && !utf8.RuneStart(line[n]) {
		n--
	}
	return line[:n]
}
