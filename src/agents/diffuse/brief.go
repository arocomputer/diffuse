package diffuse

import (
	"fmt"

	"github.com/arocomputer/diffuse/src/engine/capture"
	"github.com/arocomputer/diffuse/src/engine/report"
)

// The first message: everything the model is told about the change before it picks up
// a tool. The diff comes first so the removed code is in view, bounded by maxDiffBytes;
// the commentable lines are given as ranges per path, since the diff holds their text,
// and the session still validates every report against the full request.Lines.

// maxDiffBytes bounds the diff in the first message; the diffs that do not fit, whole
// files in path order, are named in diff_truncated instead.
const maxDiffBytes = 256 << 10

// brief is the first message's JSON.
type brief struct {
	Request       briefRequest        `json:"request"`
	Commentable   []commentable       `json:"commentable"`
	Diff          string              `json:"diff"`
	DiffTruncated []string            `json:"diff_truncated,omitempty"`
	Files         []capture.Entry     `json:"files"`
	Exclusions    []capture.Exclusion `json:"exclusions"`
}

// briefRequest is the request without its lines: the changed and withheld files, then
// the operator's instructions, the repository's guidance and the findings already
// reported on the pull request, in that order.
type briefRequest struct {
	ChangedFiles  []string `json:"changed_files"`
	ExcludedFiles []string `json:"excluded_files,omitempty"`
	Instructions  string   `json:"instructions,omitempty"`
	Guidance      string   `json:"guidance,omitempty"`
	Reported      []string `json:"already_reported,omitempty"`
	Candidates    []string `json:"candidates,omitempty"`
}

// commentable names the added lines of one path a report may anchor on, as ranges
// ("10-14") and single lines ("30").
type commentable struct {
	Path  string   `json:"path"`
	Added []string `json:"added"`
}

// newBrief assembles the first message from the admitted change.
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

// ranges compresses the commentable lines into runs per path, in the order given:
// consecutive line numbers of one path become "first-last", a lone one its number.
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
