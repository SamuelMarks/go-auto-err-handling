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
