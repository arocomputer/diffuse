// Command diffuse reviews captured Git changes with a configured model.
package main

import (
	"os"

	"github.com/arocomputer/diffuse/src/cli"
)

func main() {
	os.Exit(cli.Main(os.Args[1:], os.Stdout, os.Stderr))
}
