package review

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode"

	"github.com/arocomputer/diffuse/src/engine"
	"github.com/arocomputer/diffuse/src/engine/report"
	"github.com/arocomputer/diffuse/src/publish/github"
)

func previousFindings(ctx context.Context, target github.Target, stderr io.Writer) ([]engine.PriorFinding, string) {
	fetching, done := context.WithTimeout(ctx, time.Minute)
	defer done()
	posted, err := github.Reported(fetching, target)
	if err != nil {
		fmt.Fprintln(stderr, "diffuse review: could not read the pull request's earlier findings, reviewing without them:", err)
		return nil, "Earlier findings could not be loaded for reassessment."
	}
	entries := alreadyReported(posted)
	if omitted := len(posted) - len(entries); omitted > 0 {
		return entries, fmt.Sprintf("The review history exceeded %d bytes. Earlier findings omitted from reassessment: %d.", engine.MaxReported, omitted)
	}
	return entries, ""
}

func publish(ctx context.Context, target github.Target, result engine.ReviewResult, stderr io.Writer) error {
	// Publish a cancellation check even when the review context has expired.
	parent, timeout := ctx, 2*time.Minute
	if ctx.Err() != nil {
		parent, timeout = context.WithoutCancel(ctx), 15*time.Second
	}
	publishing, finish := context.WithTimeout(parent, timeout)
	defer finish()
	published, err := github.Publish(publishing, target, result)
	if err != nil {
		return err
	}
	if result.Report.Outcome == report.Cancelled {
		if published.CheckRun {
			fmt.Fprintf(stderr, "Published the cancelled check to %s#%d.\n", target.Repo, target.Number)
		} else {
			fmt.Fprintf(stderr, "diffuse review: --publish: the cancelled check was not posted (the token may lack checks: write)\n")
		}
	} else {
		fmt.Fprintf(stderr, "Published to %s#%d: %d new inline comment(s), %d in the review body, %d already posted; summary updated.\n", target.Repo, target.Number, published.Inline, published.InBody, published.Repeated)
	}
	return nil
}

const maxReportedTitle = 160

// alreadyReported bounds prior comments by title and total byte count, newest first.
func alreadyReported(posted []github.Posted) []engine.PriorFinding {
	clean := func(text string) string {
		return strings.Map(func(r rune) rune {
			if unicode.IsControl(r) {
				return -1
			}
			return r
		}, text)
	}
	var entries []engine.PriorFinding
	size := 0
	for _, p := range posted {
		title := clean(strings.Join(strings.Fields(p.Title), " "))
		if len(title) > maxReportedTitle {
			title = strings.ToValidUTF8(title[:maxReportedTitle], "")
		}
		if p.Removed {
			title = "(base) " + title
		}
		entry := fmt.Sprintf("%s:%d %s", clean(p.Path), p.Line, title)
		if size += len(entry); size > engine.MaxReported {
			break
		}
		entries = append(entries, engine.PriorFinding{Path: p.Path, Text: entry})
	}
	return entries
}
