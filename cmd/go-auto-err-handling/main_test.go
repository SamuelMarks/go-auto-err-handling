package main

import (
	"bytes"
	"errors"
	"io"
	"testing"

	"github.com/SamuelMarks/go-auto-err-handling/pkg/cli"
	"github.com/SamuelMarks/go-auto-err-handling/pkg/runner"
)

func TestMain_NoError(t *testing.T) {
	origRun := runFn
	origFatal := fatalf
	defer func() {
		runFn = origRun
		fatalf = origFatal
	}()

	calledFatal := false
	runFn = func(_ []string, _ io.Writer) error {
		return nil
	}
	fatalf = func(args ...interface{}) {
		calledFatal = true
	}

	main()
	if calledFatal {
		t.Fatal("expected fatalf not to be called")
	}
}

func TestMain_WithError(t *testing.T) {
	origRun := runFn
	origFatal := fatalf
	defer func() {
		runFn = origRun
		fatalf = origFatal
	}()

	expected := errors.New("boom")
	var got error
	runFn = func(_ []string, _ io.Writer) error {
		return expected
	}
	fatalf = func(args ...interface{}) {
		if len(args) > 0 {
			if err, ok := args[0].(error); ok {
				got = err
			}
		}
	}

	main()
	if got != expected {
		t.Fatalf("expected fatalf to receive %v, got %v", expected, got)
	}
}

func TestRun(t *testing.T) {
	origRunner := cli.RunRunner
	defer func() { cli.RunRunner = origRunner }()

	called := false
	cli.RunRunner = func(_ runner.Options) error {
		called = true
		return nil
	}

	var out bytes.Buffer
	if err := run([]string{}, &out); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !called {
		t.Fatal("expected cli.RunRunner to be called")
	}
}

type mockExitCoder struct {
	code int
}

func (m mockExitCoder) Error() string { return "mock error" }
func (m mockExitCoder) ExitCode() int { return m.code }

func TestMain_WithExitCoder(t *testing.T) {
	origRun := runFn
	origExit := exitFn
	origFatal := fatalf
	defer func() {
		runFn = origRun
		exitFn = origExit
		fatalf = origFatal
	}()

	var exitCode int
	exitFn = func(code int) {
		exitCode = code
	}
	calledFatal := false
	fatalf = func(_ ...interface{}) {
		calledFatal = true
	}

	runFn = func(_ []string, _ io.Writer) error {
		return mockExitCoder{code: 1}
	}
	main()
	if exitCode != 1 || calledFatal {
		t.Errorf("expected exitCode 1 and not fatal, got %d, calledFatal=%v", exitCode, calledFatal)
	}

	runFn = func(_ []string, _ io.Writer) error {
		return mockExitCoder{code: 2}
	}
	main()
	if exitCode != 2 || calledFatal {
		t.Errorf("expected exitCode 2 and not fatal, got %d, calledFatal=%v", exitCode, calledFatal)
	}
}

func TestRun_AssertAliasAndStrictErrcheck(t *testing.T) {
	origRunner := cli.RunRunner
	defer func() { cli.RunRunner = origRunner }()

	var receivedOpts runner.Options
	cli.RunRunner = func(opts runner.Options) error {
		receivedOpts = opts
		return nil
	}

	args := []string{
		"--assert",
		"--strict-errcheck",
	}

	var out bytes.Buffer
	if err := run(args, &out); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if !receivedOpts.Asserts {
		t.Error("expected Asserts to be true from --assert alias")
	}
	if !receivedOpts.StrictErrcheck {
		t.Error("expected StrictErrcheck to be true")
	}
}
