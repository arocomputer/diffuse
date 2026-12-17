package diffuse

import (
	"bufio"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"

	"github.com/arocomputer/diffuse/src/agents/share/tools"
	"github.com/arocomputer/diffuse/src/engine"
)

// workerSource is built by ./x worker. Never resolve scripts or packages in the reviewed checkout.
//
//go:embed worker.js
var workerSource string

// worker exchanges one bounded JSON line per turn with an isolated Bun process.
type worker struct {
	cmd    *exec.Cmd
	input  io.WriteCloser
	output *bufio.Scanner
	step   workerStep
}

type workerStep struct {
	Start    *workerStart   `json:"start,omitempty"`
	Results  []workerResult `json:"results,omitempty"`
	Reminder string         `json:"reminder,omitempty"`
}

type workerStart struct {
	System        string             `json:"system"`
	User          string             `json:"user"`
	Model         string             `json:"model"`
	Key           string             `json:"key"`
	Endpoint      string             `json:"endpoint"`
	Definitions   []tools.Definition `json:"definitions"`
	MaxTokens     int                `json:"maxTokens"`
	RequestLimit  int                `json:"requestLimit"`
	ResponseLimit int                `json:"responseLimit"`
}

type workerResult struct {
	ID     string `json:"id"`
	Output string `json:"output"`
}

// startWorker keeps credentials off argv, out of the environment and away from the tools.
func (c *Client) startWorker(ctx context.Context, system, user string, definitions []tools.Definition) (conversation, error) {
	dir, err := os.MkdirTemp("", "diffuse-worker-")
	if err != nil {
		return nil, errors.New("Cannot prepare Responses worker")
	}
	cmd := exec.CommandContext(ctx, c.bun, "--no-install", "--no-env-file", "--eval", workerSource)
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
		return nil, errors.New("Cannot start Responses worker")
	}
	scanner := bufio.NewScanner(out)
	scanner.Buffer(nil, maxResponseBytes)
	w := &worker{cmd: cmd, input: in, output: scanner}
	w.step.Start = &workerStart{
		System: system, User: user, Definitions: definitions,
		Model: c.config.Model, Key: c.config.APIKey, Endpoint: c.config.Endpoint,
		MaxTokens: c.config.MaxCompletionTokens, RequestLimit: maxRequestBytes, ResponseLimit: maxResponseBytes,
	}
	return w, nil
}

// close terminates the worker even if it is waiting on a remote stream.
func (w *worker) close() {
	w.input.Close()
	w.cmd.Process.Kill()
	w.cmd.Wait()
	os.RemoveAll(w.cmd.Dir)
}

// next accepts only complete replies. Never include worker stderr or raw output in reports.
func (w *worker) next(ctx context.Context, stats *engine.Stats) (turn, error) {
	stats.Requests++
	if err := json.NewEncoder(w.input).Encode(w.step); err != nil || !w.output.Scan() {
		if ctx.Err() != nil {
			return turn{}, errors.New("Review stopped")
		}
		return turn{}, errors.New("Responses worker stopped before completing a turn")
	}
	w.step = workerStep{}
	var reply struct {
		Calls []struct{ ID, Name, Arguments string }
		Usage struct {
			Input, Output *int64
			Cached        int64
		}
		Received int
		Failure  string
	}
	if err := tools.DecodeStrict(w.output.Bytes(), &reply); err != nil || reply.Received < 0 {
		return turn{}, errors.New("Invalid Responses worker reply")
	}
	stats.ReceivedBytes += reply.Received
	if reply.Received > maxResponseBytes || stats.ReceivedBytes > maxReceivedBytes {
		return turn{}, errors.New("Provider response exceeds byte budget")
	}
	if reply.Failure != "" {
		return turn{}, errors.New(reply.Failure)
	}
	t := turn{usage: &usage{reply.Usage.Input, reply.Usage.Output}}
	for _, c := range reply.Calls {
		t.kind = turnTools
		t.calls = append(t.calls, call{c.ID, c.Name, c.Arguments})
	}
	return t, nil
}

func (w *worker) results(results []toolResult) {
	for _, r := range results {
		output := r.output
		if r.isError {
			output = "error: " + output
		}
		w.step.Results = append(w.step.Results, workerResult{r.id, output})
	}
}

func (w *worker) remind(text string) { w.step.Reminder = text }
