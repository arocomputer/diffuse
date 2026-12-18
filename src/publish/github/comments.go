// The review that carries new findings: one inline comment per finding, or every
// finding folded into the review body when GitHub rejects a line; and the reading of
// those back, so a later run can tell the reviewer what was already reported.

package github

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strconv"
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
		side := "RIGHT"
		if finding.Removed {
			side = "LEFT"
		}
		comments = append(comments, comment{Path: finding.Path, Line: finding.Line, Side: side, Body: renderFinding(finding, maxFindingBytes)})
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
			fmt.Fprintf(&body, "\n\n---\n`%s:%d`%s\n\n%s", safe(finding.Path, 300), finding.Line, finding.SideLabel(), renderFinding(finding, limit))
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
	return fmt.Sprintf("%s\n\n%s\n\n<!-- diffuse:finding:%s -->", findingTitle(finding), safe(finding.Body, bodyLimit), report.Fingerprint(finding))
}

// findingTitle is shared by standalone reports and inline comments.
func findingTitle(finding report.Finding) string {
	title := "**" + prose(firstLine(finding.Title)) + "**"
	if label := severityLabel(finding.Severity); label != "" {
		return label + " · " + title
	}
	return title
}

// severityLabel is the Markdown badge for a severity: text and an emoji, never an image.
func severityLabel(severity report.Severity) string {
	return map[report.Severity]string{report.P0: "🔴 **P0**", report.P1: "🟠 **P1**", report.P2: "🟡 **P2**"}[severity]
}

// Posted is a finding already on the pull request, as the publisher's own bot wrote it:
// where it was anchored and its title as posted.
type Posted struct {
	Removed bool
	Path    string
	Line    int
	Title   string
}

// foldedLocation opens one finding in a folded review body: its `path:line` line.
var foldedLocation = regexp.MustCompile("^`(.+):([0-9]+)`( \\(base\\))?$")

// Reported lists the findings the publisher's own bot already posted on the pull
// request, newest first by the time the comment or review was posted, inline and
// folded merged together (the findings of one folded body keep its order): the inline
// comments carrying a finding marker and the findings folded into its review bodies.
// It reads only; `review --publish` gives the list to the reviewer so it can
// reassess them without posting duplicates, with the fingerprint check at publish time as the safety net.
// The listing limits of list apply.
func Reported(ctx context.Context, t Target) ([]Posted, error) {
	if t.BotLogin == "" {
		t.BotLogin = DefaultBotLogin
	}
	c := &client{target: t, http: newHTTP()}
	type dated struct {
		at string
		Posted
	}
	var all []dated
	comments, err := c.list(ctx, fmt.Sprintf("/repos/%s/pulls/%d/comments", t.Repo, t.Number))
	if err != nil {
		return nil, err
	}
	for _, it := range comments {
		if c.own(it) && findingMarker.MatchString(it.Body) && it.Path != "" {
			line := it.Line
			if line == 0 {
				line = it.OriginalLine
			}
			all = append(all, dated{it.CreatedAt, Posted{Removed: it.Side == "LEFT", Path: it.Path, Line: line, Title: postedTitle(it.Body)}})
		}
	}
	reviews, err := c.list(ctx, fmt.Sprintf("/repos/%s/pulls/%d/reviews", t.Repo, t.Number))
	if err != nil {
		return nil, err
	}
	for _, it := range reviews {
		if c.own(it) {
			for _, p := range folded(it.Body) {
				all = append(all, dated{it.SubmittedAt, p})
			}
		}
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].at > all[j].at })
	posted := make([]Posted, len(all))
	for i, d := range all {
		posted[i] = d.Posted
	}
	return posted, nil
}

// postedTitle reads a finding's title back from the first line renderFinding wrote:
// the badge and separator before it, and the bold marks around it, are dropped.
func postedTitle(body string) string {
	title := firstLine(body)
	if _, rest, found := strings.Cut(title, "** · "); found {
		title = rest
	}
	return strings.TrimSpace(strings.Trim(title, "*"))
}

// folded reads the findings back from a review body foldFindings wrote: each opens
// with its `path:line` line after a rule, then its rendered finding. A body without a
// finding marker, such as the one-line body of an inline review, yields nothing.
func folded(body string) []Posted {
	if !findingMarker.MatchString(body) {
		return nil
	}
	var out []Posted
	for _, segment := range strings.Split(body, "\n\n---\n")[1:] {
		location, rest, found := strings.Cut(segment, "\n\n")
		match := foldedLocation.FindStringSubmatch(location)
		if !found || match == nil || !findingMarker.MatchString(rest) {
			continue
		}
		line, _ := strconv.Atoi(match[2])
		out = append(out, Posted{Removed: match[3] != "", Path: match[1], Line: line, Title: postedTitle(rest)})
	}
	return out
}
