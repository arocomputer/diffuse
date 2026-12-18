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
	Description: "Search the frozen base or head by literal, Go regex, or exact symbol (ignores Go comments and strings, word boundaries elsewhere). For references use query path#function to follow Go package or Python module functions and direct import aliases. Use path_prefix or empty for all paths. Start offset at 0. With context 1-8, returns nearby source and marks matches with >. Complete lines in these windows count as reads; context 0 is discovery only. Follow next offset for more.",
	Schema: json.RawMessage(`{
 "type":"object","properties":{
 "side":{"type":"string","enum":["base","head"]},
 "query":{"type":"string"},"path_prefix":{"type":"string"},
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
		return refuse("%v", err)
	}
	if q.Mode == "references" && len(result.Lines) == 0 {
		return Result{Text: "[no direct references found; try symbol for indirect uses]"}
	}
	if len(result.Lines) == 0 {
		return Result{Text: "[no matches]"}
	}
	var text strings.Builder
	if q.Mode == "references" {
		text.WriteString("[Direct reference candidates only. Check bindings and indirect uses.]\n")
	}
	span := Event{Type: "search", Side: q.Side}
	for _, line := range result.Lines {
		if q.Context > 0 {
			if line.Match {
				text.WriteString("> ")
			} else {
				text.WriteString("  ")
			}
			if !line.Clipped {
				s.extend(&span, line.Path, line.Line)
			}
		}
		fmt.Fprintf(&text, "%s:%d\t%s", line.Path, line.Line, line.Text)
		if line.Clipped {
			text.WriteString(" [clipped; use read]")
		}
		text.WriteByte('\n')
	}
	if span.Start != 0 {
		s.record(span)
	}
	if result.Next > 0 {
		fmt.Fprintf(&text, "[truncated: continue at offset=%d]", result.Next)
	}
	return Result{Text: strings.TrimSuffix(text.String(), "\n")}
}
