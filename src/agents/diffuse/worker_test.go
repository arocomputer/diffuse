package diffuse

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/arocomputer/diffuse/src/engine/report"
)

// replayResponses injects fetch into the embedded program. The real Bun process gets
// a synthetic credential and can only receive the scripted events in this test.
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
   const done = event({type:"response.completed",response:{status:"completed",usage:{input_tokens:100,output_tokens:10}}})
   const events = event({type:"response.output_item.done",item}) + (first ? done : ` + end + `)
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
	return result.Report
}

func TestResponsesWorkerReplaysReadBeforeFinish(t *testing.T) {
	if r := replayResponses(t, "done"); r.Outcome != report.Completed {
		t.Fatalf("unexpected report: %+v", r)
	}
}

func TestResponsesWorkerRejectsTruncatedFinish(t *testing.T) {
	if r := replayResponses(t, `""`); r.Outcome != report.Partial || len(r.ReviewedFiles) != 1 {
		t.Fatalf("unexpected report: %+v", r)
	}
}

// Even a valid finish after a large event falls outside the single-turn budget.
func TestResponsesWorkerBoundsStream(t *testing.T) {
	if r := replayResponses(t, `":" + "x".repeat(1 << 20) + "\n\n" + done`); r.Outcome != report.Partial {
		t.Fatalf("unexpected report: %+v", r)
	}
}
