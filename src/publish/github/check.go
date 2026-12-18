package github

import (
	"fmt"
	"strings"

	"github.com/arocomputer/diffuse/src/engine"
	"github.com/arocomputer/diffuse/src/engine/report"
)

// checkOutput reserves success for complete reviews without issues.
func checkOutput(result engine.ReviewResult, view engine.View) (title, summary, conclusion string) {
	rep := result.Report
	coverage := view.Coverage()
	switch rep.Outcome {
	case report.Failed:
		return "Review failed", safe("The review could not be completed: "+rep.Reason, 1000), "failure"
	case report.Cancelled:
		return "Cancelled", "The review was cancelled.", "cancelled"
	}
	conclusion = "neutral"
	if rep.IssueCount() == 0 {
		if rep.Outcome == report.Completed {
			title = "No issues · "
			conclusion = "success"
		}
	} else {
		var rated []string
		for _, severity := range []report.Severity{report.P0, report.P1, report.P2} {
			if n := view.Count(severity); n > 0 {
				rated = append(rated, fmt.Sprintf("%d %s", n, severity))
			}
		}
		title = count(rep.IssueCount(), "issue")
		if len(rated) > 0 {
			title += " (" + strings.Join(rated, ", ") + ")"
		}
		title += " · "
	}
	title += coverage + " reviewed"
	if rep.Outcome == report.Partial {
		title = "Partial review · " + title
	}
	return title, truncate(markdown(result, view, ""), ""), conclusion
}
