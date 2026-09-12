package cli

import (
	"bytes"
	"errors"
	"strings"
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
	if err := Run([]string{}, &out, "dev"); !errors.Is(err, expected) && err.Error() != expected.Error() {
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

func TestRun_SingleDashFlags(t *testing.T) {
	origRunner := RunRunner
	defer func() { RunRunner = origRunner }()

	var receivedOpts runner.Options
	RunRunner = func(opts runner.Options) error {
		receivedOpts = opts
		return nil
	}

	args := []string{
		"-blank",
		"-assert",
		"-ignoretests",
		"-ignoregenerated",
		"-exclude=custom.txt",
		"-excludeonly",
		"-tags=t1,t2",
		"-mod=vendor",
		"-abspath",
		"-verbose",
		"-strict-errcheck",
	}

	var out bytes.Buffer
	if err := Run(args, &out, "dev"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if !receivedOpts.Blank {
		t.Error("expected Blank to be true")
	}
	if !receivedOpts.Asserts {
		t.Error("expected Asserts to be true from -assert")
	}
	if !receivedOpts.IgnoreTests {
		t.Error("expected IgnoreTests to be true")
	}
	if !receivedOpts.IgnoreGenerated {
		t.Error("expected IgnoreGenerated to be true")
	}
	if receivedOpts.Exclude != "custom.txt" {
		t.Errorf("expected Exclude=custom.txt, got %q", receivedOpts.Exclude)
	}
	if !receivedOpts.ExcludeOnly {
		t.Error("expected ExcludeOnly to be true")
	}
	if len(receivedOpts.Tags) != 2 || receivedOpts.Tags[0] != "t1" || receivedOpts.Tags[1] != "t2" {
		t.Errorf("expected Tags=[t1 t2], got %v", receivedOpts.Tags)
	}
	if receivedOpts.Mod != "vendor" {
		t.Errorf("expected Mod=vendor, got %q", receivedOpts.Mod)
	}
	if !receivedOpts.AbsPath {
		t.Error("expected AbsPath to be true")
	}
	if !receivedOpts.Verbose {
		t.Error("expected Verbose to be true")
	}
	if !receivedOpts.StrictErrcheck {
		t.Error("expected StrictErrcheck to be true")
	}
	if receivedOpts.Recursive {
		t.Error("expected Recursive to be false when StrictErrcheck is true")
	}
}

// TestRun_StrictErrcheckModes verifies that --strict-errcheck decouples from Check mode.
func TestRun_StrictErrcheckModes(t *testing.T) {
	origRunner := RunRunner
	defer func() { RunRunner = origRunner }()

	var receivedOpts runner.Options
	RunRunner = func(opts runner.Options) error {
		receivedOpts = opts
		return nil
	}

	var stdout bytes.Buffer
	// 1. --strict-errcheck alone defaults to Fix mode (Check == false)
	err := Run([]string{"--strict-errcheck"}, &stdout, "1.0.0")
	if err != nil {
		t.Fatalf("expected nil error, got %v", err)
	}
	if receivedOpts.Check {
		t.Error("expected Check to be false when --strict-errcheck is provided alone without --check")
	}
	if !receivedOpts.StrictErrcheck {
		t.Error("expected StrictErrcheck to be true")
	}

	// 2. --strict-errcheck with --check enables Check mode
	err = Run([]string{"--strict-errcheck", "--check"}, &stdout, "1.0.0")
	if err != nil {
		t.Fatalf("expected nil error, got %v", err)
	}
	if !receivedOpts.Check {
		t.Error("expected Check to be true when --strict-errcheck and --check are provided")
	}
}

// TestRun_FromErrcheck verifies that --from-errcheck parses stdin and file paths.
func TestRun_FromErrcheck(t *testing.T) {
	origRunner := RunRunner
	origStdin := stdinReader
	defer func() {
		RunRunner = origRunner
		stdinReader = origStdin
	}()

	var receivedOpts runner.Options
	RunRunner = func(opts runner.Options) error {
		receivedOpts = opts
		return nil
	}

	stdinReader = strings.NewReader("sample.go:10:5:\tfail()\n")
	var stdout bytes.Buffer
	err := Run([]string{"--from-errcheck=-"}, &stdout, "1.0.0")
	if err != nil {
		t.Fatalf("expected nil error, got %v", err)
	}
	if receivedOpts.ErrcheckReader == nil {
		t.Error("expected ErrcheckReader to be set from stdin")
	}

	err = Run([]string{"--from-errcheck=report.txt"}, &stdout, "1.0.0")
	if err != nil {
		t.Fatalf("expected nil error, got %v", err)
	}
	if receivedOpts.FromErrcheck != "report.txt" {
		t.Errorf("expected FromErrcheck=report.txt, got %q", receivedOpts.FromErrcheck)
	}
}
