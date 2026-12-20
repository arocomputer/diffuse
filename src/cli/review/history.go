package review

import (
	"bufio"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/arocomputer/diffuse/src/cli/term"
	"github.com/arocomputer/diffuse/src/engine"
	"github.com/arocomputer/diffuse/src/engine/capture"
	"github.com/arocomputer/diffuse/src/engine/report"
	"github.com/arocomputer/diffuse/src/store/sessions"
)

func historyStore(ctx context.Context, directory string, scope *sessions.Scope) (*sessions.Store, error) {
	root, _, err := capture.Locate(ctx, directory)
	if err != nil {
		return nil, err
	}
	if scope.Repository == "" {
		scope.Repository = filepath.Base(root)
	}
	return sessions.Open(root)
}

func finishHistory(store *sessions.Store, stderr io.Writer, id string, result engine.ReviewResult, pullRequestURL string) string {
	if store == nil {
		return ""
	}
	if err := store.Finish(id, result, pullRequestURL, time.Now().UTC()); err != nil {
		fmt.Fprintln(stderr, "diffuse review: cannot save result:", err)
		return ""
	}
	return id
}

func unchanged(store *sessions.Store, id string, prior *sessions.Record, request report.Request) (sessions.Record, bool) {
	if prior != nil && prior.Result != nil && prior.State == sessions.Completed && prior.Result.Report.Identity == request.Identity {
		return *prior, true
	}
	r, err := store.Get(id)
	return r, err == nil && r.State == sessions.Completed && r.Result != nil
}

func reviewName(r sessions.Record) string {
	if r.Result != nil && r.Result.Report.Title != "" {
		return oneParagraph(r.Result.Report.Title)
	}
	if r.Scope.Branch != "" {
		return r.Scope.Branch
	}
	if working(r) {
		return "Working tree"
	}
	return "Code review"
}

func working(r sessions.Record) bool {
	return r.Scope.Working || r.Scope.Repository == "" && r.Result != nil && r.Result.Report.Identity.BaseSHA == r.HeadSHA
}

func scopeLabel(s sessions.Scope) string {
	switch {
	case s.Working:
		return "Working tree"
	case s.Branch != "":
		return s.Branch
	case s.Base != "" && len(s.Base) < 40:
		return s.Base + "…HEAD"
	}
	return "Committed changes"
}

func savedView(r sessions.Record, verbose bool) reviewView {
	s := r.Scope
	s.Working = working(r)
	return reviewView{Scope: scopeLabel(s), PullRequestURL: r.PullRequestURL, ID: r.ID, Verbose: verbose}
}

func localResult(r sessions.Record) bool {
	return r.Result != nil && !r.Scope.Automatic && (r.State == sessions.Completed || r.State == sessions.Partial)
}

func canRecheck(rep report.Report) bool {
	if rep.IssueCount() > 0 {
		return true
	}
	for _, check := range rep.Rechecks {
		if check.Status == "unverified" {
			return true
		}
	}
	return false
}

// onBranch requires the exact HEAD when a detached or older review lacks branch information.
func onBranch(ctx context.Context, root, head, branch string, r sessions.Record) bool {
	if r.Scope.Branch == "" {
		return r.HeadSHA == head
	}
	return r.Scope.Branch == branch && (r.HeadSHA == head || capture.Descends(ctx, root, head, r.HeadSHA))
}

// chooseRecord offers the latest completed or partial result per thread in this checkout.
func chooseRecord(out io.Writer, recheck, interactive bool) (sessions.Record, error) {
	ctx := context.Background()
	root, head, err := capture.Locate(ctx, ".")
	if err != nil {
		return sessions.Record{}, err
	}
	branch := capture.Branch(ctx, root, head)
	store, err := sessions.Open(root)
	if err != nil {
		return sessions.Record{}, err
	}
	all, err := store.List(0)
	if err != nil {
		return sessions.Record{}, err
	}
	var candidates []sessions.Record
	var choices []term.Choice
	seen := map[string]bool{}
	for _, r := range all {
		if !localResult(r) {
			continue
		}
		group := cmp.Or(r.Scope.Thread, r.ID)
		if seen[group] || !onBranch(ctx, root, head, branch, r) {
			continue
		}
		seen[group] = true
		if recheck && !canRecheck(r.Result.Report) || !recheck && len(r.Result.Report.Findings) == 0 {
			continue
		}
		candidates = append(candidates, r)
		choices = append(choices, term.Choice{Label: term.Text(reviewName(r)), Detail: term.Text(scopeLabel(r.Scope)) + " · " + term.Age(time.Since(r.UpdatedAt))})
	}
	switch len(candidates) {
	case 0:
		return sessions.Record{}, errors.New("no matching findings on this branch. Open diffuse history to browse saved reviews")
	case 1:
		return candidates[0], nil
	}
	t := term.New(out)
	if !interactive || !t.Interactive() || !term.Interactive() {
		return sessions.Record{}, errors.New("multiple matching reviews. Choose one in diffuse history or specify a review ID")
	}
	i, err := t.Select("Choose a review", choices, 0, os.Stdin)
	if err != nil {
		return sessions.Record{}, err
	}
	return candidates[i], nil
}

func pickFeedback(out, stderr io.Writer, record *sessions.Record) int {
	t := term.New(out)
	if !t.Interactive() || !term.Interactive() {
		fmt.Fprintln(stderr, "Use diffuse review feedback ID NUMBER {accept|dismiss} 'reason' or ID NUMBER clear")
		return 2
	}
	fail := func(err error) int {
		if errors.Is(err, term.ErrCancelled) {
			return 0
		}
		fmt.Fprintln(stderr, "diffuse feedback:", err)
		return 2
	}
	if record == nil {
		r, err := chooseRecord(out, false, true)
		if err != nil {
			return fail(err)
		}
		record = &r
	}
	findings := engine.NewView(*record.Result).Findings
	var choices []term.Choice
	for i, f := range findings {
		choices = append(choices, term.Choice{Label: fmt.Sprintf("%d  %s", i+1, term.Text(f.Title)), Detail: fmt.Sprintf("%s:%d", term.Text(f.Path), f.Line)})
	}
	i, err := t.Select("Finding", choices, 0, os.Stdin)
	if err != nil {
		return fail(err)
	}
	action, err := t.Select("Feedback", []term.Choice{{Label: "Accept"}, {Label: "Dismiss"}, {Label: "Clear feedback"}}, 0, os.Stdin)
	if err != nil {
		return fail(err)
	}
	reason := ""
	if action != 2 {
		t.Prompt("Reason")
		reader := bufio.NewReader(term.Input)
		line, err := reader.ReadString('\n')
		if err != nil {
			return fail(err)
		}
		reason = strings.TrimSpace(line)
		if err := capture.CheckGuidance(reason); err != nil {
			return fail(err)
		}
	}
	store, err := localStore(context.Background())
	if err == nil {
		err = store.SetFeedback(findings[i], []string{"accept", "dismiss", "clear"}[action], reason)
	}
	if err != nil {
		return fail(err)
	}
	t.OK("Feedback updated", term.Text(findings[i].Title))
	return 0
}
