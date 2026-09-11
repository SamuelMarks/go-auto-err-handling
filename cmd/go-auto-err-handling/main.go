// Package main provides the canonical go-auto-err-handling CLI executable entry point.
package main

import (
	"io"
	"log"
	"os"

	"github.com/SamuelMarks/go-auto-err-handling/pkg/cli"
)

// version is set via linker flags during build (e.g., -ldflags "-X main.version=1.0.0")
var version = "dev"

// runFn and fatalf are package-level hooks to simplify testing main behavior.
var runFn = run
var fatalf = log.Fatal
var exitFn = os.Exit

// main is the CLI entry point.
// It executes the runner and handles fatal errors (including check failures) by exiting with the appropriate code.
func main() {
	if err := runFn(os.Args[1:], os.Stdout); err != nil {
		if ec, ok := err.(interface{ ExitCode() int }); ok {
			exitFn(ec.ExitCode())
			return
		}
		fatalf(err)
	}
}

// run parses arguments and executes the analysis runner.
//
// args: Command line arguments.
// stdout: Writer for logs and output.
//
// Returns an error if argument parsing or runner execution fails.
func run(args []string, stdout io.Writer) error {
	return cli.Run(args, stdout, version)
}
