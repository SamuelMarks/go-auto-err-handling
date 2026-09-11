// Command errcheck provides an exact drop-in CLI replacement for kisielk/errcheck.
package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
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
	var tagsStr, ignorePkg, ignoreStr string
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
	fs.StringVar(&tagsStr, "tags", "", "comma or space-separated list of build tags to include")
	fs.StringVar(&ignorePkg, "ignorepkg", "", "comma-separated list of package paths to ignore")
	fs.StringVar(&ignoreStr, "ignore", "", "comma-separated list of pairs of the form pkg:regex")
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
		Mod: mod,
	}

	if tagsStr != "" {
		tags := strings.FieldsFunc(tagsStr, func(c rune) bool {
			return c == ' ' || c == ','
		})
		for _, tag := range tags {
			if tag != "" {
				checker.Tags = append(checker.Tags, tag)
			}
		}
	}

	if !excludeOnly {
		checker.Exclusions.Symbols = append(checker.Exclusions.Symbols, errcheck.DefaultExcludedSymbols...)
	}

	if excludeFile != "" {
		excludes, err := errcheck.ReadExcludes(excludeFile)
		if err != nil {
			fmt.Fprintf(stderr, "Could not read exclude file: %v\n", err)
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

	if ignoreStr != "" {
		reMap := make(map[string]*regexp.Regexp)
		for _, pair := range strings.Split(ignoreStr, ",") {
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
				fmt.Fprintf(stderr, "invalid regex in -ignore: %v\n", err)
				return cli.ExitFatalError
			}
			reMap[pkgName] = compiledRe
		}
		checker.Exclusions.SymbolRegexpsByPackage = reMap
	}

	paths := fs.Args()
	if len(paths) == 0 {
		paths = []string{"."}
	}

	result, err := checkPathsFn(checker, paths...)
	if err != nil {
		fmt.Fprintf(stderr, "error: failed to check packages: %s\n", err)
		return cli.ExitFatalError
	}

	if len(result.UncheckedErrors) > 0 {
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
				fmt.Fprintf(stdout, "%s:\t%s\t%s\n", pos, uerr.FuncName, uerr.Line)
			} else {
				fmt.Fprintf(stdout, "%s:\t%s\n", pos, uerr.Line)
			}
		}
		return cli.ExitUncheckedError
	}

	return cli.ExitCodeOk
}
