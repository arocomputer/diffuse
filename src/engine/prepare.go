// Package engine owns the review pipeline around the reviewer: capturing a change from
// Git (capture_*.go), withholding what must not leave the machine, pinning the change's
// identity, running an Investigator, and the report contract (report.go, validate.go)
// that every renderer and publisher reads. It must not import another Diffuse package,
// touch the user's index or run repository hooks, and its report types and validation
// do no I/O.
package engine

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"
)

// Preparation selects local input and operator disclosure rules.
type Preparation struct {
	Capture    Options
	Disclosure Policy
	// Instructions is optional operator guidance, at most MaxInstructions bytes.
	Instructions string
}

// MaxInstructions bounds operator guidance so it cannot crowd out the change.
const MaxInstructions = 4000

// Prepared owns frozen admitted context held in memory; it holds no files.
type Prepared struct {
	snapshot   Snapshot
	exclusions []Exclusion
}

// Prepare captures and filters source without invoking any agent.
// Both local and future server workflows must pass through this boundary.
func Prepare(ctx context.Context, directory string, options Preparation) (*Prepared, error) {
	if len(options.Instructions) > MaxInstructions || strings.ContainsRune(options.Instructions, 0) || !utf8.ValidString(options.Instructions) {
		return nil, fmt.Errorf("instructions must be valid text of at most %d bytes", MaxInstructions)
	}
	captured, err := Capture(ctx, directory, options.Capture)
	if err != nil {
		return nil, err
	}
	admitted, exclusions, err := Disclose(captured, options.Disclosure)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	admitted.Request.Instructions = options.Instructions
	return &Prepared{snapshot: admitted, exclusions: exclusions}, nil
}

// Request returns an owned copy of trusted coverage and admitted diff anchors.
func (p *Prepared) Request() ReviewRequest {
	r := p.snapshot.Request
	r.ChangedFiles = append([]string(nil), r.ChangedFiles...)
	r.ExcludedFiles = append([]string(nil), r.ExcludedFiles...)
	r.Lines = append([]ChangedLine(nil), r.Lines...)
	return r
}

// Source returns a fresh, owned read-only view of the admitted bytes.
func (p *Prepared) Source() *Source { return NewSource(p.snapshot) }

// Exclusions returns an owned copy of all withheld context paths and reasons.
func (p *Prepared) Exclusions() []Exclusion {
	return append([]Exclusion(nil), p.exclusions...)
}

// Validate checks a report against the pinned identity, evidence and coverage.
func (p *Prepared) Validate(report ReviewReport) error {
	return ValidateReport(p.snapshot.Request, report)
}
