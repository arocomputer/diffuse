package capture

import (
	"bytes"
	"context"
	"fmt"
	"go/scanner"
	"go/token"
	"regexp"
	"strings"
)

const maxContext = 8

// SearchQuery selects one admitted revision and a page of matching lines.
type SearchQuery struct {
	Side    string `json:"side"`
	Query   string `json:"query"`
	Prefix  string `json:"path_prefix"`
	Mode    string `json:"mode"`
	Context int    `json:"context"`
	Offset  int    `json:"offset"`
}

// SearchLine distinguishes a match from its neighbors and a preview from evidence.
type SearchLine struct {
	SourceLine
	Match, Clipped bool
}

// SearchResult carries one page. Truncated also flags clipped source previews.
type SearchResult struct {
	Paths     []string
	Lines     []SearchLine
	Next      int // Number of matches to skip on the next page, or zero at the end.
	Truncated bool
}

// Search merges overlapping windows in path order, stopping before a window
// that will not fit. Resuming by match count is stable on the frozen source.
func (s *Source) Search(ctx context.Context, q SearchQuery) (SearchResult, error) {
	if err := ctx.Err(); err != nil {
		return SearchResult{}, err
	}
	files, err := s.files(q.Side)
	if err != nil {
		return SearchResult{}, err
	}
	if q.Prefix != "" && !safePath(strings.TrimSuffix(q.Prefix, "/")) {
		return SearchResult{}, fmt.Errorf("invalid path prefix")
	}
	if q.Context < 0 || q.Context > maxContext || q.Offset < 0 {
		return SearchResult{}, fmt.Errorf("context must be 0-8 and offset nonnegative")
	}
	entries := s.index[q.Side]
	if q.Mode == "paths" {
		if q.Context != 0 || len(q.Query) > 1024 || strings.ContainsAny(q.Query, "\n\r\x00") {
			return SearchResult{}, fmt.Errorf("paths requires context 0 and a short path substring")
		}
		var result SearchResult
		seen, used := 0, 0
		for _, entry := range entries {
			name := entry.Path
			if !entry.Text || !strings.HasPrefix(name, q.Prefix) {
				continue
			}
			if err := ctx.Err(); err != nil {
				return SearchResult{}, err
			}
			if !strings.Contains(name, q.Query) {
				continue
			}
			seen++
			if seen <= q.Offset {
				continue
			}
			if len(name)+1 > MaxToolBytes {
				return SearchResult{}, fmt.Errorf("path exceeds byte limit")
			}
			if len(result.Paths) == 50 || used+len(name)+1 > MaxToolBytes {
				result.Next, result.Truncated = seen-1, true
				break
			}
			result.Paths = append(result.Paths, name)
			used += len(name) + 1
		}
		return result, nil
	}
	var match lineMatcher
	var resolve func(string, []byte) lineMatcher
	if q.Mode == "references" {
		resolve, err = references(files, q.Query)
	} else {
		match, err = q.matcher()
	}
	if err != nil {
		return SearchResult{}, err
	}
	var result SearchResult
	seen, used := 0, 0
	for _, entry := range entries {
		name := entry.Path
		if !entry.Text || !strings.HasPrefix(name, q.Prefix) {
			continue
		}
		if err := ctx.Err(); err != nil {
			return SearchResult{}, err
		}
		data := files[name].Content
		if resolve == nil && q.Mode != "regex" && !bytes.Contains(data, []byte(q.Query)) {
			continue
		}
		test := match
		if resolve != nil {
			test = resolve(name, data)
			if test == nil {
				continue
			}
		} else if q.Mode == "symbol" && strings.HasSuffix(name, ".go") {
			test = goIdentifier(data, q.Query)
		}
		end := 0
		for i, rest := 0, data; len(rest) > 0; i++ {
			offset := len(data) - len(rest)
			var line []byte
			line, rest, _ = bytes.Cut(rest, []byte("\n"))
			if err := ctx.Err(); err != nil {
				return SearchResult{}, err
			}
			if !test(i, line) {
				continue
			}
			if seen < q.Offset {
				seen++
				continue
			}
			first := max(i-q.Context, 0)
			var window [2*maxContext + 1][]byte
			lines := matchWindow(window[:0], data, offset, i-first, q.Context)
			start, stop := max(first, end), first+len(lines)
			size := 0
			for _, text := range lines[start-first:] {
				size += len(name) + min(len(text), clippedLineBytes)
			}
			if size > MaxToolBytes {
				return SearchResult{}, fmt.Errorf("search window exceeds byte limit; reduce context")
			}
			if seen-q.Offset >= 50 || len(result.Lines)+stop-start > 200 || used+size > MaxToolBytes {
				result.Next = seen
				result.Truncated = true
				return result, nil
			}
			for j := start; j < stop; j++ {
				text := lines[j-first]
				clipped := len(text) > clippedLineBytes
				if clipped {
					text = clipLine(text)
					result.Truncated = true
				}
				result.Lines = append(result.Lines, SearchLine{SourceLine: SourceLine{name, j + 1, string(text)}, Clipped: clipped})
			}
			result.Lines[len(result.Lines)-(stop-i)].Match = true
			used += size
			end = stop
			seen++
		}
	}
	return result, nil
}

func matchWindow(rows [][]byte, data []byte, offset, before, after int) [][]byte {
	for range before {
		offset = bytes.LastIndexByte(data[:offset-1], '\n') + 1
	}
	for raw := range bytes.Lines(data[offset:]) {
		rows = append(rows, bytes.TrimSuffix(raw, []byte("\n")))
		if len(rows) == before+1+after {
			break
		}
	}
	return rows
}

type lineMatcher func(index int, line []byte) bool

// matcher uses Go's bounded-time regular expressions. Symbol matching outside
// Go is lexical and does not resolve bindings.
func (q SearchQuery) matcher() (lineMatcher, error) {
	if q.Query == "" || len(q.Query) > 1024 || strings.ContainsAny(q.Query, "\n\r\x00") {
		return nil, fmt.Errorf("query must be a nonempty single line of at most 1024 bytes")
	}
	pattern := q.Query
	switch q.Mode {
	case "", "literal":
		return func(_ int, line []byte) bool { return bytes.Contains(line, []byte(q.Query)) }, nil
	case "regex":
	case "symbol":
		if !token.IsIdentifier(q.Query) && !token.IsKeyword(q.Query) {
			return nil, fmt.Errorf("symbol requires a single identifier")
		}
		pattern = `(^|[^\pL\pN_])` + regexp.QuoteMeta(q.Query) + `([^\pL\pN_]|$)`
	default:
		return nil, fmt.Errorf("mode must be paths, literal, regex, symbol or references")
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return nil, fmt.Errorf("invalid regular expression: %w", err)
	}
	return func(_ int, line []byte) bool { return re.Match(line) }, nil
}

// goIdentifier advances once per file. Physical positions ignore //line directives,
// and the scanner skips comments and string contents without loading packages.
func goIdentifier(data []byte, name string) lineMatcher {
	file := token.NewFileSet().AddFile("", -1, len(data))
	var scan scanner.Scanner
	scan.Init(file, data, func(token.Position, string) {}, 0)
	next := -1
	return func(index int, _ []byte) bool {
		for next < index {
			pos, kind, text := scan.Scan()
			if kind == token.EOF {
				next = len(data) + 1
				break
			}
			if kind == token.IDENT && text == name {
				next = file.PositionFor(pos, false).Line - 1
			}
		}
		return next == index
	}
}
