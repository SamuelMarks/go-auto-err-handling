package main

import (
	"bytes"
	"errors"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SamuelMarks/go-auto-err-handling/pkg/cli"
	"github.com/SamuelMarks/go-auto-err-handling/pkg/errcheck"
)

// TestMainExecution verifies main() passes exit code to osExit.
func TestMainExecution(t *testing.T) {
	origExit := osExit
	origArgs := osArgs
	defer func() {
		osExit = origExit
		osArgs = origArgs
	}()
	osArgs = []string{"errcheck"}

	var capturedCode int
	osExit = func(code int) {
		capturedCode = code
	}

	origCheckPaths := checkPathsFn
	defer func() { checkPathsFn = origCheckPaths }()
	checkPathsFn = func(c *errcheck.Checker, paths ...string) (errcheck.Result, error) {
		return errcheck.Result{}, nil
	}

	main()
	if capturedCode != cli.ExitCodeOk {
		t.Errorf("expected exit code %d, got %d", cli.ExitCodeOk, capturedCode)
	}
}

// TestRun_FlagErrors verifies flag parsing errors return ExitFatalError.
func TestRun_FlagErrors(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"-nonexistent-flag"}, &stdout, &stderr)
	if code != cli.ExitFatalError {
		t.Errorf("expected exit code %d, got %d", cli.ExitFatalError, code)
	}
}

// TestRun_ExcludeFile verifies handling of valid and invalid exclude files.
func TestRun_ExcludeFile(t *testing.T) {
	tmpDir := t.TempDir()
	excludePath := filepath.Join(tmpDir, "exclude.txt")
	if err := os.WriteFile(excludePath, []byte("fmt.Println\n"), 0644); err != nil {
		t.Fatalf("failed to write exclude: %v", err)
	}

	origCheckPaths := checkPathsFn
	defer func() { checkPathsFn = origCheckPaths }()

	var capturedChecker *errcheck.Checker
	checkPathsFn = func(c *errcheck.Checker, paths ...string) (errcheck.Result, error) {
		capturedChecker = c
		return errcheck.Result{}, nil
	}

	var stdout, stderr bytes.Buffer
	code := run([]string{"-exclude", excludePath, "-excludeonly"}, &stdout, &stderr)
	if code != cli.ExitCodeOk {
		t.Fatalf("expected exit code %d, got %d (stderr: %s)", cli.ExitCodeOk, code, stderr.String())
	}
	if capturedChecker == nil || len(capturedChecker.Exclusions.Symbols) != 1 {
		t.Errorf("expected 1 excluded symbol, got: %v", capturedChecker)
	}

	// Missing exclude file error
	codeErr := run([]string{"-exclude", filepath.Join(tmpDir, "missing.txt")}, &stdout, &stderr)
	if codeErr != cli.ExitFatalError {
		t.Errorf("expected ExitFatalError for missing exclude file, got %d", codeErr)
	}
}

// TestRun_TagsAndIgnoreFlags verifies tags, ignorepkg, and ignore regex parsing.
func TestRun_TagsAndIgnoreFlags(t *testing.T) {
	origCheckPaths := checkPathsFn
	defer func() { checkPathsFn = origCheckPaths }()

	var capturedChecker *errcheck.Checker
	checkPathsFn = func(c *errcheck.Checker, paths ...string) (errcheck.Result, error) {
		capturedChecker = c
		return errcheck.Result{}, nil
	}

	var stdout, stderr bytes.Buffer
	args := []string{
		"-tags", "tag1, tag2",
		"-ignorepkg", "pkg1, pkg2",
		"-ignore", "pkg1:.*, Read|Write, ,",
		"-assert",
		"-blank",
		"-ignoretests",
		"-ignoregenerated",
		"-mod", "vendor",
	}

	code := run(args, &stdout, &stderr)
	if code != cli.ExitCodeOk {
		t.Fatalf("expected ExitCodeOk, got %d (stderr: %s)", code, stderr.String())
	}

	if len(capturedChecker.Tags) != 2 {
		t.Errorf("expected 2 tags, got %v", capturedChecker.Tags)
	}
	if len(capturedChecker.Exclusions.Packages) != 2 {
		t.Errorf("expected 2 ignored packages, got %v", capturedChecker.Exclusions.Packages)
	}
	if len(capturedChecker.Exclusions.SymbolRegexpsByPackage) != 2 {
		t.Errorf("expected 2 ignore regexes, got %v", capturedChecker.Exclusions.SymbolRegexpsByPackage)
	}
	if capturedChecker.Mod != "vendor" {
		t.Errorf("expected mod=vendor, got %q", capturedChecker.Mod)
	}

	// Invalid regex in -ignore
	badRegexCode := run([]string{"-ignore", "[unclosed"}, &stdout, &stderr)
	if badRegexCode != cli.ExitFatalError {
		t.Errorf("expected ExitFatalError on bad regex, got %d", badRegexCode)
	}
}

// TestRun_CheckPathsError verifies fatal error handling when checking paths fails.
func TestRun_CheckPathsError(t *testing.T) {
	origCheckPaths := checkPathsFn
	defer func() { checkPathsFn = origCheckPaths }()

	checkPathsFn = func(c *errcheck.Checker, paths ...string) (errcheck.Result, error) {
		return errcheck.Result{}, errors.New("check failed")
	}

	var stdout, stderr bytes.Buffer
	code := run([]string{"."}, &stdout, &stderr)
	if code != cli.ExitFatalError {
		t.Errorf("expected ExitFatalError, got %d", code)
	}
	if !strings.Contains(stderr.String(), "check failed") {
		t.Errorf("expected stderr to contain error message, got %q", stderr.String())
	}
}

// TestRun_UncheckedErrorsOutput verifies formatting of unchecked errors in standard and verbose modes.
func TestRun_UncheckedErrorsOutput(t *testing.T) {
	origCheckPaths := checkPathsFn
	origGetwd := getwdFn
	defer func() {
		checkPathsFn = origCheckPaths
		getwdFn = origGetwd
	}()

	wd := "/app/root"
	getwdFn = func() (string, error) {
		return wd, nil
	}

	checkPathsFn = func(c *errcheck.Checker, paths ...string) (errcheck.Result, error) {
		return errcheck.Result{
			UncheckedErrors: []errcheck.UncheckedError{
				{
					Pos:      token.Position{Filename: "/app/root/pkg/file.go", Line: 12, Column: 5},
					Line:     "fail()",
					FuncName: "pkg.fail",
				},
			},
		}, nil
	}

	// 1. Relative Standard output
	var stdout1, stderr1 bytes.Buffer
	code1 := run([]string{"."}, &stdout1, &stderr1)
	if code1 != cli.ExitUncheckedError {
		t.Errorf("expected ExitUncheckedError, got %d", code1)
	}
	if !strings.Contains(stdout1.String(), "pkg/file.go:12:5:\tfail()") {
		t.Errorf("unexpected standard output:\n%s", stdout1.String())
	}

	// 2. Absolute Verbose output
	var stdout2, stderr2 bytes.Buffer
	code2 := run([]string{"-abspath", "-verbose", "."}, &stdout2, &stderr2)
	if code2 != cli.ExitUncheckedError {
		t.Errorf("expected ExitUncheckedError, got %d", code2)
	}
	if !strings.Contains(stdout2.String(), "/app/root/pkg/file.go:12:5:\tpkg.fail\tfail()") {
		t.Errorf("unexpected verbose output:\n%s", stdout2.String())
	}

	// 3. getwd error fallback
	getwdFn = func() (string, error) {
		return "", errors.New("wd error")
	}
	var stdout3, stderr3 bytes.Buffer
	code3 := run([]string{"."}, &stdout3, &stderr3)
	if code3 != cli.ExitUncheckedError {
		t.Errorf("expected ExitUncheckedError, got %d", code3)
	}
}
