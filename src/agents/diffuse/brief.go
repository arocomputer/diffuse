package diffuse

import (
	"fmt"

	"github.com/arocomputer/diffuse/src/engine/capture"
	"github.com/arocomputer/diffuse/src/engine/report"
)

// Omitted diffs are listed by path in diff_truncated.
const maxDiffBytes = 256 << 10

type brief struct {
	Request       briefRequest        `json:"request"`
	Commentable   []commentable       `json:"commentable"`
	Diff          string              `json:"diff"`
	DiffTruncated []string            `json:"diff_truncated,omitempty"`
	Files         []capture.Entry     `json:"files"`
	Exclusions    []capture.Exclusion `json:"exclusions"`
}

type briefRequest struct {
	ChangedFiles  []string `json:"changed_files"`
	ExcludedFiles []string `json:"excluded_files,omitempty"`
	Instructions  string   `json:"instructions,omitempty"`
	Guidance      string   `json:"guidance,omitempty"`
	Reported      []string `json:"already_reported,omitempty"`
	Candidates    []string `json:"candidates,omitempty"`
}

type commentable struct {
	Path  string   `json:"path"`
	Added []string `json:"added"`
}

func newBrief(request report.Request, source *capture.Source, exclusions []capture.Exclusion) brief {
	diff, truncated := source.Diff(maxDiffBytes)
	return brief{
		Request:       briefRequest{ChangedFiles: request.ChangedFiles, ExcludedFiles: request.ExcludedFiles, Instructions: request.Instructions, Guidance: request.Guidance, Reported: request.Reported, Candidates: request.Candidates},
		Commentable:   ranges(request.Lines),
		Diff:          diff,
		DiffTruncated: truncated,
		Files:         source.Manifest(),
		Exclusions:    exclusions,
	}
}

// ranges groups adjacent added lines for the prompt. Report validation uses the original lines.
func ranges(lines []report.ChangedLine) []commentable {
	out := []commentable{}
	first, last := 0, 0
	flush := func() {
		if first == 0 {
			return
		}
		run := fmt.Sprint(first)
		if last > first {
			run = fmt.Sprintf("%d-%d", first, last)
		}
		out[len(out)-1].Added = append(out[len(out)-1].Added, run)
		first, last = 0, 0
	}
	for _, line := range lines {
		if len(out) == 0 || out[len(out)-1].Path != line.Path {
			flush()
			out = append(out, commentable{Path: line.Path, Added: []string{}})
		}
		if first != 0 && line.Line == last+1 {
			last = line.Line
			continue
		}
		flush()
		first, last = line.Line, line.Line
	}
	flush()
	return out
}
