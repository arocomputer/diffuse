package share

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/arocomputer/diffuse/src/engine/capture"
	"github.com/arocomputer/diffuse/src/engine/report"
)

func agentChange() (report.Request, *capture.Source) {
	identity := report.ChangeIdentity{BaseSHA: strings.Repeat("a", 40), HeadSHA: strings.Repeat("b", 40), WorkspaceDigest: strings.Repeat("c", 64), DiffDigest: strings.Repeat("d", 64), ContextDigest: strings.Repeat("e", 64)}
	request := report.Request{Identity: identity, ChangedFiles: []string{"a.go"}, Lines: []report.ChangedLine{{Path: "a.go", Line: 1, Text: "after"}}}
	source := capture.NewSource(capture.Snapshot{
		Files:     map[string]capture.File{"a.go": {Mode: "100644", Content: []byte("after\n")}},
		BaseFiles: map[string]capture.File{"a.go": {Mode: "100644", Content: []byte("before\n")}},
		Diffs:     map[string]string{"a.go": "--- a/a.go\n+++ b/a.go\n@@ -1 +1 @@\n-before\n+after\n"},
	})
	return request, source
}

// standIn is a spec shaped like Claude Code's, without pins: the prompt on stdin, the
// final message on stdout and the state in .claude, which is all a shell-script agent
// has to honor. It keeps these tests independent of the real spec packages.
func standIn() Spec {
	return Spec{Kind: "claude", Label: "Stand-in", Binary: "claude", State: ".claude", StateEnv: "CLAUDE_CONFIG_DIR",
		Arguments: func(string, string, string) []string { return nil }, Login: []string{"auth", "login"}, Status: []string{"auth", "status"}}
}

// script builds a runner whose agent is a shell script running body, with no sandbox.
func script(t *testing.T, body string, mutate ...func(*Config)) *Runner {
	t.Helper()
	executable := filepath.Join(t.TempDir(), "claude")
	if err := os.WriteFile(executable, []byte("#!/bin/sh\n"+body+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	config := Config{Spec: standIn(), Executable: executable, Home: filepath.Join(t.TempDir(), "home"), Sandbox: "none", Timeout: 10 * time.Second}
	for _, m := range mutate {
		m(&config)
	}
	client, err := NewRunner(config)
	if err != nil {
		t.Fatal(err)
	}
	return client
}

const completed = `printf '%s' '{"outcome":"completed","reviewed_files":["a.go"],"reason":"","findings":[{"path":"a.go","line":1,"title":"t","body":"b","evidence":"after"}]}'`

// The stand-in reads the shared brief from stdin and the diff from change.diff beside
// the copies, then answers with the JSON object the brief asks for.
func TestRunReadsMaterializedSourceAndAttachesThePinnedIdentity(t *testing.T) {
	request, source := agentChange()
	client := script(t, `brief=$(cat); case "$brief" in *'<what-to-report>'*'Return exactly one JSON object'*) ;; *) exit 9;; esac
test "$(cat head/a.go)" = after && test "$(cat base/a.go)" = before && grep -q '"a.go"' change.json && grep -q '^+after$' change.diff && `+completed)
	result := client.Run(context.Background(), request, source, nil)
	if result.Report.Outcome != report.Completed || len(result.Report.Findings) != 1 {
		t.Fatalf("report = %+v", result.Report)
	}
	if err := report.Validate(request, result.Report); err != nil {
		t.Fatal(err)
	}
}

func TestInvalidAgentOutputBecomesAFailedReportNeverAFinding(t *testing.T) {
	request, source := agentChange()
	for name, body := range map[string]string{
		"prose":     `echo no json here`,
		"unknown":   `echo '{"outcome":"completed","reviewed_files":[],"reason":"","findings":[],"extra":1}'`,
		"outcome":   `echo '{"outcome":"failed","reviewed_files":[],"reason":"x","findings":[]}'`,
		"identity":  `echo '{"identity":{},"outcome":"completed","reviewed_files":[],"reason":"","findings":[]}'`,
		"exit code": completed + `; exit 3`,
	} {
		if rep := script(t, body).Run(context.Background(), request, source, nil).Report; rep.Outcome != report.Failed || len(rep.Findings) != 0 {
			t.Errorf("%s: %+v", name, rep)
		}
	}
}

func TestFencedAndSurroundedJSONIsAccepted(t *testing.T) {
	request, source := agentChange()
	fence := "```"
	client := script(t, "printf 'Here you go:\\n"+fence+"json\\n'; "+completed+"; printf '\\n"+fence+"\\n'")
	if rep := client.Run(context.Background(), request, source, nil).Report; rep.Outcome != report.Completed {
		t.Fatalf("report = %+v", rep)
	}
}

func TestTimeoutKillsTheWholeProcessGroup(t *testing.T) {
	request, source := agentChange()
	marker := filepath.Join(t.TempDir(), "survived")
	client := script(t, `(sleep 4; touch `+marker+`) & sleep 30`, func(c *Config) { c.Timeout = time.Second })
	started := time.Now()
	rep := client.Run(context.Background(), request, source, nil).Report
	if rep.Outcome != report.Failed || !strings.Contains(rep.Reason, "time budget") || time.Since(started) > 4*time.Second {
		t.Fatalf("report = %+v after %v", rep, time.Since(started))
	}
	time.Sleep(4500 * time.Millisecond)
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("a descendant process outlived the timeout")
	}
}

func TestCancellationAndOutputLimit(t *testing.T) {
	request, source := agentChange()
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(300*time.Millisecond, cancel)
	if rep := script(t, `sleep 30`).Run(ctx, request, source, nil).Report; rep.Outcome != report.Cancelled {
		t.Fatalf("cancel: %+v", rep)
	}
	if rep := script(t, `yes`).Run(context.Background(), request, source, nil).Report; rep.Outcome != report.Failed || !strings.Contains(rep.Reason, "more output") {
		t.Fatalf("limit: %+v", rep)
	}
}

func TestNewRejectsUnsafeOrIncompleteConfiguration(t *testing.T) {
	home := t.TempDir()
	for name, config := range map[string]Config{
		"spec":     {Executable: "sh", Home: home, Sandbox: "none"},
		"missing":  {Spec: standIn(), Executable: "diffuse-no-such-program", Home: home, Sandbox: "none"},
		"relative": {Spec: standIn(), Executable: "sh", Home: "rel", Sandbox: "none"},
		"env name": {Spec: standIn(), Executable: "sh", Home: home, Sandbox: "none", PassEnv: []string{"A=B"}},
		"sandbox":  {Spec: standIn(), Executable: "sh", Home: home, Sandbox: "docker"},
		"timeout":  {Spec: standIn(), Executable: "sh", Home: home, Sandbox: "none", Timeout: 1500 * time.Millisecond},
		"model":    {Spec: standIn(), Executable: "sh", Home: home, Sandbox: "none", Model: "bad model"},
	} {
		if _, err := NewRunner(config); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestProfileDigestChangesWithSandboxAndModelAndIsOtherwiseStable(t *testing.T) {
	a := script(t, `true`)
	b := script(t, `true`, func(c *Config) { c.Model = "m" })
	if a.Profile().Digest == b.Profile().Digest || a.Profile().Digest != script(t, `true`).Profile().Digest {
		t.Fatal("digest must identify the model, and be stable for the same settings")
	}
}

func TestNewCreatesThePrivateHomeAndStateDirectory(t *testing.T) {
	client := script(t, `true`)
	for _, name := range []string{"", client.config.Spec.State} {
		info, err := os.Stat(filepath.Join(client.config.Home, name))
		if err != nil || info.Mode().Perm() != 0o700 {
			t.Fatalf("%q: %v %v", name, info, err)
		}
	}
}
