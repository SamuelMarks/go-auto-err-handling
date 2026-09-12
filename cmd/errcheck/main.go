// Command errcheck provides an exact drop-in CLI replacement for kisielk/errcheck.
package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/SamuelMarks/go-auto-err-handling/pkg/cli"
	"github.com/SamuelMarks/go-auto-err-handling/pkg/errcheck"
)

var osExit = os.Exit
var checkPathsFn = (*errcheck.Checker).CheckPaths
var getwdFn = os.Getwd
var osArgs = os.Args

// main is the CLI entry point for errcheck.
func main() {
	code := run(osArgs[1:], os.Stdout, os.Stderr)
	osExit(code)
}

// tagsFlag implements flag.Value to accumulate build tags from multiple flag instances.
type tagsFlag []string

// String formats the tags slice as a comma-separated string.
func (f *tagsFlag) String() string {
	if f == nil {
		return ""
	}
	return strings.Join(*f, ",")
}

// Set appends comma- or space-delimited tags to the slice.
//
// s: Tag argument string.
//
// Returns an error if tag processing fails.
func (f *tagsFlag) Set(s string) error {
	if s == "" {
		return nil
	}
	tags := strings.FieldsFunc(s, func(c rune) bool {
		return c == ' ' || c == ','
	})
	for _, tag := range tags {
		if tag != "" {
			*f = append(*f, tag)
		}
	}
	return nil
}

// ignoreFlag implements flag.Value to accumulate package:regex pairs across multiple flag instances.
type ignoreFlag map[string]*regexp.Regexp

// String formats the map of package regexes.
func (f ignoreFlag) String() string {
	if f == nil {
		return ""
	}
	var pairs []string
	for pkg, re := range f {
		if re == nil {
			continue
		}
		if pkg == "" {
			pairs = append(pairs, re.String())
		} else {
			pairs = append(pairs, fmt.Sprintf("%s:%s", pkg, re.String()))
		}
	}
	sort.Strings(pairs)
	return strings.Join(pairs, ",")
}

// Set parses comma-separated pkg:regex pairs and inserts compiled regexes into the map.
//
// s: The input string of pkg:regex pairs.
//
// Returns an error if regex compilation fails.
func (f ignoreFlag) Set(s string) error {
	if s == "" {
		return nil
	}
	for _, pair := range strings.Split(s, ",") {
		pair = strings.TrimSpace(pair)
		if pair == "" {
			continue
		}
		colonIndex := strings.Index(pair, ":")
		var pkgName, reStr string
		if colonIndex == -1 {
			pkgName = ""
			reStr = pair
		} else {
			pkgName = pair[:colonIndex]
			reStr = pair[colonIndex+1:]
		}
		compiledRe, err := regexp.Compile(reStr)
		if err != nil {
			return err
		}
		f[pkgName] = compiledRe
	}
	return nil
}

// logf writes a formatted message to stderr if verbose logging is enabled.
//
// w: Destination writer for logging.
// verbose: Whether verbose mode is active.
// msg: Message format string.
// args: Format arguments.
func logf(w io.Writer, verbose bool, msg string, args ...any) {
	if verbose && w != nil {
		if _, err := fmt.Fprintf(w, msg+"\n", args...); err != nil {
			return
		}
	}
}

// reportResult formats and prints discovered unchecked errors to stdout.
//
// stdout: Destination writer for formatted error messages.
// result: The result containing unchecked errors.
// abspath: If true, prints absolute file paths.
// verbose: If true, prints the function name when available.
func reportResult(stdout io.Writer, result errcheck.Result, abspath bool, verbose bool) {
	wd, err := getwdFn()
	if err != nil {
		wd = ""
	}

	for _, uerr := range result.UncheckedErrors {
		pos := uerr.Pos.String()
		if !abspath && wd != "" {
			if rel, err := filepath.Rel(wd, pos); err == nil {
				pos = rel
			}
		}

		if verbose && uerr.FuncName != "" {
			if _, err := fmt.Fprintf(stdout, "%s:\t%s\t%s\n", pos, uerr.FuncName, uerr.Line); err != nil {
				return
			}
		} else {
			if _, err := fmt.Fprintf(stdout, "%s:\t%s\n", pos, uerr.Line); err != nil {
				return
			}
		}
	}
}

// run parses command line arguments and runs the error checker.
//
// args: Command line arguments without program name.
// stdout: Destination writer for output.
// stderr: Destination writer for error messages.
//
// Returns the process exit status code (0, 1, or 2).
func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("errcheck", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var checkBlank, checkAsserts bool
	var ignoreTests, ignoreGenerated bool
	var verbose, abspath bool
	var tags tagsFlag
	var ignorePkg string
	ignore := make(ignoreFlag)
	var excludeFile string
	var excludeOnly bool
	var mod string

	fs.BoolVar(&checkBlank, "blank", false, "if true, check for errors assigned to blank identifier")
	fs.BoolVar(&checkAsserts, "asserts", false, "if true, check for ignored type assertion results")
	fs.BoolVar(&checkAsserts, "assert", false, "alias for -asserts")
	fs.BoolVar(&ignoreTests, "ignoretests", false, "if true, checking of _test.go files is disabled")
	fs.BoolVar(&ignoreGenerated, "ignoregenerated", false, "if true, checking of files with generated code is disabled")
	fs.BoolVar(&verbose, "verbose", false, "produce more verbose logging")
	fs.BoolVar(&abspath, "abspath", false, "print absolute paths to files")
	fs.Var(&tags, "tags", "comma or space-separated list of build tags to include")
	fs.StringVar(&ignorePkg, "ignorepkg", "", "comma-separated list of package paths to ignore")
	fs.Var(ignore, "ignore", "comma-separated list of pairs of the form pkg:regex")
	fs.StringVar(&excludeFile, "exclude", "", "path to a file containing a list of functions to exclude")
	fs.BoolVar(&excludeOnly, "excludeonly", false, "use only excludes from -exclude file")
	fs.StringVar(&mod, "mod", "", "module download mode to use: readonly or vendor")

	if err := fs.Parse(args); err != nil {
		return cli.ExitFatalError
	}

	checker := &errcheck.Checker{
		Exclusions: errcheck.Exclusions{
			BlankAssignments: !checkBlank,
			TypeAssertions:   !checkAsserts,
			TestFiles:        ignoreTests,
			GeneratedFiles:   ignoreGenerated,
		},
		Tags: tags,
		Mod:  mod,
	}

	if verbose {
		checker.LogWriter = stderr
	}

	if !excludeOnly {
		checker.Exclusions.Symbols = append(checker.Exclusions.Symbols, errcheck.DefaultExcludedSymbols...)
	}

	if excludeFile != "" {
		excludes, err := errcheck.ReadExcludes(excludeFile)
		if err != nil {
			if _, pErr := fmt.Fprintf(stderr, "Could not read exclude file: %v\n", err); pErr != nil {
				return cli.ExitFatalError
			}
			return cli.ExitFatalError
		}
		checker.Exclusions.Symbols = append(checker.Exclusions.Symbols, excludes...)
	}

	if ignorePkg != "" {
		for _, p := range strings.Split(ignorePkg, ",") {
			p = strings.TrimSpace(p)
			if p != "" {
				checker.Exclusions.Packages = append(checker.Exclusions.Packages, p)
			}
		}
	}

	if len(ignore) > 0 {
		checker.Exclusions.SymbolRegexpsByPackage = ignore
	}

	paths := fs.Args()
	if len(paths) == 0 {
		paths = []string{"."}
	}

	result, err := checkPathsFn(checker, paths...)
	if err != nil {
		if _, pErr := fmt.Fprintf(stderr, "error: failed to check packages: %s\n", err); pErr != nil {
			return cli.ExitFatalError
		}
		return cli.ExitFatalError
	}

	if len(result.UncheckedErrors) > 0 {
		reportResult(stdout, result, abspath, verbose)
		return cli.ExitUncheckedError
	}

	return cli.ExitCodeOk
}
