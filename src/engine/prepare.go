// Package engine coordinates shared review preparation independently of a CLI or server.
package engine

import (
	"context"

	"github.com/arocomputer/diffuse/src/core"
	"github.com/arocomputer/diffuse/src/workspace"
)

// Preparation selects local input, operator disclosure rules and artifact parent.
type Preparation struct {
	Capture    workspace.Options
	Disclosure workspace.Policy
	Parent     string
}

// Prepared owns frozen admitted context and its private materialized artifact.
// Do not use it concurrently with Close or an untrusted writer.
type Prepared struct {
	snapshot   workspace.Snapshot
	exclusions []workspace.Exclusion
	artifact   *workspace.Materialized
}

// Prepare captures, filters and materializes source without invoking any agent.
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
	artifact, err := workspace.Materialize(options.Parent, admitted)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		artifact.Close()
		return nil, err
	}
	return &Prepared{snapshot: admitted, exclusions: exclusions, artifact: artifact}, nil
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

// Directory identifies admitted base/head source only, not the original checkout.
func (p *Prepared) Directory() string { return p.artifact.Directory() }

// Validate checks artifact integrity before accepting a report against pinned input.
func (p *Prepared) Validate(report core.ReviewReport) error {
	if err := p.artifact.Verify(p.snapshot); err != nil {
		return err
	}
	return core.ValidateReport(p.snapshot.Request, report)
}

// Close releases the private artifact after execution or cancellation.
func (p *Prepared) Close() error { return p.artifact.Close() }
