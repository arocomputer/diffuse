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

// Result is a tool's answer. IsError means the call was refused and Text says why and
// what to do instead; the model is expected to correct and retry.
type Result struct {
	Text    string
	IsError bool
}

// maxArgumentBytes bounds one call's arguments.
const maxArgumentBytes = 8192

// listed bounds how many files or lines a refusal names.
const listed = 20

type fileSide struct{ path, side string }

// Session tracks one frozen review. The harness dispatches calls serially.
type Session struct {
	source     *capture.Source
	request    report.Request
	exclusions []capture.Exclusion
	events     io.Writer

	changed  []string                    // changed, non-withheld files in request order
	withheld map[string]bool             // changed files the reviewer must not see
	deleted  map[string]bool             // changed files absent from head
	lines    map[fileSide]map[int]string // anchors by path and revision

	reads          map[fileSide]map[int]bool
	findings       []report.Finding
	rechecks       []report.Recheck
	fingerprints   map[string]int // fingerprint to finding number
	rejected       string         // the last report attempt, if rejected and unresolved
	finished       bool
	outcome        report.Outcome
	reason         string
	title, summary string
}

// NewSession starts a review over source for request. exclusions name what was
// withheld and why; events, when non-nil, receives one JSON line per accepted read,
// finding and finish.
func NewSession(source *capture.Source, request report.Request, exclusions []capture.Exclusion, events io.Writer) *Session {
	s := &Session{
		source: source, request: request, exclusions: exclusions, events: events,
		withheld:     make(map[string]bool),
		deleted:      make(map[string]bool),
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
	head := map[string]bool{}
	for _, entry := range source.Manifest() {
		if entry.Side == "head" {
			head[entry.Path] = true
		}
	}
	for _, name := range request.ChangedFiles {
		if s.withheld[name] {
			continue
		}
		s.changed = append(s.changed, name)
		if !head[name] {
			s.deleted[name] = true
		}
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

// Definitions exposes recheck only when a PR already has findings.
func Definitions(prior bool) []Definition {
	defs := []Definition{readDefinition, searchDefinition, diffDefinition, reportDefinition, finishDefinition}
	if prior {
		defs = append(defs, recheckDefinition)
	}
	return defs
}

var readDefinition = Definition{
	Name:        "read",
	Description: "Read lines of one captured file. side is base (before the change) or head (after); start is the first line and count how many (at most 200, and at most 64 KiB). Lines come back as number<TAB>text; a final line [truncated: continue at start=N] means more remains. Inspect all added lines on head and all deleted lines on base. Use diff to see both at once.",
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
	case "read":
		return s.read(ctx, arguments)
	case "diff":
		return s.diff(ctx, arguments)
	case "search":
		return s.search(ctx, arguments)
	case "recheck":
		return s.recheck(arguments)
	case "report":
		return s.report(arguments)
	case "finish":
		return s.finish(arguments)
	}
	var names []string
	for _, d := range Definitions(len(s.rechecks) > 0) {
		names = append(names, d.Name)
	}
	return refuse("unknown tool %q; the tools are %s", name, join(names))
}

// DeferDecision refuses a report or finish batched with an investigation.
// A skipped report still requires a retry or explicit abandonment.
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
	out.ReviewedFiles, out.PartialFiles, _ = s.coverage()
	if s.finished {
		out.Outcome, out.Reason = s.outcome, s.reason
	} else {
		out.Outcome, out.Reason = report.Partial, "the reviewer did not finish"
	}
	return out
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
	s.record(event)
	if len(result.Lines) == 0 {
		return Result{Text: "[end of file]"}
	}
	var text strings.Builder
	for _, line := range result.Lines {
		fmt.Fprintf(&text, "%d\t%s\n", line.Line, line.Text)
	}
	if result.Truncated {
		fmt.Fprintf(&text, "[truncated: continue at start=%d]", event.End+1)
	}
	return Result{Text: strings.TrimSuffix(text.String(), "\n")}
}

// finish refuses unresolved reports and prevents clean completion with missing coverage.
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
		_, _, unread := s.coverage()
		if len(unread) > 0 {
			problems = append(problems, fmt.Sprintf("completed requires every changed file read; still unread: %s. Read them, or finish partial with a reason", list(unread)))
		}
	}
	if len(problems) > 0 {
		return refuse("%s", strings.Join(problems, "; "))
	}
	reason := args.Reason
	if outcome == report.Completed {
		reason = ""
		if len(s.request.ExcludedFiles) > 0 {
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

// withheldReason is the partial reason for withheld changed files, stated without
// quoting their content.
func (s *Session) withheldReason() string {
	names := s.request.ExcludedFiles
	verb := "was"
	if len(names) > 1 {
		verb = "were"
	}
	return fmt.Sprintf("%s %s excluded and %s not reviewed.", join(names), verb, verb)
}

// list names at most twenty items, then how many more there are.
func list(items []string) string {
	if len(items) <= listed {
		return strings.Join(items, ", ")
	}
	return fmt.Sprintf("%s and %d more", strings.Join(items[:listed], ", "), len(items)-listed)
}

// join writes names as prose: "a", "a and b", "a, b and c".
func join(names []string) string {
	if len(names) <= 1 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

func refuse(format string, a ...any) Result {
	return Result{Text: fmt.Sprintf(format, a...), IsError: true}
}
