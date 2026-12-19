package review

import (
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/arocomputer/diffuse/src/cli/term"
	"github.com/arocomputer/diffuse/src/engine"
	"github.com/arocomputer/diffuse/src/engine/capture"
	"github.com/arocomputer/diffuse/src/engine/report"
	"github.com/arocomputer/diffuse/src/publish/github"
)

func writeReview(out io.Writer, format string, view reviewView, result engine.ReviewResult) error {
	switch format {
	case "markdown":
		_, err := fmt.Fprintln(out, github.Markdown(result, view.All))
		return err
	case "json":
		encoder := json.NewEncoder(out)
		if view.ID == "" {
			encoder.SetIndent("", "  ")
		}
		return encoder.Encode(struct {
			engine.ReviewResult
			ReviewID string `json:"review_id,omitempty"`
		}{result, view.ID})
	default:
		t := term.New(out)
		return renderReview(out, t, renderWidth(t.Width()), view, result)
	}
}

func printScope(stderr io.Writer, prepared *engine.Prepared, request report.Request) {
	for _, excluded := range prepared.Exclusions() {
		fmt.Fprintf(stderr, "Excluded %s (%s)\n", term.Text(excluded.Path), term.Text(excluded.Reason))
	}
	printGuidance(stderr, prepared, request, "")
}

func printDryRun(out io.Writer, prepared *engine.Prepared, where, format string, working bool) int {
	request := prepared.Request()
	if format == "json" {
		encoder := json.NewEncoder(out)
		encoder.SetIndent("", "  ")
		if encoder.Encode(struct {
			Destination string              `json:"destination"`
			Request     report.Request      `json:"request"`
			Exclusions  []capture.Exclusion `json:"exclusions"`
		}{where, request, prepared.Exclusions()}) != nil {
			return 3
		}
		return 0
	}
	var text strings.Builder
	if dest := term.New(out); dest.Interactive() {
		t := term.With(&text, true, dest.Colored())
		t.Header("Preview")
		width := renderWidth(dest.Width())
		text.WriteString(wrap(where, width, "  ") + "\n")
		target := fmt.Sprintf("%.12s", request.Identity.HeadSHA)
		if working {
			target = "Working tree"
		}
		t.Say("%s", t.Dim(fmt.Sprintf("%.12s → %s", request.Identity.BaseSHA, target)))
		t.Blank()
		excluded := make(map[string]bool, len(request.ExcludedFiles))
		for _, path := range request.ExcludedFiles {
			excluded[path] = true
		}
		t.Say("%s  %s", t.Bold(plural(len(request.ChangedFiles)-len(excluded), "file")), t.Dim(plural(len(request.Lines), "commentable line")))
		for _, path := range request.ChangedFiles {
			if !excluded[path] {
				for _, line := range term.Hardwrap(term.Text(path), width-4) {
					t.Say("  %s", line)
				}
			}
		}
		for _, e := range prepared.Exclusions() {
			t.Warn("Withheld", term.Text(e.Path)+" · "+term.Text(e.Reason))
		}
		t.Blank()
		printGuidance(&text, prepared, request, " (from the base revision)")
		t.Say("%s", t.Dim("Dry run · nothing sent"))
	} else {
		fmt.Fprintf(&text, "Would review %d changed file(s) with %d commentable line(s).\n", len(request.ChangedFiles), len(request.Lines))
		fmt.Fprintf(&text, "Base %.12s, head %.12s.\nDestination: %s\n", request.Identity.BaseSHA, request.Identity.HeadSHA, term.Text(where))
		for _, name := range request.ChangedFiles {
			fmt.Fprintf(&text, "  %s\n", term.Text(name))
		}
		for _, excluded := range prepared.Exclusions() {
			fmt.Fprintf(&text, "Withheld: %s (%s)\n", term.Text(excluded.Path), term.Text(excluded.Reason))
		}
		printGuidance(&text, prepared, request, " (from the base revision)")
	}
	if _, err := io.WriteString(out, text.String()); err != nil {
		return 3
	}
	return 0
}

func firstLine(text string, limit int) string {
	if line, _, found := strings.Cut(text, "\n"); found {
		text = line + "…"
	}
	if len(text) > limit {
		text = strings.ToValidUTF8(text[:limit], "") + "…"
	}
	return text
}

func printGuidance(w io.Writer, prepared *engine.Prepared, request report.Request, suffix string) {
	if request.Instructions != "" {
		fmt.Fprintf(w, "Instructions: %s\n", term.Text(firstLine(request.Instructions, 200)))
	}
	if len(request.Reported) > 0 {
		fmt.Fprintf(w, "Previously reported: %d finding(s)\n", len(request.Reported))
	}
	if request.Site != "" {
		fmt.Fprintf(w, "Optional browser: %s (recorded, isolated test data only)\n", term.Text(request.Site))
	}
	if request.VideoBase != "" {
		fmt.Fprintf(w, "Recording links: %s (no upload)\n", term.Text(request.VideoBase))
	}
	if request.Verify {
		fmt.Fprintln(w, "Verification: separate model pass for findings")
	}
	if request.LocalRules != "" {
		fmt.Fprintf(w, "Personal guidance: %s in Diffuse home\n", request.PersonalPath)
	}
	if len(request.Feedback) > 0 {
		fmt.Fprintf(w, "Local feedback: %d decision(s)\n", len(request.Feedback))
	}
	if suffix != "" {
		for _, ref := range request.ContextFiles {
			fmt.Fprintf(w, "Context: %s\n", term.Text(ref.Path))
		}
		if request.CodeMode {
			fmt.Fprintln(w, "Experimental code mode enabled")
		}
	}
	for _, link := range request.Links {
		if link.Reason != "" {
			fmt.Fprintf(w, "Linked repository: %s (%s, review will be partial)\n", term.Text(link.Repository), link.Reason)
		} else if suffix != "" {
			fmt.Fprintf(w, "Linked repository: %s @ %.12s\n", term.Text(link.Repository), link.Head)
		}
	}
	guidePath := cmp.Or(request.GuidancePath, capture.GuidancePath)
	if request.Guidance != "" {
		fmt.Fprintf(w, "Guidance: %s%s\n", guidePath, suffix)
	}
	if why := prepared.GuidanceIgnored(); why != "" {
		fmt.Fprintf(w, "Guidance ignored: %s in the base revision is not used because %s\n", guidePath, why)
	}
	for _, guide := range request.ScopedGuidance {
		fmt.Fprintf(w, "Guidance: %s/%s%s\n", term.Text(guide.Directory), cmp.Or(guide.Path, capture.GuidancePath), suffix)
	}
	for _, skip := range prepared.SkippedGuides() {
		fmt.Fprintf(w, "Guidance ignored: %s (%s)\n", term.Text(skip.Path), skip.Reason)
	}
}
