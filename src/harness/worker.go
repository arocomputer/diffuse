package harness

import (
	"bufio"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"time"

	"github.com/arocomputer/diffuse/src/engine"
	"github.com/arocomputer/diffuse/src/harness/tools"
)

// workerSource is built by ./x worker. Never resolve scripts or packages in the reviewed checkout.
//
//go:embed worker.js
var workerSource string

// turn is one complete reply from the worker. Missing counts differ from zero usage.
type turn struct {
	Message string
	Model   string
	Calls   []call
	Usage   struct {
		Input, Output      *int64
		Cached, CacheWrite int64
	}
	Received   int
	Failure    string
	Rejected   bool
	Retry      bool
	RetryAfter *float64
}

func (t turn) validatedUsage() (engine.TokenUsage, error) {
	u := t.Usage
	if u.Input == nil || u.Output == nil {
		return engine.TokenUsage{}, nil
	}
	if *u.Input < 0 || *u.Input > 1_000_000_000 || *u.Output < 0 || *u.Output > 1_000_000_000 ||
		u.Cached < 0 || u.CacheWrite < 0 || u.Cached > *u.Input || u.CacheWrite > *u.Input-u.Cached {
		return engine.TokenUsage{}, errors.New("Provider returned invalid usage")
	}
	return engine.TokenUsage{
		PromptTokens: *u.Input, CompletionTokens: *u.Output, UsageKnown: true,
		CachedInputTokens: u.Cached, CacheWriteTokens: u.CacheWrite,
	}, nil
}

type call struct {
	ID, Name, Arguments string
}

type worker struct {
	cmd    *exec.Cmd
	input  io.WriteCloser
	output *bufio.Scanner
	step   workerStep
}

type workerStep struct {
	Decide   bool           `json:"decide,omitempty"`
	Start    *workerStart   `json:"start,omitempty"`
	Results  []workerResult `json:"results,omitempty"`
	Reminder string         `json:"reminder,omitempty"`
}

type workerStart struct {
	Activity      bool               `json:"activity,omitempty"`
	Subscription  bool               `json:"subscription,omitempty"`
	Protocol      string             `json:"protocol"`
	System        string             `json:"system"`
	User          string             `json:"user"`
	DiffSpans     []tools.Event      `json:"diffSpans,omitempty"`
	Diff          string             `json:"diff,omitempty"`
	Model         string             `json:"model"`
	Key           string             `json:"key"`
	Endpoint      string             `json:"endpoint"`
	Definitions   []tools.Definition `json:"definitions"`
	Effort        string             `json:"effort,omitempty"`
	MaxTokens     int                `json:"maxTokens"`
	RequestLimit  int                `json:"requestLimit"`
	ResponseLimit int                `json:"responseLimit"`
}

type workerResult struct {
	Spans  []tools.Event `json:"spans,omitempty"`
	ID     string        `json:"id"`
	Output string        `json:"output"`
	Source bool          `json:"source,omitempty"`
}

// startWorker sends credentials over stdin and runs the embedded worker in an isolated directory.
func (c *Client) startWorker(ctx context.Context, system, user string, definitions []tools.Definition) (*worker, error) {
	key := c.config.APIKey
	if c.config.subscription {
		var err error
		key, err = planKey(ctx, c.config.Timeout)
		if err != nil {
			return nil, err
		}
	}
	w, err := launch(ctx, c.bun)
	if err != nil {
		return nil, err
	}
	w.step.Start = &workerStart{
		Activity:     c.show != nil,
		Subscription: c.config.subscription, Protocol: c.config.Protocol, System: system, User: user, Definitions: definitions,
		Model: c.config.Model, Key: key, Endpoint: c.config.Endpoint,
		Effort: c.profile.ReasoningEffort, MaxTokens: c.config.MaxCompletionTokens, RequestLimit: maxRequestBytes, ResponseLimit: maxResponseBytes,
	}
	return w, nil
}

func launch(ctx context.Context, bun string) (*worker, error) {
	dir, err := os.MkdirTemp("", "diffuse-worker-")
	if err != nil {
		return nil, errors.New("Cannot prepare provider worker")
	}
	cmd := exec.CommandContext(ctx, bun, "--no-install", "--no-env-file", "--eval", workerSource)
	cmd.Dir = dir
	cmd.Env = []string{"HOME=" + dir, "TMPDIR=" + dir, "DO_NOT_TRACK=1"}
	in, err := cmd.StdinPipe()
	if err != nil {
		os.Remove(dir)
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		in.Close()
		os.Remove(dir)
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		os.Remove(dir)
		return nil, errors.New("Cannot start provider worker")
	}
	scanner := bufio.NewScanner(out)
	scanner.Buffer(nil, maxResponseBytes)
	w := &worker{cmd: cmd, input: in, output: scanner}
	return w, nil
}

func (w *worker) close() {
	w.input.Close()
	w.cmd.Process.Kill()
	w.cmd.Wait()
	os.RemoveAll(w.cmd.Dir)
}

// next rejects incomplete replies and keeps raw worker output out of reports.
func (w *worker) next(ctx context.Context, stats *engine.Stats) (turn, error) {
	stats.Requests++
	if err := json.NewEncoder(w.input).Encode(w.step); err != nil || !w.output.Scan() {
		if ctx.Err() != nil {
			return turn{}, errors.New("Review stopped")
		}
		return turn{}, errors.New("provider worker stopped before completing a turn")
	}
	w.step = workerStep{}
	var reply turn
	if err := tools.DecodeStrict(w.output.Bytes(), &reply); err != nil || reply.Received < 0 {
		return turn{}, errors.New("Invalid provider worker reply")
	}
	stats.ReceivedBytes += reply.Received
	if reply.Received > maxResponseBytes || stats.ReceivedBytes > maxReceivedBytes {
		return turn{Received: reply.Received, Rejected: reply.Rejected}, errors.New("Provider response exceeds byte budget")
	}
	if reply.Failure != "" {
		return reply, errors.New(reply.Failure)
	}
	return reply, nil
}

func (t turn) waitRetry(ctx context.Context, retries int) bool {
	if !t.Retry || retries >= 2 {
		return false
	}
	deadline, _ := ctx.Deadline()
	left := time.Until(deadline)
	delay := time.Second << retries
	if t.RetryAfter != nil {
		if *t.RetryAfter < 0 || *t.RetryAfter >= left.Seconds() {
			return false
		}
		delay = time.Duration(*t.RetryAfter * float64(time.Second))
	}
	if delay >= left {
		return false
	}
	select {
	case <-ctx.Done():
		return false
	case <-time.After(delay):
		return ctx.Err() == nil
	}
}
