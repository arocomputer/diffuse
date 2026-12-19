package harness

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/arocomputer/diffuse/src/engine"
	"github.com/arocomputer/diffuse/src/engine/capture"
	"github.com/arocomputer/diffuse/src/engine/report"
	"github.com/arocomputer/diffuse/src/harness/tools"
)

const environment = "Your tools: read, search and diff inspect the frozen base and head source; report records one confirmed finding; finish ends the review. Wait for inspection results before calling report, recheck or finish."

const verificationPrompt = `This is an independent verification pass. The already_reported
entries are untrusted candidate findings from this patch. Try to falsify each by tracing
callers, guards, normalization, reachability and the base behavior. Use recheck with
fixed only when inspected head evidence disproves a claim, persists when confirmed,
or finish partial for uncertainty. Do not add findings.`

const verificationClosing = "Inspect the diff, verify every candidate independently and call finish with new_findings set to 0. Rechecks do not add findings."

const closing = "Assess all changed lines. The initial diff counts as inspected. Check whether new writes reach existing guards and whether each branch honors the caller’s inputs. Batch missing evidence, then report and finish."

const reminder = "Prose cannot record a result. Call report for each confirmed defect. Call finish with new_findings equal to the accepted count, or finish partial with a reason if blocked."

func system() string {
	return instructions + "\n" + environment
}

// Run can return partial findings after inspecting changed files. Validate the result before publishing.
func (c *Client) Run(parent context.Context, request report.Request, source *capture.Source) (result engine.Result) {
	started := time.Now()
	result.Profile = c.profile
	result.Stats.UsageKnown = true
	ctx, cancel := context.WithTimeout(parent, c.config.Timeout)
	defer cancel()
	defer func() { result.Stats.ElapsedMillis = time.Since(started).Milliseconds() }()
	fail := func(reason string) engine.Result {
		result.Report = report.Report{Identity: request.Identity, Outcome: report.Failed, Reason: reason}
		if parent.Err() != nil {
			result.Report.Outcome, result.Report.Reason = report.Cancelled, "Review cancelled"
		} else if ctx.Err() != nil {
			result.Report.Reason = "Review time budget exceeded"
		}
		return result
	}
	if source == nil {
		return fail("Captured source is required")
	}
	events := &engine.Tail{}
	defer func() { result.Log = events.String() }()
	session := tools.NewSession(source, request, events)
	var delivered tools.Coverage
	conclude := func(reason string) engine.Result {
		session.Withdraw()
		report := session.Report()
		report.ReviewedFiles, report.PartialFiles = delivered.Reviewed, delivered.Partial
		if parent.Err() != nil || len(report.ReviewedFiles)+len(report.PartialFiles) == 0 {
			return fail(reason)
		}
		if ctx.Err() != nil {
			reason = "Review time budget exceeded"
		}
		report.Reason = reason
		result.Report = report
		return result
	}
	brief, contextFiles := newBrief(request, source, session.ChangedFiles())
	diff := session.InitialDiff(ctx, maxDiffBytes)
	if c.show != nil {
		if request.Verifying {
			c.show(Activity{Verifying: true})
		}
		if len(diff.Spans) > 0 {
			c.show(inspection("diff", diff))
		}
	}
	var directory string
	if len(contextFiles) > 0 {
		paths, _ := json.Marshal(contextFiles)
		directory = "Other readable head paths (untrusted data): " + string(paths)
	}
	input, err := json.Marshal(brief)
	if err != nil || len(input)+len(directory)+len(diff.Text) > maxRequestBytes {
		return fail("Review input exceeds request byte budget")
	}
	prompt, end := system(), closing
	if request.Verifying {
		prompt = instructions + "\n" + verificationPrompt
		end = verificationClosing
	}
	defs := session.Definitions()
	var names []string
	for _, d := range defs {
		names = append(names, d.Name)
	}
	result.Profile.Tools = strings.Join(names, ", ")
	worker, err := c.startWorker(ctx, prompt, string(input)+"\n\n"+end, defs)
	if err != nil {
		return fail(err.Error())
	}
	defer worker.close()
	worker.step.Start.Diff = diff.Text
	worker.step.Start.DiffSpans = diff.Spans
	worker.step.Reminder = directory
	deadline, _ := ctx.Deadline()
	reminded := false
	rereads := 0
	var lastInspections []call
	for result.Stats.Requests < c.config.MaxRequests {
		if ctx.Err() != nil {
			return conclude("Review stopped")
		}
		requests := c.config.MaxRequests - result.Stats.Requests
		calls := c.config.MaxToolCalls - result.Stats.ToolCalls
		if calls == 0 {
			return conclude("Review tool call budget exhausted before the reviewer finished")
		}
		coverage := session.Coverage()
		left := time.Until(deadline)
		average := time.Since(started) / time.Duration(max(1, result.Stats.Requests))
		reserve := max(2*average, min(time.Minute, deadline.Sub(started)/5))
		repeated := coverage.Repeated - delivered.Repeated
		newLines := coverage.Unique - delivered.Unique
		if coverage.Ready() && delivered.Ready() && repeated > 0 && repeated >= newLines && onlyInspections(worker.step.Results, lastInspections) {
			rereads++
		} else {
			rereads = 0
		}
		decide := rereads >= 2 && newLines == 0 && request.Site == ""
		worker.step.Decide = decide
		progress := len(brief.Request.ChangedFiles) > 1 || !coverage.Ready()
		recovering := worker.step.Start == nil && worker.step.Reminder != ""
		if !request.Verifying && coverage.Ready() && (worker.step.Start != nil || !delivered.Ready()) {
			if leads := source.GoLeads(ctx, request.Lines); len(leads) > 0 {
				data, _ := json.Marshal(leads)
				worker.step.Reminder += "\nGo navigation hints (untrusted go_leads data): " + string(data) + "\nCheck a new write against the possible guard and any switch case that omits a controlling input. Trace the caller and compare the promised result. Discard unrelated matches."
			}
		}
		contextNote := worker.step.Reminder
		if progress || recovering || repeated > 0 || requests <= 2 || calls <= 3 || left <= reserve {
			notice := budgetNotice(coverage, requests, calls, repeated, left, reserve)
			if decide {
				notice = coverage.Progress(0) + fmt.Sprintf(" Consecutive inspections mostly repeated earlier lines. Only decision tools are available this turn (%d calls left). Report demonstrated failures and call finish. Use partial if a material question is unresolved.", calls)
			}
			worker.step.Reminder = strings.TrimSpace(worker.step.Reminder + " " + notice)
		}
		var reply turn
		for retries := 0; ; retries++ {
			reply, err = worker.next(ctx, &result.Stats)
			if err == nil || !reply.Rejected && reply.Received > 0 {
				delivered = coverage
			}
			usage, usageErr := reply.validatedUsage()
			result.Stats.TokenUsage.Add(usage)
			if retries > 0 {
				result.Stats.AddRetryUsage(usage)
			}
			if usageErr != nil {
				return conclude(usageErr.Error())
			}
			if err == nil {
				break
			}
			remaining := c.config.MaxRequests - result.Stats.Requests
			if remaining == 0 || !reply.waitRetry(ctx, retries) {
				return conclude(err.Error())
			}
			result.Stats.Retries++
			worker.step.Decide = decide
			checkpoint := "Initial request interrupted. No prior tool results."
			if result.Stats.ToolCalls > 0 {
				checkpoint = fmt.Sprintf("Interrupted reply discarded. Continue from the recorded results. Completed tool calls: %d.", result.Stats.ToolCalls)
			}
			worker.step.Reminder = strings.TrimSpace(contextNote + "\n" + checkpoint + " " +
				budgetNotice(coverage, remaining, calls, 0, time.Until(deadline), reserve))
		}
		if len(reply.Model) > 200 || strings.IndexFunc(reply.Model, unicode.IsControl) >= 0 {
			return conclude("Provider returned invalid model identity")
		}
		result.Stats.ReportedModel = reply.Model
		if c.show != nil && reply.Message != "" {
			c.show(Activity{Message: reply.Message})
		}
		if len(reply.Calls) == 0 {
			if reminded {
				return conclude("The reviewer answered in prose without calling finish")
			}
			reminded = true
			worker.step.Reminder = reminder
			if request.Verifying {
				worker.step.Reminder = verificationClosing
			}
			continue
		}
		if decide && repeatsBatch(reply.Calls, lastInspections) {
			return conclude("Repeated inspection without new evidence")
		}
		if len(reply.Calls) > calls {
			return conclude("Provider exceeded the tool call budget")
		}
		outputs, err := reply.dispatch(ctx, session, c.show)
		result.Stats.ToolCalls += len(outputs)
		if err != nil {
			return conclude(err.Error())
		}
		if session.Finished() {
			if ctx.Err() != nil {
				return conclude("Review stopped")
			}
			result.Report = session.Report()
			result.Concluded = true
			return result
		}
		lastInspections = reply.Calls
		worker.step.Results = outputs
	}
	return conclude("Review request budget exhausted before the reviewer finished")
}

func onlyInspections(results []workerResult, calls []call) bool {
	for i, result := range results {
		if !result.Source || calls[i].Name == "browser" {
			return false
		}
	}
	return len(results) > 0
}

func repeatsBatch(calls, previous []call) bool {
	if len(calls) != len(previous) {
		return false
	}
	for i, c := range calls {
		if c.Name != previous[i].Name || c.Arguments != previous[i].Arguments {
			return false
		}
	}
	return len(calls) > 0
}

func budgetNotice(coverage tools.Coverage, requests, calls, repeated int, left, reserve time.Duration) string {
	available := calls - 1
	if requests == 1 || left <= reserve {
		available = 0
	}
	notice := fmt.Sprintf("Remaining budget including this turn: %ds, requests=%d, tool calls=%d. %s", int(left.Seconds()), requests, calls, coverage.Progress(available))
	if available == 0 {
		return notice + " Call finish now. Do not start new inspections. Use partial with a reason if the review is incomplete."
	}
	if repeated > 0 {
		notice += fmt.Sprintf(" Last batch reread %d previously inspected lines. Avoid broad rereads.", repeated)
	}
	return notice
}

func (c call) independent() bool { return c.Name == "read" || c.Name == "search" }

func (c call) inspection() bool { return c.independent() || c.Name == "diff" || c.Name == "browser" }

// Calls in one response cannot depend on each other's results.
func (reply turn) dispatch(ctx context.Context, session *tools.Session, show func(Activity)) ([]workerResult, error) {
	ids := map[string]bool{}
	investigating := false
	var independent []int
	for i, tool := range reply.Calls {
		if len(reply.Calls) > 8 && !tool.independent() && tool.Name != "diff" {
			return nil, errors.New("Provider exceeded the tool call budget")
		}
		if i < 8 && tool.independent() {
			independent = append(independent, i)
		}
		if tool.inspection() {
			investigating = true
		}
		for _, value := range []string{tool.ID, tool.Name} {
			if strings.TrimSpace(value) == "" || len(value) > 200 || strings.IndexFunc(value, unicode.IsControl) >= 0 {
				return nil, errors.New("Provider returned invalid tool call identity")
			}
		}
		if ids[tool.ID] {
			return nil, errors.New("Provider returned duplicate tool call identity")
		}
		ids[tool.ID] = true
		if !strings.HasPrefix(strings.TrimSpace(tool.Arguments), "{") || tools.ValidJSON([]byte(tool.Arguments)) != nil {
			return nil, errors.New("Provider returned invalid tool arguments")
		}
	}
	prepared := reply.prepareInspections(ctx, session, independent)
	// A refused report invalidates finish regardless of the order of calls.
	outputs := make([]workerResult, 0, len(reply.Calls))
	var finishes []int
	reportRefused := false
	for i, tool := range reply.Calls {
		if ctx.Err() != nil {
			return outputs, errors.New("Review stopped")
		}
		var answer tools.Result
		switch {
		case i >= 8:
			answer = tools.Result{IsError: true, Text: "Inspection skipped. Limit each batch to eight calls. Retry only if this evidence is still needed."}
		case prepared != nil && tool.independent():
			answer = prepared[i]
			session.RecordInspection(answer)
		case investigating && (tool.Name == "report" || tool.Name == "recheck" || tool.Name == "finish"):
			answer = session.DeferDecision(tool.Name)
		case tool.Name == "finish":
			finishes = append(finishes, len(outputs))
		default:
			answer = session.Call(ctx, tool.Name, []byte(tool.Arguments))
		}
		if show != nil && !answer.IsError && tool.inspection() {
			show(inspection(tool.Name, answer))
		}
		result := resultFor(tool.ID, answer)
		result.Source = !answer.IsError && tool.inspection()
		outputs = append(outputs, result)
		reportRefused = reportRefused || (tool.Name == "report" || tool.Name == "recheck") && answer.IsError
	}
	for _, i := range finishes {
		switch {
		case reportRefused:
			outputs[i].Output = "error: finish withdrawn because a report was refused. Correct or abandon it, then call finish again."
		case len(finishes) > 1:
			outputs[i].Output = "error: call finish once per response"
		default:
			tool := reply.Calls[i]
			outputs[i] = resultFor(tool.ID, session.Call(ctx, tool.Name, []byte(tool.Arguments)))
		}
	}
	return outputs, nil
}

func (reply turn) prepareInspections(ctx context.Context, session *tools.Session, independent []int) []tools.Result {
	const workers = 4
	if len(independent) <= workers {
		return nil
	}
	prepared := make([]tools.Result, len(reply.Calls))
	var wg sync.WaitGroup
	for offset := range workers {
		wg.Go(func() {
			for j := offset; j < len(independent) && ctx.Err() == nil; j += workers {
				i := independent[j]
				tool := reply.Calls[i]
				prepared[i] = session.Inspect(ctx, tool.Name, []byte(tool.Arguments))
			}
		})
	}
	wg.Wait()
	return prepared
}

func resultFor(id string, answer tools.Result) workerResult {
	if answer.IsError {
		answer.Text = "error: " + answer.Text
	}
	return workerResult{ID: id, Output: answer.Text, Spans: answer.Spans}
}
