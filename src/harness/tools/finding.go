package tools

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/arocomputer/diffuse/src/engine/report"
)

var reportDefinition = Definition{
	Name: "report",
	Description: "Record one confirmed defect per call. Anchor on a non-blank changed line inspected earlier and quote it exactly in evidence. " +
		"Use side=head for additions or side=base for removals, with that revision’s line number. When a check disappears, cite the deleted condition on base even if a different statement replaces it. " +
		"When impact depends on a caller in another file, support must cite the inspected nonblank head line where the input is passed or the result misused. Otherwise use null. " +
		"Use P1 for a material regression, P2 for limited impact. Reserve P0 for demonstrated critical impact such as irreversible data loss, unauthorized access or a widespread outage. " +
		"Give a one-line title (1 to 120 characters) and a body (1 to 4000 characters) giving the failing input, why it passes existing checks, and the actual versus expected result.",
	Schema: json.RawMessage(`{
		"type":"object",
		"properties":{
			"side":{"type":"string","enum":["base","head"]},
			"path":{"type":"string"},
			"line":{"type":"integer","minimum":1},
			"title":{"type":"string"},
			"body":{"type":"string"},
			"severity":{"type":"string","enum":["P0","P1","P2"]},
			"evidence":{"type":"string"},
			"support":{
				"type":["object","null"],
				"properties":{"path":{"type":"string"},"line":{"type":"integer","minimum":1}},
				"required":["path","line"],
				"additionalProperties":false
			}
		},
		"required":["side","path","line","title","body","severity","evidence","support"],
		"additionalProperties":false
	}`),
}

func (s *Session) reject(what string) {
	s.rejected = what
	s.finished = false
}

func (s *Session) report(arguments []byte) Result {
	var args struct {
		Side      string           `json:"side"`
		Path      string           `json:"path"`
		Line      int              `json:"line"`
		Title     string           `json:"title"`
		Body      string           `json:"body"`
		Severity  string           `json:"severity"`
		Evidence  string           `json:"evidence"`
		Recording string           `json:"recording"`
		Support   *report.Citation `json:"support"`
	}
	if err := DecodeStrict(arguments, &args); err != nil {
		s.reject("report with invalid arguments")
		return refuse("report takes side, path, line, title, body, severity, evidence and support: %v", err)
	}
	reject := func(format string, a ...any) Result {
		s.reject(fmt.Sprintf("report on %s:%d", args.Path, args.Line))
		return refuse(format, a...)
	}
	switch {
	case s.withheld[args.Path]:
		return reject("%s was withheld from this review and cannot be reported on", args.Path)
	case !slices.Contains(s.changed, args.Path):
		return reject("%s is not a changed file; the changed files are %s", args.Path, list(s.changed))
	}
	if args.Side != "head" && args.Side != "base" {
		return reject("side must be head or base")
	}
	key := fileSide{args.Path, args.Side}
	text, commentable := s.lines[key][args.Line]
	if !commentable {
		return reject("line %d of %s is not commentable; %s on %s", args.Line, args.Path, s.commentable(key), args.Side)
	}
	if strings.TrimSpace(text) == "" {
		return reject("line %d is blank; anchor on the nearest non-blank changed line", args.Line)
	}
	if !s.reads[key][args.Line] {
		return reject("read %s:%d from %s before reporting on it", args.Path, args.Line, args.Side)
	}
	if strings.TrimSpace(args.Evidence) != strings.TrimSpace(text) {
		quote, _ := json.Marshal(strings.TrimSpace(text))
		return reject("evidence does not match %s %s:%d. Retry with this evidence value: %s", args.Side, args.Path, args.Line, quote)
	}
	switch report.Severity(args.Severity) {
	case report.P0, report.P1, report.P2:
	default:
		return reject("severity must be P0, P1 or P2")
	}
	if !report.ValidTitle(args.Title, 120) {
		return reject("title must be 1 to 120 characters on one line")
	}
	if n := utf8.RuneCountInString(args.Body); n < 1 || n > 4000 || strings.TrimSpace(args.Body) == "" {
		return reject("body must be 1 to 4000 characters")
	}
	if ref := args.Support; ref != nil {
		if ref.Path == args.Path || ref.Path == "" {
			return reject("use support: null for a finding contained in one file. Only cite support for a caller in another file")
		}
		if ref.Line < 1 {
			return reject("support needs a positive line number on head")
		}
		if !s.reads[fileSide{ref.Path, "head"}][ref.Line] {
			return reject("support must cite a line read from head. Inspect %s:%d on head before retrying", ref.Path, ref.Line)
		}
		if !s.source.HasCaller(ref.Path, ref.Line) {
			return reject("support needs a nonblank caller line on head. For Go, cite an expression inside a function or initializer in a parseable file")
		}
		args.Body += fmt.Sprintf("\n\nSee %s:%d.", ref.Path, ref.Line)
	}
	finding := report.Finding{Removed: args.Side == "base", Path: args.Path, Line: args.Line, Severity: report.Severity(args.Severity), Title: args.Title, Body: args.Body, Evidence: text}
	if args.Support != nil {
		finding.Support = *args.Support
	}
	fingerprint := report.Fingerprint(finding)
	if n, seen := s.fingerprints[fingerprint]; seen {
		return reject("already recorded as finding %d", n)
	}
	if args.Recording != "" {
		if err := s.attach(&finding, args.Recording); err != nil {
			return reject("%v", err)
		}
	}
	s.findings = append(s.findings, finding)
	s.fingerprints[fingerprint] = len(s.findings)
	s.rejected = ""
	s.write(Event{Type: "finding", Finding: &finding})
	return Result{Text: fmt.Sprintf("recorded finding %d", len(s.findings))}
}

func (s *Session) commentable(key fileSide) string {
	var numbers []int
	for _, line := range s.request.Lines {
		if line.Path == key.path && line.Side() == key.side {
			numbers = append(numbers, line.Line)
		}
	}
	if len(numbers) == 0 {
		return "it has no commentable lines"
	}
	parts := make([]string, 0, maxListed)
	for i, n := range numbers {
		if i == maxListed {
			parts = append(parts, fmt.Sprintf("and %d more", len(numbers)-maxListed))
			break
		}
		parts = append(parts, fmt.Sprint(n))
	}
	return "its commentable lines are " + strings.Join(parts, ", ")
}
