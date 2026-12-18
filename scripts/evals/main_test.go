package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/arocomputer/diffuse/src/store/config"
)

func writeFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// TestEvalToolScoresAProfileAgainstLabelledCases drives the whole tool: a profile, two
// cases built from base/head trees, a stub provider that always reports the same
// finding, and the resulting precision, recall and clean-case noise.
func TestEvalToolScoresAProfileAgainstLabelledCases(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		data, _ := io.ReadAll(r.Body)
		var payload struct {
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		if json.Unmarshal(data, &payload) != nil || len(payload.Messages) < 2 || !strings.HasPrefix(payload.Messages[1].Content, `{"request":`) {
			t.Error("unexpected provider payload")
			return
		}
		steps := []struct{ name, arguments string }{
			{"read", `{"side":"head","path":"a.go","start":1,"count":200}`},
			{"report", `{"side":"head","support":null,"path":"a.go","line":2,"title":"Defect","body":"Why","severity":"P1","evidence":"var x = 1"}`},
			{"finish", `{"new_findings":1,"outcome":"completed","reason":"","title":"Declare x","summary":"The change declares x."}`},
		}
		if len(payload.Messages) == 2 {
			steps = steps[:1]
		} else {
			steps = steps[1:]
		}
		var calls []map[string]any
		for i, c := range steps {
			calls = append(calls, map[string]any{"id": fmt.Sprintf("call_%d", i), "type": "function", "function": map[string]string{"name": c.name, "arguments": c.arguments}})
		}
		body, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"finish_reason": "tool_calls", "delta": map[string]any{"tool_calls": calls}}}})
		fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", body)
	}))
	t.Cleanup(server.Close)

	t.Setenv("DIFFUSE_HOME", t.TempDir())
	path, err := config.Path()
	if err != nil {
		t.Fatal(err)
	}
	if err := config.Save(path, config.Settings{Provider: "custom", Endpoint: server.URL + "/v1/chat/completions", Model: "fake"}); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	for name, expected := range map[string]string{"bug": `{"expected":[{"path":"a.go","line":2}]}`, "clean": `{"expected":[]}`} {
		writeFiles(t, filepath.Join(root, name), map[string]string{"case.json": expected, "base/a.go": "package a\n", "head/a.go": "package a\nvar x = 1\n"})
	}
	var out, diagnostic bytes.Buffer
	code := run([]string{"-repeat", "2", "-format", "json", root}, &out, &diagnostic)
	var result struct {
		Runs    []struct{ Case string } `json:"runs"`
		Summary struct {
			Matched, Unmatched, Missed int
			CleanRunsWithNoise         int `json:"clean_case_runs_with_findings"`
			Precision, Recall          float64
		} `json:"summary"`
	}
	if code != 0 || json.Unmarshal(out.Bytes(), &result) != nil {
		t.Fatalf("run: %d %s %s", code, out.String(), diagnostic.String())
	}
	s := result.Summary
	if len(result.Runs) != 4 || calls.Load() != 8 || s.Matched != 2 || s.Unmatched != 2 || s.Missed != 0 || s.CleanRunsWithNoise != 2 || s.Precision != 0.5 || s.Recall != 1 {
		t.Fatalf("summary = %+v, runs %d, calls %d", s, len(result.Runs), calls.Load())
	}
	out.Reset()
	if code := run([]string{root}, &out, &diagnostic); code != 0 || !strings.Contains(out.String(), "Precision 50%, recall 100%") {
		t.Fatalf("text output: %d %s", code, out.String())
	}
	if code := run([]string{filepath.Join(root, "missing")}, &out, &diagnostic); code != 3 {
		t.Fatalf("a missing root exits %d, want 3", code)
	}
	if code := run([]string{"-repeat", "0", root}, &out, &diagnostic); code != 2 {
		t.Fatalf("a bad repeat exits %d, want 2", code)
	}
}

// A billing rejection should neither repeat across cases nor score as a missed bug.
func TestProviderPaymentRequiredStopsEvaluation(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusPaymentRequired)
	}))
	defer server.Close()
	t.Setenv("DIFFUSE_HOME", t.TempDir())
	path, err := config.Path()
	if err != nil {
		t.Fatal(err)
	}
	if err := config.Save(path, config.Settings{Provider: "custom", Endpoint: server.URL, Model: "fake"}); err != nil {
		t.Fatal(err)
	}
	var out, diagnostic bytes.Buffer
	code := run([]string{"-repeat", "3", "../../evals/defects/empty-search"}, &out, &diagnostic)
	if code != 3 || calls.Load() != 1 || !strings.Contains(diagnostic.String(), "HTTP 402") || !strings.Contains(out.String(), "recall n/a") {
		t.Fatalf("code=%d calls=%d %s %s", code, calls.Load(), out.String(), diagnostic.String())
	}
}
