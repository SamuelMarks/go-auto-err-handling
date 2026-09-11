package cli

import (
	"io"
	"log"
	"os"
	"strings"

	"github.com/SamuelMarks/go-auto-err-handling/pkg/runner"
	"github.com/alecthomas/kong"
)

// RunRunner is a test hook for swapping runner execution.
var RunRunner = runner.Run

// KongNew is a test hook for swapping the Kong parser constructor.
var KongNew = kong.New

// stdinReader is a test hook for swapping standard input.
var stdinReader io.Reader = os.Stdin

// Run parses arguments and executes the analysis runner.
//
// args: Command line arguments.
// stdout: Writer for logs and output.
// version: Application version string for display with --version.
//
// Returns an error if argument parsing or runner execution fails.
func Run(args []string, stdout io.Writer, version string) error {
	var cfg Config
	parser, err := KongNew(&cfg,
		kong.Name("go-auto-err-handling"),
		kong.Description("Automatically inject error handling into Go code."),
		kong.Writers(stdout, io.Discard),
		kong.Vars{"version": version},
	)
	if err != nil {
		return NewExitError(ExitFatalError, err)
	}

	normalizedArgs := NormalizeArgs(args)
	_, err = parser.Parse(normalizedArgs)
	if err != nil {
		return NewExitError(ExitFatalError, err)
	}

	log.SetOutput(stdout)
	log.Printf("Starting analysis on paths: %v", cfg.Paths)

	var tags []string
	if cfg.Tags != "" {
		for _, t := range strings.FieldsFunc(cfg.Tags, func(r rune) bool {
			return r == ',' || r == ' '
		}) {
			if t != "" {
				tags = append(tags, t)
			}
		}
	}

	recursive := !cfg.NoRecursive
	if cfg.StrictErrcheck {
		recursive = false
	}

	check := cfg.Check
	if cfg.StrictErrcheck {
		check = true
	}

	var errcheckReader io.Reader
	fromErrcheck := cfg.FromErrcheck
	if fromErrcheck == "-" {
		errcheckReader = stdinReader
		fromErrcheck = ""
	}

	// Map CLI Config to Library Options.
	opts := runner.Options{
		EnablePreexistingErr: cfg.EnablePreexistingErr,
		EnableNonExistingErr: cfg.EnableNonExistingErr,
		EnableThirdPartyErr:  cfg.EnableThirdPartyErr,
		EnableTestRefactor:   cfg.EnableTestRefactor,
		Check:                check,
		ExcludeGlob:          cfg.ExcludeGlob,
		ExcludeSymbolGlob:    cfg.ExcludeSymbolGlob,
		DryRun:               cfg.DryRun,
		UseDefaultExclusions: cfg.UseDefaultExclusions,
		Paths:                cfg.Paths,
		MainHandler:          cfg.MainHandler,
		NonErrorFallback:     cfg.NonErrorFallback,
		ErrorTemplate:        cfg.ErrorTemplate,
		PanicToReturn:        cfg.PanicToReturn,
		RetainPanics:         cfg.RetainPanics,
		Recursive:            recursive,
		Blank:                cfg.Blank,
		Asserts:              cfg.Asserts,
		StrictErrcheck:       cfg.StrictErrcheck,
		IgnoreTests:          cfg.IgnoreTests,
		IgnoreGenerated:      cfg.IgnoreGenerated,
		Exclude:              cfg.Exclude,
		ExcludeOnly:          cfg.ExcludeOnly,
		Tags:                 tags,
		Mod:                  cfg.Mod,
		AbsPath:              cfg.AbsPath,
		Verbose:              cfg.Verbose,
		Ignore:               cfg.Ignore,
		IgnorePkg:            cfg.IgnorePkg,
		FromErrcheck:         fromErrcheck,
		ErrcheckReader:       errcheckReader,
		Stdout:               stdout,
	}

	// Log active modes.
	log.Printf("Active Levels: Preexisting=%v, ReturnTypeChanges=%v, ThirdParty=%v",
		opts.EnablePreexistingErr, opts.EnableNonExistingErr, opts.EnableThirdPartyErr)

	if opts.Check {
		log.Printf("Mode: CI Check (Verification)")
	}

	return RunRunner(opts)
}
