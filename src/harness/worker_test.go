package harness

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/arocomputer/diffuse/src/engine/report"
)

func replayResponses(t *testing.T, end string, unavailable bool) report.Report {
	t.Helper()
	t.Setenv("GITHUB_TOKEN", "must-stay-in-parent")
	original := workerSource
	defer func() { workerSource = original }()
	workerSource = `
 let n = 0
 globalThis.fetch = async (url, init) => {
   const body = JSON.parse(init.body)
   if (process.env.GITHUB_TOKEN || init.headers.authorization !== "Bearer fake" ||
       url !== "https://example.invalid/v1/responses" || init.redirect !== "error" ||
       !body.stream || body.store || body.max_output_tokens !== 4096 || body.tools.map(t => t.name).join() !== "read,search,diff,report,finish")
     throw Error("bad request")
   const first = n++ === 0
   if (!first && body.input.filter(x => x.type==="function_call_output" && x.call_id==="1" && x.output.includes("after")).length !== 1)
     throw Error("read was not replayed")
   if (n === 2 && ` + strconv.FormatBool(unavailable) + `)
     return new Response("private failure", {status:503,headers:{"Retry-After":"0"}})
   if (n === 3 && (!init.body.includes("Completed tool calls: 1") || init.body.includes("private failure")))
     throw Error("missing or unsafe progress")
   const item = {type:"function_call",call_id:String(n),name:first?"read":"finish",
     arguments: first ? '` + readHead + `' : '` + finishOne + `'}
   const event = data => "data: "+JSON.stringify(data)+"\n\n"
   const done = event({type:"response.completed",response:{status:"completed",model:"actual",usage:{input_tokens:0,output_tokens:0}}})
   const finding = {type:"function_call",call_id:"r",name:"report",arguments:'` + reportArgs("after") + `'}
   const prefix = first ? "" : event({type:"response.output_item.done",item:finding})
   const events = prefix + event({type:"response.output_item.done",item}) + (first ? done : ` + end + `)
   return new Response(events)
 }
 ` + original
	requests := 2
	if unavailable {
		requests++
	}
	client, err := New(Config{Protocol: Responses, Endpoint: "https://example.invalid/v1/responses", Model: "test", APIKey: "fake", Timeout: 5 * time.Second, MaxRequests: requests})
	if err != nil {
		t.Fatal(err)
	}
	request, source := reviewInput()
	result := client.Run(context.Background(), request, source)
	if err := report.Validate(request, result.Report); err != nil {
		t.Fatal(err)
	}
	if result.Stats.Requests != requests || strings.Contains(result.Log, "Bearer fake") {
		t.Fatalf("unexpected worker result: %+v", result)
	}
	if end == "done" && (result.Stats.UsageKnown == unavailable || result.Stats.ReportedModel != "actual" || result.Stats.ReceivedBytes <= 0) {
		t.Fatalf("missing provider metadata: %+v", result.Stats)
	}
	return result.Report
}

func TestResponsesWorkerReplaysReadBeforeReportAndFinish(t *testing.T) {
	for _, unavailable := range []bool{false, true} {
		if r := replayResponses(t, "done", unavailable); r.Outcome != report.Completed || len(r.Findings) != 1 || r.Findings[0].Evidence != "after" {
			t.Fatalf("unexpected report: %+v", r)
		}
	}
}

func TestResponsesWorkerRejectsTruncatedFinish(t *testing.T) {
	if r := replayResponses(t, `""`, false); r.Outcome != report.Partial || len(r.ReviewedFiles) != 1 || len(r.Findings) != 0 {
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
			if r := replayResponses(t, end, false); r.Outcome != report.Partial || len(r.ReviewedFiles) != 1 || len(r.Findings) != 0 {
				t.Fatalf("unexpected report: %+v", r)
			}
		})
	}
}

func TestResponsesWorkerBoundsStream(t *testing.T) {
	if r := replayResponses(t, `":" + "x".repeat(1 << 20) + "\n\n" + done`, false); r.Outcome != report.Partial {
		t.Fatalf("unexpected report: %+v", r)
	}
}

func TestOpenCodeGoKeepsASessionPerReview(t *testing.T) {
	original := workerSource
	t.Cleanup(func() { workerSource = original })
	turns, _ := json.Marshal([]string{
		chatTurn(call{"1", "read", readHead}),
		chatTurn(call{"2", "finish", finishDone}),
	})
	workerSource = `
    const turns=` + string(turns) + `
    let session
    globalThis.fetch = async (_, init) => {
        const headers=new Headers(init.headers)
        const id=headers.get("x-opencode-session")
        const body=JSON.parse(init.body)
        if (body.reasoning_effort!=="low" || body.max_completion_tokens!==8192) throw Error()
        if (!id || (session && session!==id) || !headers.get("user-agent")?.startsWith("diffuse/")) throw Error()
        session=id
        return new Response(turns.shift())
    }
    ` + original
	client, err := New(Config{Endpoint: "https://opencode.ai/inference/go/openai/v1/chat/completions", Model: "deepseek-v4.1-flash", APIKey: "fake"})
	if err != nil {
		t.Fatal(err)
	}
	request, source := reviewInput()
	if r := client.Run(t.Context(), request, source); !r.Concluded || r.Report.Outcome != report.Completed {
		t.Fatalf("Go conversation failed: %+v", r)
	}
}
