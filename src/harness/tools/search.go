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
	Description: "Search one revision. Start with path_prefix empty and offset 0. Context 0 gives previews. Context 1-8 returns nearby lines that count as reads when complete. Follow next offset for more.",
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
		return Result{Text: "[no references found; try symbol for indirect uses]"}
	}
	if len(result.Lines) == 0 {
		return Result{Text: "[no matches]"}
	}
	var text strings.Builder
	if q.Mode == "references" {
		text.WriteString("[Reference candidates. Check the actual call, guards, receiver types and any rebinding.]\n")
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
