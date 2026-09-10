package cli

import (
	"bytes"
	"errors"
	"testing"

	"github.com/SamuelMarks/go-auto-err-handling/pkg/runner"
	"github.com/alecthomas/kong"
)

func TestRun_ParseError(t *testing.T) {
	origRunner := RunRunner
	defer func() { RunRunner = origRunner }()

	RunRunner = func(_ runner.Options) error {
		return nil
	}

	var out bytes.Buffer
	if err := Run([]string{"--definitely-not-a-flag"}, &out, "dev"); err == nil {
		t.Fatal("expected parse error")
	}
}

func TestRun_Success(t *testing.T) {
	origRunner := RunRunner
	defer func() { RunRunner = origRunner }()

	called := false
	RunRunner = func(_ runner.Options) error {
		called = true
		return nil
	}

	var out bytes.Buffer
	if err := Run([]string{}, &out, "dev"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !called {
		t.Fatal("expected runner to be called")
	}
}

func TestRun_CheckMode(t *testing.T) {
	origRunner := RunRunner
	defer func() { RunRunner = origRunner }()

	called := false
	RunRunner = func(opts runner.Options) error {
		called = true
		if !opts.Check {
			t.Fatal("expected Check to be true")
		}
		return nil
	}

	var out bytes.Buffer
	if err := Run([]string{"--check"}, &out, "dev"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !called {
		t.Fatal("expected runner to be called")
	}
}

func TestRun_RunnerError(t *testing.T) {
	origRunner := RunRunner
	defer func() { RunRunner = origRunner }()

	expected := errors.New("runner failure")
	RunRunner = func(_ runner.Options) error {
		return expected
	}

	var out bytes.Buffer
	if err := Run([]string{}, &out, "dev"); err != expected {
		t.Fatalf("expected %v, got %v", expected, err)
	}
}

func TestRun_KongNewError(t *testing.T) {
	orig := KongNew
	defer func() { KongNew = orig }()

	expected := errors.New("kong new failed")
	KongNew = func(_ interface{}, _ ...kong.Option) (*kong.Kong, error) {
		return nil, expected
	}

	var out bytes.Buffer
	if err := Run([]string{}, &out, "dev"); err != expected {
		t.Fatalf("expected %v, got %v", expected, err)
	}
}

func TestRun_ErrcheckFlags(t *testing.T) {
	origRunner := RunRunner
	defer func() { RunRunner = origRunner }()

	var receivedOpts runner.Options
	RunRunner = func(opts runner.Options) error {
		receivedOpts = opts
		return nil
	}

	args := []string{
		"--blank",
		"--asserts",
		"--ignoretests",
		"--ignoregenerated",
		"--exclude=excludes.txt",
		"--excludeonly",
		"--tags=tag1,tag2 ,tag3",
		"--mod=readonly",
		"--abspath",
		"--verbose",
		"--ignore=fmt:.*",
		"--ignorepkg=os,io",
	}

	var out bytes.Buffer
	if err := Run(args, &out, "dev"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if !receivedOpts.Blank {
		t.Error("expected Blank to be true")
	}
	if !receivedOpts.Asserts {
		t.Error("expected Asserts to be true")
	}
	if !receivedOpts.IgnoreTests {
		t.Error("expected IgnoreTests to be true")
	}
	if !receivedOpts.IgnoreGenerated {
		t.Error("expected IgnoreGenerated to be true")
	}
	if receivedOpts.Exclude != "excludes.txt" {
		t.Errorf("expected Exclude=excludes.txt, got %q", receivedOpts.Exclude)
	}
	if !receivedOpts.ExcludeOnly {
		t.Error("expected ExcludeOnly to be true")
	}
	if len(receivedOpts.Tags) != 3 || receivedOpts.Tags[0] != "tag1" || receivedOpts.Tags[1] != "tag2" || receivedOpts.Tags[2] != "tag3" {
		t.Errorf("expected Tags=[tag1 tag2 tag3], got %v", receivedOpts.Tags)
	}
	if receivedOpts.Mod != "readonly" {
		t.Errorf("expected Mod=readonly, got %q", receivedOpts.Mod)
	}
	if !receivedOpts.AbsPath {
		t.Error("expected AbsPath to be true")
	}
	if !receivedOpts.Verbose {
		t.Error("expected Verbose to be true")
	}
	if receivedOpts.Ignore != "fmt:.*" {
		t.Errorf("expected Ignore=fmt:.*, got %q", receivedOpts.Ignore)
	}
	if receivedOpts.IgnorePkg != "os,io" {
		t.Errorf("expected IgnorePkg=os,io, got %q", receivedOpts.IgnorePkg)
	}
}
