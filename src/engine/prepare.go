// Package engine is the review workflow and what renderers read: Prepare captures a
// change (package capture), withholds what must not leave the machine and pins the
// change's identity; Review runs an Investigator over it and accepts its report only
// after package report validates it; View is the one shape every renderer shows. It
// imports only its two subpackages and must not touch the user's index, run repository
// hooks or decide what is true itself.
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

// Preparation selects local input and operator disclosure rules.
type Preparation struct {
	Capture    capture.Options
	Disclosure capture.Policy
	// Instructions is optional operator guidance, at most MaxInstructions bytes.
	Instructions string
	// Reported is what earlier runs already posted on the pull request, one
	// "path:line title" entry each without control characters, at most MaxReported
	// bytes in all. It becomes the request's data field of the same name, apart from
	// the instructions, so the reviewer avoids repeating a finding without ever
	// taking comment text as guidance.
	Reported []string
}

// MaxInstructions bounds operator guidance so it cannot crowd out the change;
// MaxReported bounds the list of findings already on the pull request the same way.
const (
	MaxInstructions = 4000
	MaxReported     = 4 << 10
)

// Prepared owns frozen admitted context held in memory; it holds no files.
type Prepared struct {
	snapshot   capture.Snapshot
	exclusions []capture.Exclusion
}

// Prepare captures and filters source without invoking any agent.
// Both local and future server workflows must pass through this boundary.
func Prepare(ctx context.Context, directory string, options Preparation) (*Prepared, error) {
	if len(options.Instructions) > MaxInstructions || strings.ContainsRune(options.Instructions, 0) || !utf8.ValidString(options.Instructions) {
		return nil, fmt.Errorf("instructions must be valid text of at most %d bytes", MaxInstructions)
	}
	size := 0
	for _, entry := range options.Reported {
		size += len(entry)
		if size > MaxReported || !utf8.ValidString(entry) || strings.ContainsFunc(entry, unicode.IsControl) {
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
	admitted.Request.Instructions = strings.TrimSpace(options.Instructions)
	admitted.Request.Reported = append([]string(nil), options.Reported...)
	return &Prepared{snapshot: admitted, exclusions: exclusions}, nil
}

// Request returns an owned copy of trusted coverage and admitted diff anchors.
func (p *Prepared) Request() report.Request {
	r := p.snapshot.Request
	r.ChangedFiles = append([]string(nil), r.ChangedFiles...)
	r.ExcludedFiles = append([]string(nil), r.ExcludedFiles...)
	r.Lines = append([]report.ChangedLine(nil), r.Lines...)
	r.ScopedGuidance = append([]report.DirectoryGuide(nil), r.ScopedGuidance...)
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

// SkippedGuides lists unusable directory advice for the operator.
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
		if _, ok := p.snapshot.Files[ref.Path].Line(ref.Line); !ok {
			return fmt.Errorf("supporting line is absent from admitted head")
		}
	}
	return nil
}
