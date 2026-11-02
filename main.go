// Command diffuse reviews code changes with a model or agent you choose. The program
// lives in src/cli; this file only names the binary and turns its result into an exit
// status.
package main

import (
	"os"

	"github.com/arocomputer/diffuse/src/cli"
)

func main() {
	os.Exit(cli.Main(os.Args[1:], os.Stdout, os.Stderr))
}
