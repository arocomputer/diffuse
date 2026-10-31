package engine

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/arocomputer/diffuse/src/core"
	"github.com/arocomputer/diffuse/src/runner"
	"github.com/arocomputer/diffuse/src/workspace"
)

// providerFunc supplies protocol responses without opening sockets or using accounts.
type providerFunc func(*http.Request) (*http.Response, error)

func (f providerFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestSharedReviewFiltersSourceAndValidatesResult(t *testing.T) {
	directory := preparationFixture(t)
	calls := 0
	client, err := runner.New(runner.Config{Endpoint: "https://model.example/chat", Model: "test-model", Transport: providerFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		data, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(data), "old secret") || strings.Contains(string(data), "new secret") {
			t.Fatal("excluded source reached provider")
		}
		var payload struct {
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		if err := json.Unmarshal(data, &payload); err != nil {
			t.Fatal(err)
		}
		var input struct {
			Request core.ReviewRequest `json:"request"`
		}
		if len(payload.Messages) < 2 {
			t.Fatal("missing source input")
		}
		if err := json.Unmarshal([]byte(payload.Messages[1].Content), &input); err != nil {
			t.Fatal(err)
		}
		report := core.ReviewReport{Identity: input.Request.Identity, Outcome: core.Partial, Reason: "Sensitive source excluded", ReviewedFiles: []string{"code.go"}, Findings: []core.Finding{{Path: "code.go", Line: 1, Title: "Example defect", Body: "Example triggering conditions", Evidence: "admitted"}}}
		content, _ := json.Marshal(report)
		body, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"finish_reason": "stop", "message": map[string]string{"role": "assistant", "content": string(content)}}}})
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(body))), Header: http.Header{}}, nil
	})})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	result, err := Review(context.Background(), directory, Preparation{Capture: workspace.Options{Base: "HEAD"}}, client)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 || result.Report.Outcome != core.Partial || len(result.Report.Findings) != 1 || len(result.Exclusions) != 1 || result.Stats.Requests != 1 {
		t.Fatal("shared review did not run correctly", result)
	}
}
