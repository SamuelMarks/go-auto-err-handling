package runner

import (
	"errors"
	"testing"
)

// TestCheckError_Methods verifies CheckError methods and exit code.
func TestCheckError_Methods(t *testing.T) {
	err := NewCheckError(5)
	if err.ExitCode() != ExitUncheckedError {
		t.Errorf("expected exit code %d, got %d", ExitUncheckedError, err.ExitCode())
	}
	expectedMsg := "check failed: 5 unhandled errors found"
	if err.Error() != expectedMsg {
		t.Errorf("expected %q, got %q", expectedMsg, err.Error())
	}
}

// TestFatalError_Methods verifies FatalError methods, unwrapping, and nil error handling.
func TestFatalError_Methods(t *testing.T) {
	underlying := errors.New("underlying fatal failure")
	err := NewFatalError(underlying)

	if err.ExitCode() != ExitFatalError {
		t.Errorf("expected exit code %d, got %d", ExitFatalError, err.ExitCode())
	}
	if err.Error() != "underlying fatal failure" {
		t.Errorf("expected %q, got %q", "underlying fatal failure", err.Error())
	}
	if !errors.Is(err, underlying) {
		t.Errorf("expected errors.Is to match underlying error")
	}
	if err.Unwrap() != underlying {
		t.Errorf("expected Unwrap to return underlying error")
	}

	// Nil error branch
	nilErr := NewFatalError(nil)
	if nilErr.Error() != "fatal error" {
		t.Errorf("expected %q, got %q", "fatal error", nilErr.Error())
	}
	if nilErr.Unwrap() != nil {
		t.Errorf("expected nil unwrap")
	}
}
