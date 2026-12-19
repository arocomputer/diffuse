//go:build browser

package review

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/arocomputer/diffuse/src/engine/report"
	"github.com/arocomputer/diffuse/src/store/home"
)

func TestRecordedBrowserReview(t *testing.T) {
	base, err := home.Dir()
	if err != nil {
		t.Fatal(err)
	}
	isolatedHome(t)
	dir := os.Getenv("DIFFUSE_HOME")
	if err := os.Symlink(filepath.Join(base, "browser"), filepath.Join(dir, "browser")); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) (int, string, string) {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), os.Getenv("DIFFUSE_TEST_BINARY"), args...)
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + dir, "DIFFUSE_HOME=" + dir, "PLAYWRIGHT_BROWSERS_PATH=" + os.Getenv("PLAYWRIGHT_BROWSERS_PATH")}
		var out, diagnostics bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &diagnostics
		if err := cmd.Run(); err != nil && cmd.ProcessState == nil {
			t.Fatal(err)
		}
		return cmd.ProcessState.ExitCode(), out.String(), diagnostics.String()
	}
	t.Chdir(t.TempDir())
	fixtureGit(t, ".", "-c", "init.templateDir=", "init", "-q")
	if err := os.WriteFile("cart.js", []byte("total.textContent = 'Total $20'\n"), 0600); err != nil {
		t.Fatal(err)
	}
	fixtureGit(t, ".", "add", "cart.js")
	fixtureGit(t, ".", "commit", "-qm", "cart")
	const code = "total.textContent = 'Total $0'"
	if err := os.WriteFile("cart.js", []byte(code+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	var outside, write atomic.Bool
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { outside.Store(true) }))
	defer other.Close()
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			write.Store(true)
		}
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, other.URL, 302)
			return
		}
		fmt.Fprintf(w, `<h1>Cart</h1><label>Quantity <input></label><button onclick="%s">Add item</button>
  <p id="total">Total $10</p><img src="%s"><img src="/redirect"><script>fetch('/write',{method:'POST'}).catch(()=>{})</script>`, code, other.URL)
	}))
	defer site.Close()
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		var body struct {
			Messages []struct{ Role, Content string }
			Tools    []struct{ Function struct{ Name string } }
		}
		if err := json.Unmarshal(data, &body); err != nil || len(body.Messages) < 2 {
			t.Error("invalid payload")
			return
		}
		var observations []string
		for _, m := range body.Messages {
			if m.Role == "tool" {
				observations = append(observations, m.Content)
			}
		}
		if strings.Contains(body.Messages[0].Content, "independent verification pass") {
			for _, tool := range body.Tools {
				if tool.Function.Name == "browser" || tool.Function.Name == "report" {
					t.Error("verification exposed discovery tools")
				}
			}
			if len(observations) == 0 {
				w.Write(toolTurn([]string{"diff"}, []map[string]any{{"path": "cart.js", "start": 1, "count": 10}}))
			} else {
				w.Write(toolTurn([]string{"recheck", "finish"}, []map[string]any{
					{"index": 1, "status": "persists", "path": "cart.js", "line": 1, "evidence": code, "reason": "The handler still unconditionally displays zero."},
					{"new_findings": 0, "outcome": "completed", "reason": "", "title": "Reset the cart total", "summary": "Verified the zero value."},
				}))
			}
			return
		}
		if len(observations) == 0 {
			w.Write(toolTurn([]string{"diff", "browser"}, []map[string]any{
				{"path": "cart.js", "start": 1, "count": 10},
				{"path": "/", "steps": []map[string]string{{"action": "fill", "target": "Quantity", "value": "2"}, {"action": "click", "target": "Add item", "value": ""}}},
			}))
			return
		}
		obs := observations[len(observations)-1]
		name := regexp.MustCompile(`video-[0-9]+`).FindString(obs)
		if name == "" || !strings.Contains(obs, "Total $10") || !strings.Contains(obs, "Total $0") {
			t.Errorf("missing browser evidence: %s", obs)
			return
		}
		w.Write(toolTurn([]string{"report", "finish"}, []map[string]any{
			{"side": "head", "path": "cart.js", "line": 1, "title": "Adding items resets the total", "body": "Adding two items displays zero.", "severity": "P1", "evidence": code, "recording": name, "support": nil},
			{"new_findings": 1, "outcome": "completed", "reason": "", "title": "Reset the cart total", "summary": "The total now resets when adding items."},
		}))
	}))
	defer model.Close()
	if status, _, diagnostic := run("setup", "--provider", "custom", "--endpoint", model.URL+"/v1/chat/completions", "--model", "fake"); status != 0 {
		t.Fatal(diagnostic)
	}
	status, text, diagnostic := run("review", "--verify", "--working", "--format", "json", "--site", site.URL, "--video-url", "https://media.example.test/runs/1")
	var saved struct {
		Report       report.Report
		Verification struct{ Checks []report.Recheck }
		ID           string `json:"review_id"`
	}
	if status != 1 || json.Unmarshal([]byte(text), &saved) != nil || len(saved.Verification.Checks) != 1 || saved.Verification.Checks[0].Status != "persists" || len(saved.Report.Findings) != 1 {
		t.Fatalf("%d %s %s", status, text, diagnostic)
	}
	f := saved.Report.Findings[0]
	video, err := os.ReadFile(filepath.Join(dir, "data", "recordings", f.Recording))
	if err != nil || len(video) < 1000 || fmt.Sprintf("%x.webm", sha256.Sum256(video)) != f.Recording || outside.Load() || write.Load() {
		t.Fatalf("recording %v, bytes %d, outside %t, write %t", err, len(video), outside.Load(), write.Load())
	}
	status, md, _ := run("review", "show", saved.ID, "--format", "markdown")
	if status != 0 || !strings.Contains(md, "[Watch reproduction](https://media.example.test/runs/1/"+f.Recording+")") {
		t.Fatal(md)
	}
}
