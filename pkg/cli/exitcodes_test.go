package cli

import (
	"errors"
	"testing"
)

// TestExitError_Methods tests the methods of ExitError including nil Err handling.
func TestExitError_Methods(t *testing.T) {
	underlying := errors.New("underlying failure")
	exitErr := NewExitError(ExitFatalError, underlying)

	if exitErr.ExitCode() != ExitFatalError {
		t.Errorf("expected exit code %d, got %d", ExitFatalError, exitErr.ExitCode())
	}
	if exitErr.Error() != "underlying failure" {
		t.Errorf("expected %q, got %q", "underlying failure", exitErr.Error())
	}
	if !errors.Is(exitErr, underlying) {
		t.Errorf("expected errors.Is to match underlying error")
	}
	if exitErr.Unwrap() != underlying {
		t.Errorf("expected Unwrap to return underlying error")
	}

	// Nil error branch
	nilErr := NewExitError(ExitUncheckedError, nil)
	if nilErr.Error() != "exit code 1" {
		t.Errorf("expected %q, got %q", "exit code 1", nilErr.Error())
	}
	if nilErr.Unwrap() != nil {
		t.Errorf("expected nil unwrap")
	}
}
