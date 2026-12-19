package engine

import (
	"fmt"
	"sort"
	"strings"

	"github.com/arocomputer/diffuse/src/engine/capture"
	"github.com/arocomputer/diffuse/src/engine/report"
)

// View orders findings and measures coverage against the captured change.
type View struct {
	// Findings ordered by severity (P0, P1, P2, unrated), then path and line.
	Findings []report.Finding
	// Reviewed counts fully inspected files. Partial counts files inspected in part.
	Reviewed, Partial, Changed int
	// Withheld includes all exclusions for records predating changed_files.
	Withheld     []capture.Exclusion
	Verification string
	Assessment   string
	Issues       string
	Files        []FileSummary
}

// FileSummary counts new and still-open issues at their current locations.
type FileSummary struct {
	Path   string
	Issues int
}

func NewView(result ReviewResult) View {
	view := View{Findings: append([]report.Finding(nil), result.Report.Findings...), Reviewed: len(result.Report.ReviewedFiles), Partial: len(result.Report.PartialFiles), Changed: len(result.ChangedFiles)}
	sort.SliceStable(view.Findings, func(i, j int) bool {
		a, b := view.Findings[i], view.Findings[j]
		if a.Severity.Rank() != b.Severity.Rank() {
			return a.Severity.Rank() < b.Severity.Rank()
		}
		if a.Path != b.Path {
			return a.Path < b.Path
		}
		return a.Line < b.Line
	})
	rep := result.Report
	if n := rep.IssueCount(); n > 0 {
		view.Issues = count(n, "issue")
		var rated []string
		for _, severity := range []report.Severity{report.P0, report.P1, report.P2} {
			if n := view.Count(severity); n > 0 {
				rated = append(rated, fmt.Sprintf("%d %s", n, severity))
			}
		}
		if len(rated) > 0 {
			view.Issues += " (" + strings.Join(rated, ", ") + ")"
		}
	}
	switch rep.Outcome {
	case report.Completed:
		view.Assessment = "No findings recorded"
		if view.Issues != "" {
			view.Assessment = "Changes recommended"
		} else if n := len(rep.Rechecks); n > 0 {
			view.Assessment = "All " + count(n, "finding") + " resolved"
			if n == 1 {
				view.Assessment = "Finding resolved"
			}
		}
	case report.Partial:
		view.Assessment = "Partial review"
	case report.Failed, report.Cancelled:
		view.Assessment = "Review " + string(rep.Outcome)
	}
	index := map[string]int{}
	add := func(path string) {
		i, ok := index[path]
		if !ok {
			i = len(view.Files)
			index[path] = i
			view.Files = append(view.Files, FileSummary{Path: path})
		}
		view.Files[i].Issues++
	}
	for _, f := range view.Findings {
		add(f.Path)
	}
	for _, c := range rep.Rechecks {
		if c.Open() {
			add(c.Path)
		}
	}
	changed := map[string]bool{}
	for _, file := range result.ChangedFiles {
		changed[file] = true
	}
	for _, exclusion := range result.Exclusions {
		if result.ChangedFiles == nil || changed[exclusion.Path] {
			view.Withheld = append(view.Withheld, exclusion)
		}
	}
	if v := result.Verification; v != nil {
		view.Verification = fmt.Sprintf("%s, %d unconfirmed", count(len(view.Findings), "finding"), len(v.Unconfirmed))
		if v.Failed != "" {
			view.Verification = "not verified: " + v.Failed
		}
	}
	return view
}

func count(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// Coverage labels partial files consistently in the CLI, PR summary and check.
func (v View) Coverage() string {
	seen := v.Reviewed + v.Partial
	text := count(seen, "file")
	if v.Changed > 0 {
		text = fmt.Sprintf("%d of %s", seen, count(v.Changed, "file"))
	}
	if v.Partial > 0 {
		text += fmt.Sprintf(" (%d partial)", v.Partial)
	}
	return text
}

// Count reports how many findings carry severity s; the empty severity counts unrated ones.
func (v View) Count(s report.Severity) int {
	n := 0
	for _, finding := range v.Findings {
		if finding.Severity == s {
			n++
		}
	}
	return n
}
