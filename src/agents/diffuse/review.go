package diffuse

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/arocomputer/diffuse/src/agents/share"
	"github.com/arocomputer/diffuse/src/agents/share/tools"
	"github.com/arocomputer/diffuse/src/engine"
	"github.com/arocomputer/diffuse/src/engine/capture"
	"github.com/arocomputer/diffuse/src/engine/report"
)

const environment = "Your tools: read and search give you the frozen base and head source; report records one confirmed finding; finish ends the review."

const bashEnvironment = "Your tools: bash runs one shell command in the read-only review directory (base/ before the change, head/ after, change.diff, change.json), with no network; use it to explore. report records one confirmed finding; finish ends the review."

const closing = "Review the change above with the tools: read every changed file, report each defect you confirm, then call finish."

const reminder = "The review has no result yet. Continue investigating with the tools and report each confirmed defect, then call finish with outcome completed or partial."

func system(bash bool) string {
	if bash {
		return share.Instructions + "\n" + bashEnvironment
	}
	return share.Instructions + "\n" + environment
}

// Run returns a partial report after an interrupted review with measured coverage.
// Callers must validate the report against the captured change.
func (c *Client) Run(parent context.Context, request report.Request, source *capture.Source, exclusions []capture.Exclusion) (result engine.Result) {
	started := time.Now()
	result.Profile = c.profile
	result.Stats.UsageKnown = true
	result.Report = report.Report{Identity: request.Identity, Outcome: report.Failed, Reason: "Investigation did not finish"}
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
	session := tools.NewSession(source, request, exclusions, tools.Limits{Calls: c.config.MaxToolCalls}, events)
	if c.config.Shell != nil {
		dir, err := os.MkdirTemp("", "diffuse-review-")
		if err != nil {
			return fail("Could not create the review directory")
		}
		defer os.RemoveAll(dir)
		if dir, err = filepath.EvalSymlinks(dir); err != nil {
			return fail("Could not create the review directory")
		}
		if err := source.Materialize(dir); err != nil {
			return fail("Could not materialize the captured source")
		}
		if err := capture.WriteChange(dir, request, exclusions); err != nil {
			return fail("Could not write the change description")
		}
		session.UseBash(c.config.Shell, dir)
	}
	conclude := func(reason string) engine.Result {
		session.Withdraw()
		report := session.Report()
		if parent.Err() != nil || len(report.ReviewedFiles) == 0 {
			return fail(reason)
		}
		result.Report = report
		return result
	}
	input, err := json.Marshal(newBrief(request, source, exclusions))
	if err != nil || len(input) > maxRequestBytes {
		return fail("Review input exceeds request byte budget")
	}
	proto, err := c.start(ctx, system(c.config.Shell != nil), string(input)+"\n\n"+closing, session.Definitions())
	if err != nil {
		return fail(err.Error())
	}
	defer proto.close()
	usageComplete := true
	reminded := false
	for result.Stats.Requests < c.config.MaxRequests {
		if ctx.Err() != nil {
			return conclude("Review stopped")
		}
		result.Stats.UsageKnown = false
		reply, err := proto.next(ctx, &result.Stats)
		if err != nil {
			return conclude(err.Error())
		}
		if reply.usage == nil || reply.usage.prompt == nil || reply.usage.completion == nil {
			usageComplete = false
		} else {
			if *reply.usage.prompt < 0 || *reply.usage.prompt > 1_000_000_000 || *reply.usage.completion < 0 || *reply.usage.completion > 1_000_000_000 {
				return conclude("Provider returned invalid usage")
			}
			result.Stats.PromptTokens += *reply.usage.prompt
			result.Stats.CompletionTokens += *reply.usage.completion
		}
		result.Stats.UsageKnown = usageComplete
		if len(reply.model) > 200 || strings.IndexFunc(reply.model, unicode.IsControl) >= 0 {
			return conclude("Provider returned invalid model identity")
		}
		result.Stats.ReportedModel = reply.model
		if len(reply.calls) == 0 {
			if reminded {
				return conclude("The reviewer answered in prose without calling finish")
			}
			reminded = true
			proto.remind(reminder)
			continue
		}
		if len(reply.calls) > 8 || result.Stats.ToolCalls+len(reply.calls) > c.config.MaxToolCalls {
			return conclude("Agent exceeded tool call budget or returned invalid tool state")
		}
		ids := map[string]bool{}
		for _, tool := range reply.calls {
			for _, value := range []string{tool.id, tool.name} {
				if strings.TrimSpace(value) == "" || len(value) > 200 || strings.IndexFunc(value, unicode.IsControl) >= 0 {
					return conclude("Agent returned invalid tool call identity")
				}
			}
			if ids[tool.id] {
				return conclude("Agent returned duplicate tool call identity")
			}
			ids[tool.id] = true
			if !strings.HasPrefix(strings.TrimSpace(tool.arguments), "{") || tools.ValidJSON([]byte(tool.arguments)) != nil {
				return conclude("Agent returned invalid tool arguments")
			}
		}
		outputs := make([]toolResult, 0, len(reply.calls))
		reportRefused := false
		for _, tool := range reply.calls {
			if ctx.Err() != nil {
				return conclude("Review stopped")
			}
			result.Stats.ToolCalls++
			answer := session.Call(ctx, tool.name, []byte(tool.arguments))
			outputs = append(outputs, toolResult{id: tool.id, output: answer.Text, isError: answer.IsError})
			reportRefused = reportRefused || tool.name == "report" && answer.IsError
		}
		if reportRefused {
			session.Withdraw()
			for i, tool := range reply.calls {
				if tool.name == "finish" && !outputs[i].isError {
					outputs[i] = toolResult{id: tool.id, output: "finish withdrawn: a report in this response was refused; correct or abandon it, then call finish again", isError: true}
				}
			}
		}
		proto.results(outputs)
		if session.Finished() {
			if ctx.Err() != nil {
				return conclude("Review stopped")
			}
			result.Report = session.Report()
			result.Concluded = true
			return result
		}
	}
	return conclude("Review request budget exhausted before the reviewer finished")
}
