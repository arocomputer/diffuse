package review

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/arocomputer/diffuse/src/cli/term"
	"github.com/arocomputer/diffuse/src/engine/capture"
	"github.com/arocomputer/diffuse/src/runner"
	"github.com/arocomputer/diffuse/src/store/sessions"
)

// entry indexes local reports by store and ID. Published summaries exist only for this session.
type entry struct {
	ID                           string    `json:"id,omitempty"`
	Title                        string    `json:"title"`
	Repo                         string    `json:"repository,omitempty"`
	Branch                       string    `json:"branch,omitempty"`
	URL                          string    `json:"pull_request_url,omitempty"`
	Model                        string    `json:"model,omitempty"`
	Status                       string    `json:"status"`
	Updated                      time.Time `json:"updated_at"`
	store                        sessions.Store
	thread, search, remote, head string
	findings                     bool
	eligible                     func() bool // Nil unless the report could be rechecked from its branch.
}

// recheck asks Git on first use because most listed reports are never opened.
func (e entry) recheck() bool  { return e.eligible != nil && e.eligible() }
func (e entry) feedback() bool { return e.findings && e.recheck() }

func pullParts(path string) (string, string) {
	i := strings.LastIndex(path, "/pull/")
	if i <= 0 {
		return "", ""
	}
	repo, number := strings.TrimPrefix(path[:i], "/"), path[i+len("/pull/"):]
	if !runner.ValidName(repo) || number == "" || strings.Trim(number, "0123456789") != "" {
		return "", ""
	}
	return repo, number
}

func (e entry) pull() (string, string) {
	if e.URL != "" {
		if u, err := url.Parse(e.URL); err == nil && u.Host != "" {
			return pullParts(u.Path)
		}
	}
	return "", ""
}

func (e entry) source() string {
	if repo, number := e.pull(); repo != "" {
		return repo + " #" + number
	}
	if e.Branch == "" {
		return cmp.Or(e.Repo, "Local")
	}
	return e.Repo + " · " + e.Branch
}

func savedEntry(s sessions.Store, r sessions.Record) entry {
	e := entry{store: s, head: r.HeadSHA, ID: r.ID, Repo: r.Scope.Repository, Branch: r.Scope.Branch, Title: reviewName(r), URL: r.PullRequestURL,
		Updated: r.UpdatedAt, Status: string(r.Effective()), thread: cmp.Or(r.Scope.Thread, r.ID)}
	if r.Result != nil {
		e.search = strings.Join(r.Result.ChangedFiles, " ")
		e.Model = r.Result.Profile.Model
		if r.State == sessions.Completed {
			e.Status = "Clean"
			if n := r.Result.Report.IssueCount(); n > 0 {
				e.Status = plural(n, "issue")
			} else if len(r.Result.Report.Rechecks) > 0 {
				e.Status = "Resolved"
			}
		}
	}
	return e
}

func entries(ctx context.Context, repo string) ([]entry, error) {
	// The browser can stay open longer than ctx allows for listing.
	browsing := context.WithoutCancel(ctx)
	type checkout struct {
		store              *sessions.Store
		root, head, branch string
	}
	current := sync.OnceValue(func() (c checkout) {
		if c.root, c.head, _ = capture.Locate(browsing, "."); c.root != "" {
			c.store, _ = sessions.Open(c.root)
			c.branch = capture.Branch(browsing, c.root, c.head)
		}
		return c
	})
	var all []entry
	err := sessions.Metadata(func(s sessions.Store, r sessions.Record) {
		if repo != "" && !strings.HasPrefix(strings.ToLower(r.PullRequestURL), "https://github.com/"+strings.ToLower(repo)+"/pull/") {
			return
		}
		e := savedEntry(s, r)
		if localResult(r) && canRecheck(r.Result.Report) {
			e.findings = len(r.Result.Report.Findings) > 0
			e.eligible = sync.OnceValue(func() bool {
				c := current()
				return c.store != nil && *c.store == s && onBranch(browsing, c.root, c.head, c.branch, r)
			})
		}
		all = append(all, e)
	})
	if err != nil {
		return nil, err
	}
	if repo != "" {
		items, err := runner.Summaries(ctx, repo)
		if err != nil {
			return nil, err
		}
		for _, item := range items {
			if slices.ContainsFunc(all, func(e entry) bool {
				return strings.EqualFold(e.URL, item.URL) && e.Title == item.Title && len(e.head) >= 8 && strings.HasSuffix(item.Body, fmt.Sprintf(" · `%.8s`</sub>", e.head))
			}) {
				continue
			}
			all = append(all, entry{Repo: repo, Title: item.Title, URL: item.URL, Updated: item.Updated, Status: "Published", remote: item.Body})
		}
	}
	slices.SortStableFunc(all, func(a, b entry) int { return b.Updated.Compare(a.Updated) })
	return all, nil
}

func history(args []string, out, stderr io.Writer) int {
	flags := flag.NewFlagSet("history", flag.ContinueOnError)
	flags.SetOutput(stderr)
	repo := flags.String("github", "", "include published summaries for OWNER/REPO")
	format := flags.String("format", "text", "output format: text or json")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if flags.NArg() != 0 || *format != "text" && *format != "json" || *repo != "" && !runner.ValidName(*repo) {
		fmt.Fprintln(stderr, "usage: diffuse history [--github OWNER/REPO] [--format text|json]")
		return 2
	}
	t := term.New(out)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	done := func() {}
	if *repo != "" && *format == "text" {
		done = t.Working("Reading GitHub reviews")
	}
	all, err := entries(ctx, *repo)
	done()
	if err != nil {
		fmt.Fprintln(stderr, "diffuse history:", term.Text(err.Error()))
		return 3
	}
	if *format == "json" {
		if all == nil {
			all = []entry{}
		}
		if json.NewEncoder(out).Encode(all) != nil {
			return 3
		}
		return 0
	}
	if len(all) == 0 {
		if *repo != "" {
			t.Say("No recent reviews for %s", *repo)
		} else {
			t.Say("No saved reviews yet")
			t.Say("GitHub  diffuse history --github OWNER/REPO")
		}
		return 0
	}
	if !t.Interactive() || !term.Interactive() || os.Getenv("CI") != "" {
		for _, e := range all {
			t.Say("%s  %s  %s  %s", term.Text(e.Title), term.Text(e.source()), term.Text(e.Status), term.Age(time.Since(e.Updated)))
		}
		return 0
	}
	m := newBrowser(t, all)
	if _, err := tea.NewProgram(m, tea.WithInput(os.Stdin), tea.WithOutput(out)).Run(); err != nil {
		fmt.Fprintln(stderr, "diffuse history:", err)
		return 3
	}
	if m.action == "" {
		return 0
	}
	selected := m.selected()
	r, err := selected.store.Get(selected.ID)
	if err != nil || r.Result == nil || !r.UpdatedAt.Equal(selected.Updated) {
		fmt.Fprintln(stderr, "Review changed. Reopen diffuse history")
		return 1
	}
	ctx = context.Background()
	root, head, err := capture.Locate(ctx, ".")
	if err != nil || !onBranch(ctx, root, head, capture.Branch(ctx, root, head), r) {
		fmt.Fprintln(stderr, "Switch to the reviewed branch first")
		return 2
	}
	if m.action == "feedback" {
		return pickFeedback(out, stderr, &r)
	}
	return startReview(nil, out, stderr, options{resume: true, prior: &r})
}

// openPull leaves SSH users on the terminal link instead of launching a server-side browser.
func openPull(link string) error {
	u, err := url.Parse(link)
	if err != nil || u.Scheme != "https" || u.Host != "github.com" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("Use the PR link above")
	}
	repo, _ := pullParts(u.Path)
	if repo == "" {
		return errors.New("Invalid PR link")
	}
	if os.Getenv("SSH_CONNECTION") != "" || runtime.GOOS != "darwin" && os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
		return errors.New("Open the PR link above")
	}
	program := "xdg-open"
	if runtime.GOOS == "darwin" {
		program = "open"
	}
	cmd := exec.Command(program, link)
	cmd.Dir = "/"
	cmd.Env = []string{}
	for _, key := range []string{"HOME", "PATH", "DISPLAY", "WAYLAND_DISPLAY", "XDG_RUNTIME_DIR", "DBUS_SESSION_BUS_ADDRESS", "XAUTHORITY", "LANG"} {
		if v, ok := os.LookupEnv(key); ok {
			cmd.Env = append(cmd.Env, key+"="+v)
		}
	}
	if err := cmd.Start(); err != nil {
		return errors.New("Open the PR link above")
	}
	go cmd.Wait()
	return nil
}
