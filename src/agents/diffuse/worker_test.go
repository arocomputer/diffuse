package diffuse

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/arocomputer/diffuse/src/engine/report"
)

func replayResponses(t *testing.T, end string) report.Report {
	t.Helper()
	t.Setenv("GITHUB_TOKEN", "must-stay-in-parent")
	original := workerSource
	t.Cleanup(func() { workerSource = original })
	workerSource = `
 let n = 0
 globalThis.fetch = async (url, init) => {
   const body = JSON.parse(init.body)
   if (process.env.GITHUB_TOKEN || init.headers.authorization !== "Bearer fake" ||
       url !== "https://example.invalid/v1/responses" || init.redirect !== "error" ||
       !body.stream || body.store || body.max_output_tokens !== 4096 || body.tools.map(t => t.name).join() !== "read,search,report,finish")
     throw Error("bad request")
   const first = n++ === 0
   if (!first && !body.input.some(x => x.type==="function_call_output" && x.call_id==="1" && x.output.includes("after")))
     throw Error("read was not replayed")
   const item = {type:"function_call",call_id:String(n),name:first?"read":"finish",
     arguments: first ? '` + readHead + `' : '` + finishDone + `'}
   const event = data => "data: "+JSON.stringify(data)+"\n\n"
   const done = event({type:"response.completed",response:{status:"completed",model:"actual",usage:{input_tokens:0,output_tokens:0}}})
   const finding = {type:"function_call",call_id:"r",name:"report",arguments:'` + reportArgs("after") + `'}
   const prefix = first ? "" : event({type:"response.output_item.done",item:finding})
   const events = prefix + event({type:"response.output_item.done",item}) + (first ? done : ` + end + `)
   return new Response(events)
 }
 ` + original
	client, err := New(Config{Protocol: Responses, Endpoint: "https://example.invalid/v1/responses", Model: "test", APIKey: "fake", Timeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	request, source := reviewInput()
	result := client.Run(context.Background(), request, source, nil)
	if err := report.Validate(request, result.Report); err != nil {
		t.Fatal(err)
	}
	if result.Stats.Requests != 2 || strings.Contains(result.Log, "Bearer fake") {
		t.Fatalf("unexpected worker result: %+v", result)
	}
	if end == "done" && (!result.Stats.UsageKnown || result.Stats.ReportedModel != "actual" || result.Stats.ReceivedBytes <= 0) {
		t.Fatalf("missing provider metadata: %+v", result.Stats)
	}
	return result.Report
}

func TestResponsesWorkerReplaysReadBeforeReportAndFinish(t *testing.T) {
	if r := replayResponses(t, "done"); r.Outcome != report.Completed || len(r.Findings) != 1 || r.Findings[0].Evidence != "after" {
		t.Fatalf("unexpected report: %+v", r)
	}
}

func TestResponsesWorkerRejectsTruncatedFinish(t *testing.T) {
	if r := replayResponses(t, `""`); r.Outcome != report.Partial || len(r.ReviewedFiles) != 1 || len(r.Findings) != 0 {
		t.Fatalf("unexpected report: %+v", r)
	}
}

func TestResponsesWorkerRejectsUnsafeFinish(t *testing.T) {
	for name, end := range map[string]string{
		"unterminated": `done.slice(0, -1)`,
		"duplicate":    `event({type:"response.output_item.done",item}) + done`,
		"refusal":      `event({type:"response.refusal.done"}) + done`,
	} {
		t.Run(name, func(t *testing.T) {
			if r := replayResponses(t, end); r.Outcome != report.Partial || len(r.ReviewedFiles) != 1 || len(r.Findings) != 0 {
				t.Fatalf("unexpected report: %+v", r)
			}
		})
	}
}

func TestResponsesWorkerBoundsStream(t *testing.T) {
	if r := replayResponses(t, `":" + "x".repeat(1 << 20) + "\n\n" + done`); r.Outcome != report.Partial {
		t.Fatalf("unexpected report: %+v", r)
	}
}
