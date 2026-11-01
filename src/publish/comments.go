// The review that carries new findings: one inline comment per finding, or every
// finding folded into the review body when GitHub rejects a line.

package publish

import (
	"fmt"
	"strings"

	"github.com/arocomputer/diffuse/src/engine/report"
)

type comment struct {
	Path string `json:"path"`
	Line int    `json:"line"`
	Side string `json:"side"`
	Body string `json:"body"`
}

// renderReview builds the review that carries new findings: a one-line body and an
// inline comment per finding, or, when inBody is set, the findings folded into the
// body for the fallback path. Each finding ends with its hidden fingerprint marker.
func renderReview(findings []report.Finding, inBody bool) (string, []comment) {
	if inBody {
		return foldFindings(findings), nil
	}
	var comments []comment
	for _, finding := range findings {
		comments = append(comments, comment{Path: finding.Path, Line: finding.Line, Side: "RIGHT", Body: renderFinding(finding, maxFindingBytes)})
	}
	return count(len(findings), "new issue") + ".", comments
}

// foldFindings is the fallback review body with every finding in it. When the body
// would pass GitHub's limit it shortens each finding's explanation evenly, never a
// title, location or marker, so every fingerprint survives and a later run still sees
// the finding as posted. Only a run with well over a hundred new findings cannot fit
// even then; GitHub then rejects the body and publication fails openly.
func foldFindings(findings []report.Finding) string {
	fold := func(limit int) string {
		var body strings.Builder
		body.WriteString(count(len(findings), "new issue") + ".")
		for _, finding := range findings {
			fmt.Fprintf(&body, "\n\n---\n`%s:%d`\n\n%s", safe(finding.Path, 300), finding.Line, renderFinding(finding, limit))
		}
		return body.String()
	}
	body := fold(maxFindingBytes)
	if len(body) <= maxBodyBytes {
		return body
	}
	// Share what the fixed parts leave evenly, then back off for the bytes that
	// neutralizing the text adds.
	limit := max((maxBodyBytes-len(fold(0)))/len(findings), 0)
	for body = fold(limit); len(body) > maxBodyBytes && limit > 0; body = fold(limit) {
		limit = limit * 3 / 4
	}
	return body
}

// renderFinding is one inline comment: the severity label and title, the body cut at
// bodyLimit bytes, then the hidden fingerprint marker that a later run looks for.
func renderFinding(finding report.Finding, bodyLimit int) string {
	title := safe(firstLine(finding.Title), 200)
	if finding.Severity != "" {
		title = severityLabel(finding.Severity) + " · " + title
	} else {
		title = "**" + title + "**"
	}
	return fmt.Sprintf("%s\n\n%s\n\n<!-- diffuse:finding:%s -->", title, safe(finding.Body, bodyLimit), report.Fingerprint(finding))
}

// severityLabel is the Markdown badge for a severity: text and an emoji, never an image.
func severityLabel(severity report.Severity) string {
	return map[report.Severity]string{report.P0: "🔴 **P0**", report.P1: "🟠 **P1**", report.P2: "🟡 **P2**"}[severity]
}
