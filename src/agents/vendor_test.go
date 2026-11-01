package agents

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/arocomputer/diffuse/src/engine"
)

func agentChange() (engine.ReviewRequest, *engine.Source) {
	identity := engine.ChangeIdentity{BaseSHA: strings.Repeat("a", 40), HeadSHA: strings.Repeat("b", 40), WorkspaceDigest: strings.Repeat("c", 64), DiffDigest: strings.Repeat("d", 64), ContextDigest: strings.Repeat("e", 64)}
	request := engine.ReviewRequest{Identity: identity, ChangedFiles: []string{"a.go"}, Lines: []engine.ChangedLine{{Path: "a.go", Line: 1, Text: "after"}}}
	source := engine.NewSource(engine.Snapshot{
		Files:     map[string]engine.File{"a.go": {Mode: "100644", Content: []byte("after\n")}},
		BaseFiles: map[string]engine.File{"a.go": {Mode: "100644", Content: []byte("before\n")}},
	})
	return request, source
}

// script builds a client whose "Claude Code" is a shell script running body, with no
// sandbox. The adapter hands any agent its prompt on stdin and reads the final JSON
// message from stdout, which is all a stand-in has to honor.
func script(t *testing.T, body string, mutate ...func(*VendorConfig)) *Vendor {
	t.Helper()
	executable := filepath.Join(t.TempDir(), "claude")
	if err := os.WriteFile(executable, []byte("#!/bin/sh\n"+body+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	config := VendorConfig{Kind: Claude, Executable: executable, Home: filepath.Join(t.TempDir(), "home"), Sandbox: "none", Timeout: 10 * time.Second}
	for _, m := range mutate {
		m(&config)
	}
	client, err := NewVendor(config)
	if err != nil {
		t.Fatal(err)
	}
	return client
}

const completed = `printf '%s' '{"outcome":"completed","reviewed_files":["a.go"],"reason":"","findings":[{"path":"a.go","line":1,"title":"t","body":"b","evidence":"after"}]}'`

func TestRunReadsMaterializedSourceAndAttachesThePinnedIdentity(t *testing.T) {
	request, source := agentChange()
	client := script(t, `test "$(cat head/a.go)" = after && test "$(cat base/a.go)" = before && grep -q '"a.go"' change.json && `+completed)
	result := client.Run(context.Background(), request, source, nil)
	if result.Report.Outcome != engine.Completed || len(result.Report.Findings) != 1 {
		t.Fatalf("report = %+v", result.Report)
	}
	if err := engine.ValidateReport(request, result.Report); err != nil {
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
		if report := script(t, body).Run(context.Background(), request, source, nil).Report; report.Outcome != engine.Failed || len(report.Findings) != 0 {
			t.Errorf("%s: %+v", name, report)
		}
	}
}

func TestFencedAndSurroundedJSONIsAccepted(t *testing.T) {
	request, source := agentChange()
	fence := "```"
	client := script(t, "printf 'Here you go:\\n"+fence+"json\\n'; "+completed+"; printf '\\n"+fence+"\\n'")
	if report := client.Run(context.Background(), request, source, nil).Report; report.Outcome != engine.Completed {
		t.Fatalf("report = %+v", report)
	}
}

func TestTimeoutKillsTheWholeProcessGroup(t *testing.T) {
	request, source := agentChange()
	marker := filepath.Join(t.TempDir(), "survived")
	client := script(t, `(sleep 4; touch `+marker+`) & sleep 30`, func(c *VendorConfig) { c.Timeout = time.Second })
	started := time.Now()
	report := client.Run(context.Background(), request, source, nil).Report
	if report.Outcome != engine.Failed || !strings.Contains(report.Reason, "time budget") || time.Since(started) > 4*time.Second {
		t.Fatalf("report = %+v after %v", report, time.Since(started))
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
	if report := script(t, `sleep 30`).Run(ctx, request, source, nil).Report; report.Outcome != engine.Cancelled {
		t.Fatalf("cancel: %+v", report)
	}
	if report := script(t, `yes`).Run(context.Background(), request, source, nil).Report; report.Outcome != engine.Failed || !strings.Contains(report.Reason, "more output") {
		t.Fatalf("limit: %+v", report)
	}
}

func TestNewRejectsUnsafeOrIncompleteConfiguration(t *testing.T) {
	home := t.TempDir()
	for name, config := range map[string]VendorConfig{
		"kind":     {Kind: "gpt", Home: home, Sandbox: "none"},
		"missing":  {Kind: Claude, Executable: "diffuse-no-such-program", Home: home, Sandbox: "none"},
		"relative": {Kind: Claude, Executable: "sh", Home: "rel", Sandbox: "none"},
		"env name": {Kind: Claude, Executable: "sh", Home: home, Sandbox: "none", PassEnv: []string{"A=B"}},
		"sandbox":  {Kind: Claude, Executable: "sh", Home: home, Sandbox: "docker"},
		"timeout":  {Kind: Claude, Executable: "sh", Home: home, Sandbox: "none", Timeout: 1500 * time.Millisecond},
		"model":    {Kind: Claude, Executable: "sh", Home: home, Sandbox: "none", Model: "bad model"},
	} {
		if _, err := NewVendor(config); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestProfileDigestChangesWithSandboxAndModelAndIsOtherwiseStable(t *testing.T) {
	a := script(t, `true`)
	b := script(t, `true`, func(c *VendorConfig) { c.Model = "m" })
	if a.Profile().Digest == b.Profile().Digest || a.Profile().Digest != script(t, `true`).Profile().Digest {
		t.Fatal("digest must identify the model, and be stable for the same settings")
	}
}

func TestNewCreatesPrivateVendorStateDirectories(t *testing.T) {
	client := script(t, `true`)
	for _, name := range []string{"", ".claude", ".codex"} {
		info, err := os.Stat(filepath.Join(client.config.Home, name))
		if err != nil || info.Mode().Perm() != 0o700 {
			t.Fatalf("%q: %v %v", name, info, err)
		}
	}
}
