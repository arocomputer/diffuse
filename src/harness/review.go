package harness

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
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

const closing = "Review the change above with the tools: inspect both sides of each change, follow affected callers, report confirmed regressions, then call finish."

const reminder = "Prose cannot record a result. Call report for each confirmed defect. Call finish with new_findings equal to the accepted count, or finish partial with a reason if blocked."

func system() string {
	return instructions + "\n" + environment
}

// Run can return partial findings after inspecting changed files. Validate the result before publishing.
func (c *Client) Run(parent context.Context, request report.Request, source *capture.Source, exclusions []capture.Exclusion) (result engine.Result) {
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
	session := tools.NewSession(source, request, exclusions, events)
	conclude := func(reason string) engine.Result {
		session.Withdraw()
		report := session.Report()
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
	input, err := json.Marshal(newBrief(request, source, exclusions))
	if err != nil || len(input) > maxRequestBytes {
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
	usageComplete := true
	reminded := false
	for result.Stats.Requests < c.config.MaxRequests {
		if ctx.Err() != nil {
			return conclude("Review stopped")
		}
		result.Stats.UsageKnown = false
		reply, err := worker.next(ctx, &result.Stats)
		if err != nil {
			return conclude(err.Error())
		}
		if reply.Usage.Input == nil || reply.Usage.Output == nil {
			usageComplete = false
		} else {
			if *reply.Usage.Input < 0 || *reply.Usage.Input > 1_000_000_000 || *reply.Usage.Output < 0 || *reply.Usage.Output > 1_000_000_000 {
				return conclude("Provider returned invalid usage")
			}
			result.Stats.PromptTokens += *reply.Usage.Input
			result.Stats.CompletionTokens += *reply.Usage.Output
		}
		result.Stats.UsageKnown = usageComplete
		if len(reply.Model) > 200 || strings.IndexFunc(reply.Model, unicode.IsControl) >= 0 {
			return conclude("Provider returned invalid model identity")
		}
		result.Stats.ReportedModel = reply.Model
		if len(reply.Calls) == 0 {
			if reminded {
				return conclude("The reviewer answered in prose without calling finish")
			}
			reminded = true
			worker.step.Reminder = reminder
			if request.Verifying {
				worker.step.Reminder = verificationClosing
			}
			worker.step.Reminder += " " + session.Progress()
			continue
		}
		if len(reply.Calls) > 8 || result.Stats.ToolCalls+len(reply.Calls) > c.config.MaxToolCalls {
			return conclude("Provider exceeded the tool call budget")
		}
		outputs, err := reply.dispatch(ctx, session)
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
		requests := c.config.MaxRequests - result.Stats.Requests
		calls := c.config.MaxToolCalls - result.Stats.ToolCalls
		if calls == 0 {
			return conclude("Review tool call budget exhausted before the reviewer finished")
		}
		worker.step.Results = outputs
		if requests <= 2 || calls <= 3 {
			worker.step.Reminder = fmt.Sprintf("Remaining budget including this turn: requests=%d, tool calls=%d. %s Reserve a call for finish. If inspection is incomplete, finish partial with a reason.", requests, calls, session.Progress())
		}
	}
	return conclude("Review request budget exhausted before the reviewer finished")
}

// Calls in one response cannot depend on each other's results.
func (reply turn) dispatch(ctx context.Context, session *tools.Session) ([]workerResult, error) {
	ids := map[string]bool{}
	investigating := false
	for _, tool := range reply.Calls {
		if tool.Name == "read" || tool.Name == "search" || tool.Name == "diff" || tool.Name == "browser" {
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
	// A refused report invalidates finish regardless of the order of calls.
	outputs := make([]workerResult, 0, len(reply.Calls))
	var finishes []int
	reportRefused := false
	for _, tool := range reply.Calls {
		if ctx.Err() != nil {
			return outputs, errors.New("Review stopped")
		}
		var answer tools.Result
		switch {
		case investigating && (tool.Name == "report" || tool.Name == "recheck" || tool.Name == "finish"):
			answer = session.DeferDecision(tool.Name)
		case tool.Name == "finish":
			finishes = append(finishes, len(outputs))
		default:
			answer = session.Call(ctx, tool.Name, []byte(tool.Arguments))
		}
		result := resultFor(tool.ID, answer)
		result.Source = !answer.IsError && (tool.Name == "read" || tool.Name == "search" || tool.Name == "diff" || tool.Name == "browser")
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

func resultFor(id string, answer tools.Result) workerResult {
	if answer.IsError {
		answer.Text = "error: " + answer.Text
	}
	return workerResult{ID: id, Output: answer.Text}
}
