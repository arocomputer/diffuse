//go:build integration

package store_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/arocomputer/diffuse/src/core"
	"github.com/arocomputer/diffuse/src/engine"
	"github.com/arocomputer/diffuse/src/runner"
	"github.com/arocomputer/diffuse/src/server"
	"github.com/arocomputer/diffuse/src/store"
)

// protocolFunc replaces only HTTP transport; the worker/store/engine remain real.
type protocolFunc func(*http.Request) (*http.Response, error)

func (f protocolFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// workerFixture creates remote-free input that the worker must freeze and disclose.
func workerFixture(t *testing.T) string {
	t.Helper()
	directory := t.TempDir()
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command(git, args...)
		cmd.Dir = directory
		cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + directory, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.invalid", "GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.invalid"}
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("fixture git failed: %v: %s", err, out)
		}
	}
	run("-c", "init.templateDir=", "init", "-q")
	if err := os.WriteFile(filepath.Join(directory, "code.go"), []byte("before\n"), 0600); err != nil {
		t.Fatal(err)
	}
	run("add", "code.go")
	run("-c", "core.hooksPath="+os.DevNull, "commit", "-qm", "fixture")
	if err := os.WriteFile(filepath.Join(directory, "code.go"), []byte("after\n"), 0600); err != nil {
		t.Fatal(err)
	}
	return directory
}

// reply supplies a bound fake report without a live model or provider account.
func reply(request core.ReviewRequest) *http.Response {
	report, _ := json.Marshal(core.ReviewReport{Identity: request.Identity, Outcome: core.Completed, ReviewedFiles: request.ChangedFiles})
	body, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"finish_reason": "stop", "message": map[string]string{"role": "assistant", "content": string(report)}}}})
	return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(string(body)))}
}

func TestDurableWorkerRunsOnceAndReopensStoredResult(t *testing.T) {
	database, _ := database(t)
	ctx := context.Background()
	directory := workerFixture(t)
	prepared, err := engine.Prepare(ctx, directory, engine.Preparation{Parent: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer prepared.Close()
	request := prepared.Request()
	artifact := prepared.Directory()
	calls := 0
	client, err := runner.New(runner.Config{Endpoint: "https://model.example/chat", Model: "model", Transport: protocolFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		data, _ := io.ReadAll(r.Body)
		if strings.Contains(string(data), "diffuse_test") || strings.Contains(string(data), "lease_token") {
			t.Fatal("database authority reached agent")
		}
		return reply(request), nil
	})})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	job, err := server.RecordReview(ctx, database, prepared, client, t.Name(), "delivery", 0)
	if err != nil {
		t.Fatal(err)
	}
	if job.State != "completed" || job.Result == nil || calls != 1 {
		t.Fatal("worker did not persist validated execution", job)
	}
	if _, err := os.Stat(artifact); !os.IsNotExist(err) {
		t.Fatal("worker retained private artifact", err)
	}
	second, err := engine.Prepare(ctx, directory, engine.Preparation{Parent: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	replayed, err := server.RecordReview(ctx, database, second, client, t.Name(), "delivery", 0)
	if err != nil || replayed.ID != job.ID || calls != 1 {
		t.Fatal("duplicate delivery repeated provider execution", err)
	}
}

func TestDurableWorkerCannotOverwriteOperatorCancellation(t *testing.T) {
	database, admin := database(t)
	ctx := context.Background()
	prepared, err := engine.Prepare(ctx, workerFixture(t), engine.Preparation{Parent: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer prepared.Close()
	request := prepared.Request()
	client, err := runner.New(runner.Config{Endpoint: "https://model.example/chat", Model: "model", Transport: protocolFunc(func(*http.Request) (*http.Response, error) {
		var id string
		if err := admin.QueryRow(ctx, `SELECT id FROM diffuse.jobs WHERE scope=$1`, t.Name()).Scan(&id); err != nil {
			t.Fatal(err)
		}
		if err := database.Cancel(ctx, id); err != nil {
			t.Fatal(err)
		}
		return reply(request), nil
	})})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	job, err := server.RecordReview(ctx, database, prepared, client, t.Name(), "delivery", 0)
	if !errors.Is(err, store.ErrLease) {
		t.Fatal("worker accepted a result after cancellation", err)
	}
	stored, err := database.Get(ctx, job.ID)
	if err != nil || stored.Result == nil || stored.Result.Report.Outcome != core.Cancelled {
		t.Fatal("operator cancellation overwritten", err)
	}
}

func TestSupersededDuplicateDeliveryStillReturnsItsStoredResult(t *testing.T) {
	database, _ := database(t)
	ctx := context.Background()
	directory := workerFixture(t)
	calls := 0
	var client *runner.Client
	record := func(key string, generation int64) (store.Job, error) {
		prepared, err := engine.Prepare(ctx, directory, engine.Preparation{Parent: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		if client == nil {
			request := prepared.Request()
			client, err = runner.New(runner.Config{Endpoint: "https://model.example/chat", Model: "model", Transport: protocolFunc(func(*http.Request) (*http.Response, error) {
				calls++
				return reply(request), nil
			})})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(client.Close)
		}
		return server.RecordReview(ctx, database, prepared, client, t.Name(), key, generation)
	}
	first, err := record("delivery", 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := record("newer", first.Generation); err != nil {
		t.Fatal(err)
	}
	replayed, err := record("delivery", 0)
	if err != nil || replayed.ID != first.ID || !replayed.Superseded || replayed.Result == nil || calls != 2 {
		t.Fatal("superseded duplicate lost its historical result", replayed, err, calls)
	}
}
