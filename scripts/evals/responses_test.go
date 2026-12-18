package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/arocomputer/diffuse/src/engine/report"
	"github.com/arocomputer/diffuse/src/harness"
)

func TestResponsesFollowsTheUnchangedCaller(t *testing.T) {
	for _, test := range []struct {
		name, group, file, symbol, caller, change, guard, report, summary, citation string
	}{
		{
			name:     "cart-total",
			group:    "defects",
			file:     "catalog.ts",
			symbol:   "price",
			caller:   "lookup(sku)",
			change:   "return prices[sku]",
			guard:    "lookup(sku) ?? 0",
			report:   `{"side":"head","path":"catalog.ts","line":4,"title":"Missing products invalidate the cart total","body":"An unknown SKU returns undefined, causing the sum to become NaN.","severity":"P1","evidence":"return prices[sku]","support":{"path":"cart.ts","line":4}}`,
			summary:  "Product lookup drops the missing price fallback.",
			citation: "cart.ts:4",
		},
		{
			name:     "empty-search",
			group:    "defects",
			file:     "search.go",
			symbol:   "matches",
			caller:   "json.Marshal(result)",
			change:   "var hits []string",
			guard:    "result = []string{}",
			report:   `{"side":"head","path":"search.go","line":7,"title":"Empty searches return null","body":"When no name matches, the caller encodes a nil slice as null instead of the promised array.","severity":"P1","evidence":"var hits []string","support":{"path":"handler.go","line":8}}`,
			summary:  "Search now starts with a nil slice.",
			citation: "handler.go:8",
		},
		{
			name:     "local-alias",
			group:    "defects",
			file:     "index.go",
			symbol:   "position",
			caller:   "lookup(allowed, value)",
			change:   "return -1",
			guard:    "index >= 0",
			report:   `{"side":"head","path":"index.go","line":9,"title":"Filter accepts values outside the list","body":"A missing value now returns -1, which passes the caller's upper bound check and enters the result.","severity":"P1","evidence":"return -1","support":{"path":"filter.go","line":16}}`,
			summary:  "The lookup now returns -1 for missing values.",
			citation: "filter.go:16",
		},
		{
			name:     "empty-batch",
			group:    "removed",
			file:     "metrics.py",
			symbol:   "_average",
			caller:   "return _average(samples)",
			change:   "-    if not values:",
			guard:    "if samples else 0",
			report:   `{"side":"base","path":"metrics.py","line":3,"title":"Empty reports raise ZeroDivisionError","body":"On days without samples the daily report divides by zero after losing its empty input guard.","severity":"P1","evidence":"if not values:","support":{"path":"report.py","line":6}}`,
			summary:  "The averaging guard was removed.",
			citation: "report.py:6",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var turn struct {
					Input []struct{ Type, Output string }
				}
				if err := json.NewDecoder(r.Body).Decode(&turn); err != nil {
					t.Error(err)
					return
				}
				w.Header().Set("Content-Type", "text/event-stream")
				call := func(id, name, args string) {
					fmt.Fprintf(w, "data: {\"type\":\"response.output_item.done\",\"item\":{\"type\":\"function_call\",\"call_id\":%q,\"name\":%q,\"arguments\":%q}}\n\n", id, name, args)
				}
				var results []string
				for _, item := range turn.Input {
					if item.Type == "function_call_output" {
						results = append(results, item.Output)
					}
				}
				switch len(results) {
				case 0:
					call("1", "search", fmt.Sprintf(`{"side":"head","query":%q,"mode":"references","context":4,"offset":0,"path_prefix":""}`, test.file+"#"+test.symbol))
					call("2", "diff", fmt.Sprintf(`{"path":%q,"start":1,"count":20}`, test.file))
				case 2:
					if !strings.Contains(results[1], test.change) || !strings.Contains(results[0], test.caller) {
						t.Errorf("missing function or caller in %q", results)
						return
					}
					count := 0
					if !strings.Contains(results[0], test.guard) {
						count++
						call("3", "report", test.report)
					}
					call("4", "finish", fmt.Sprintf(`{"new_findings":%d,"outcome":"completed","reason":"","title":"Update the example behavior","summary":%q}`, count, test.summary))
				default:
					t.Errorf("unexpected tool results: %q", results)
					return
				}
				fmt.Fprint(w, "data: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\",\"model\":\"test\"}}\n\n")
			}))
			defer server.Close()
			client, err := harness.New(harness.Config{Protocol: harness.Responses, Endpoint: server.URL + "/v1/responses", Model: "test", APIKey: "fake"})
			if err != nil {
				t.Fatal(err)
			}
			for _, group := range []string{test.group, "traps"} {
				cases, err := Load("../../evals/" + group + "/" + test.name)
				if err != nil {
					t.Fatal(err)
				}
				run := evalOnce(t.Context(), client, cases[0], 1)
				t.Logf("%s: %s, %d findings, %d matched", group, run.Outcome, run.Score.Findings, run.Score.Matched)
				if run.Outcome != report.Completed || run.Score.Missed != 0 || run.Score.Unmatched != 0 || (run.Score.Matched == 1 && !strings.Contains(run.Log, test.citation)) {
					t.Fatalf("%s: %+v", group, run)
				}
			}
		})
	}
}
