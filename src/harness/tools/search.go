package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/arocomputer/diffuse/src/engine/capture"
)

var searchDefinition = Definition{
	Name:        "search",
	Description: "Search admitted files on one revision. Results exclude withheld paths. Start with path_prefix empty and offset 0. Context 0 gives previews. Context 1-8 groups numbered lines by file, marks matches with > and counts complete lines as reads. Follow next offset for more.",
	Schema: json.RawMessage(`{
 "type":"object","properties":{
 "side":{"type":"string","enum":["base","head"]},
 "query":{"type":"string","description":"literal: exact text, regex: Go pattern, symbol: a single identifier like Add, references: path#function like math.go#Add, app.py#run or cart.ts#price, or file.go#Type.Method for Go method candidates"},"path_prefix":{"type":"string"},
 "mode":{"type":"string","enum":["literal","regex","symbol","references"]},
 "context":{"type":"integer","minimum":0,"maximum":8},
 "offset":{"type":"integer","minimum":0}},
 "required":["side","query","path_prefix","mode","context","offset"],"additionalProperties":false}`),
}

// search records only contiguous, fully visible context. Matches without
// context and clipped previews cannot establish an anchor.
func (s *Session) search(ctx context.Context, arguments []byte) Result {
	var q capture.SearchQuery
	if err := DecodeStrict(arguments, &q); err != nil {
		return refuse("invalid search: %v", err)
	}
	result, err := s.source.Search(ctx, q)
	if err != nil {
		switch q.Mode {
		case "references":
			return refuse("%v. Use query file.go#Function, file.go#Type.Method, module.py#function or module.ts#binding. For a name alone, use mode symbol", err)
		case "symbol":
			return refuse("%v. Use one identifier like Add. For expressions or punctuation, use mode literal", err)
		}
		return refuse("%v", err)
	}
	if q.Mode == "references" && len(result.Lines) == 0 {
		return Result{Text: "[no references in admitted files; try symbol for indirect uses]"}
	}
	if len(result.Lines) == 0 {
		return Result{Text: "[no matches in admitted files]"}
	}
	var text strings.Builder
	if q.Mode == "references" {
		text.WriteString("[Reference candidates. Check the actual call, guards, receiver types and any rebinding.]\n")
	}
	var spans []Event
	record := func(e Event) { spans = append(spans, e) }
	span := Event{Type: "search", Side: q.Side}
	files := 0
	for i, line := range result.Lines {
		newFile := i == 0 || result.Lines[i-1].Path != line.Path
		if newFile {
			files++
		}
		if q.Context > 0 {
			if newFile {
				fmt.Fprintf(&text, "@@ %q\n", line.Path)
			} else if result.Lines[i-1].Line+1 != line.Line {
				text.WriteString("@@\n")
			}
			if line.Match {
				text.WriteString("> ")
			} else {
				text.WriteString("  ")
			}
			if !line.Clipped {
				extend(&span, line.Path, line.Line, record)
			}
		} else {
			text.WriteString(line.Path)
			text.WriteByte(':')
		}
		fmt.Fprintf(&text, "%d\t%s", line.Line, line.Text)
		if line.Clipped {
			text.WriteString(" [clipped; use read]")
		}
		text.WriteByte('\n')
	}
	if span.Start != 0 {
		record(span)
	}
	if result.Next > 0 {
		fmt.Fprintf(&text, "[truncated: continue at offset=%d]", result.Next)
	}
	return Result{Text: strings.TrimSuffix(text.String(), "\n"), Spans: spans, MatchedFiles: files}
}
