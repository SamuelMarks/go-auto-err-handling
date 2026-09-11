// Package cli provides the go-auto-err-handling CLI configuration and execution engine.
package cli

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

// ExitError wraps an underlying error with an explicit process exit status code.
type ExitError struct {
	// Code is the numeric process exit status.
	Code int
	// Err is the underlying error.
	Err error
}

// Error returns the wrapped error message, or a default message if Err is nil.
func (e *ExitError) Error() string {
	if e.Err == nil {
		return fmt.Sprintf("exit code %d", e.Code)
	}
	return e.Err.Error()
}

// Unwrap returns the underlying error.
func (e *ExitError) Unwrap() error {
	return e.Err
}

// ExitCode returns the configured process exit status.
func (e *ExitError) ExitCode() int {
	return e.Code
}

// NewExitError constructs a new ExitError wrapping the given error with an exit code.
//
// code: The process exit status code.
// err: The underlying cause of the failure.
//
// Returns a pointer to the initialized ExitError.
func NewExitError(code int, err error) *ExitError {
	return &ExitError{Code: code, Err: err}
}
