//go:build integration

package store_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/arocomputer/diffuse/src/core"
	"github.com/arocomputer/diffuse/src/store"
)

func TestBuiltCLIDurableReviewAndHistoryAgainstFakeProvider(t *testing.T) {
	database(t) // Refuse any DSN not provisioned by the disposable harness.
	cli := os.Getenv("DIFFUSE_TEST_CLI")
	if cli == "" {
		t.Fatal("use ./x integration; a built CLI is required")
	}
	directory := workerFixture(t)
	var calls atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		data, err := io.ReadAll(io.LimitReader(r.Body, 2<<20))
		if err != nil {
			t.Error(err)
			w.WriteHeader(500)
			return
		}
		if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer synthetic-test-key" || bytes.Contains(data, []byte("synthetic-test-key")) || bytes.Contains(data, []byte("postgres://")) {
			t.Error("incorrect target or authority in provider prompt")
			w.WriteHeader(500)
			return
		}
		var payload struct {
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		if json.Unmarshal(data, &payload) != nil || len(payload.Messages) < 2 {
			t.Error("invalid provider payload")
			w.WriteHeader(500)
			return
		}
		var input struct {
			Request core.ReviewRequest `json:"request"`
		}
		if json.Unmarshal([]byte(payload.Messages[1].Content), &input) != nil {
			t.Error("invalid captured input")
			w.WriteHeader(500)
			return
		}
		response := reply(input.Request)
		defer response.Body.Close()
		w.Header().Set("Content-Type", "application/json")
		if _, err := io.Copy(w, response.Body); err != nil {
			t.Error(err)
		}
	}))
	defer provider.Close()
	run := func(args ...string) []byte {
		t.Helper()
		cmd := exec.Command(cli, args...)
		cmd.Dir = directory
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + directory, "TMPDIR=" + os.Getenv("TMPDIR"), "DIFFUSE_DATABASE_URL=" + os.Getenv("DIFFUSE_TEST_DATABASE_URL"), "DIFFUSE_API_KEY=synthetic-test-key"}
		var diagnostic bytes.Buffer
		cmd.Stderr = &diagnostic
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("CLI %v failed: %v: %s", args, err, diagnostic.String())
		}
		return out
	}
	run("database", "migrate")
	args := []string{"review", "--working", "--base", "HEAD", "--endpoint", provider.URL + "/v1/chat/completions", "--model", "fake-model", "--database-env", "DIFFUSE_DATABASE_URL", "--scope", t.Name(), "--job-key", "delivery", "--format", "json"}
	var result struct {
		JobID  string            `json:"job_id"`
		Report core.ReviewReport `json:"report"`
	}
	if err := json.Unmarshal(run(args...), &result); err != nil {
		t.Fatal(err)
	}
	if result.JobID == "" || result.Report.Outcome != core.Completed || calls.Load() != 1 {
		t.Fatal("CLI did not execute/persist a real workflow")
	}
	if out := string(run("review", "status", result.JobID, "--format", "json")); !strings.Contains(out, `"state":"completed"`) || strings.Contains(out, "lease_token") || strings.Contains(out, "request") {
		t.Fatal("status exposed authority/source or lost state", out)
	}
	var saved store.Job
	if err := json.Unmarshal(run("review", "show", result.JobID, "--format", "json"), &saved); err != nil {
		t.Fatal(err)
	}
	if saved.Result == nil || saved.Result.Report.Identity != result.Report.Identity {
		t.Fatal("CLI history lost pinned result")
	}
	var repeated struct {
		JobID string `json:"job_id"`
	}
	if err := json.Unmarshal(run(args...), &repeated); err != nil {
		t.Fatal(err)
	}
	if repeated.JobID != result.JobID || calls.Load() != 1 {
		t.Fatal("CLI idempotency repeated the provider request")
	}
}
