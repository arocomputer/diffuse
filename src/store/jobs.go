package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/arocomputer/diffuse/src/core"
	"github.com/arocomputer/diffuse/src/engine"
	"github.com/arocomputer/diffuse/src/runner"
	"github.com/arocomputer/diffuse/src/workspace"
	"github.com/jackc/pgx/v5"
)

// Submission pins one captured request/profile to an operator-defined review scope.
// ExpectedGeneration is a CAS fence read before capture/upstream freshness checks.
// DedupeKey is scoped idempotency, not permission to change an existing job's input.
type Submission struct {
	Scope              string
	DedupeKey          string
	ExpectedGeneration int64
	Request            core.ReviewRequest
	Profile            runner.Profile
	Exclusions         []workspace.Exclusion
	AttemptLimit       int
}

// Job is history/status, deliberately excluding active lease authority.
type Job struct {
	ID           string                `json:"id"`
	Scope        string                `json:"scope"`
	Generation   int64                 `json:"generation"`
	State        string                `json:"state"`
	Superseded   bool                  `json:"superseded"`
	LeaseExpired bool                  `json:"lease_expired"`
	Attempts     int                   `json:"attempts"`
	AttemptLimit int                   `json:"attempt_limit"`
	Request      core.ReviewRequest    `json:"request"`
	Profile      runner.Profile        `json:"profile"`
	Exclusions   []workspace.Exclusion `json:"exclusions"`
	Result       *engine.ReviewResult  `json:"result,omitempty"`
	CreatedAt    time.Time             `json:"created_at"`
	UpdatedAt    time.Time             `json:"updated_at"`
}

// Generation returns zero for a new scope without creating or mutating it.
func (s *Store) Generation(ctx context.Context, scope string) (int64, error) {
	if !validName(scope, 256) {
		return 0, fmt.Errorf("invalid review scope")
	}
	var generation int64
	err := s.pool.QueryRow(ctx, `SELECT generation FROM diffuse.scopes WHERE name=$1`, scope).Scan(&generation)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("cannot read review generation")
	}
	return generation, nil
}

// Submit atomically deduplicates, advances generation and supersedes in-flight work.
// The caller must establish upstream freshness; generation alone does not order SCM events.
func (s *Store) Submit(ctx context.Context, input Submission) (Job, error) {
	if input.AttemptLimit == 0 {
		input.AttemptLimit = 1
	}
	if err := validateSubmission(input); err != nil {
		return Job{}, err
	}
	if input.Exclusions == nil {
		input.Exclusions = []workspace.Exclusion{}
	}
	request, _ := json.Marshal(input.Request)
	profile, _ := json.Marshal(input.Profile)
	exclusions, _ := json.Marshal(input.Exclusions)
	data, _ := json.Marshal(struct {
		Request    core.ReviewRequest
		Profile    runner.Profile
		Exclusions []workspace.Exclusion
		Attempts   int
	}{input.Request, input.Profile, input.Exclusions, input.AttemptLimit})
	hash := sha256.Sum256(data)
	digest := hex.EncodeToString(hash[:])
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Job{}, fmt.Errorf("cannot begin review submission")
	}
	defer tx.Rollback(context.Background())
	if _, err := tx.Exec(ctx, `INSERT INTO diffuse.scopes(name) VALUES ($1) ON CONFLICT DO NOTHING`, input.Scope); err != nil {
		return Job{}, fmt.Errorf("cannot initialize review scope")
	}
	var generation int64
	if err := tx.QueryRow(ctx, `SELECT generation FROM diffuse.scopes WHERE name=$1 FOR UPDATE`, input.Scope).Scan(&generation); err != nil {
		return Job{}, fmt.Errorf("cannot lock review scope")
	}
	var id, existingDigest string
	err = tx.QueryRow(ctx, `SELECT id,input_digest FROM diffuse.jobs WHERE scope=$1 AND dedupe_key=$2`, input.Scope, input.DedupeKey).Scan(&id, &existingDigest)
	if err == nil {
		if existingDigest != digest {
			return Job{}, ErrConflict
		}
		if err := tx.Commit(ctx); err != nil {
			return Job{}, fmt.Errorf("cannot commit duplicate submission")
		}
		return s.Get(ctx, id)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return Job{}, fmt.Errorf("cannot check review idempotency")
	}
	if generation != input.ExpectedGeneration {
		return Job{}, ErrConflict
	}
	id = identifier()
	generation++
	if _, err := tx.Exec(ctx, `UPDATE diffuse.scopes SET generation=$2 WHERE name=$1`, input.Scope, generation); err != nil {
		return Job{}, fmt.Errorf("cannot advance review scope")
	}
	if _, err := tx.Exec(ctx, `UPDATE diffuse.jobs SET state='superseded',lease_token=NULL,lease_until=NULL,updated_at=clock_timestamp() WHERE scope=$1 AND state IN ('queued','running')`, input.Scope); err != nil {
		return Job{}, fmt.Errorf("cannot supersede old review")
	}
	if _, err := tx.Exec(ctx, `INSERT INTO diffuse.jobs(id,scope,generation,dedupe_key,input_digest,request,profile,exclusions,attempt_limit) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`, id, input.Scope, generation, input.DedupeKey, digest, request, profile, exclusions, input.AttemptLimit); err != nil {
		return Job{}, fmt.Errorf("cannot persist review submission")
	}
	if err := tx.Commit(ctx); err != nil {
		return Job{}, fmt.Errorf("cannot commit review submission; retry only with the same idempotency key")
	}
	return s.Get(ctx, id)
}

// validateSubmission bounds durable input and validates trusted coverage before enqueue.
func validateSubmission(input Submission) error {
	if !validName(input.Scope, 256) || !validName(input.DedupeKey, 128) || input.ExpectedGeneration < 0 || input.AttemptLimit < 1 || input.AttemptLimit > 10 {
		return fmt.Errorf("invalid review submission metadata")
	}
	if err := core.ValidateReport(input.Request, core.ReviewReport{Identity: input.Request.Identity, Outcome: core.Partial, Reason: "Input validation"}); err != nil {
		return fmt.Errorf("invalid captured request")
	}
	data, err := json.Marshal(input)
	if err != nil || len(data) > 2<<20 {
		return fmt.Errorf("review submission exceeds byte budget")
	}
	client, err := runner.New(runner.Config{Endpoint: input.Profile.Endpoint, Model: input.Profile.Model, MaxRequests: input.Profile.MaxRequests, MaxToolCalls: input.Profile.MaxToolCalls, MaxCompletionTokens: input.Profile.MaxCompletionTokens, Timeout: time.Duration(input.Profile.TimeoutSeconds) * time.Second})
	if err != nil {
		return fmt.Errorf("invalid review execution profile")
	}
	defer client.Close()
	if client.Profile() != input.Profile {
		return fmt.Errorf("review profile does not match this execution implementation")
	}
	seen := map[string]bool{}
	for _, excluded := range input.Exclusions {
		if !validName(excluded.Path, 4096) || !validName(excluded.Reason, 256) || seen[excluded.Path] {
			return fmt.Errorf("invalid review exclusions")
		}
		seen[excluded.Path] = true
	}
	for _, name := range input.Request.ExcludedFiles {
		if !seen[name] {
			return fmt.Errorf("missing changed-file exclusion")
		}
	}
	return nil
}

const jobSelect = `SELECT j.id,j.scope,j.generation,j.state,j.generation<>s.generation,(j.state='running' AND j.lease_until<=clock_timestamp()),j.attempts,j.attempt_limit,j.request,j.profile,j.exclusions,j.result,j.created_at,j.updated_at FROM diffuse.jobs j JOIN diffuse.scopes s ON s.name=j.scope WHERE j.id=$1`

// Get reads bounded immutable input/results without exposing a lease token.
func (s *Store) Get(ctx context.Context, id string) (Job, error) {
	if !validID(id) {
		return Job{}, ErrNotFound
	}
	return scanJob(s.pool.QueryRow(ctx, jobSelect, id))
}

// scanJob decodes and revalidates one jobSelect row, on the pool or inside a transaction.
func scanJob(row pgx.Row) (Job, error) {
	var job Job
	var request, profile, exclusions, result []byte
	err := row.Scan(&job.ID, &job.Scope, &job.Generation, &job.State, &job.Superseded, &job.LeaseExpired, &job.Attempts, &job.AttemptLimit, &request, &profile, &exclusions, &result, &job.CreatedAt, &job.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Job{}, ErrNotFound
	}
	if err != nil {
		return Job{}, fmt.Errorf("cannot read review record")
	}
	if json.Unmarshal(request, &job.Request) != nil || json.Unmarshal(profile, &job.Profile) != nil || json.Unmarshal(exclusions, &job.Exclusions) != nil {
		return Job{}, fmt.Errorf("stored review input is invalid")
	}
	if core.ValidateReport(job.Request, core.ReviewReport{Identity: job.Request.Identity, Outcome: core.Partial, Reason: "Stored input validation"}) != nil {
		return Job{}, fmt.Errorf("stored review request is invalid")
	}
	if len(result) != 0 {
		job.Result = &engine.ReviewResult{}
		if json.Unmarshal(result, job.Result) != nil || core.ValidateReport(job.Request, job.Result.Report) != nil || job.Result.Profile != job.Profile || !slices.Equal(job.Result.Exclusions, job.Exclusions) || string(job.Result.Report.Outcome) != job.State {
			return Job{}, fmt.Errorf("stored review result is invalid")
		}
	}
	return job, nil
}
