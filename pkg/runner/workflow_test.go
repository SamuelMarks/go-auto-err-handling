package runner

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/SamuelMarks/go-auto-err-handling/pkg/errcheck"
)

// TestEndToEndWorkflow verifies the complete error check and remediation lifecycle:
// 1. errcheck on clean code exits 0 (0 errors).
// 2. errcheck on unhandled errors reports errors.
// 3. go-auto-err-handling remediates unhandled errors.
// 4. re-running errcheck on auto-fixed code reports 0 errors.
// 5. pipe workflow: errcheck output piped into go-auto-err-handling --from-errcheck auto-fixes errors.
func TestEndToEndWorkflow(t *testing.T) {
	tmpDir := t.TempDir()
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

	goMod := []byte("module example.com/e2eworkflow\n\ngo 1.22\n")
	if err := os.WriteFile(filepath.Join(tmpDir, "go.mod"), goMod, 0644); err != nil {
		t.Fatalf("failed to write go.mod: %v", err)
	}

	// 1. Clean code: error is checked properly
	cleanSrc := []byte(`package main

import "os"

func checkFile() error {
	if _, err := os.ReadFile("main.go"); err != nil {
		return err
	}
	return nil
}

func main() {
	if err := checkFile(); err != nil {
		return
	}
}
`)
	if err := os.WriteFile(filepath.Join(tmpDir, "main.go"), cleanSrc, 0644); err != nil {
		t.Fatalf("failed to write main.go: %v", err)
	}

	var checker errcheck.Checker
	res, err := checker.CheckPaths(".")
	if err != nil {
		t.Fatalf("checking clean code failed: %v", err)
	}
	if len(res.UncheckedErrors) != 0 {
		t.Fatalf("expected 0 unchecked errors on clean code, got %d: %+v", len(res.UncheckedErrors), res.UncheckedErrors)
	}

	// 2. Code with unhandled errors
	unhandledSrc := []byte(`package main

import "os"

func doWork() error {
	os.ReadFile("main.go")
	return nil
}

func main() {
	doWork()
}
`)
	if err := os.WriteFile(filepath.Join(tmpDir, "main.go"), unhandledSrc, 0644); err != nil {
		t.Fatalf("failed to write unhandled main.go: %v", err)
	}

	resUnhandled, err := checker.CheckPaths(".")
	if err != nil {
		t.Fatalf("checking unhandled code failed: %v", err)
	}
	if len(resUnhandled.UncheckedErrors) != 2 {
		t.Fatalf("expected exactly 2 unchecked errors, got %d", len(resUnhandled.UncheckedErrors))
	}

	// 3. Remediate with go-auto-err-handling
	optsFix := Options{
		Paths:                []string{"."},
		EnablePreexistingErr: true,
		EnableNonExistingErr: true,
		EnableThirdPartyErr:  true,
		DryRun:               false,
	}
	if err := Run(optsFix); err != nil {
		t.Fatalf("Run auto-remediation failed: %v", err)
	}

	// 4. Re-run errcheck on fixed code -> should have 0 unchecked errors
	resAfterFix, err := checker.CheckPaths(".")
	if err != nil {
		t.Fatalf("re-checking auto-fixed code failed: %v", err)
	}
	if len(resAfterFix.UncheckedErrors) != 0 {
		t.Fatalf("expected 0 unchecked errors after remediation, got %d: %+v", len(resAfterFix.UncheckedErrors), resAfterFix.UncheckedErrors)
	}

	// 5. Pipe workflow: errcheck output piped into from-errcheck
	pipeSrc := []byte(`package main

import "os"

func step() error {
	os.ReadFile("main.go")
	return nil
}

func main() {
	step()
}
`)
	if err := os.WriteFile(filepath.Join(tmpDir, "main.go"), pipeSrc, 0644); err != nil {
		t.Fatalf("failed to write pipe main.go: %v", err)
	}

	resPipe, err := checker.CheckPaths(".")
	if err != nil {
		t.Fatalf("checking pipe code failed: %v", err)
	}
	if len(resPipe.UncheckedErrors) == 0 {
		t.Fatal("expected unchecked errors for pipe workflow")
	}

	var pipeBuffer bytes.Buffer
	for _, uerr := range resPipe.UncheckedErrors {
		pipeBuffer.WriteString(fmt.Sprintf("%s:%d:%d:\t%s\n", uerr.Pos.Filename, uerr.Pos.Line, uerr.Pos.Column, uerr.Line))
	}

	optsPipe := Options{
		Paths:                []string{"."},
		ErrcheckReader:       &pipeBuffer,
		EnablePreexistingErr: true,
		EnableNonExistingErr: true,
		EnableThirdPartyErr:  true,
		DryRun:               false,
	}
	if err := Run(optsPipe); err != nil {
		t.Fatalf("Run with piped errcheck reader failed: %v", err)
	}

	resAfterPipe, err := checker.CheckPaths(".")
	if err != nil {
		t.Fatalf("re-checking piped fixed code failed: %v", err)
	}
	if len(resAfterPipe.UncheckedErrors) != 0 {
		t.Fatalf("expected 0 unchecked errors after pipe remediation, got %d: %+v", len(resAfterPipe.UncheckedErrors), resAfterPipe.UncheckedErrors)
	}
}
