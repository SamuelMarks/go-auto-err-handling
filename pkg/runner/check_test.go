package runner

import (
	"os"
	"path/filepath"
	"testing"
)

// TestRun_CheckMode verifies that verification mode works effectively.
func TestRun_CheckMode(t *testing.T) {
	tmpDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(tmpDir, "go.mod"), []byte("module checktest\ngo 1.22\n"), 0644); err != nil {
		t.Fatalf("failed to write go.mod: %v", err)
	}

	// Source with unhandled error
	src := `package main
func fail() error { return nil } 
func main() { 
  fail() 
} 
`
	srcPath := filepath.Join(tmpDir, "main.go")
	if err := os.WriteFile(srcPath, []byte(src), 0644); err != nil {
		t.Fatalf("failed to write source: %v", err)
	}

	oldWd, err := os.Getwd()
	if err != nil {
		t.Fatalf("failed to getwd: %v", err)
	}
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatalf("failed to chdir: %v", err)
	}
	defer func() {
		if chErr := os.Chdir(oldWd); chErr != nil {
			t.Errorf("failed to restore working dir: %v", chErr)
		}
	}()

	// 1. Run in Check Mode -> Should Fail
	optsFail := Options{
		Check:                true,
		EnablePreexistingErr: true,
		EnableNonExistingErr: true,
		Paths:                []string{"."},
	}

	err = Run(optsFail)
	if err == nil {
		t.Error("Expected error in Check mode when issues exist, got nil")
	} else if err.Error() != "check failed: 1 unhandled errors found" {
		t.Errorf("Unexpected error message: %v", err)
	}

	// Verify file NOT modified
	content, err := os.ReadFile(srcPath)
	if err != nil {
		t.Fatalf("failed to read file: %v", err)
	}
	if string(content) != src {
		t.Error("File was modified in Check mode")
	}

	// 2. Run in Standard Mode -> Should Fix
	optsFix := Options{
		EnablePreexistingErr: true,
		EnableNonExistingErr: true,
		Paths:                []string{"."},
	}
	if err := Run(optsFix); err != nil {
		t.Fatalf("Fix run failed: %v", err)
	}

	// 3. Run in Check Mode again -> Should Pass
	optsPass := Options{
		Check:                true,
		EnablePreexistingErr: true,
		EnableNonExistingErr: true,
		Paths:                []string{"."},
	}
	if err := Run(optsPass); err != nil {
		t.Errorf("Expected pass in Check mode after fix, got error: %v", err)
	}
}
