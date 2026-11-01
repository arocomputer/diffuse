package share

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// The bash tool: one shell command at a time inside a Shell, over a materialized copy
// of the source, so a model investigates with cat, grep, sed and the rest instead of
// learning read and search. Each command is recorded in the event stream before it
// runs. Nothing a command does reaches the repository, the host or the network.

const (
	defaultCommandTimeout = 30 * time.Second
	maxCommandTimeout     = 120 * time.Second
)

var bashDefinition = Definition{
	Name:        "bash",
	Description: "Run one shell command (/bin/sh -c) in the read-only review directory: base/ holds the files before the change, head/ holds them after, change.diff is their unified diff and change.json lists the changed files, the commentable added lines and the withheld files. Use it to read and search the code (cat, sed, grep, rg, find, ls, diff). There is no network, nothing outside the directory and nothing to write. stdout and stderr come back together, cut at 64 KiB with a note. timeout_seconds is the wall-clock limit, 1 to 120; 0 means 30.",
	Schema:      json.RawMessage(`{"type":"object","properties":{"command":{"type":"string"},"timeout_seconds":{"type":"integer","minimum":0,"maximum":120}},"required":["command","timeout_seconds"],"additionalProperties":false}`),
}

// bashFinishDefinition is finish without the unread-file refusal, which needs reads
// the session cannot observe in this mode.
var bashFinishDefinition = Definition{
	Name:        "finish",
	Description: "End the review once you have read every changed file. outcome is completed when you assessed every changed file, otherwise partial with a non-empty reason; summary is two or three sentences on what the change does (at most 1000 bytes). The call is refused while your last report was refused and not retried; calling finish again after that refusal abandons the refused report. When files were withheld from the review the outcome is recorded as partial. Calling finish again replaces the earlier outcome.",
	Schema:      finishDefinition.Schema,
}

// UseBash replaces read and search with bash: shell runs each command in dir, the
// materialized copy of the source (base/, head/, change.json and change.diff), which
// must be symlink-resolved. Coverage is then declared by finish rather than measured,
// so report no longer requires a read and finish no longer refuses for unread files.
func (s *Session) UseBash(shell *Shell, dir string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.shell, s.dir = shell, dir
}

// commandTimeout bounds the model's timeout_seconds: zero means the default, and the
// maximum is refused rather than clipped so the model learns the limit.
func commandTimeout(seconds int) (time.Duration, error) {
	timeout := time.Duration(seconds) * time.Second
	switch {
	case seconds == 0:
		return defaultCommandTimeout, nil
	case seconds < 0 || timeout > maxCommandTimeout:
		return 0, fmt.Errorf("timeout_seconds must be 0 (meaning %d) or 1 to %d", int(defaultCommandTimeout/time.Second), int(maxCommandTimeout/time.Second))
	}
	return timeout, nil
}

// bash runs one command and answers with its output and how it ended. A failing exit
// status, a timeout and truncation are answers the model reads and acts on, not
// refusals; only bad arguments are refused.
func (s *Session) bash(ctx context.Context, arguments []byte) Result {
	var args struct {
		Command string `json:"command"`
		Timeout int    `json:"timeout_seconds"`
	}
	if err := DecodeStrict(arguments, &args); err != nil {
		return refuse("bash takes command and timeout_seconds: %v", err)
	}
	if strings.TrimSpace(args.Command) == "" {
		return refuse("command must not be empty")
	}
	timeout, err := commandTimeout(args.Timeout)
	if err != nil {
		return refuse("%v", err)
	}
	s.write(Event{Type: "command", Command: args.Command})
	out := s.shell.Run(ctx, s.dir, args.Command, timeout)
	var notes []string
	if text := strings.TrimSuffix(out.Text, "\n"); text != "" {
		notes = append(notes, text)
	}
	if out.Truncated {
		notes = append(notes, fmt.Sprintf("[truncated: output exceeds %d KiB]", MaxCommandOutput>>10))
	}
	if out.TimedOut {
		notes = append(notes, fmt.Sprintf("[killed: the command ran longer than %d seconds]", int(timeout/time.Second)))
	}
	if out.Exit > 0 {
		notes = append(notes, fmt.Sprintf("[exit status %d]", out.Exit))
	}
	if out.Exit < 0 && !out.Truncated && !out.TimedOut {
		notes = append(notes, "[the command did not complete]")
	}
	if len(notes) == 0 {
		return Result{Text: "[no output]"}
	}
	return Result{Text: strings.Join(notes, "\n")}
}
