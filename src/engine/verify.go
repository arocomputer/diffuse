package engine

import (
	"context"
	"encoding/json"

	"github.com/arocomputer/diffuse/src/engine/report"
)

func (p *Prepared) verify(ctx context.Context, client Investigator, result *ReviewResult) {
	v := &Verification{}
	result.Verification = v
	incomplete := func(reason string) {
		v.Failed = reason
		result.Report.Outcome = report.Partial
		result.Report.Reason = reason
		result.Concluded = false
	}
	next := *p
	req := p.Request()
	req.Verify, req.Verifying = false, true
	req.Site, req.VideoBase = "", ""
	req.Reported = nil
	size := 0
	for _, f := range result.Report.Findings {
		f.Recording, f.VideoBase = "", ""
		data, _ := json.Marshal(f)
		size += len(data)
		if size > 32<<10 {
			incomplete("Verification input exceeds 32 KiB")
			return
		}
		req.Reported = append(req.Reported, string(data))
	}
	next.snapshot.Request = req
	checked := next.Review(ctx, client)
	v.Profile, v.Stats = &checked.Profile, &checked.Stats
	a, b := &result.Stats, checked.Stats
	a.Requests += b.Requests
	a.ToolCalls += b.ToolCalls
	a.ElapsedMillis += b.ElapsedMillis
	a.ReceivedBytes += b.ReceivedBytes
	a.PromptTokens += b.PromptTokens
	a.CompletionTokens += b.CompletionTokens
	a.UsageKnown = a.UsageKnown && b.UsageKnown
	if checked.Report.Outcome != report.Completed || len(checked.Report.Findings) != 0 {
		incomplete("Verification did not complete. Original findings retained")
		return
	}
	v.Summary = checked.Report.Summary
	v.Checks = checked.Report.Rechecks
	var confirmed []report.Finding
	for i, f := range result.Report.Findings {
		if v.Checks[i].Status == "fixed" {
			v.Unconfirmed = append(v.Unconfirmed, f)
		} else {
			confirmed = append(confirmed, f)
		}
	}
	result.Report.Findings = confirmed
}
