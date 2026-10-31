//go:build integration

package store_test

import (
	"context"
	"errors"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/arocomputer/diffuse/src/core"
	"github.com/arocomputer/diffuse/src/engine"
	"github.com/arocomputer/diffuse/src/runner"
	"github.com/arocomputer/diffuse/src/store"
	"github.com/jackc/pgx/v5"
)

// database opens only the owned socket cluster provisioned by ./x integration.
func database(t *testing.T) (*store.Store, *pgx.Conn) {
	t.Helper()
	address := os.Getenv("DIFFUSE_TEST_DATABASE_URL")
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "postgres" || u.User == nil || u.User.Username() != "diffuse_test" || u.Path != "/diffuse_test" || !strings.Contains(u.Query().Get("host"), "/diffuse-db.") || !strings.HasSuffix(u.Query().Get("host"), "/socket") {
		t.Fatal("use ./x integration; a disposable socket database is required")
	}
	s, err := store.Open(context.Background(), address)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	if err := s.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	admin, err := pgx.Connect(context.Background(), address)
	if err != nil {
		t.Fatal("cannot connect disposable test administrator")
	}
	t.Cleanup(func() { admin.Close(context.Background()) })
	return s, admin
}

// submission pins synthetic valid input and a real credential-free execution profile.
func submission(t *testing.T, scope string) store.Submission {
	t.Helper()
	c, err := runner.New(runner.Config{Endpoint: "https://model.example/chat", Model: "model"})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	r := core.ReviewRequest{Identity: core.ChangeIdentity{BaseSHA: strings.Repeat("a", 40), HeadSHA: strings.Repeat("b", 40), WorkspaceDigest: strings.Repeat("c", 64), DiffDigest: strings.Repeat("d", 64), ContextDigest: strings.Repeat("e", 64)}, ChangedFiles: []string{"code.go"}, Lines: []core.ChangedLine{{Path: "code.go", Line: 1, Text: "captured"}}}
	return store.Submission{Scope: scope, DedupeKey: "delivery-1", Request: r, Profile: c.Profile()}
}

// completed provides candidate output; persistence still validates it independently.
func completed(job store.Job) engine.ReviewResult {
	return engine.ReviewResult{Result: runner.Result{Report: core.ReviewReport{Identity: job.Request.Identity, Outcome: core.Completed, ReviewedFiles: []string{"code.go"}}, Profile: job.Profile}, Exclusions: job.Exclusions}
}

func TestDurableIdempotencyAndGenerationFences(t *testing.T) {
	s, _ := database(t)
	ctx := context.Background()
	input := submission(t, t.Name())
	first, err := s.Submit(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	again, err := s.Submit(ctx, input)
	if err != nil || again.ID != first.ID {
		t.Fatal("delivery replay created another review", err)
	}
	changed := input
	changed.Request.Identity.ContextDigest = strings.Repeat("f", 64)
	if _, err := s.Submit(ctx, changed); !errors.Is(err, store.ErrConflict) {
		t.Fatal("idempotency key accepted different source", err)
	}
	changed = input
	changed.DedupeKey = "delivery-2"
	if _, err := s.Submit(ctx, changed); !errors.Is(err, store.ErrConflict) {
		t.Fatal("stale generation advanced scope", err)
	}
	changed.ExpectedGeneration = first.Generation
	second, err := s.Submit(ctx, changed)
	if err != nil {
		t.Fatal(err)
	}
	old, err := s.Get(ctx, first.ID)
	if err != nil || !old.Superseded || old.State != "superseded" {
		t.Fatal("older queued work remained current", old, err)
	}
	again, err = s.Submit(ctx, input)
	if err != nil || again.ID != first.ID || !again.Superseded {
		t.Fatal("old duplicate delivery resurrected work", err)
	}
	if second.Generation != 2 {
		t.Fatal("generation did not advance once")
	}
}

func TestConcurrentClaimsHaveOneExecutionOwner(t *testing.T) {
	s, _ := database(t)
	ctx := context.Background()
	job, err := s.Submit(ctx, submission(t, t.Name()))
	if err != nil {
		t.Fatal(err)
	}
	var group sync.WaitGroup
	leases := make(chan store.Lease, 2)
	failures := make(chan error, 2)
	for i := 0; i < 2; i++ {
		group.Add(1)
		go func() {
			defer group.Done()
			lease, err := s.Claim(ctx, job.ID, 30*time.Second)
			if err != nil {
				failures <- err
			} else {
				leases <- lease
			}
		}()
	}
	group.Wait()
	close(leases)
	close(failures)
	if len(leases) != 1 || len(failures) != 1 {
		t.Fatal("concurrent claims shared execution ownership")
	}
	for err := range failures {
		if !errors.Is(err, store.ErrNotFound) {
			t.Fatal(err)
		}
	}
	for lease := range leases {
		if err := s.Renew(ctx, job.ID, lease.Token, 30*time.Second); err != nil {
			t.Fatal(err)
		}
	}
}

func TestConcurrentSubmissionsCannotBothAdvanceOneGeneration(t *testing.T) {
	s, _ := database(t)
	ctx := context.Background()
	first := submission(t, t.Name())
	second := first
	second.DedupeKey = "other-delivery"
	results := make(chan error, 2)
	var group sync.WaitGroup
	for _, input := range []store.Submission{first, second} {
		group.Add(1)
		go func(input store.Submission) { defer group.Done(); _, err := s.Submit(ctx, input); results <- err }(input)
	}
	group.Wait()
	close(results)
	success, conflicts := 0, 0
	for err := range results {
		if err == nil {
			success++
		} else if errors.Is(err, store.ErrConflict) {
			conflicts++
		} else {
			t.Fatal(err)
		}
	}
	if success != 1 || conflicts != 1 {
		t.Fatal("concurrent submissions bypassed generation CAS")
	}
}

func TestLeaseRecoveryFencesOldAttemptAndBoundsRetries(t *testing.T) {
	s, admin := database(t)
	ctx := context.Background()
	input := submission(t, t.Name())
	input.AttemptLimit = 2
	job, err := s.Submit(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	first, err := s.Claim(ctx, job.ID, 30*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	expire := func() {
		t.Helper()
		if _, err := admin.Exec(ctx, `UPDATE diffuse.jobs SET lease_until=clock_timestamp()-interval '1 second' WHERE id=$1`, job.ID); err != nil {
			t.Fatal(err)
		}
	}
	expire()
	second, err := s.Claim(ctx, job.ID, 30*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if second.Token == first.Token || second.Job.Attempts != 2 {
		t.Fatal("attempt lease was reused")
	}
	if err := s.Renew(ctx, job.ID, first.Token, 30*time.Second); !errors.Is(err, store.ErrLease) {
		t.Fatal("stale worker renewed lease", err)
	}
	if err := s.Finish(ctx, job.ID, first.Token, completed(job)); !errors.Is(err, store.ErrLease) {
		t.Fatal("stale worker persisted result", err)
	}
	expire()
	if _, err := s.Claim(ctx, job.ID, 30*time.Second); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("attempt budget ignored", err)
	}
	failed, err := s.Get(ctx, job.ID)
	if err != nil || failed.State != "failed" || failed.Result == nil || failed.Result.Report.Reason == "" {
		t.Fatal("exhausted lease did not become a visible failure", failed, err)
	}
}

func TestCompletionIsValidatedDurableAndIdempotent(t *testing.T) {
	s, _ := database(t)
	ctx := context.Background()
	job, err := s.Submit(ctx, submission(t, t.Name()))
	if err != nil {
		t.Fatal(err)
	}
	lease, err := s.Claim(ctx, job.ID, 30*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	result := completed(job)
	wrong := result
	wrong.Report.Identity.HeadSHA = strings.Repeat("f", 40)
	if err := s.Finish(ctx, job.ID, lease.Token, wrong); err == nil {
		t.Fatal("wrong identity persisted")
	}
	if err := s.Finish(ctx, job.ID, lease.Token, result); err != nil {
		t.Fatal(err)
	}
	if err := s.Finish(ctx, job.ID, lease.Token, result); err != nil {
		t.Fatal("completion retry was not idempotent", err)
	}
	wrong = result
	wrong.Report.Reason = "different result"
	if err := s.Finish(ctx, job.ID, lease.Token, wrong); !errors.Is(err, store.ErrLease) {
		t.Fatal("completion was overwritten", err)
	}
	other, err := store.Open(ctx, os.Getenv("DIFFUSE_TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	stored, err := other.Get(ctx, job.ID)
	if err != nil || stored.State != "completed" || stored.Result == nil || stored.Result.Report.Identity != job.Request.Identity {
		t.Fatal("result did not survive a new connection", err)
	}
}

func TestSupersessionAndCancellationRevokeActiveLease(t *testing.T) {
	s, _ := database(t)
	ctx := context.Background()
	input := submission(t, t.Name())
	job, err := s.Submit(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	lease, err := s.Claim(ctx, job.ID, 30*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	input.ExpectedGeneration = job.Generation
	input.DedupeKey = "delivery-2"
	next, err := s.Submit(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Finish(ctx, job.ID, lease.Token, completed(job)); !errors.Is(err, store.ErrLease) {
		t.Fatal("obsolete revision persisted a result", err)
	}
	nextLease, err := s.Claim(ctx, next.ID, 30*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Cancel(ctx, next.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.Renew(ctx, next.ID, nextLease.Token, 30*time.Second); !errors.Is(err, store.ErrLease) {
		t.Fatal("cancelled lease renewed", err)
	}
	cancelled, err := s.Get(ctx, next.ID)
	if err != nil || cancelled.Result == nil || cancelled.Result.Report.Outcome != core.Cancelled {
		t.Fatal("cancelled review missing terminal report", err)
	}
}

func TestMigrationLedgerRejectsChangedAndNewerSchemas(t *testing.T) {
	s, admin := database(t)
	ctx := context.Background()
	if err := s.Migrate(ctx); err != nil {
		t.Fatal("idempotent migration failed", err)
	}
	var original string
	if err := admin.QueryRow(ctx, `SELECT checksum FROM diffuse.migrations WHERE version=1`).Scan(&original); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx, `UPDATE diffuse.migrations SET checksum='changed' WHERE version=1`); err != nil {
		t.Fatal(err)
	}
	if err := s.Migrate(ctx); err == nil {
		t.Fatal("changed applied migration accepted")
	}
	if _, err := admin.Exec(ctx, `UPDATE diffuse.migrations SET checksum=$1 WHERE version=1`, original); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx, `INSERT INTO diffuse.migrations(version,checksum) VALUES (999,'future')`); err != nil {
		t.Fatal(err)
	}
	if err := s.Migrate(ctx); err == nil {
		t.Fatal("future schema accepted")
	}
	if _, err := admin.Exec(ctx, `DELETE FROM diffuse.migrations WHERE version=999`); err != nil {
		t.Fatal(err)
	}
}
