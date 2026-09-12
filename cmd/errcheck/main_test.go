package main

import (
	"bytes"
	"errors"
	"go/token"
	"os"
	"os/exec"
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
	codeErrFail := run([]string{"-exclude", filepath.Join(tmpDir, "missing.txt")}, &stdout, failWriter{})
	if codeErrFail != cli.ExitFatalError {
		t.Errorf("expected ExitFatalError for missing exclude file with failWriter, got %d", codeErrFail)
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
	codeFail := run([]string{"."}, &stdout, failWriter{})
	if codeFail != cli.ExitFatalError {
		t.Errorf("expected ExitFatalError with failWriter, got %d", codeFail)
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

	// 4. Verbose output with empty FuncName should match standard format
	checkPathsFn = func(c *errcheck.Checker, paths ...string) (errcheck.Result, error) {
		return errcheck.Result{
			UncheckedErrors: []errcheck.UncheckedError{
				{
					Pos:      token.Position{Filename: "main.go", Line: 5, Column: 2},
					Line:     "fail()",
					FuncName: "",
				},
			},
		}, nil
	}
	var stdout4, stderr4 bytes.Buffer
	code4 := run([]string{"-verbose", "."}, &stdout4, &stderr4)
	if code4 != cli.ExitUncheckedError {
		t.Errorf("expected ExitUncheckedError, got %d", code4)
	}
	if !strings.Contains(stdout4.String(), "main.go:5:2:\tfail()") {
		t.Errorf("expected standard format for empty FuncName in verbose mode, got:\n%s", stdout4.String())
	}

	// 5. Synthetic line directive or missing file should render "??"
	checkPathsFn = func(c *errcheck.Checker, paths ...string) (errcheck.Result, error) {
		return errcheck.Result{
			UncheckedErrors: []errcheck.UncheckedError{
				{
					Pos:      token.Position{Filename: "myfile.txt", Line: 100, Column: 0},
					Line:     "??",
					FuncName: "myFunc",
				},
			},
		}, nil
	}
	var stdout5, stderr5 bytes.Buffer
	code5 := run([]string{"."}, &stdout5, &stderr5)
	if code5 != cli.ExitUncheckedError {
		t.Errorf("expected ExitUncheckedError, got %d", code5)
	}
	if !strings.Contains(stdout5.String(), "myfile.txt:100:\t??\n") {
		t.Errorf("expected 'myfile.txt:100:\\t??\\n' in output, got:\n%s", stdout5.String())
	}

	// 6. Test reportResult error branches with failWriter
	resFail := errcheck.Result{
		UncheckedErrors: []errcheck.UncheckedError{
			{Pos: token.Position{Filename: "f.go", Line: 1}, Line: "f()", FuncName: "myFunc"},
		},
	}
	reportResult(failWriter{}, resFail, false, false)
	reportResult(failWriter{}, resFail, false, true)
}

// failWriter simulates an io.Writer that always fails.
type failWriter struct{}

func (failWriter) Write(p []byte) (int, error) {
	return 0, errors.New("write failure")
}

// TestTagsFlag_Methods tests tagsFlag String and Set methods.
func TestTagsFlag_Methods(t *testing.T) {
	var nilTags *tagsFlag
	if nilTags.String() != "" {
		t.Errorf("expected empty string for nil tagsFlag")
	}

	var tags tagsFlag
	if tags.String() != "" {
		t.Errorf("expected empty string for empty tagsFlag")
	}

	if err := tags.Set(""); err != nil {
		t.Errorf("unexpected error for empty string: %v", err)
	}

	if err := tags.Set("tag1 tag2,tag3"); err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if len(tags) != 3 || tags[0] != "tag1" || tags[1] != "tag2" || tags[2] != "tag3" {
		t.Errorf("unexpected tags: %v", tags)
	}
	if tags.String() != "tag1,tag2,tag3" {
		t.Errorf("expected tag1,tag2,tag3, got %q", tags.String())
	}
}

// TestIgnoreFlag_Methods tests ignoreFlag String and Set methods.
func TestIgnoreFlag_Methods(t *testing.T) {
	var nilIgnore ignoreFlag
	if nilIgnore.String() != "" {
		t.Errorf("expected empty string for nil ignoreFlag")
	}

	ignore := make(ignoreFlag)
	if ignore.String() != "" {
		t.Errorf("expected empty string for empty ignoreFlag")
	}

	// Test nil regexp in map
	ignoreWithNil := ignoreFlag{"nilPkg": nil}
	if ignoreWithNil.String() != "" {
		t.Errorf("expected empty string for nil regexp in map, got %q", ignoreWithNil.String())
	}

	if err := ignore.Set(""); err != nil {
		t.Errorf("unexpected error: %v", err)
	}

	if err := ignore.Set("pkg1:.*, Close.*, ,"); err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if len(ignore) != 2 {
		t.Errorf("expected 2 regexes, got %v", ignore)
	}
	str := ignore.String()
	if !strings.Contains(str, "pkg1:.*") || !strings.Contains(str, "Close.*") {
		t.Errorf("unexpected String output: %q", str)
	}

	if err := ignore.Set("[invalid"); err == nil {
		t.Error("expected error for invalid regex, got nil")
	}
}

// TestLogf tests the logf helper function.
func TestLogf(t *testing.T) {
	var buf bytes.Buffer
	logf(nil, true, "ignored")
	logf(&buf, false, "should not log")
	if buf.Len() != 0 {
		t.Errorf("expected no output when verbose is false, got %q", buf.String())
	}

	logf(&buf, true, "checking %s", "my/pkg")
	if !strings.Contains(buf.String(), "checking my/pkg\n") {
		t.Errorf("expected checking my/pkg, got %q", buf.String())
	}
	logf(failWriter{}, true, "checking %s", "my/pkg")
}

// TestRun_RepeatedFlags tests accumulating -tags and -ignore across multiple flag instances.
func TestRun_RepeatedFlags(t *testing.T) {
	origCheckPaths := checkPathsFn
	defer func() { checkPathsFn = origCheckPaths }()

	var capturedChecker *errcheck.Checker
	checkPathsFn = func(c *errcheck.Checker, paths ...string) (errcheck.Result, error) {
		capturedChecker = c
		return errcheck.Result{}, nil
	}

	var stdout, stderr bytes.Buffer
	args := []string{
		"-tags", "tag1",
		"-tags", "tag2,tag3",
		"-ignore", "pkg1:re1",
		"-ignore", "pkg2:re2",
	}

	code := run(args, &stdout, &stderr)
	if code != cli.ExitCodeOk {
		t.Fatalf("expected ExitCodeOk, got %d (stderr: %s)", code, stderr.String())
	}

	if len(capturedChecker.Tags) != 3 {
		t.Errorf("expected 3 accumulated tags, got %v", capturedChecker.Tags)
	}
	if len(capturedChecker.Exclusions.SymbolRegexpsByPackage) != 2 {
		t.Errorf("expected 2 accumulated ignore regexes, got %v", capturedChecker.Exclusions.SymbolRegexpsByPackage)
	}
}

// TestBinaryExecution_Integration tests real binary invocation of cmd/errcheck with exit codes 0, 1, and 2.
//
// t: The testing context.
func TestBinaryExecution_Integration(t *testing.T) {
	binDir := t.TempDir()
	binPath := filepath.Join(binDir, "errcheck")
	buildCmd := exec.Command("go", "build", "-o", binPath, ".")
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("failed to build errcheck binary: %v\nOutput: %s", err, string(out))
	}

	cleanPkgDir := filepath.Join(binDir, "cleanpkg")
	if err := os.MkdirAll(cleanPkgDir, 0755); err != nil {
		t.Fatalf("failed to create cleanpkg dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(cleanPkgDir, "go.mod"), []byte("module example.com/cleanpkg\n\ngo 1.22\n"), 0644); err != nil {
		t.Fatalf("failed to write go.mod: %v", err)
	}

	cleanSrc := []byte(`package main

func main() {}
`)
	if err := os.WriteFile(filepath.Join(cleanPkgDir, "main.go"), cleanSrc, 0644); err != nil {
		t.Fatalf("failed to write clean main.go: %v", err)
	}

	// 1. Clean run -> exit 0
	cleanCmd := exec.Command(binPath, ".")
	cleanCmd.Dir = cleanPkgDir
	cleanOut, cleanErr := cleanCmd.CombinedOutput()
	if cleanErr != nil {
		t.Errorf("expected exit 0 on clean code, got error: %v (output: %s)", cleanErr, string(cleanOut))
	}

	// 2. Unchecked error run -> exit 1
	errPkgDir := filepath.Join(binDir, "errpkg")
	if err := os.MkdirAll(errPkgDir, 0755); err != nil {
		t.Fatalf("failed to create errpkg dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(errPkgDir, "go.mod"), []byte("module example.com/errpkg\n\ngo 1.22\n"), 0644); err != nil {
		t.Fatalf("failed to write go.mod: %v", err)
	}

	errSrc := []byte(`package main

import "errors"

func fail() error { return errors.New("fail") }

func main() {
	fail()
}
`)
	if err := os.WriteFile(filepath.Join(errPkgDir, "main.go"), errSrc, 0644); err != nil {
		t.Fatalf("failed to write err main.go: %v", err)
	}

	errCmd := exec.Command(binPath, ".")
	errCmd.Dir = errPkgDir
	errOut, errErr := errCmd.CombinedOutput()
	if errErr == nil {
		t.Fatalf("expected exit 1 on unchecked error, got success: %s", string(errOut))
	}
	var exitErr *exec.ExitError
	if errors.As(errErr, &exitErr) {
		if exitErr.ExitCode() != 1 {
			t.Errorf("expected exit code 1, got %d", exitErr.ExitCode())
		}
	} else {
		t.Errorf("expected ExitError, got %T: %v", errErr, errErr)
	}
	if !strings.Contains(string(errOut), "main.go:8") || !strings.Contains(string(errOut), "fail()") {
		t.Errorf("unexpected output: %s", string(errOut))
	}

	// 3. Verbose run -> includes function name
	verboseCmd := exec.Command(binPath, "-verbose", ".")
	verboseCmd.Dir = errPkgDir
	verboseOut, verboseErr := verboseCmd.CombinedOutput()
	if verboseErr == nil {
		t.Fatalf("expected exit 1 on verbose unchecked error, got success: %s", string(verboseOut))
	}
	if !strings.Contains(string(verboseOut), "fail()") {
		t.Errorf("expected verbose output to contain fail(), got %s", string(verboseOut))
	}

	// 4. Invalid flag run -> exit 2
	badCmd := exec.Command(binPath, "-invalid-flag-xyz")
	badCmd.Dir = errPkgDir
	badOut, badErr := badCmd.CombinedOutput()
	if badErr == nil {
		t.Fatalf("expected exit 2 on invalid flag, got success: %s", string(badOut))
	}
	if errors.As(badErr, &exitErr) {
		if exitErr.ExitCode() != 2 {
			t.Errorf("expected exit code 2, got %d (output: %s)", exitErr.ExitCode(), string(badOut))
		}
	}
}
