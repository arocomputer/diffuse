package github

import (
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
		title = view.Issues + " · "
	}
	title += coverage + " reviewed"
	if rep.Outcome == report.Partial {
		title = "Partial review · " + title
	}
	return title, truncate(markdown(result, view, ""), ""), conclusion
}
