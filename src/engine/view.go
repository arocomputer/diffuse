package engine

import (
	"fmt"
	"sort"

	"github.com/arocomputer/diffuse/src/engine/capture"
	"github.com/arocomputer/diffuse/src/engine/report"
)

// View is the one shape every renderer (terminal, GitHub, JSON consumers) shows of a
// result: findings in display order, counts per severity and coverage measured against
// the captured change. Renderers differ in presentation, never in facts.
type View struct {
	// Findings ordered by severity (P0, P1, P2, unrated), then path and line.
	Findings []report.Finding
	// Reviewed counts fully inspected files. Partial counts other files
	// with some changed lines inspected. Changed includes withheld paths.
	Reviewed, Partial, Changed int
	// Withheld lists changed files kept from the reviewer, with reasons. For a result
	// saved before changed_files existed (nil, not empty) it lists every exclusion,
	// since the two cannot be told apart.
	Withheld []capture.Exclusion
	// Verification summarizes the optional second pass in older saved reviews.
	Verification string
}

// NewView derives the shared view from a result.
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
