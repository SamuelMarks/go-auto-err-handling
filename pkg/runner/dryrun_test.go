package runner

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestRun_DryRun verifies dry-run prints diffs and doesn't verify files.
func TestRun_DryRun(t *testing.T) {
	tmpDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(tmpDir, "go.mod"), []byte("module test\ngo 1.22\n"), 0644); err != nil {
		t.Fatalf("failed to write go.mod: %v", err)
	}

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

	// Options: Enable NonExisting (Level 1) to force signature check on main
	opts := Options{
		EnableNonExistingErr: true,
		EnablePreexistingErr: true,
		Paths:                []string{"."},
		DryRun:               true,
	}

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("failed to create pipe: %v", err)
	}
	old := os.Stdout
	os.Stdout = w

	err = Run(opts)

	w.Close()
	os.Stdout = old
	if err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	if _, err := io.Copy(&buf, r); err != nil {
		t.Fatalf("failed to copy buffer: %v", err)
	}
	out := buf.String()

	if !strings.Contains(out, "err := fail()") {
		t.Errorf("Expected diff in stdout. Got:\n%s", out)
	}

	content, err := os.ReadFile(srcPath)
	if err != nil {
		t.Fatalf("failed to read file: %v", err)
	}
	if string(content) != src {
		t.Error("File modified on disk")
	}
}
