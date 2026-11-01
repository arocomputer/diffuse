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

// parseInterspersed parses flags that may appear before or after positional
// arguments, returning the positionals in order. The standard parser stops at the
// first non-flag, which would turn `show --format json ID` into a wrong ID.
func parseInterspersed(flags *flag.FlagSet, args []string) ([]string, error) {
	var positional []string
	for {
		if err := flags.Parse(args); err != nil {
			return nil, err
		}
		if flags.NArg() == 0 {
			return positional, nil
		}
		positional = append(positional, flags.Arg(0))
		args = flags.Args()[1:]
	}
}

// recordCommand reads history/status or revokes work, without model/provider access.
func recordCommand(args []string, stdout, stderr io.Writer) int {
	action := args[0]
	flags := flag.NewFlagSet("review "+action+" ID", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() {
		fmt.Fprintf(stderr, "Usage: diffuse review %s ID [flags]\n", action)
		flags.PrintDefaults()
	}
	variable := flags.String("database-env", "DIFFUSE_DATABASE_URL", "environment variable containing PostgreSQL URL")
	format := flags.String("format", "text", "output format: text or json")
	positional, err := parseInterspersed(flags, args[1:])
	if err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if len(positional) != 1 {
		fmt.Fprintf(stderr, "diffuse review %s: exactly one persisted review ID is required\n", action)
		return 2
	}
	id := positional[0]
	if (*format != "text" && *format != "json") || *variable == "" || os.Getenv(*variable) == "" {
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
