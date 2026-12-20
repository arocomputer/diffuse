// Package tools measures review coverage and validates findings over frozen source.
package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/arocomputer/diffuse/src/engine/capture"
	"github.com/arocomputer/diffuse/src/engine/report"
)

// Definition describes a review tool and its argument schema to the provider.
type Definition struct {
	Name        string
	Description string
	Schema      json.RawMessage
}

// Result returns tool output or a refusal the reviewer can correct.
type Result struct {
	Text         string
	IsError      bool
	Spans        []Event
	MatchedFiles int
}

const maxArgumentBytes = 8192

const maxListed = 20

type fileSide struct{ path, side string }

// Session tracks one frozen review. Only Inspect may run concurrently.
type Session struct {
	source  *capture.Source
	request report.Request
	events  io.Writer

	changed  []string
	withheld map[string]bool
	lines    map[fileSide]map[int]string

	unique, repeated int
	reads            map[fileSide]map[int]bool
	findings         []report.Finding
	rechecks         []report.Recheck
	recordings       map[string][]byte
	browserCalls     int
	fingerprints     map[string]int
	rejected         string
	finished         bool
	outcome          report.Outcome
	reason           string
	title, summary   string
}

// NewSession tracks admitted evidence and optionally streams accepted events as JSON lines.
func NewSession(source *capture.Source, request report.Request, events io.Writer) *Session {
	s := &Session{
		source: source, request: request, events: events,
		withheld:     make(map[string]bool),
		lines:        make(map[fileSide]map[int]string),
		reads:        make(map[fileSide]map[int]bool),
		fingerprints: make(map[string]int),
	}
	for _, previous := range request.Reported {
		s.rechecks = append(s.rechecks, report.Recheck{Previous: previous, Status: "unverified"})
	}
	for _, name := range request.ExcludedFiles {
		s.withheld[name] = true
	}
	for _, name := range request.ChangedFiles {
		if s.withheld[name] {
			continue
		}
		s.changed = append(s.changed, name)
	}
	for _, line := range request.Lines {
		key := fileSide{line.Path, line.Side()}
		if s.lines[key] == nil {
			s.lines[key] = make(map[int]string)
		}
		s.lines[key][line.Line] = line.Text
	}
	return s
}

func Definitions(prior, browser bool) []Definition {
	defs := []Definition{readDefinition, searchDefinition, diffDefinition, reportDefinition, finishDefinition}
	if prior {
		defs = append(defs, recheckDefinition)
	}
	if browser {
		return withBrowser(defs)
	}
	return defs
}

var readDefinition = Definition{
	Name:        "read",
	Description: "Read an enclosing function or guard in one captured file. Start near the relevant line, typically 15-40 lines. For callers use search with context first. side is base (before the change) or head (after); start is the first line and count how many (at most 200, and at most 64 KiB). Lines come back as number<TAB>text; a final line [truncated: continue at start=N] means more remains. Inspect all added lines on head and all deleted lines on base. Use diff to see both at once.",
	Schema:      json.RawMessage(`{"type":"object","properties":{"side":{"type":"string","enum":["base","head"]},"path":{"type":"string"},"start":{"type":"integer","minimum":1},"count":{"type":"integer","minimum":1,"maximum":200}},"required":["side","path","start","count"],"additionalProperties":false}`),
}

var finishDefinition = Definition{
	Name:        "finish",
	Description: "End the review. Call report for each defect first. Set new_findings to the number of accepted new findings, excluding rechecks. Describe the patch in title and summary. Use completed only after full inspection and rechecks. Otherwise use partial with a reason.",
	Schema: json.RawMessage(`{
		"type":"object",
		"properties":{
			"outcome":{"type":"string","enum":["completed","partial"]},
			"reason":{"type":"string"},
			"new_findings":{"type":"integer","minimum":0},
			"title":{"type":"string","maxLength":80},
			"summary":{"type":"string"}
		},
		"required":["outcome","reason","new_findings","title","summary"],
		"additionalProperties":false
	}`),
}

// Call decodes one bounded tool request after the harness admits the batch.
func (s *Session) Call(ctx context.Context, name string, arguments []byte) Result {
	if len(arguments) > maxArgumentBytes {
		if name == "report" {
			s.reject("report with oversized arguments")
		}
		return refuse("tool arguments exceed %d bytes", maxArgumentBytes)
	}
	switch name {
	case "browser":
		return s.browser(ctx, arguments)
	case "read", "search", "code":
		result := s.Inspect(ctx, name, arguments)
		s.RecordInspection(result)
		return result
	case "diff":
		return s.diff(ctx, arguments)
	case "recheck":
		return s.recheck(arguments)
	case "report":
		if s.request.Verifying {
			return refuse("use recheck to assess existing candidates")
		}
		return s.report(arguments)
	case "finish":
		return s.finish(arguments)
	}
	var names []string
	for _, d := range s.Definitions() {
		names = append(names, d.Name)
	}
	return refuse("unknown tool %q; the tools are %s", name, join(names))
}

// DeferDecision rejects decisions made before the same batch's inspection results are available.
func (s *Session) DeferDecision(name string) Result {
	if name == "report" {
		s.reject("report batched with investigation")
	}
	return refuse("inspect the tool results first, then retry %s in a separate response", name)
}

// Finished reports whether finish has been accepted and not withdrawn since.
func (s *Session) Finished() bool {
	return s.finished
}

// Withdraw clears a finish when the review deadline wins the race with dispatch.
func (s *Session) Withdraw() {
	s.finished = false
	s.title, s.summary = "", ""
}

// Report returns accepted findings and coverage. An unfinished session is partial.
func (s *Session) Report() report.Report {
	out := report.Report{Identity: s.request.Identity, ReviewedFiles: []string{}, Findings: append([]report.Finding{}, s.findings...), Title: s.title, Summary: s.summary}
	out.Rechecks = append([]report.Recheck(nil), s.rechecks...)
	coverage := s.Coverage()
	out.ReviewedFiles, out.PartialFiles = coverage.Reviewed, coverage.Partial
	if s.finished {
		out.Outcome, out.Reason = s.outcome, s.reason
	} else {
		out.Outcome, out.Reason = report.Partial, "the reviewer did not finish"
	}
	return out
}

// Inspect reads only frozen source. Apply its evidence in call order with RecordInspection.
func (s *Session) Inspect(ctx context.Context, name string, arguments []byte) Result {
	if len(arguments) > maxArgumentBytes {
		return refuse("tool arguments exceed %d bytes", maxArgumentBytes)
	}
	switch name {
	case "code":
		if !s.request.CodeMode {
			return refuse("code mode is disabled")
		}
		return s.code(ctx, arguments)
	case "search":
		return s.search(ctx, arguments)
	case "read":
		return s.read(ctx, arguments)
	}
	return refuse("expected read or search")
}

// RecordInspection publishes evidence and log entries after parallel work has joined.
func (s *Session) RecordInspection(result Result) {
	for _, span := range result.Spans {
		s.record(span)
	}
}

func (s *Session) read(ctx context.Context, arguments []byte) Result {
	var args struct {
		Side  string `json:"side"`
		Path  string `json:"path"`
		Start int    `json:"start"`
		Count int    `json:"count"`
	}
	if err := DecodeStrict(arguments, &args); err != nil {
		return refuse("read takes side, path, start and count: %v", err)
	}
	result, err := s.source.Read(ctx, args.Side, args.Path, args.Start, args.Count)
	if err != nil {
		return refuse("%v", err)
	}
	event := Event{Type: "read", Side: args.Side, Path: args.Path}
	if len(result.Lines) > 0 {
		event.Start = result.Lines[0].Line
		event.End = result.Lines[len(result.Lines)-1].Line
	} else if args.Start != 1 {
		return Result{Text: "[end of file]"}
	}
	if len(result.Lines) == 0 {
		return Result{Text: "[end of file]", Spans: []Event{event}}
	}
	var text strings.Builder
	for _, line := range result.Lines {
		fmt.Fprintf(&text, "%d\t%s\n", line.Line, line.Text)
	}
	if result.Truncated {
		fmt.Fprintf(&text, "[truncated: continue at start=%d]", event.End+1)
	}
	return Result{Text: strings.TrimSuffix(text.String(), "\n"), Spans: []Event{event}}
}

func (s *Session) finish(arguments []byte) Result {
	var args struct {
		Outcome     string `json:"outcome"`
		NewFindings *int   `json:"new_findings"`
		Reason      string `json:"reason"`
		Title       string `json:"title"`
		Summary     string `json:"summary"`
	}
	if err := DecodeStrict(arguments, &args); err != nil {
		return refuse("finish takes outcome, reason, new_findings, title and summary: %v", err)
	}
	outcome := report.Outcome(args.Outcome)
	if outcome != report.Completed && outcome != report.Partial {
		return refuse("outcome must be completed or partial")
	}
	if !report.ValidTitle(args.Title, report.MaxTitle) {
		return refuse("title must be a single line of 1 to %d characters", report.MaxTitle)
	}
	args.Title = strings.Join(strings.Fields(args.Title), " ")
	if len(args.Summary) > report.MaxSummary || strings.TrimSpace(args.Summary) == "" {
		return refuse("summarize the behavior change in one to three sentences, at most %d bytes", report.MaxSummary)
	}
	if outcome == report.Partial && strings.TrimSpace(args.Reason) == "" {
		return refuse("a partial outcome needs a reason")
	}
	var problems []string
	if args.NewFindings == nil || *args.NewFindings != len(s.findings) {
		problems = append(problems, fmt.Sprintf("accepted %d new findings. Call report for each missing defect, then set new_findings to the accepted count excluding rechecks", len(s.findings)))
	}
	if s.rejected != "" {
		problems = append(problems, fmt.Sprintf("your last %s was refused and not retried: fix it and call report again, or call finish again to abandon it", s.rejected))
		s.rejected = ""
	}
	if outcome == report.Completed {
		for i, check := range s.rechecks {
			if check.Status == "unverified" {
				problems = append(problems, fmt.Sprintf("recheck earlier finding %d or finish partial with a reason", i+1))
				break
			}
		}
		if unread := s.Coverage().missing; len(unread) > 0 {
			problems = append(problems, fmt.Sprintf("completed requires every changed file read; still unread: %s. Read them, or finish partial with a reason", list(unread)))
		}
	}
	if len(problems) > 0 {
		return refuse("%s", strings.Join(problems, "; "))
	}
	reason := args.Reason
	if outcome == report.Completed {
		reason = ""
		// Coverage still lists withheld agent files, but a change of nothing else has no review to complete.
		if n := len(s.request.ExcludedFiles); n > len(s.request.AgentFiles) || n > 0 && len(s.changed) == 0 {
			outcome, reason = report.Partial, s.withheldReason()
		}
	}
	s.finished, s.outcome, s.reason, s.title, s.summary = true, outcome, reason, args.Title, strings.Join(strings.Fields(args.Summary), " ")
	s.write(Event{Type: "finish", Outcome: outcome, Reason: reason, Title: s.title, Summary: s.summary})
	if reason == "" {
		return Result{Text: "finished: completed"}
	}
	return Result{Text: fmt.Sprintf("finished: partial (%s)", reason)}
}

func (s *Session) withheldReason() string {
	names := s.request.ExcludedFiles
	if len(names) == 1 {
		return names[0] + " was excluded and was not reviewed."
	}
	return fmt.Sprintf("%d changed files were excluded from review.", len(names))
}

func list(items []string) string {
	if len(items) <= maxListed {
		return strings.Join(items, ", ")
	}
	return fmt.Sprintf("%s and %d more", strings.Join(items[:maxListed], ", "), len(items)-maxListed)
}

func join(names []string) string {
	if len(names) <= 1 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

func refuse(format string, a ...any) Result {
	return Result{Text: fmt.Sprintf(format, a...), IsError: true}
}
