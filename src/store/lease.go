package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/arocomputer/diffuse/src/core"
	"github.com/arocomputer/diffuse/src/engine"
	"github.com/arocomputer/diffuse/src/runner"
	"github.com/jackc/pgx/v5"
)

// Lease grants temporary, attempt-specific completion authority, not SCM credentials.
// Never expose Token through status APIs, model prompts or normal logs.
type Lease struct {
	Job   Job
	Token string
	Until time.Time
}

// Claim leases an exact job, or the oldest eligible job when id is empty.
// Expired attempts may be retried only within the operator's explicit attempt limit.
// At most 100 exhausted leases are finalized per call; no provider call is retried here.
func (s *Store) Claim(ctx context.Context, id string, duration time.Duration) (Lease, error) {
	if (id != "" && !validID(id)) || !validDuration(duration) {
		return Lease{}, fmt.Errorf("invalid claim parameters")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Lease{}, fmt.Errorf("cannot begin review claim")
	}
	defer tx.Rollback(context.Background())
	_, err = tx.Exec(ctx, `WITH expired AS (
 SELECT id FROM diffuse.jobs WHERE state='running' AND lease_until<=clock_timestamp() AND attempts>=attempt_limit FOR UPDATE SKIP LOCKED LIMIT 100
) UPDATE diffuse.jobs j SET state='failed',lease_token=NULL,lease_until=NULL,updated_at=clock_timestamp(),
 result=jsonb_build_object('report',jsonb_build_object('identity',j.request->'identity','outcome','failed','reason','Execution lease expired; attempt budget exhausted','reviewed_files','[]'::jsonb,'findings','[]'::jsonb),'profile',j.profile,'stats','{}'::jsonb,'exclusions',j.exclusions)
 FROM expired e WHERE j.id=e.id`)
	if err != nil {
		return Lease{}, fmt.Errorf("cannot finalize expired leases")
	}
	var chosen string
	err = tx.QueryRow(ctx, `SELECT j.id FROM diffuse.jobs j JOIN diffuse.scopes s ON s.name=j.scope
 WHERE ($1='' OR j.id=$1) AND j.generation=s.generation AND j.attempts<j.attempt_limit
 AND (j.state='queued' OR (j.state='running' AND j.lease_until<=clock_timestamp()))
 ORDER BY j.created_at,j.id FOR UPDATE OF j SKIP LOCKED LIMIT 1`, id).Scan(&chosen)
	if errors.Is(err, pgx.ErrNoRows) {
		if err := tx.Commit(ctx); err != nil {
			return Lease{}, fmt.Errorf("cannot commit lease recovery")
		}
		return Lease{}, ErrNotFound
	}
	if err != nil {
		return Lease{}, fmt.Errorf("cannot select ready review")
	}
	lease := Lease{Token: identifier()}
	if err := tx.QueryRow(ctx, `UPDATE diffuse.jobs SET state='running',attempts=attempts+1,lease_token=$2,lease_until=clock_timestamp()+($3::bigint*interval '1 millisecond'),updated_at=clock_timestamp() WHERE id=$1 RETURNING lease_until`, chosen, lease.Token, duration.Milliseconds()).Scan(&lease.Until); err != nil {
		return Lease{}, fmt.Errorf("cannot acquire review lease")
	}
	// Read inside the transaction: a failed read after commit would strand a consumed attempt.
	lease.Job, err = scanJob(tx.QueryRow(ctx, jobSelect, chosen))
	if err != nil {
		return Lease{}, err
	}
	if lease.Job.State != "running" || lease.Job.Superseded {
		return Lease{}, ErrLease
	}
	if err := tx.Commit(ctx); err != nil {
		return Lease{}, fmt.Errorf("review claim outcome unknown; do not execute without confirmed lease")
	}
	return lease, nil
}

// Renew extends only a live, current generation/attempt. Lost leases cannot revive.
func (s *Store) Renew(ctx context.Context, id, token string, duration time.Duration) error {
	if !validID(id) || !validID(token) || !validDuration(duration) {
		return ErrLease
	}
	command, err := s.pool.Exec(ctx, `UPDATE diffuse.jobs j SET lease_until=clock_timestamp()+($3::bigint*interval '1 millisecond'),updated_at=clock_timestamp()
 FROM diffuse.scopes s WHERE j.id=$1 AND j.lease_token=$2 AND j.state='running' AND j.lease_until>clock_timestamp() AND s.name=j.scope AND s.generation=j.generation`, id, token, duration.Milliseconds())
	if err != nil {
		return fmt.Errorf("cannot renew review lease")
	}
	if command.RowsAffected() != 1 {
		return ErrLease
	}
	return nil
}

// Finish validates result binding, then atomically fences against newer work.
// Retrying the exact same successful completion/token is idempotent; differing results fail.
// This is result persistence, not an exactly-once external publication guarantee.
func (s *Store) Finish(ctx context.Context, id, token string, result engine.ReviewResult) error {
	if !validID(id) || !validID(token) {
		return ErrLease
	}
	job, err := s.Get(ctx, id)
	if err != nil {
		return err
	}
	if core.ValidateReport(job.Request, result.Report) != nil || result.Profile != job.Profile || !slices.Equal(result.Exclusions, job.Exclusions) {
		return fmt.Errorf("result does not match pinned review input and execution profile")
	}
	if result.Exclusions == nil {
		// Equality above admits nil only for a job with no exclusions; store [] not null.
		result.Exclusions = job.Exclusions
	}
	data, err := json.Marshal(result)
	if err != nil || len(data) > 1<<20 {
		return fmt.Errorf("review result exceeds byte budget")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("cannot begin result persistence")
	}
	defer tx.Rollback(context.Background())
	if _, err := tx.Exec(ctx, `SELECT s.name FROM diffuse.scopes s JOIN diffuse.jobs j ON j.scope=s.name WHERE j.id=$1 FOR UPDATE OF s`, id); err != nil {
		return fmt.Errorf("cannot lock review generation")
	}
	command, err := tx.Exec(ctx, `UPDATE diffuse.jobs j SET state=$3,result=$4,finished_token=$2,lease_token=NULL,lease_until=NULL,updated_at=clock_timestamp()
 FROM diffuse.scopes s WHERE j.id=$1 AND j.lease_token=$2 AND j.state='running' AND j.lease_until>clock_timestamp() AND s.name=j.scope AND s.generation=j.generation`, id, token, string(result.Report.Outcome), data)
	if err != nil {
		return fmt.Errorf("cannot persist review result")
	}
	if command.RowsAffected() != 1 {
		var duplicate bool
		if err := tx.QueryRow(ctx, `SELECT finished_token=$2 AND result=$3::jsonb FROM diffuse.jobs WHERE id=$1`, id, token, data).Scan(&duplicate); err != nil || !duplicate {
			return ErrLease
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("completion outcome unknown; retry only the identical result and lease token")
	}
	return nil
}

// Cancel records operator cancellation and revokes any queued/running lease.
func (s *Store) Cancel(ctx context.Context, id string) error {
	job, err := s.Get(ctx, id)
	if err != nil {
		return err
	}
	if job.State == "cancelled" {
		return nil
	}
	result := engine.ReviewResult{Result: runner.Result{Report: core.ReviewReport{Identity: job.Request.Identity, Outcome: core.Cancelled, Reason: "Cancelled by operator"}, Profile: job.Profile}, Exclusions: job.Exclusions}
	data, _ := json.Marshal(result)
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("cannot begin cancellation")
	}
	defer tx.Rollback(context.Background())
	if _, err := tx.Exec(ctx, `SELECT s.name FROM diffuse.scopes s JOIN diffuse.jobs j ON j.scope=s.name WHERE j.id=$1 FOR UPDATE OF s`, id); err != nil {
		return fmt.Errorf("cannot lock cancellation")
	}
	command, err := tx.Exec(ctx, `UPDATE diffuse.jobs SET state='cancelled',result=$2,lease_token=NULL,lease_until=NULL,updated_at=clock_timestamp() WHERE id=$1 AND state IN ('queued','running')`, id, data)
	if err != nil {
		return fmt.Errorf("cannot cancel review")
	}
	if command.RowsAffected() != 1 {
		return ErrConflict
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("cancellation outcome unknown; inspect review status")
	}
	return nil
}

// validDuration keeps lease renewal/recovery clocks server-owned and bounded.
func validDuration(duration time.Duration) bool {
	return duration >= 3*time.Second && duration <= time.Hour && duration%time.Millisecond == 0
}
