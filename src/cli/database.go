package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/arocomputer/diffuse/src/store"
)

// databaseCommand applies real migrations only on explicit operator request.
func databaseCommand(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] != "migrate" {
		fmt.Fprintln(stderr, "diffuse database: use 'database migrate --help'")
		return 2
	}
	flags := flag.NewFlagSet("database migrate", flag.ContinueOnError)
	flags.SetOutput(stderr)
	variable := flags.String("database-env", "DIFFUSE_DATABASE_URL", "environment variable containing explicit PostgreSQL URL")
	if err := flags.Parse(args[1:]); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if flags.NArg() != 0 || *variable == "" || os.Getenv(*variable) == "" {
		fmt.Fprintln(stderr, "diffuse database: an explicit database URL environment variable is required")
		return 2
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	database, err := store.Open(ctx, os.Getenv(*variable))
	if err != nil {
		fmt.Fprintln(stderr, "diffuse database:", err)
		return 3
	}
	defer database.Close()
	if err := database.Migrate(ctx); err != nil {
		fmt.Fprintln(stderr, "diffuse database:", err)
		return 3
	}
	if _, err := fmt.Fprintln(stdout, "Review database migrations verified and applied."); err != nil {
		return 3
	}
	return 0
}

// recordCommand reads history/status or revokes work, without model/provider access.
func recordCommand(args []string, stdout, stderr io.Writer) int {
	action := args[0]
	flags := flag.NewFlagSet("review "+action+" ID", flag.ContinueOnError)
	flags.SetOutput(stderr)
	variable := flags.String("database-env", "DIFFUSE_DATABASE_URL", "environment variable containing PostgreSQL URL")
	format := flags.String("format", "text", "output format: text or json")
	if len(args) == 2 && (args[1] == "--help" || args[1] == "-h") {
		flags.PrintDefaults()
		return 0
	}
	if len(args) < 2 {
		fmt.Fprintln(stderr, "diffuse review: a persisted review ID is required")
		return 2
	}
	id := args[1]
	if err := flags.Parse(args[2:]); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if flags.NArg() != 0 || (*format != "text" && *format != "json") || *variable == "" || os.Getenv(*variable) == "" {
		fmt.Fprintln(stderr, "diffuse review: invalid record arguments or missing database URL")
		return 2
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	database, err := store.Open(ctx, os.Getenv(*variable))
	if err != nil {
		fmt.Fprintln(stderr, "diffuse review:", err)
		return 3
	}
	defer database.Close()
	if action == "cancel" {
		if err := database.Cancel(ctx, id); err != nil {
			fmt.Fprintln(stderr, "diffuse review:", err)
			return 3
		}
	}
	job, err := database.Get(ctx, id)
	if err != nil {
		fmt.Fprintln(stderr, "diffuse review:", err)
		return 3
	}
	if action == "show" {
		if job.Result == nil {
			fmt.Fprintln(stderr, "diffuse review: this job has no terminal report; use review status")
			return 4
		}
		if *format == "json" {
			if err := json.NewEncoder(stdout).Encode(job); err != nil {
				return 3
			}
		} else {
			fmt.Fprintf(stdout, "Review ID: %s; superseded: %t\n", job.ID, job.Superseded)
			if err := renderReview(stdout, *job.Result, "text"); err != nil {
				return 3
			}
		}
	} else {
		// Status intentionally omits source anchors, results and execution lease authority.
		status := struct {
			ID           string `json:"id"`
			State        string `json:"state"`
			Generation   int64  `json:"generation"`
			Superseded   bool   `json:"superseded"`
			LeaseExpired bool   `json:"lease_expired"`
			Attempts     int    `json:"attempts"`
			AttemptLimit int    `json:"attempt_limit"`
		}{job.ID, job.State, job.Generation, job.Superseded, job.LeaseExpired, job.Attempts, job.AttemptLimit}
		if *format == "json" {
			if err := json.NewEncoder(stdout).Encode(status); err != nil {
				return 3
			}
		} else {
			if _, err := fmt.Fprintf(stdout, "%s: %s; generation %d; attempts %d/%d; superseded: %t; lease expired: %t\n", job.ID, job.State, job.Generation, job.Attempts, job.AttemptLimit, job.Superseded, job.LeaseExpired); err != nil {
				return 3
			}
		}
	}
	return 0
}
