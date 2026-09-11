package errcheck

import (
	pkgerrcheck "github.com/SamuelMarks/go-auto-err-handling/pkg/errcheck"
)

// ErrNoGoFiles is returned when a package contains no Go source files.
var ErrNoGoFiles = pkgerrcheck.ErrNoGoFiles

// DefaultExcludedSymbols is the canonical list of standard library functions and methods
// excluded by default to avoid noise (e.g. fmt.Println, bytes.Buffer.Write).
var DefaultExcludedSymbols = pkgerrcheck.DefaultExcludedSymbols

// ReadExcludes reads an exclude file containing function and method signatures,
// ignoring lines that start with // comments or empty lines.
//
// path: The filesystem path to the exclude file.
//
// Returns the slice of excluded signatures, or an error if reading fails.
func ReadExcludes(path string) ([]string, error) {
	return pkgerrcheck.ReadExcludes(path)
}

// Analyzer is the go/analysis Analyzer for errcheck.
var Analyzer = pkgerrcheck.Analyzer

// UncheckedError describes an unhandled error or type assertion location.
type UncheckedError = pkgerrcheck.UncheckedError

// Result contains all unchecked errors discovered by the Checker.
type Result = pkgerrcheck.Result

// Exclusions defines the exclusion criteria for the Checker.
type Exclusions = pkgerrcheck.Exclusions

// Checker coordinates package loading and static error checking matching errcheck.
type Checker = pkgerrcheck.Checker
