// Package engine coordinates shared review preparation independently of a CLI or server.
package engine

import (
	"context"

	"github.com/arocomputer/diffuse/src/core"
	"github.com/arocomputer/diffuse/src/workspace"
)

// Preparation selects local input and operator disclosure rules.
type Preparation struct {
	Capture    workspace.Options
	Disclosure workspace.Policy
}

// Prepared owns frozen admitted context held in memory; it holds no files.
type Prepared struct {
	snapshot   workspace.Snapshot
	exclusions []workspace.Exclusion
}

// Prepare captures and filters source without invoking any agent.
// Both local and future server workflows must pass through this boundary.
func Prepare(ctx context.Context, directory string, options Preparation) (*Prepared, error) {
	captured, err := workspace.Capture(ctx, directory, options.Capture)
	if err != nil {
		return nil, err
	}
	admitted, exclusions, err := workspace.Disclose(captured, options.Disclosure)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return &Prepared{snapshot: admitted, exclusions: exclusions}, nil
}

// Request returns an owned copy of trusted coverage and admitted diff anchors.
func (p *Prepared) Request() core.ReviewRequest {
	r := p.snapshot.Request
	r.ChangedFiles = append([]string(nil), r.ChangedFiles...)
	r.ExcludedFiles = append([]string(nil), r.ExcludedFiles...)
	r.Lines = append([]core.ChangedLine(nil), r.Lines...)
	return r
}

// Exclusions returns an owned copy of all withheld context paths and reasons.
func (p *Prepared) Exclusions() []workspace.Exclusion {
	return append([]workspace.Exclusion(nil), p.exclusions...)
}

// Validate checks a report against the pinned identity, evidence and coverage.
func (p *Prepared) Validate(report core.ReviewReport) error {
	return core.ValidateReport(p.snapshot.Request, report)
}
