package harness

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/arocomputer/diffuse/src/engine"
	"github.com/arocomputer/diffuse/src/engine/report"
)

func TestMessagesCachesTheBriefAndResultsBeforeTransientReminders(t *testing.T) {
	r, bodies := replay(t, Config{Protocol: Messages, MaxRequests: 2},
		messagesTurn(call{"1", "read", readHead}), messagesTurn(call{"2", "finish", finishDone}))
	if !r.Concluded || len(bodies) != 2 {
		t.Fatal(r.Report)
	}
	for i, body := range bodies {
		var request struct {
			Messages []struct {
				Content []struct {
					Type  string
					Text  string
					Cache json.RawMessage `json:"cache_control"`
				}
			}
		}
		if err := json.Unmarshal(body, &request); err != nil {
			t.Fatal(err)
		}
		blocks := request.Messages[len(request.Messages)-1].Content
		if len(blocks) != 2 || blocks[0].Type != []string{"text", "tool_result"}[i] || blocks[0].Cache == nil ||
			!strings.Contains(blocks[1].Text, "Remaining budget") || blocks[1].Cache != nil {
			t.Fatalf("turn %d cached a changing reminder", i+1)
		}
	}
}

func messagesTurn(calls ...call) string {
	var events strings.Builder
	event := func(data string) { fmt.Fprintf(&events, "data: %s\n\n", data) }
	event(`{"type":"message_start","message":{"model":"claude-test","usage":{"input_tokens":10,"cache_read_input_tokens":6,"cache_creation_input_tokens":2}}}`)
	event(`{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":"checking","signature":"signed"}}`)
	event(`{"type":"content_block_stop","index":0}`)
	for i, c := range calls {
		event(fmt.Sprintf(`{"type":"content_block_start","index":%d,"content_block":{"type":"tool_use","id":%q,"name":%q,"input":{}}}`, i+1, c.ID, c.Name))
		event(fmt.Sprintf(`{"type":"content_block_delta","index":%d,"delta":{"type":"input_json_delta","partial_json":%q}}`, i+1, c.Arguments))
		event(fmt.Sprintf(`{"type":"content_block_stop","index":%d}`, i+1))
	}
	event(`{"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":4}}`)
	event(`{"type":"message_stop"}`)
	return events.String()
}

func TestMessagesReplaysSignedBlocksAndGroupsResults(t *testing.T) {
	r, bodies := replay(t, Config{Protocol: Messages},
		messagesTurn(call{"1", "read", readHead}, call{"2", "search", searchHead}),
		messagesTurn(call{"3", "report", reportArgs("wrong")}),
		messagesTurn(call{"4", "report", reportArgs("after")}, call{"5", "finish", finishOne}))
	want := engine.TokenUsage{PromptTokens: 54, CachedInputTokens: 18, CacheWriteTokens: 6, CompletionTokens: 12, UsageKnown: true}
	if r.Report.Outcome != report.Completed || len(r.Report.Findings) != 1 || r.Stats.TokenUsage != want {
		t.Fatalf("result: %+v", r)
	}
	last := string(bodies[2])
	for _, part := range []string{`"signature":"signed"`, `"type":"tool_result"`, `"tool_use_id":"1"`, `"tool_use_id":"2"`, `error: evidence does not match`, `"input_schema"`, `"stream":true`} {
		if !strings.Contains(last, part) {
			t.Fatalf("missing %q in Messages history", part)
		}
	}
}

func TestMessagesResumeInterruptedFirstTurn(t *testing.T) {
	lost := messagesTurn(call{"lost", "finish", finishDone})
	r, bodies := replay(t, Config{Protocol: Messages, MaxRequests: 2},
		strings.TrimSuffix(lost, "data: {\"type\":\"message_stop\"}\n\n"),
		messagesTurn(call{"new", "finish", finishDone}))
	if !r.Concluded || r.Stats.Retries != 1 || r.Stats.ToolCalls != 1 || len(bodies) != 2 ||
		!strings.Contains(string(bodies[1]), "No prior tool results") || strings.Contains(string(bodies[1]), `"id":"lost"`) {
		t.Fatal(r.Report, r.Stats)
	}
}

func TestMessagesRejectsIncompleteFinish(t *testing.T) {
	finish := messagesTurn(call{"2", "finish", finishDone})
	for _, reason := range []string{"max_tokens", "refusal", "pause_turn", "stop_sequence", "end_turn"} {
		t.Run(reason, func(t *testing.T) {
			body := strings.Replace(finish, `"stop_reason":"tool_use"`, `"stop_reason":"`+reason+`"`, 1)
			turns := []string{messagesTurn(call{"1", "read", readHead}), body}
			if reason == "max_tokens" {
				turns = append(turns, body)
			}
			r, _ := replay(t, Config{Protocol: Messages}, turns...)
			if r.Report.Outcome != report.Partial || r.Concluded {
				t.Fatal(r.Report)
			}
		})
	}
}

func TestActivitySeparatesPublicTextFromThinkingAndTools(t *testing.T) {
	request, source := reviewInput()
	turn := messagesTurn(call{"1", "search", searchHead}, call{"2", "read", readHead})
	const text = `data: {"type":"content_block_start","index":3,"content_block":{"type":"text","text":""}}

data: {"type":"content_block_delta","index":3,"delta":{"type":"text_delta","text":"Checking callers.\n\nSecond paragraph."}}

data: {"type":"content_block_stop","index":3}

`
	const end = `data: {"type":"message_delta"`
	turn = strings.Replace(turn, end, text+end, 1)
	var got []Activity
	result, _ := replayActivity(t, Config{Protocol: Messages}, request, source,
		func(a Activity) { got = append(got, a) }, turn, messagesTurn(call{"3", "finish", finishDone}))
	want := []Activity{
		{Tool: "diff", Path: "code.go", Files: 1},
		{Message: "Checking callers."},
		{Tool: "search", Files: 1},
		{Tool: "read", Path: "code.go", Start: 1, End: 1},
	}
	if !result.Concluded || !slices.Equal(got, want) || strings.Contains(result.Log, "Checking callers.") {
		t.Fatalf("activity: %+v, log: %s", got, result.Log)
	}
}
