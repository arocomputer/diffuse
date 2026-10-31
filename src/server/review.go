// Package server coordinates durable review work; no network service is exposed yet.
package server

import (
	"context"
	"fmt"
	"time"

	"github.com/arocomputer/diffuse/src/core"
	"github.com/arocomputer/diffuse/src/engine"
	"github.com/arocomputer/diffuse/src/runner"
	"github.com/arocomputer/diffuse/src/store"
)

const leaseDuration = 30 * time.Second

// RecordReview submits and executes prepared input under a durable fenced lease.
// Duplicate deliveries with a stored result, even a since-superseded one, return it
// without another model call; superseded work without a result is a conflict.
// It consumes/closes preparation; the caller must read generation before capture.
// No database/lease authority is sent to the model. This is not a daemon or SCM publisher.
func RecordReview(ctx context.Context, database *store.Store, prepared *engine.Prepared, client *runner.Client, scope, key string, generation int64) (record store.Job, failure error) {
	if database == nil || prepared == nil || client == nil {
		return store.Job{}, fmt.Errorf("database, prepared input and model client are required")
	}
	defer func() {
		if err := prepared.Close(); err != nil {
			failure = fmt.Errorf("private workspace cleanup failed")
		}
	}()
	job, err := database.Submit(ctx, store.Submission{Scope: scope, DedupeKey: key, ExpectedGeneration: generation, Request: prepared.Request(), Profile: client.Profile(), Exclusions: prepared.Exclusions()})
	if err != nil {
		return store.Job{}, err
	}
	if job.Result != nil {
		return job, nil
	}
	if job.Superseded {
		return job, store.ErrConflict
	}
	lease, err := database.Claim(ctx, job.ID, leaseDuration)
	if err != nil {
		latest, readErr := database.Get(ctx, job.ID)
		if readErr == nil && latest.Result != nil && !latest.Superseded {
			return latest, nil
		}
		return job, err
	}
	if err := database.Renew(ctx, job.ID, lease.Token, leaseDuration); err != nil {
		return job, err
	}
	execution, cancel := context.WithCancel(ctx)
	defer cancel()
	finished := make(chan struct{})
	heartbeat := make(chan error, 1)
	go func() {
		ticker := time.NewTicker(leaseDuration / 3)
		defer ticker.Stop()
		for {
			select {
			case <-finished:
				heartbeat <- nil
				return
			case <-execution.Done():
				heartbeat <- nil
				return
			case <-ticker.C:
				renewal, stop := context.WithTimeout(execution, 5*time.Second)
				err := database.Renew(renewal, job.ID, lease.Token, leaseDuration)
				stop()
				if err != nil {
					if ctx.Err() != nil {
						heartbeat <- nil
						return
					}
					cancel()
					heartbeat <- err
					return
				}
			}
		}
	}()
	result := prepared.Review(execution, client)
	close(finished)
	heartbeatErr := <-heartbeat
	if err := prepared.Close(); err != nil {
		result.Report = core.ReviewReport{Identity: prepared.Request().Identity, Outcome: core.Failed, Reason: "Private workspace cleanup failed"}
	}
	// Cancellation still gets a bounded opportunity to persist its terminal outcome.
	persistence, stop := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer stop()
	if heartbeatErr != nil {
		return job, fmt.Errorf("review lease renewal failed; result was not accepted")
	}
	if err := database.Finish(persistence, job.ID, lease.Token, result); err != nil {
		return job, err
	}
	return database.Get(persistence, job.ID)
}
