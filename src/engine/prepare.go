// Package engine prepares a captured change, runs a review and validates the result.
package engine

import (
	"context"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/arocomputer/diffuse/src/engine/capture"
	"github.com/arocomputer/diffuse/src/engine/report"
)

// PriorFinding pairs an untrusted description with its original path for disclosure.
type PriorFinding struct {
	Path string
	Text string
}

type Preparation struct {
	Capture         capture.Options
	Disclosure      capture.Policy
	Instructions    string
	LocalRules      string
	PersonalPath    string
	CodeMode        bool
	Feedback        []report.Feedback
	Site, VideoBase string
	Verify          bool
	Reported        []PriorFinding
}

// MaxInstructions and MaxReported bound operator guidance and prior findings in bytes.
const (
	MaxInstructions = 4000
	MaxReported     = 4 << 10
)

// Prepared holds the admitted snapshot and exclusions for one review.
type Prepared struct {
	snapshot   capture.Snapshot
	exclusions []capture.Exclusion
}

// Prepare captures the change and applies disclosure policy before any provider call.
func Prepare(ctx context.Context, directory string, options Preparation) (*Prepared, error) {
	if len(options.Instructions) > MaxInstructions || strings.ContainsRune(options.Instructions, 0) || !utf8.ValidString(options.Instructions) {
		return nil, fmt.Errorf("instructions must be valid text of at most %d bytes", MaxInstructions)
	}
	if err := report.CheckSite(options.Site, options.VideoBase); err != nil {
		return nil, err
	}
	if err := capture.CheckGuidance(options.LocalRules); err != nil {
		return nil, err
	}
	size := 0
	for _, entry := range options.Reported {
		size += len(entry.Text)
		if size > MaxReported || !utf8.ValidString(entry.Text) || strings.ContainsFunc(entry.Text, unicode.IsControl) {
			return nil, fmt.Errorf("the already-reported list must be valid text without control characters, at most %d bytes", MaxReported)
		}
	}
	captured, err := capture.Capture(ctx, directory, options.Capture)
	if err != nil {
		return nil, err
	}
	admitted, exclusions, err := capture.Disclose(captured, options.Disclosure)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	admitted.Request.CodeMode = options.CodeMode
	admitted.Request.PersonalPath = options.PersonalPath
	admitted.Request.LocalRules = strings.TrimSpace(options.LocalRules)
	admitted.Request.Site, admitted.Request.VideoBase = options.Site, options.VideoBase
	admitted.Request.Verify = options.Verify
	remaining := MaxInstructions
	for _, note := range options.Feedback {
		if !note.Valid() || capture.CheckGuidance(note.Reason) != nil {
			return nil, fmt.Errorf("invalid local feedback")
		}
		if _, ok := admitted.Diffs[note.Path]; !ok {
			continue
		}
		remaining -= len(note.Path) + len(note.Reason)
		if remaining < 0 {
			break
		}
		admitted.Request.Feedback = append(admitted.Request.Feedback, note)
	}
	admitted.Request.Instructions = strings.TrimSpace(options.Instructions)
	for _, entry := range options.Reported {
		_, head := admitted.Files[entry.Path]
		_, base := admitted.BaseFiles[entry.Path]
		if head || base {
			admitted.Request.Reported = append(admitted.Request.Reported, entry.Text)
		}
	}
	return &Prepared{snapshot: admitted, exclusions: exclusions}, nil
}

// Request returns an owned copy of trusted coverage and admitted diff anchors.
func (p *Prepared) Request() report.Request {
	r := p.snapshot.Request
	r.ChangedFiles = append([]string(nil), r.ChangedFiles...)
	r.ExcludedFiles = append([]string(nil), r.ExcludedFiles...)
	r.AgentFiles = append([]string(nil), r.AgentFiles...)
	r.Lines = append([]report.ChangedLine(nil), r.Lines...)
	r.ScopedGuidance = append([]report.DirectoryGuide(nil), r.ScopedGuidance...)
	r.Feedback = append([]report.Feedback(nil), r.Feedback...)
	r.ContextFiles = append([]report.ContextFile(nil), r.ContextFiles...)
	r.Repositories = append([]string(nil), r.Repositories...)
	r.Links = append([]report.Link(nil), r.Links...)
	r.Reported = append([]string(nil), r.Reported...)
	return r
}

// Source returns a fresh, owned read-only view of the admitted bytes.
func (p *Prepared) Source() *capture.Source { return capture.NewSource(p.snapshot) }

// Exclusions returns an owned copy of all withheld context paths and reasons.
func (p *Prepared) Exclusions() []capture.Exclusion {
	return append([]capture.Exclusion(nil), p.exclusions...)
}

// GuidanceIgnored says why the base revision's capture.GuidancePath was present but
// not used, or is empty when it was used or absent.
func (p *Prepared) GuidanceIgnored() string { return p.snapshot.GuidanceIgnored }

func (p *Prepared) SkippedGuides() []capture.Exclusion {
	return append([]capture.Exclusion(nil), p.snapshot.SkippedGuides...)
}

// Validate checks a report against the pinned identity, evidence and coverage.
func (p *Prepared) Validate(rep report.Report) error {
	if err := report.Validate(p.snapshot.Request, rep); err != nil {
		return err
	}
	for _, check := range rep.Rechecks {
		if check.Status == "unverified" {
			continue
		}
		line, ok := p.snapshot.Files[check.Path].Line(check.Line)
		if !ok || line != check.Evidence {
			return fmt.Errorf("recheck does not quote admitted head")
		}
	}
	for _, finding := range rep.Findings {
		ref := finding.Support
		if ref == (report.Citation{}) {
			continue
		}
		if !p.snapshot.Files[ref.Path].CallerLine(ref.Path, ref.Line) {
			return fmt.Errorf("supporting line is absent or lacks caller code on admitted head")
		}
	}
	return nil
}

// Link resolves the requested trees only after both model destinations are known.
func (p *Prepared) Link(ctx context.Context, approved map[string]string) error {
	return p.snapshot.Link(ctx, approved)
}
