package main

import (
	"io"
	"log"
	"os"

	"github.com/SamuelMarks/go-auto-err-handling/pkg/cli"
	"github.com/SamuelMarks/go-auto-err-handling/pkg/runner"
	"github.com/alecthomas/kong"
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
	origKong := cli.KongNew
	origRunner := cli.RunRunner
	cli.KongNew = kongNew
	cli.RunRunner = runRunner
	defer func() {
		cli.KongNew = origKong
		cli.RunRunner = origRunner
	}()
	return cli.Run(args, stdout, version)
}

// runRunner is a test hook for swapping runner execution.
var runRunner = runner.Run

// kongNew is a test hook for swapping the Kong parser constructor.
var kongNew = kong.New
