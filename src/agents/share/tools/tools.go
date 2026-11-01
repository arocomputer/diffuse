// Package tools is the review a model performs, as four tools over a frozen Source:
// read and search to investigate, report to record one confirmed finding, and finish
// to end the review. A Session validates each call at once and answers with what is
// wrong and how to fix it, so the output contract lives in the tool descriptions and
// the model never writes a report document. Coverage is computed from what was read,
// never from what the model claims. The tools are transport-agnostic: the diffuse
// reviewer exposes them as provider function tools, and a stdio MCP adapter can
// expose the same Definitions and Call without further logic. Each accepted read,
// finding and finish is one line of the event stream (events.go), and every argument
// passes strict JSON decoding (json.go).
//
// Where the host can sandbox a process, UseBash replaces read and search with bash:
// one shell command at a time in a materialized copy of the source, run by a
// sandbox.Shell. The session cannot see what such a command read, so coverage is
// then declared by finish, as an agent declares it, rather than measured.
package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/arocomputer/diffuse/src/agents/share/sandbox"
	"github.com/arocomputer/diffuse/src/engine/capture"
	"github.com/arocomputer/diffuse/src/engine/report"
)

// Limits bounds one session.
type Limits struct {
	// Calls is how many read, search and report calls the session answers before it
	// refuses them; finish is always answered. Zero means 64.
	Calls int
}

// Definition describes one tool to whatever transport presents it: the name the model
// calls, the contract in plain words, a JSON Schema for the arguments object, and
// whether the call changes nothing. ReadOnly is unused by the diffuse reviewer; the
// planned stdio tool server for the agents reports it as the MCP read-only hint.
type Definition struct {
	Name        string
	Description string
	Schema      json.RawMessage
	ReadOnly    bool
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

// Session is one review's tool state over a frozen Source. It is safe for concurrent
// calls. Create it with NewSession.
type Session struct {
	mu         sync.Mutex
	source     *capture.Source
	request    report.Request
	exclusions []capture.Exclusion
	limits     Limits
	events     io.Writer

	changed  []string                  // changed, non-withheld files in request order
	withheld map[string]bool           // changed files the reviewer must not see
	deleted  map[string]bool           // changed files absent from head
	lines    map[string]map[int]string // commentable added lines by path

	shell *sandbox.Shell // the bash tool's sandbox, nil when read and search are offered
	dir   string         // the materialized copy bash runs in

	calls        int
	reads        map[string]bool // changed files that count as read
	findings     []report.Finding
	fingerprints map[string]int // fingerprint to finding number
	rejected     string         // the last report attempt, if rejected and unresolved
	finished     bool
	assessedAll  bool // the reviewer finished claiming every changed file was assessed
	outcome      report.Outcome
	reason       string
	summary      string
}

// NewSession starts a review over source for request. exclusions name what was
// withheld and why; events, when non-nil, receives one JSON line per accepted read,
// finding and finish.
func NewSession(source *capture.Source, request report.Request, exclusions []capture.Exclusion, limits Limits, events io.Writer) *Session {
	if limits.Calls <= 0 {
		limits.Calls = 64
	}
	s := &Session{source: source, request: request, exclusions: exclusions, limits: limits, events: events, withheld: map[string]bool{}, deleted: map[string]bool{}, lines: map[string]map[int]string{}, reads: map[string]bool{}, fingerprints: map[string]int{}}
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
		if s.lines[line.Path] == nil {
			s.lines[line.Path] = map[int]string{}
		}
		s.lines[line.Path][line.Line] = line.Text
	}
	return s
}

// Definitions returns the session's tools in the order a model should meet them:
// read, search, report and finish, or bash, report and finish after UseBash.
func (s *Session) Definitions() []Definition { return Tools(s.shell != nil) }

// Tools returns the definitions of one mode: with bash, the shell replaces read and
// search and finish no longer promises to refuse for unread files; without it, the
// four tools over the frozen source.
func Tools(bash bool) []Definition {
	if bash {
		return []Definition{bashDefinition, reportDefinition, bashFinishDefinition}
	}
	return []Definition{readDefinition, searchDefinition, reportDefinition, finishDefinition}
}

var readDefinition = Definition{
	Name:        "read",
	Description: "Read lines of one captured file. side is base (before the change) or head (after); start is the first line and count how many (at most 200, and at most 64 KiB). Lines come back as number<TAB>text; a final line [truncated: continue at start=N] means more remains. A changed file counts as reviewed once a read from head (from base if the change deleted it) returned a line of it, or end-of-file at start=1 because it is empty; a file whose lines cannot be returned stays unread.",
	Schema:      json.RawMessage(`{"type":"object","properties":{"side":{"type":"string","enum":["base","head"]},"path":{"type":"string"},"start":{"type":"integer","minimum":1},"count":{"type":"integer","minimum":1,"maximum":200}},"required":["side","path","start","count"],"additionalProperties":false}`),
	ReadOnly:    true,
}

var searchDefinition = Definition{
	Name:        "search",
	Description: "Literal, case-sensitive search over every captured text file on one side, for callers, definitions and uses. path_prefix narrows to a directory or file and may be empty. Matches come back as path:line<TAB>text, at most 50 and 64 KiB, with a final [truncated] line when more matched.",
	Schema:      json.RawMessage(`{"type":"object","properties":{"side":{"type":"string","enum":["base","head"]},"query":{"type":"string"},"path_prefix":{"type":"string"}},"required":["side","query","path_prefix"],"additionalProperties":false}`),
	ReadOnly:    true,
}

var reportDefinition = Definition{
	Name:        "report",
	Description: "Record one confirmed finding; call it as soon as reading the code has confirmed a defect, once per defect. path is a changed file and line one of its commentable added lines (listed in the request), which you must have read from head; a blank line is refused, so anchor on the nearest non-blank added line. evidence quotes that line exactly as read shows it. A removed behavior has no added line: anchor it on the nearest added line of the same change and say in body what was removed. severity is P0 (wrong on a normal path, data loss or a security flaw), P1 (wrong on a realistic edge case) or P2 (real but minor or unlikely). title is one line of 1 to 120 characters; body (1 to 4000) names the input or situation that triggers the defect and what goes wrong. A refused call says what is wrong and how to fix it; correct it and call report again.",
	Schema:      json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"},"line":{"type":"integer","minimum":1},"title":{"type":"string"},"body":{"type":"string"},"severity":{"type":"string","enum":["P0","P1","P2"]},"evidence":{"type":"string"}},"required":["path","line","title","body","severity","evidence"],"additionalProperties":false}`),
}

var finishDefinition = Definition{
	Name:        "finish",
	Description: "End the review once every changed file has been read. outcome is completed when you assessed every changed file, otherwise partial with a non-empty reason; summary is two or three sentences on what the change does (at most 1000 bytes). The call is refused, with the list, while a changed file is unread (read it, or finish partial with a reason) or while your last report was refused and not retried; calling finish again after that refusal abandons the refused report. When files were withheld from the review the outcome is recorded as partial. Calling finish again replaces the earlier outcome.",
	Schema:      json.RawMessage(`{"type":"object","properties":{"outcome":{"type":"string","enum":["completed","partial"]},"reason":{"type":"string"},"summary":{"type":"string"}},"required":["outcome","reason","summary"],"additionalProperties":false}`),
}

// Call runs one tool on strictly decoded arguments. An unknown tool, oversized or
// ambiguous arguments and an exhausted budget are refusals, never panics.
func (s *Session) Call(ctx context.Context, name string, arguments []byte) Result {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(arguments) > maxArgumentBytes {
		if name == "report" {
			s.reject("report with oversized arguments")
		}
		return refuse("tool arguments exceed %d bytes", maxArgumentBytes)
	}
	if name != "finish" {
		s.calls++
		if s.calls > s.limits.Calls {
			return refuse("the budget of %d tool calls is spent; call finish now", s.limits.Calls)
		}
	}
	switch {
	case name == "read" && s.shell == nil:
		return s.read(ctx, arguments)
	case name == "search" && s.shell == nil:
		return s.search(ctx, arguments)
	case name == "bash" && s.shell != nil:
		return s.bash(ctx, arguments)
	case name == "report":
		return s.report(arguments)
	case name == "finish":
		return s.finish(arguments)
	}
	names := make([]string, 0, 4)
	for _, d := range s.Definitions() {
		names = append(names, d.Name)
	}
	return refuse("unknown tool %q; the tools are %s", name, join(names))
}

// Finished reports whether finish has been accepted and not withdrawn since.
func (s *Session) Finished() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.finished
}

// Withdraw takes back an accepted finish. The transport calls it when a report in the
// same response was refused, whatever the order of the two: the review must not end
// on a refusal the model has not seen, so it gets every result back and finishes again.
func (s *Session) Withdraw() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.finished = false
}

// Report assembles the review from what was accepted: the request's identity, findings
// in the order recorded, coverage computed from reads (with bash, declared by finish:
// every changed file that was not withheld when finish claimed completion, otherwise only
// the files with findings), and the finish outcome. A session that never finished is
// partial with the reason "the reviewer did not finish", keeping the findings accepted
// so far; it is never a clean completion.
func (s *Session) Report() report.Report {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := report.Report{Identity: s.request.Identity, ReviewedFiles: []string{}, Findings: append([]report.Finding{}, s.findings...), Summary: s.summary}
	found := map[string]bool{}
	for _, f := range s.findings {
		found[f.Path] = true
	}
	for _, name := range s.changed {
		// With bash, reads are not tracked: only a finish that claims completion vouches
		// for every file; otherwise just the files with findings are claimed.
		if s.reads[name] || (s.shell != nil && (found[name] || (s.finished && s.assessedAll))) {
			out.ReviewedFiles = append(out.ReviewedFiles, name)
		}
	}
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
	// A read counts only when it returned a line, or answered end-of-file at line 1,
	// which only an empty file does. End-of-file after lines that could not be
	// returned (over the byte limit) proves nothing was reviewed.
	counts := (args.Side == "head" || s.deleted[args.Path]) && !s.withheld[args.Path] && (len(result.Lines) > 0 || args.Start == 1)
	if counts {
		s.reads[args.Path] = true
	}
	if len(result.Lines) == 0 {
		if counts {
			s.write(Event{Type: "read", Side: args.Side, Path: args.Path})
		}
		return Result{Text: "[end of file]"}
	}
	var text strings.Builder
	for _, line := range result.Lines {
		fmt.Fprintf(&text, "%d\t%s\n", line.Line, line.Text)
	}
	last := result.Lines[len(result.Lines)-1].Line
	if result.Truncated {
		fmt.Fprintf(&text, "[truncated: continue at start=%d]", last+1)
	}
	s.write(Event{Type: "read", Side: args.Side, Path: args.Path, Start: result.Lines[0].Line, End: last})
	return Result{Text: strings.TrimSuffix(text.String(), "\n")}
}

func (s *Session) search(ctx context.Context, arguments []byte) Result {
	var args struct {
		Side   string `json:"side"`
		Query  string `json:"query"`
		Prefix string `json:"path_prefix"`
	}
	if err := DecodeStrict(arguments, &args); err != nil {
		return refuse("search takes side, query and path_prefix: %v", err)
	}
	result, err := s.source.Search(ctx, args.Side, args.Query, args.Prefix)
	if err != nil {
		return refuse("%v", err)
	}
	if len(result.Lines) == 0 {
		return Result{Text: "[no matches]"}
	}
	var text strings.Builder
	for _, line := range result.Lines {
		fmt.Fprintf(&text, "%s:%d\t%s\n", line.Path, line.Line, line.Text)
	}
	if result.Truncated {
		text.WriteString("[truncated: more matched than fit; narrow the query or path_prefix]")
	}
	return Result{Text: strings.TrimSuffix(text.String(), "\n")}
}

// reject remembers a refused report as unresolved and withdraws a finish accepted
// before it, so the model gets to correct or abandon the report and finish again; a
// transport that batches calls also withdraws a finish accepted after it (Withdraw).
func (s *Session) reject(what string) {
	s.rejected = what
	s.finished = false
}

// report validates one finding completely before recording it. Every refusal states
// the problem and the fix, and the evidence stored is the true line text.
func (s *Session) report(arguments []byte) Result {
	var args struct {
		Path     string `json:"path"`
		Line     int    `json:"line"`
		Title    string `json:"title"`
		Body     string `json:"body"`
		Severity string `json:"severity"`
		Evidence string `json:"evidence"`
	}
	if err := DecodeStrict(arguments, &args); err != nil {
		s.reject("report with invalid arguments")
		return refuse("report takes path, line, title, body, severity and evidence: %v", err)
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
	text, commentable := s.lines[args.Path][args.Line]
	if !commentable {
		return reject("line %d of %s is not commentable; %s. A removed behavior is reported on the nearest added line, saying in body what was removed", args.Line, args.Path, s.commentable(args.Path))
	}
	if strings.TrimSpace(text) == "" {
		return reject("line %d is blank; anchor on the nearest non-blank added line", args.Line)
	}
	if strings.TrimSpace(args.Evidence) != strings.TrimSpace(text) {
		return reject("evidence does not match; line %d is: %s", args.Line, text)
	}
	switch report.Severity(args.Severity) {
	case report.P0, report.P1, report.P2:
	default:
		return reject("severity must be P0, P1 or P2")
	}
	if n := utf8.RuneCountInString(args.Title); n < 1 || n > 120 || strings.TrimSpace(args.Title) == "" {
		return reject("title must be 1 to 120 characters")
	}
	if n := utf8.RuneCountInString(args.Body); n < 1 || n > 4000 || strings.TrimSpace(args.Body) == "" {
		return reject("body must be 1 to 4000 characters")
	}
	if !s.reads[args.Path] && s.shell == nil {
		return reject("read %s from head before reporting on it", args.Path)
	}
	s.reads[args.Path] = true
	finding := report.Finding{Path: args.Path, Line: args.Line, Severity: report.Severity(args.Severity), Title: args.Title, Body: args.Body, Evidence: text}
	fingerprint := report.Fingerprint(finding)
	if n, seen := s.fingerprints[fingerprint]; seen {
		return reject("already recorded as finding %d", n)
	}
	s.findings = append(s.findings, finding)
	s.fingerprints[fingerprint] = len(s.findings)
	s.rejected = ""
	s.write(Event{Type: "finding", Finding: &finding})
	return Result{Text: fmt.Sprintf("recorded finding %d", len(s.findings))}
}

// finish records the outcome. It refuses, naming everything at once, while the last
// report is unresolved or a changed file is unread (not with bash, where reads are
// not observed); that refusal counts as abandoning the unresolved report. Withheld
// files turn completed into partial.
func (s *Session) finish(arguments []byte) Result {
	var args struct {
		Outcome string `json:"outcome"`
		Reason  string `json:"reason"`
		Summary string `json:"summary"`
	}
	if err := DecodeStrict(arguments, &args); err != nil {
		return refuse("finish takes outcome, reason and summary: %v", err)
	}
	outcome := report.Outcome(args.Outcome)
	if outcome != report.Completed && outcome != report.Partial {
		return refuse("outcome must be completed or partial")
	}
	if len(args.Summary) > report.MaxSummary || strings.TrimSpace(args.Summary) == "" {
		return refuse("summary must be two or three sentences on what the change does, at most %d bytes", report.MaxSummary)
	}
	if outcome == report.Partial && strings.TrimSpace(args.Reason) == "" {
		return refuse("a partial outcome needs a reason")
	}
	var problems []string
	if s.rejected != "" {
		problems = append(problems, fmt.Sprintf("your last %s was refused and not retried: fix it and call report again, or call finish again to abandon it", s.rejected))
		s.rejected = ""
	}
	if outcome == report.Completed && s.shell == nil {
		var unread []string
		for _, name := range s.changed {
			if !s.reads[name] {
				unread = append(unread, name)
			}
		}
		if len(unread) > 0 {
			problems = append(problems, fmt.Sprintf("completed requires every changed file read; still unread: %s. Read them, or finish partial with a reason", list(unread)))
		}
	}
	if len(problems) > 0 {
		return refuse("%s", strings.Join(problems, "; "))
	}
	reason := args.Reason
	s.assessedAll = outcome == report.Completed
	if outcome == report.Completed {
		reason = ""
		if len(s.request.ExcludedFiles) > 0 {
			outcome, reason = report.Partial, s.withheldReason()
		}
	}
	s.finished, s.outcome, s.reason, s.summary = true, outcome, reason, args.Summary
	s.write(Event{Type: "finish", Outcome: outcome, Reason: reason, Summary: args.Summary})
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

// commentable describes the lines of path a report may anchor on, at most the first
// twenty of them.
func (s *Session) commentable(path string) string {
	var numbers []int
	for _, line := range s.request.Lines {
		if line.Path == path {
			numbers = append(numbers, line.Line)
		}
	}
	if len(numbers) == 0 {
		return "it has no commentable lines"
	}
	parts := make([]string, 0, listed)
	for i, n := range numbers {
		if i == listed {
			parts = append(parts, fmt.Sprintf("and %d more", len(numbers)-listed))
			break
		}
		parts = append(parts, fmt.Sprint(n))
	}
	return "its commentable lines are " + strings.Join(parts, ", ")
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

// The bash tool: one shell command at a time inside a sandbox.Shell, over a materialized copy
// of the source, so a model investigates with cat, grep, sed and the rest instead of
// learning read and search. Each command is recorded in the event stream before it
// runs. Nothing a command does reaches the repository, the host or the network.

const (
	defaultCommandTimeout = 30 * time.Second
	maxCommandTimeout     = 120 * time.Second
)

var bashDefinition = Definition{
	Name:        "bash",
	Description: "Run one shell command (/bin/sh -c) in the read-only review directory: base/ holds the files before the change, head/ holds them after, change.diff is their unified diff and change.json lists the changed files, the commentable added lines and the withheld files. Use it to read and search the code (cat, sed, grep, rg, find, ls, diff). There is no network, nothing outside the directory and nothing to write. stdout and stderr come back together, cut at 64 KiB with a note. timeout_seconds is the wall-clock limit, 1 to 120; 0 means 30.",
	Schema:      json.RawMessage(`{"type":"object","properties":{"command":{"type":"string"},"timeout_seconds":{"type":"integer","minimum":0,"maximum":120}},"required":["command","timeout_seconds"],"additionalProperties":false}`),
}

// bashFinishDefinition is finish without the unread-file refusal, which needs reads
// the session cannot observe in this mode.
var bashFinishDefinition = Definition{
	Name:        "finish",
	Description: "End the review once you have read every changed file. outcome is completed when you assessed every changed file, otherwise partial with a non-empty reason; summary is two or three sentences on what the change does (at most 1000 bytes). The call is refused while your last report was refused and not retried; calling finish again after that refusal abandons the refused report. When files were withheld from the review the outcome is recorded as partial. Calling finish again replaces the earlier outcome.",
	Schema:      finishDefinition.Schema,
}

// UseBash replaces read and search with bash: shell runs each command in dir, the
// materialized copy of the source (base/, head/, change.json and change.diff), which
// must be symlink-resolved. Coverage is then declared by finish rather than measured,
// so report no longer requires a read and finish no longer refuses for unread files.
func (s *Session) UseBash(shell *sandbox.Shell, dir string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.shell, s.dir = shell, dir
}

// commandTimeout bounds the model's timeout_seconds: zero means the default, and the
// maximum is refused rather than clipped so the model learns the limit.
func commandTimeout(seconds int) (time.Duration, error) {
	timeout := time.Duration(seconds) * time.Second
	switch {
	case seconds == 0:
		return defaultCommandTimeout, nil
	case seconds < 0 || timeout > maxCommandTimeout:
		return 0, fmt.Errorf("timeout_seconds must be 0 (meaning %d) or 1 to %d", int(defaultCommandTimeout/time.Second), int(maxCommandTimeout/time.Second))
	}
	return timeout, nil
}

// bash runs one command and answers with its output and how it ended. A failing exit
// status, a timeout and truncation are answers the model reads and acts on, not
// refusals; only bad arguments are refused.
func (s *Session) bash(ctx context.Context, arguments []byte) Result {
	var args struct {
		Command string `json:"command"`
		Timeout int    `json:"timeout_seconds"`
	}
	if err := DecodeStrict(arguments, &args); err != nil {
		return refuse("bash takes command and timeout_seconds: %v", err)
	}
	if strings.TrimSpace(args.Command) == "" {
		return refuse("command must not be empty")
	}
	timeout, err := commandTimeout(args.Timeout)
	if err != nil {
		return refuse("%v", err)
	}
	s.write(Event{Type: "command", Command: args.Command})
	out := s.shell.Run(ctx, s.dir, args.Command, timeout)
	var notes []string
	if text := strings.TrimSuffix(out.Text, "\n"); text != "" {
		notes = append(notes, text)
	}
	if out.Truncated {
		notes = append(notes, fmt.Sprintf("[truncated: output exceeds %d KiB]", sandbox.MaxCommandOutput>>10))
	}
	if out.TimedOut {
		notes = append(notes, fmt.Sprintf("[killed: the command ran longer than %d seconds]", int(timeout/time.Second)))
	}
	if out.Exit > 0 {
		notes = append(notes, fmt.Sprintf("[exit status %d]", out.Exit))
	}
	if out.Exit < 0 && !out.Truncated && !out.TimedOut {
		notes = append(notes, "[the command did not complete]")
	}
	if len(notes) == 0 {
		return Result{Text: "[no output]"}
	}
	return Result{Text: strings.Join(notes, "\n")}
}
