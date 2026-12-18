package harness

import (
	_ "embed"
	"fmt"

	"github.com/arocomputer/diffuse/src/engine/capture"
	"github.com/arocomputer/diffuse/src/engine/report"
)

//go:embed brief.md
var instructions string

const maxDiffBytes = 32 << 10

type brief struct {
	Request     briefRequest    `json:"request"`
	Commentable []commentable   `json:"commentable"`
	Files       []capture.Entry `json:"files"`
}

type briefRequest struct {
	ChangedFiles   []string                `json:"changed_files"`
	Withheld       int                     `json:"withheld_changes,omitempty"`
	Instructions   string                  `json:"instructions,omitempty"`
	Guidance       string                  `json:"guidance,omitempty"`
	ScopedGuidance []report.DirectoryGuide `json:"scoped_guidance,omitempty"`
	LocalRules     string                  `json:"local_rules,omitempty"`
	Feedback       []report.Feedback       `json:"feedback,omitempty"`
	Reported       []string                `json:"already_reported,omitempty"`
}

type commentable struct {
	Path    string   `json:"path"`
	Added   []string `json:"added,omitempty"`
	Removed []string `json:"removed,omitempty"`
}

func newBrief(request report.Request, source *capture.Source, admitted []string) (brief, []string) {
	var contextFiles []string
	b := brief{
		Request: briefRequest{
			ChangedFiles: admitted, Withheld: len(request.ExcludedFiles),
			Instructions: request.Instructions, Guidance: request.Guidance,
			LocalRules: request.LocalRules, Feedback: request.Feedback,
			ScopedGuidance: request.ScopedGuidance, Reported: request.Reported,
		},
		Commentable: ranges(request.Lines),
	}
	changed := make(map[string]bool, len(admitted))
	for _, path := range admitted {
		changed[path] = true
	}
	for _, entry := range source.Manifest() {
		if changed[entry.Path] {
			b.Files = append(b.Files, entry)
		} else if entry.Side == "head" && entry.Text {
			contextFiles = append(contextFiles, entry.Path)
		}
	}
	return b, contextFiles
}

func ranges(lines []report.ChangedLine) []commentable {
	out := []commentable{}
	var removed bool
	first, last := 0, 0
	flush := func() {
		if first == 0 {
			return
		}
		run := fmt.Sprint(first)
		if last > first {
			run = fmt.Sprintf("%d-%d", first, last)
		}
		entry := &out[len(out)-1]
		if removed {
			entry.Removed = append(entry.Removed, run)
		} else {
			entry.Added = append(entry.Added, run)
		}
		first, last = 0, 0
	}
	for _, line := range lines {
		if len(out) == 0 || out[len(out)-1].Path != line.Path {
			flush()
			out = append(out, commentable{Path: line.Path})
		}
		if first != 0 && line.Removed == removed && line.Line == last+1 {
			last = line.Line
			continue
		}
		flush()
		first, last, removed = line.Line, line.Line, line.Removed
	}
	flush()
	return out
}
