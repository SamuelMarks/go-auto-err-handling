// Package cli provides the go-auto-err-handling CLI configuration and execution engine.
package cli

import "github.com/alecthomas/kong"

// Config holds the complete configuration mapping to CLI flags.
// Fields use positive logic ("Enable...") defaulting to true to ensure
// the tool performs analysis by default unless explicitly disabled.
type Config struct {
	// EnablePreexistingErr enables fixes for functions that already return an error
	// (Level 0 Analysis).
	EnablePreexistingErr bool `name:"local-preexisting-err" help:"Enable fixes for functions that already return an error." default:"true"`

	// EnableNonExistingErr enables changing function signatures to add error returns
	// (Level 1 Analysis).
	//
	// This modifies the function signature to include an error return value,
	// updates all return statements within the function, and injects error handling
	// for the specific call that triggered the refactor.
	EnableNonExistingErr bool `name:"return-type-changes" help:"Enable changing function signatures to return errors." default:"true"`

	// EnableThirdPartyErr enables checking errors from third-party libraries
	// (Level 2 Analysis).
	EnableThirdPartyErr bool `name:"third-party" help:"Enable checking errors from third-party dependencies." default:"true"`

	// EnableTestRefactor allows modification of test function bodies.
	// Note: Standard 'TestX' signatures are never modified by the runner to avoid breaking 'go test',
	// but this flag allows body refactoring within tests.
	EnableTestRefactor bool `name:"test-func-changes" help:"Enable refactoring within test functions (Test*, Example*, Benchmark*)." default:"true"`

	// PanicToReturn enables rewriting of explicit panic() calls into return error statements.
	PanicToReturn bool `name:"panic-to-return" help:"Enable rewriting explicit panic() calls to return errors." default:"false"`

	// RetainPanics, if true, restricts panic replacement to only those wrapping errors.
	// String panics (often used for assertions/unreachable code) are preserved.
	RetainPanics bool `name:"retain-panics" help:"If enabled, only rewrites panics that wrap errors. String panics are preserved." default:"false"`

	// NoRecursive disables recursive analysis of subdirectories.
	// By default, the tool recursively analyzes subdirectories (converting '.' to './...').
	NoRecursive bool `name:"no-recursive" help:"Disable recursive analysis of subdirectories." default:"false"`

	// Check enables CI/Linter mode.
	// If true, the tool performs analysis and reports unhandled errors with a non-zero exit code,
	// without modifying files. Implies --dry-run.
	Check bool `name:"check" aliases:"verify" help:"Repo verification mode. exits with 1 if unhandled errors are found. Implies --dry-run."`

	// ExcludeGlob is a list of file glob patterns to exclude from analysis.
	ExcludeGlob []string `name:"exclude-glob" help:"Glob patterns to exclude files (e.g. '*_test.go')."`

	// ExcludeSymbolGlob is a list of symbol glob patterns to exclude.
	ExcludeSymbolGlob []string `name:"exclude-symbol-glob" help:"Glob patterns to exclude symbols (e.g. 'fmt.Println')."`

	// Paths to analyze.
	Paths []string `arg:"" optional:"" help:"Directories to analyze." default:"."`

	// DryRun enables preview mode.
	DryRun bool `name:"dry-run" help:"Print changes to stdout instead of writing files."`

	// UseDefaultExclusions applies the default list of ignored symbols (fmt, log, etc).
	// If true (default), standard noise filters are applied.
	// Disable with --no-default-exclusions to check everything.
	UseDefaultExclusions bool `name:"default-exclusions" help:"Use standard exclusion list (fmt, log, etc)." default:"true"`

	// MainHandler strategy for entry points.
	MainHandler string `name:"main-handler" help:"Strategy for main/init: 'log-fatal', 'os-exit', 'panic'." default:"log-fatal"`

	// NonErrorFallback strategy for functions that do not return error.
	NonErrorFallback string `name:"non-error-fallback" help:"Fallback strategy when functions don't return errors: 'log', 'fatal', 'panic'." default:"log"`

	// ErrorTemplate template for return statements.
	ErrorTemplate string `name:"error-template" help:"Template for return (e.g. '{return-zero}, err')." default:"{return-zero}, err"`

	// Blank enables checking for errors assigned to blank identifier.
	Blank bool `name:"blank" help:"If true, check for errors assigned to blank identifier." default:"false"`

	// Asserts enables checking for ignored type assertion results.
	Asserts bool `name:"asserts" aliases:"assert" help:"If true, check for ignored type assertion results." default:"false"`

	// StrictErrcheck restricts detection scope to strict errcheck rules (5 statement types, type assertions, recover).
	StrictErrcheck bool `name:"strict-errcheck" help:"Enforce strict errcheck detection scope without requiring check mode." default:"false"`

	// IgnoreTests disables checking of _test.go files.
	IgnoreTests bool `name:"ignoretests" help:"If true, checking of _test.go files is disabled." default:"false"`

	// IgnoreGenerated disables checking of files with generated code headers.
	IgnoreGenerated bool `name:"ignoregenerated" help:"If true, checking of files with generated code is disabled." default:"false"`

	// Exclude specifies path to file containing list of functions to exclude.
	Exclude string `name:"exclude" help:"Path to file containing list of functions to exclude from checking."`

	// ExcludeOnly specifies that only exclusions from the exclude file should be used.
	ExcludeOnly bool `name:"excludeonly" help:"Use only excludes from --exclude file, disabling default excludes." default:"false"`

	// Tags specifies build tags to include.
	Tags string `name:"tags" help:"Space- or comma-separated list of build tags to include."`

	// Mod specifies module download mode.
	Mod string `name:"mod" help:"Module download mode (readonly or vendor)."`

	// AbsPath specifies printing absolute paths to files in reports.
	AbsPath bool `name:"abspath" help:"Print absolute paths to files." default:"false"`

	// Verbose specifies printing verbose output with selector names.
	Verbose bool `name:"verbose" help:"Produce more verbose logging and output." default:"false"`

	// Ignore specifies legacy comma-separated pkg:regex pairs.
	Ignore string `name:"ignore" help:"Comma-separated list of pkg:regex pairs to ignore."`

	// IgnorePkg specifies legacy comma-separated list of package paths to ignore.
	IgnorePkg string `name:"ignorepkg" help:"Comma-separated list of package paths to ignore."`

	// FromErrcheck specifies a file path (or '-' for stdin) containing errcheck output to auto-fix.
	FromErrcheck string `name:"from-errcheck" help:"Path to file (or '-' for stdin) containing errcheck output to auto-fix."`

	// Version prints the version information and exits.
	Version kong.VersionFlag `name:"version" help:"Print version information and exit."`
}
