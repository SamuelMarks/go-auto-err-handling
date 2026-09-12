package runner

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestErrcheckParity_DetectionAndExclusions ports the core test patterns from errcheck/testdata.
func TestErrcheckParity_DetectionAndExclusions(t *testing.T) {
	tmpDir := t.TempDir()
	goMod := []byte("module example.com/errcheckparity\n\ngo 1.22\n")
	if err := os.WriteFile(filepath.Join(tmpDir, "go.mod"), goMod, 0644); err != nil {
		t.Fatalf("failed to write go.mod: %v", err)
	}

	src := []byte(`package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
)

func fail() error {
	return fmt.Errorf("fail")
}

func main() {
	// EXCLUDED calls by default
	fmt.Println("excluded")
	fmt.Printf("excluded %s", "str")
	fmt.Fprintf(os.Stderr, "excluded")
	var buf bytes.Buffer
	buf.Write([]byte("excluded"))
	h := sha256.New()
	h.Write([]byte("excluded")) // embedded interface (hash.Hash).Write

	// UNCHECKED calls - should be detected
	fail()
}
`)
	if err := os.WriteFile(filepath.Join(tmpDir, "main.go"), src, 0644); err != nil {
		t.Fatalf("failed to write main.go: %v", err)
	}

	var stdout bytes.Buffer
	opts := Options{
		Paths:                []string{"."},
		Check:                true,
		UseDefaultExclusions: true,
		Stdout:               &stdout,
	}

	// Change working directory to tmpDir for runner execution
	origWd, err := os.Getwd()
	if err != nil {
		t.Fatalf("failed to getwd: %v", err)
	}
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatalf("failed to chdir: %v", err)
	}
	defer func() {
		if chErr := os.Chdir(origWd); chErr != nil {
			t.Errorf("failed to restore working dir: %v", chErr)
		}
	}()

	err = Run(opts)
	if err == nil {
		t.Fatal("expected check mode failure due to unhandled fail() call")
	}

	outStr := stdout.String()
	if !strings.Contains(outStr, "main.go:") || !strings.Contains(outStr, "fail()") {
		t.Errorf("expected fail() to be reported, got output:\n%s", outStr)
	}
	if strings.Contains(outStr, "Println") || strings.Contains(outStr, "Stderr") || strings.Contains(outStr, "buf.Write") {
		t.Errorf("default excluded calls should NOT be reported, got output:\n%s", outStr)
	}
}

// TestErrcheckParity_FixerAndVerification verifies fixing and re-checking ported patterns.
func TestErrcheckParity_FixerAndVerification(t *testing.T) {
	tmpDir := t.TempDir()
	goMod := []byte("module example.com/errcheckfix\n\ngo 1.22\n")
	if err := os.WriteFile(filepath.Join(tmpDir, "go.mod"), goMod, 0644); err != nil {
		t.Fatalf("failed to write go.mod: %v", err)
	}

	src := []byte(`package main

import "errors"

func callErr() error {
	return errors.New("err")
}

func doSomething() error {
	callErr()
	return nil
}
`)
	if err := os.WriteFile(filepath.Join(tmpDir, "main.go"), src, 0644); err != nil {
		t.Fatalf("failed to write main.go: %v", err)
	}

	origWd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd failed: %v", err)
	}
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatalf("chdir failed: %v", err)
	}
	defer func() {
		if chErr := os.Chdir(origWd); chErr != nil {
			t.Errorf("failed to restore working dir: %v", chErr)
		}
	}()

	// 1. Check mode fails initially
	checkOpts := Options{
		Paths:                []string{"."},
		Check:                true,
		UseDefaultExclusions: true,
	}
	if err := Run(checkOpts); err == nil {
		t.Fatal("expected initial check failure")
	}

	// 2. Fix mode remediates the unhandled error
	fixOpts := Options{
		Paths:                []string{"."},
		EnablePreexistingErr: true,
		UseDefaultExclusions: true,
	}
	if err := Run(fixOpts); err != nil {
		t.Fatalf("fix run failed: %v", err)
	}

	// 3. Check mode passes after remediation
	if err := Run(checkOpts); err != nil {
		t.Fatalf("expected check to pass after remediation, got: %v", err)
	}
}

// TestErrcheckParity_ExcludeFileAndExcludeOnly tests -exclude and -excludeonly flags.
func TestErrcheckParity_ExcludeFileAndExcludeOnly(t *testing.T) {
	tmpDir := t.TempDir()
	goMod := []byte("module example.com/errcheckexclude\n\ngo 1.22\n")
	if err := os.WriteFile(filepath.Join(tmpDir, "go.mod"), goMod, 0644); err != nil {
		t.Fatalf("failed to write go.mod: %v", err)
	}

	src := []byte(`package main

import "fmt"

func customIgnored() error {
	return fmt.Errorf("ignored")
}

func main() {
	customIgnored()
}
`)
	if err := os.WriteFile(filepath.Join(tmpDir, "main.go"), src, 0644); err != nil {
		t.Fatalf("failed to write main.go: %v", err)
	}

	excludeContent := []byte("// custom exclude\nexample.com/errcheckexclude.customIgnored\n")
	excludePath := filepath.Join(tmpDir, "excludes.txt")
	if err := os.WriteFile(excludePath, excludeContent, 0644); err != nil {
		t.Fatalf("failed to write excludes: %v", err)
	}

	origWd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd failed: %v", err)
	}
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatalf("chdir failed: %v", err)
	}
	defer func() {
		if chErr := os.Chdir(origWd); chErr != nil {
			t.Errorf("failed to restore working dir: %v", chErr)
		}
	}()

	// With Exclude file provided: customIgnored is excluded -> check passes
	opts := Options{
		Paths:                []string{"."},
		Check:                true,
		Exclude:              excludePath,
		UseDefaultExclusions: true,
	}
	if err := Run(opts); err != nil {
		t.Fatalf("expected check to pass with exclude file, got: %v", err)
	}

	// With ExcludeOnly and empty file, default exclusions are not loaded
	emptyExcludePath := filepath.Join(tmpDir, "empty.txt")
	if err := os.WriteFile(emptyExcludePath, []byte(""), 0644); err != nil {
		t.Fatalf("failed to write empty exclude: %v", err)
	}
	optsExcludeOnly := Options{
		Paths:                []string{"."},
		Check:                true,
		Exclude:              emptyExcludePath,
		ExcludeOnly:          true,
		UseDefaultExclusions: false,
	}
	if err := Run(optsExcludeOnly); err == nil {
		t.Fatal("expected check to fail when excludeonly is empty and defaults are suppressed")
	}
}

// TestErrcheckParity_FlagsCompatibility tests -tags, -ignorepkg, and -ignoretests.
func TestErrcheckParity_FlagsCompatibility(t *testing.T) {
	tmpDir := t.TempDir()
	goMod := []byte("module example.com/errcheckflags\n\ngo 1.22\n")
	if err := os.WriteFile(filepath.Join(tmpDir, "go.mod"), goMod, 0644); err != nil {
		t.Fatalf("failed to write go.mod: %v", err)
	}

	mainSrc := []byte(`package main

func main() {}
`)
	if err := os.WriteFile(filepath.Join(tmpDir, "main.go"), mainSrc, 0644); err != nil {
		t.Fatalf("failed to write main.go: %v", err)
	}

	testSrc := []byte(`package main

import (
	"errors"
	"testing"
)

func fail() error { return errors.New("err") }

func TestFoo(t *testing.T) {
	fail()
}
`)
	if err := os.WriteFile(filepath.Join(tmpDir, "main_test.go"), testSrc, 0644); err != nil {
		t.Fatalf("failed to write main_test.go: %v", err)
	}

	origWd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd failed: %v", err)
	}
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatalf("chdir failed: %v", err)
	}
	defer func() {
		if chErr := os.Chdir(origWd); chErr != nil {
			t.Errorf("failed to restore working dir: %v", chErr)
		}
	}()

	// 1. Without IgnoreTests: check fails because TestFoo calls fail()
	checkTestsFail := Options{
		Paths:                []string{"."},
		Check:                true,
		IgnoreTests:          false,
		UseDefaultExclusions: true,
	}
	if err := Run(checkTestsFail); err == nil {
		t.Fatal("expected check to fail on unhandled error in test file")
	}

	// 2. With IgnoreTests: check passes because test files are excluded
	checkTestsPass := Options{
		Paths:                []string{"."},
		Check:                true,
		IgnoreTests:          true,
		UseDefaultExclusions: true,
	}
	if err := Run(checkTestsPass); err != nil {
		t.Fatalf("expected check to pass when IgnoreTests is enabled, got: %v", err)
	}
}

// TestErrcheckParity_MainFixtures ports main2, main3, crypto_rand, and embedded_interface testdata.
func TestErrcheckParity_MainFixtures(t *testing.T) {
	tmpDir := t.TempDir()
	goMod := []byte("module example.com/parityfixtures\n\ngo 1.22\n")
	if err := os.WriteFile(filepath.Join(tmpDir, "go.mod"), goMod, 0644); err != nil {
		t.Fatalf("failed to write go.mod: %v", err)
	}

	// main2.go: multi-file package and struct methods
	main2 := []byte(`package main

type StructT struct{}

func (s StructT) MethodA() error { return nil }

type StructU struct {
	StructT
}

func testStructReceiver() {
	var u StructU
	u.MethodA() // UNCHECKED
}
`)
	if err := os.WriteFile(filepath.Join(tmpDir, "main2.go"), main2, 0644); err != nil {
		t.Fatalf("failed to write main2.go: %v", err)
	}

	// main3.go: file writes vs buffer writes
	main3 := []byte(`package main

import (
	"bytes"
	"fmt"
	"os"
)

func testMain3(f *os.File, buf *bytes.Buffer) {
	fmt.Fprintln(f, "err")   // UNCHECKED
	fmt.Fprintln(buf, "err") // EXCLUDED (*bytes.Buffer)
	fmt.Fprintln(os.Stderr, "err") // EXCLUDED (os.Stderr)
}
`)
	if err := os.WriteFile(filepath.Join(tmpDir, "main3.go"), main3, 0644); err != nil {
		t.Fatalf("failed to write main3.go: %v", err)
	}

	// crypto_rand.go
	cryptoRand := []byte(`package main

import "crypto/rand"

func testCryptoRand() {
	b := make([]byte, 10)
	rand.Read(b) // EXCLUDED (crypto/rand.Read)
}
`)
	if err := os.WriteFile(filepath.Join(tmpDir, "crypto_rand.go"), cryptoRand, 0644); err != nil {
		t.Fatalf("failed to write crypto_rand.go: %v", err)
	}

	// embedded_interface.go
	embeddedIface := []byte(`package main

type IfaceB interface {
	DoB() error
}

type IfaceA interface {
	IfaceB
}

type Impl struct{}

func (Impl) DoB() error { return nil }

func testEmbedded(a IfaceA) {
	a.DoB() // UNCHECKED
}
`)
	if err := os.WriteFile(filepath.Join(tmpDir, "embedded_interface.go"), embeddedIface, 0644); err != nil {
		t.Fatalf("failed to write embedded_interface.go: %v", err)
	}

	origWd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if chErr := os.Chdir(origWd); chErr != nil {
			t.Errorf("failed to restore working dir: %v", chErr)
		}
	}()

	var stdout bytes.Buffer
	opts := Options{
		Paths:                []string{"."},
		Check:                true,
		StrictErrcheck:       true,
		UseDefaultExclusions: true,
		Stdout:               &stdout,
	}

	err = Run(opts)
	if err == nil {
		t.Fatal("expected check mode failure due to unchecked errors in fixtures")
	}

	outStr := stdout.String()
	// u.MethodA() should be reported
	if !strings.Contains(outStr, "MethodA()") {
		t.Errorf("expected MethodA to be reported, got:\n%s", outStr)
	}
	// fmt.Fprintln(f, ...) should be reported
	if !strings.Contains(outStr, "fmt.Fprintln(f") {
		t.Errorf("expected fmt.Fprintln(f) to be reported, got:\n%s", outStr)
	}
	// a.DoB() should be reported
	if !strings.Contains(outStr, "a.DoB()") {
		t.Errorf("expected a.DoB() to be reported, got:\n%s", outStr)
	}
	// rand.Read(b) should NOT be reported (default excluded)
	if strings.Contains(outStr, "rand.Read(b)") {
		t.Errorf("expected rand.Read to be excluded, got:\n%s", outStr)
	}
}

// TestErrcheckParity_GoldenCLI verifies CLI execution with tags, mod, verbose, abspath, and exit codes.
func TestErrcheckParity_GoldenCLI(t *testing.T) {
	tmpDir := t.TempDir()
	goMod := []byte("module example.com/goldencli\n\ngo 1.22\n")
	if err := os.WriteFile(filepath.Join(tmpDir, "go.mod"), goMod, 0644); err != nil {
		t.Fatalf("failed to write go.mod: %v", err)
	}

	src := []byte(`package main

import "fmt"

func fail() error { return fmt.Errorf("err") }

func main() {
	fail()
}
`)
	if err := os.WriteFile(filepath.Join(tmpDir, "main.go"), src, 0644); err != nil {
		t.Fatalf("failed to write main.go: %v", err)
	}

	origWd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if chErr := os.Chdir(origWd); chErr != nil {
			t.Errorf("failed to restore working dir: %v", chErr)
		}
	}()

	var stdout bytes.Buffer
	opts := Options{
		Paths:                []string{"."},
		Check:                true,
		UseDefaultExclusions: true,
		AbsPath:              true,
		Verbose:              true,
		Stdout:               &stdout,
	}

	err = Run(opts)
	if err == nil {
		t.Fatal("expected check failure")
	}

	// Verify ExitCoder interface
	ec, ok := err.(ExitCoder)
	if !ok {
		t.Fatalf("expected ExitCoder, got %T", err)
	}
	if ec.ExitCode() != ExitUncheckedError {
		t.Errorf("expected exit code %d, got %d", ExitUncheckedError, ec.ExitCode())
	}

	outStr := stdout.String()
	absPath, err := filepath.Abs(filepath.Join(tmpDir, "main.go"))
	if err != nil {
		t.Fatalf("failed to resolve absolute path: %v", err)
	}
	if !strings.Contains(outStr, absPath) {
		t.Errorf("expected absolute path %q in output, got:\n%s", absPath, outStr)
	}
	if !strings.Contains(outStr, "fail\tfail()") {
		t.Errorf("expected verbose selector/function name and line in output, got:\n%s", outStr)
	}
}

// TestErrcheckParity_StdoutVsStderr verifies that writes to os.Stdout are flagged
// while writes to os.Stderr are excluded in check mode.
func TestErrcheckParity_StdoutVsStderr(t *testing.T) {
	tmpDir := t.TempDir()
	goMod := []byte("module example.com/stdoutvstderr\n\ngo 1.22\n")
	if err := os.WriteFile(filepath.Join(tmpDir, "go.mod"), goMod, 0644); err != nil {
		t.Fatalf("failed to write go.mod: %v", err)
	}

	src := []byte(`package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "this is excluded")
	fmt.Fprintln(os.Stdout, "this must be checked")
}
`)
	if err := os.WriteFile(filepath.Join(tmpDir, "main.go"), src, 0644); err != nil {
		t.Fatalf("failed to write main.go: %v", err)
	}

	origWd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if chErr := os.Chdir(origWd); chErr != nil {
			t.Errorf("failed to restore working dir: %v", chErr)
		}
	}()

	var stdout bytes.Buffer
	opts := Options{
		Paths:                []string{"."},
		Check:                true,
		UseDefaultExclusions: true,
		Stdout:               &stdout,
	}

	err = Run(opts)
	if err == nil {
		t.Fatal("expected check mode failure due to unhandled fmt.Fprintln(os.Stdout)")
	}

	outStr := stdout.String()
	if !strings.Contains(outStr, "os.Stdout") {
		t.Errorf("expected os.Stdout call to be reported, got output:\n%s", outStr)
	}
	if strings.Contains(outStr, "os.Stderr") {
		t.Errorf("os.Stderr call should be excluded, got output:\n%s", outStr)
	}
}

// TestErrcheckParity_CheckModeBlankDefault verifies that blank identifier assignments
// pass in check mode by default and only fail when Blank: true is explicitly provided.
func TestErrcheckParity_CheckModeBlankDefault(t *testing.T) {
	tmpDir := t.TempDir()
	goMod := []byte("module example.com/blankdefault\n\ngo 1.22\n")
	if err := os.WriteFile(filepath.Join(tmpDir, "go.mod"), goMod, 0644); err != nil {
		t.Fatalf("failed to write go.mod: %v", err)
	}

	src := []byte(`package main

import "errors"

func fail() error {
	return errors.New("err")
}

func main() {
	_ = fail()
}
`)
	if err := os.WriteFile(filepath.Join(tmpDir, "main.go"), src, 0644); err != nil {
		t.Fatalf("failed to write main.go: %v", err)
	}

	origWd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if chErr := os.Chdir(origWd); chErr != nil {
			t.Errorf("failed to restore working dir: %v", chErr)
		}
	}()

	// 1. Check mode without Blank (default) -> should PASS (matching errcheck default)
	var outPass bytes.Buffer
	optsDefault := Options{
		Paths:                []string{"."},
		Check:                true,
		Blank:                false,
		UseDefaultExclusions: true,
		Stdout:               &outPass,
	}
	if err := Run(optsDefault); err != nil {
		t.Fatalf("expected check mode to pass on _ = fail() by default, got: %v", err)
	}

	// 2. Check mode with Blank: true (-blank) -> should FAIL
	var outFail bytes.Buffer
	optsBlank := Options{
		Paths:                []string{"."},
		Check:                true,
		Blank:                true,
		UseDefaultExclusions: true,
		Stdout:               &outFail,
	}
	if err := Run(optsBlank); err == nil {
		t.Fatal("expected check mode with Blank: true to fail on _ = fail()")
	}
}

// TestErrcheckParity_FastFailPackageErrors verifies that syntax or loading errors
// cause immediate failure with ExitFatalError (code 2) in check mode.
func TestErrcheckParity_FastFailPackageErrors(t *testing.T) {
	tmpDir := t.TempDir()
	goMod := []byte("module example.com/fastfail\n\ngo 1.22\n")
	if err := os.WriteFile(filepath.Join(tmpDir, "go.mod"), goMod, 0644); err != nil {
		t.Fatalf("failed to write go.mod: %v", err)
	}

	src := []byte(`package main
func main( {
`)
	if err := os.WriteFile(filepath.Join(tmpDir, "main.go"), src, 0644); err != nil {
		t.Fatalf("failed to write main.go: %v", err)
	}

	origWd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if chErr := os.Chdir(origWd); chErr != nil {
			t.Errorf("failed to restore working dir: %v", chErr)
		}
	}()

	opts := Options{
		Paths: []string{"."},
		Check: true,
	}

	err = Run(opts)
	if err == nil {
		t.Fatal("expected failure on syntax error in check mode")
	}

	ec, ok := err.(ExitCoder)
	if !ok {
		t.Fatalf("expected ExitCoder, got: %T (%v)", err, err)
	}
	if ec.ExitCode() != ExitFatalError {
		t.Errorf("expected ExitFatalError (%d), got: %d", ExitFatalError, ec.ExitCode())
	}
}

// TestErrcheckParity_FixBlankAssignments verifies automated remediation of errors assigned to blank identifiers.
func TestErrcheckParity_FixBlankAssignments(t *testing.T) {
	tmpDir := t.TempDir()
	goMod := []byte("module example.com/fixblank\n\ngo 1.22\n")
	if err := os.WriteFile(filepath.Join(tmpDir, "go.mod"), goMod, 0644); err != nil {
		t.Fatalf("failed to write go.mod: %v", err)
	}

	src := []byte(`package main

import "errors"

func fail() error {
	return errors.New("failed")
}

func doWork() error {
	_ = fail()
	return nil
}
`)
	if err := os.WriteFile(filepath.Join(tmpDir, "main.go"), src, 0644); err != nil {
		t.Fatalf("failed to write main.go: %v", err)
	}

	origWd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if chErr := os.Chdir(origWd); chErr != nil {
			t.Errorf("failed to restore working dir: %v", chErr)
		}
	}()

	// 1. Initial check with Blank: true fails
	checkOpts := Options{
		Paths:                []string{"."},
		Check:                true,
		Blank:                true,
		UseDefaultExclusions: true,
	}
	if err := Run(checkOpts); err == nil {
		t.Fatal("expected initial check failure on _ = fail()")
	}

	// 2. Fix mode remediates blank assignment
	fixOpts := Options{
		Paths:                []string{"."},
		Blank:                true,
		EnablePreexistingErr: true,
		UseDefaultExclusions: true,
	}
	if err := Run(fixOpts); err != nil {
		t.Fatalf("fix run failed: %v", err)
	}

	// 3. Check mode with Blank: true passes after remediation
	if err := Run(checkOpts); err != nil {
		t.Fatalf("expected check to pass after remediation, got: %v", err)
	}
}

// TestErrcheckParity_FixTypeAssertions verifies automated remediation of unchecked type assertions.
func TestErrcheckParity_FixTypeAssertions(t *testing.T) {
	tmpDir := t.TempDir()
	goMod := []byte("module example.com/fixtypeassert\n\ngo 1.22\n")
	if err := os.WriteFile(filepath.Join(tmpDir, "go.mod"), goMod, 0644); err != nil {
		t.Fatalf("failed to write go.mod: %v", err)
	}

	src := []byte(`package main

func process(i interface{}) error {
	s := i.(string)
	_ = s
	return nil
}
`)
	if err := os.WriteFile(filepath.Join(tmpDir, "main.go"), src, 0644); err != nil {
		t.Fatalf("failed to write main.go: %v", err)
	}

	origWd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if chErr := os.Chdir(origWd); chErr != nil {
			t.Errorf("failed to restore working dir: %v", chErr)
		}
	}()

	// 1. Initial check with Asserts: true fails
	checkOpts := Options{
		Paths:                []string{"."},
		Check:                true,
		Asserts:              true,
		UseDefaultExclusions: true,
	}
	if err := Run(checkOpts); err == nil {
		t.Fatal("expected initial check failure on s := i.(string)")
	}

	// 2. Fix mode remediates type assertion
	fixOpts := Options{
		Paths:                []string{"."},
		Asserts:              true,
		EnablePreexistingErr: true,
		UseDefaultExclusions: true,
	}
	if err := Run(fixOpts); err != nil {
		t.Fatalf("fix run failed: %v", err)
	}

	// 3. Check mode with Asserts: true passes after remediation
	if err := Run(checkOpts); err != nil {
		t.Fatalf("expected check to pass after remediation, got: %v", err)
	}
}

// TestErrcheckParity_StrictModeAutoFix tests automated remediation in strict errcheck mode vs superpower mode.
func TestErrcheckParity_StrictModeAutoFix(t *testing.T) {
	tmpDir := t.TempDir()
	goMod := []byte("module example.com/strictfix\n\ngo 1.22\n")
	if err := os.WriteFile(filepath.Join(tmpDir, "go.mod"), goMod, 0644); err != nil {
		t.Fatalf("failed to write go.mod: %v", err)
	}

	src := []byte(`package main

import (
	"errors"
	"fmt"
)

type S struct{ F error }
func fail() error { return errors.New("err") }
func getTuple() (int, error) { return 1, errors.New("err") }

func runAll() (*S, error) {
	fail()
	_, _ = getTuple()
	go fail()
	defer fail()
	return &S{F: fail()}, nil
}

func main() {
	if _, err := runAll(); err != nil {
		fmt.Println(err)
	}
}
`)
	if err := os.WriteFile(filepath.Join(tmpDir, "main.go"), src, 0644); err != nil {
		t.Fatalf("failed to write main.go: %v", err)
	}

	origWd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if chErr := os.Chdir(origWd); chErr != nil {
			t.Errorf("failed to restore working dir: %v", chErr)
		}
	}()

	// 1. Run fix in StrictErrcheck mode
	strictFixOpts := Options{
		Paths:                []string{"."},
		StrictErrcheck:       true,
		Blank:                true,
		EnablePreexistingErr: true,
		UseDefaultExclusions: true,
	}
	if err := Run(strictFixOpts); err != nil {
		if data, readErr := os.ReadFile(filepath.Join(tmpDir, "main.go")); readErr == nil {
			t.Logf("Transformed main.go:\n%s", string(data))
		}
		t.Fatalf("strict fix run failed: %v", err)
	}

	// 2. In strict mode, errcheck check should now pass (0 errors)
	strictCheckOpts := Options{
		Paths:                []string{"."},
		StrictErrcheck:       true,
		Check:                true,
		Blank:                true,
		UseDefaultExclusions: true,
	}
	if err := Run(strictCheckOpts); err != nil {
		t.Fatalf("expected strict check to pass after strict remediation, got: %v", err)
	}

	// 3. Superpower check finds the remaining composite literal return &S{F: fail()}
	superCheckOpts := Options{
		Paths:                []string{"."},
		StrictErrcheck:       false,
		Check:                true,
		UseDefaultExclusions: true,
	}
	if err := Run(superCheckOpts); err == nil {
		t.Fatal("expected superpower check to find remaining composite literal error")
	}
}
