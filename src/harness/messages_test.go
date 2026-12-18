package harness

import (
	"fmt"
	"strings"
	"testing"

	"github.com/arocomputer/diffuse/src/engine/report"
)

// messagesTurn emits signed thinking followed by streamed tool input.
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
		messagesTurn(call{"4", "report", reportArgs("after")}, call{"5", "finish", finishDone}))
	if r.Report.Outcome != report.Completed || len(r.Report.Findings) != 1 || !r.Stats.UsageKnown || r.Stats.PromptTokens != 54 || r.Stats.CompletionTokens != 12 {
		t.Fatalf("result: %+v", r)
	}
	last := string(bodies[2])
	for _, part := range []string{`"signature":"signed"`, `"type":"tool_result"`, `"tool_use_id":"1"`, `"tool_use_id":"2"`, `error: evidence does not match`, `"input_schema"`, `"stream":true`} {
		if !strings.Contains(last, part) {
			t.Fatalf("missing %q in Messages history", part)
		}
	}
}

func TestMessagesRejectsIncompleteFinish(t *testing.T) {
	finish := messagesTurn(call{"2", "finish", finishDone})
	for _, reason := range []string{"max_tokens", "refusal", "pause_turn", "stop_sequence", "end_turn", "missing-stop"} {
		t.Run(reason, func(t *testing.T) {
			body := strings.Replace(finish, `"stop_reason":"tool_use"`, `"stop_reason":"`+reason+`"`, 1)
			if reason == "missing-stop" {
				body = strings.TrimSuffix(finish, "data: {\"type\":\"message_stop\"}\n\n")
			}
			r, _ := replay(t, Config{Protocol: Messages}, messagesTurn(call{"1", "read", readHead}), body)
			if r.Report.Outcome != report.Partial || r.Concluded {
				t.Fatal(r.Report)
			}
		})
	}
}
