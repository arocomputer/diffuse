// The check run: an honest conclusion for the commit without blocking merges.

package publish

import (
	"fmt"
	"strings"

	"github.com/arocomputer/diffuse/src/engine"
	"github.com/arocomputer/diffuse/src/engine/report"
)

// checkOutput maps the result to a check: success only for a completed review with no
// findings, failure only when the review failed, neutral otherwise, so the check
// informs without blocking merges. The title carries the counts in one line and says
// when the review is partial; the summary then gives the reason.
func checkOutput(result engine.ReviewResult, view engine.View) (title, summary, conclusion string) {
	rep := result.Report
	coverage := count(view.Reviewed, "file")
	if view.Changed > 0 {
		coverage = fmt.Sprintf("%d of %s", view.Reviewed, count(view.Changed, "file"))
	}
	switch rep.Outcome {
	case report.Failed:
		return "Review failed", safe("The review could not be completed: "+rep.Reason, 1000), "failure"
	case report.Cancelled:
		// GitHub's own value for a run stopped before it concluded. `neutral` would say
		// the review ran and took no position; a cancelled one took none because it
		// never finished, and the check should read that way.
		return "Cancelled", "The review was cancelled.", "cancelled"
	}
	conclusion = "neutral"
	if len(view.Findings) == 0 {
		title = "No issues"
		summary = fmt.Sprintf("No issues found in %s. This is not proof the change is correct.", coverage)
		if rep.Outcome == report.Completed {
			conclusion = "success"
		}
	} else {
		var rated []string
		for _, severity := range []report.Severity{report.P0, report.P1, report.P2} {
			if n := view.Count(severity); n > 0 {
				rated = append(rated, fmt.Sprintf("%d %s", n, severity))
			}
		}
		title = count(len(view.Findings), "issue")
		if len(rated) > 0 {
			title += " (" + strings.Join(rated, ", ") + ")"
		}
		summary = fmt.Sprintf("%s found in %s; see the review comments.", count(len(view.Findings), "issue"), coverage)
	}
	title += " · " + coverage + " reviewed"
	if rep.Outcome == report.Partial {
		title = "Partial review · " + title
		summary = safe("This review is partial: "+rep.Reason, 1000) + "\n\n" + summary
	}
	return title, summary, conclusion
}
