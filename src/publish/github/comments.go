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

func inlineComments(findings []report.Finding) []comment {
	var comments []comment
	for _, finding := range findings {
		side := "RIGHT"
		if finding.Removed {
			side = "LEFT"
		}
		comments = append(comments, comment{Path: finding.Path, Line: finding.Line, Side: side, Body: renderFinding(finding, maxFindingBytes)})
	}
	return comments
}

func foldFindings(findings []report.Finding) []string {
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
		return []string{body}
	}
	fixed := len(fold(0))
	if fixed > maxBodyBytes && len(findings) > 1 {
		mid := len(findings) / 2
		return append(foldFindings(findings[:mid]), foldFindings(findings[mid:])...)
	}
	// Escaping mentions and media can expand the text past GitHub's limit.
	limit := max((maxBodyBytes-fixed)/len(findings), 0)
	for body = fold(limit); len(body) > maxBodyBytes && limit > 0; body = fold(limit) {
		limit = limit * 3 / 4
	}
	return []string{body}
}

func recordingLink(f report.Finding) string {
	if link := f.VideoLink(); link != "" {
		return "\n\n[Watch reproduction](" + link + ")"
	}
	return ""
}

func renderFinding(finding report.Finding, bodyLimit int) string {
	return fmt.Sprintf("%s\n\n%s\n\n<!-- diffuse:finding:%s -->", findingTitle(finding), safe(finding.Body, bodyLimit)+recordingLink(finding), report.Fingerprint(finding))
}

func findingTitle(finding report.Finding) string {
	title := "**" + prose(firstLine(finding.Title)) + "**"
	if label := severityLabel(finding.Severity); label != "" {
		return label + " · " + title
	}
	return title
}

func severityLabel(severity report.Severity) string {
	return map[report.Severity]string{report.P0: "🔴 **P0**", report.P1: "🟠 **P1**", report.P2: "🟡 **P2**"}[severity]
}

// Posted identifies a finding previously published by the configured bot.
type Posted struct {
	Removed bool
	Path    string
	Line    int
	Title   string
}

var foldedLocation = regexp.MustCompile("^`(.+):([0-9]+)`( \\(base\\))?$")

// Reported returns the bot's inline and folded findings in reverse posting order.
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

func postedTitle(body string) string {
	title := firstLine(body)
	if _, rest, found := strings.Cut(title, "** · "); found {
		title = rest
	}
	return strings.TrimSpace(strings.Trim(title, "*"))
}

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
