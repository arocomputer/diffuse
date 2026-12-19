package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/arocomputer/diffuse/src/engine/capture"
)

var codeDefinition = Definition{
	Name:        "code",
	Description: "Filter contiguous search windows before returning source. One instruction per line (max 8): path SUBSTRING, skip-path SUBSTRING, near TEXT, omit TEXT. Each keeps matching windows (skip-path and omit discard matches). Literal operands. Example: skip-path _test.go\nnear Encode(. Start offset 0. A filtered page cannot prove absence.",
	Schema: json.RawMessage(`{"type":"object","properties":{
		"side":{"type":"string","enum":["head","base"]},
		"mode":{"type":"string","enum":["references","literal","symbol"]},
		"query":{"type":"string"},"context":{"type":"integer","minimum":1,"maximum":8},
		"offset":{"type":"integer","minimum":0},"program":{"type":"string","maxLength":1024}
	},"required":["side","mode","query","context","offset","program"],"additionalProperties":false}`),
}

// code interprets a loop-free filter over a single bounded search page.
// Instructions have no host bindings and can only remove whole windows.
func (s *Session) code(ctx context.Context, arguments []byte) Result {
	var args struct {
		Side, Mode, Query, Program string
		Context, Offset            int
	}
	if err := DecodeStrict(arguments, &args); err != nil || args.Context < 1 || len(args.Program) > 1024 ||
		(args.Mode != "literal" && args.Mode != "references" && args.Mode != "symbol") {
		return refuse("invalid code query")
	}
	steps := strings.Split(args.Program, "\n")
	if len(steps) > 8 {
		return refuse("at most eight filters")
	}
	type filter struct{ op, value string }
	var filters []filter
	for _, step := range steps {
		op, value, _ := strings.Cut(step, " ")
		if value == "" || (op != "near" && op != "omit" && op != "path" && op != "skip-path") {
			return refuse("expected path, skip-path, near or omit and a literal")
		}
		filters = append(filters, filter{op, value})
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	q := capture.SearchQuery{Side: args.Side, Mode: args.Mode, Query: args.Query, Context: args.Context, Offset: args.Offset}
	page, err := s.source.Search(ctx, q)
	if err != nil {
		return refuse("%v", err)
	}
	all := page.Lines
	page.Lines = nil
windows:
	for len(all) > 0 {
		if ctx.Err() != nil {
			return refuse("code query timed out")
		}
		n := 1
		for n < len(all) && all[n].Path == all[0].Path && all[n].Line == all[n-1].Line+1 {
			n++
		}
		window := all[:n]
		all = all[n:]
		for _, f := range filters {
			match := false
			if f.op == "path" || f.op == "skip-path" {
				match = strings.Contains(window[0].Path, f.value)
			} else {
				for _, row := range window {
					if strings.Contains(row.Text, f.value) {
						match = true
						break
					}
				}
			}
			if match == (f.op == "omit" || f.op == "skip-path") {
				continue windows
			}
		}
		page.Lines = append(page.Lines, window...)
	}
	if len(page.Lines) == 0 {
		out := "[no windows passed filters on this page]"
		if page.Next > 0 {
			out += fmt.Sprintf(" [continue at offset=%d]", page.Next)
		}
		return Result{Text: out}
	}
	answer := searchOutput(q, page)
	if len(answer.Text) > capture.MaxToolBytes {
		return refuse("filtered output too large; reduce context")
	}
	return answer
}
