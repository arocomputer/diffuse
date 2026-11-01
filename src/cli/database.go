package main

import (
	"context"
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
