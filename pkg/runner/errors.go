// Package runner orchestrates analysis, transformation, and code generation.
package runner

import "fmt"

const (
	// ExitCodeOk indicates successful command execution.
	ExitCodeOk = 0
	// ExitUncheckedError indicates that unhandled errors were found in check mode.
	ExitUncheckedError = 1
	// ExitFatalError indicates a fatal error such as invalid flags, load failures, or IO errors.
	ExitFatalError = 2
)

// ExitCoder is implemented by errors that specify an explicit process exit status.
type ExitCoder interface {
	error
	ExitCode() int
}

// CheckError indicates that unhandled errors were detected during verification mode.
type CheckError struct {
	// Count is the number of unhandled error sites detected.
	Count int
}

// Error returns the human-readable summary of unhandled errors detected.
func (e *CheckError) Error() string {
	return fmt.Sprintf("check failed: %d unhandled errors found", e.Count)
}

// ExitCode returns ExitUncheckedError (1).
func (e *CheckError) ExitCode() int {
	return ExitUncheckedError
}

// FatalError represents a fatal execution failure (e.g., package loading or IO failure).
type FatalError struct {
	// Err is the underlying execution failure.
	Err error
}

// Error returns the wrapped failure message or a default string if nil.
func (e *FatalError) Error() string {
	if e.Err == nil {
		return "fatal error"
	}
	return e.Err.Error()
}

// Unwrap returns the underlying error.
func (e *FatalError) Unwrap() error {
	return e.Err
}

// ExitCode returns ExitFatalError (2).
func (e *FatalError) ExitCode() int {
	return ExitFatalError
}

// NewCheckError creates a CheckError representing unhandled errors found in verification.
//
// count: Number of unhandled error sites.
//
// Returns a pointer to CheckError.
func NewCheckError(count int) *CheckError {
	return &CheckError{Count: count}
}

// NewFatalError creates a FatalError wrapping an execution error.
//
// err: The underlying cause of the failure.
//
// Returns a pointer to FatalError.
func NewFatalError(err error) *FatalError {
	return &FatalError{Err: err}
}
