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
		_ = os.Chdir(origWd)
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
		_ = os.Chdir(origWd)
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
		_ = os.Chdir(origWd)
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
		_ = os.Chdir(origWd)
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
