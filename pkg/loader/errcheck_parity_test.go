package loader

import (
	"os"
	"path/filepath"
	"testing"
)

// TestLoadPackages_TagsAndMod verifies build tags and module flags during package loading.
func TestLoadPackages_TagsAndMod(t *testing.T) {
	tmpDir := t.TempDir()
	goMod := []byte("module example.com/testtags\n\ngo 1.22\n")
	if err := os.WriteFile(filepath.Join(tmpDir, "go.mod"), goMod, 0644); err != nil {
		t.Fatalf("failed to write go.mod: %v", err)
	}

	defaultSrc := []byte(`package main

func main() {}
`)
	if err := os.WriteFile(filepath.Join(tmpDir, "main.go"), defaultSrc, 0644); err != nil {
		t.Fatalf("failed to write main.go: %v", err)
	}

	taggedSrc := []byte(`//go:build customtag

package main

func customFunc() {}
`)
	if err := os.WriteFile(filepath.Join(tmpDir, "tagged.go"), taggedSrc, 0644); err != nil {
		t.Fatalf("failed to write tagged.go: %v", err)
	}

	// 1. Without tag: tagged.go should not be included
	pkgsNoTag, err := LoadPackagesWithOptions(LoadOptions{
		Patterns: []string{"."},
		Dir:      tmpDir,
	})
	if err != nil {
		t.Fatalf("LoadPackagesWithOptions failed: %v", err)
	}
	if len(pkgsNoTag) == 0 {
		t.Fatal("expected at least 1 package")
	}
	hasTagged := false
	for _, f := range pkgsNoTag[0].GoFiles {
		if filepath.Base(f) == "tagged.go" {
			hasTagged = true
		}
	}
	if hasTagged {
		t.Error("expected tagged.go to be excluded when tag is absent")
	}

	// 2. With tag: tagged.go should be included
	pkgsWithTag, err := LoadPackagesWithOptions(LoadOptions{
		Patterns: []string{"."},
		Dir:      tmpDir,
		Tags:     []string{"customtag"},
		Mod:      "readonly",
	})
	if err != nil {
		t.Fatalf("LoadPackagesWithOptions with tag failed: %v", err)
	}
	hasTagged = false
	for _, f := range pkgsWithTag[0].GoFiles {
		if filepath.Base(f) == "tagged.go" {
			hasTagged = true
		}
	}
	if !hasTagged {
		t.Error("expected tagged.go to be included when tag is present")
	}
}

// TestLoadPackages_IgnoreTestsOption verifies the IgnoreTests flag in LoadOptions.
func TestLoadPackages_IgnoreTestsOption(t *testing.T) {
	tmpDir := t.TempDir()
	goMod := []byte("module example.com/testignoretests\n\ngo 1.22\n")
	if err := os.WriteFile(filepath.Join(tmpDir, "go.mod"), goMod, 0644); err != nil {
		t.Fatalf("failed to write go.mod: %v", err)
	}

	mainSrc := []byte("package main\nfunc main() {}\n")
	if err := os.WriteFile(filepath.Join(tmpDir, "main.go"), mainSrc, 0644); err != nil {
		t.Fatalf("failed to write main.go: %v", err)
	}

	testSrc := []byte("package main\nimport \"testing\"\nfunc TestX(t *testing.T) {}\n")
	if err := os.WriteFile(filepath.Join(tmpDir, "main_test.go"), testSrc, 0644); err != nil {
		t.Fatalf("failed to write main_test.go: %v", err)
	}

	// 1. With IgnoreTests: false (default), test files are loaded
	pkgsWithTests, err := LoadPackagesWithOptions(LoadOptions{
		Patterns:    []string{"."},
		Dir:         tmpDir,
		IgnoreTests: false,
	})
	if err != nil {
		t.Fatalf("loading with tests failed: %v", err)
	}
	hasTestFile := false
	for _, pkg := range pkgsWithTests {
		for _, f := range pkg.GoFiles {
			if filepath.Base(f) == "main_test.go" {
				hasTestFile = true
			}
		}
	}
	if !hasTestFile {
		t.Error("expected main_test.go to be present when IgnoreTests is false")
	}

	// 2. With IgnoreTests: true, test files are not loaded
	pkgsNoTests, err := LoadPackagesWithOptions(LoadOptions{
		Patterns:    []string{"."},
		Dir:         tmpDir,
		IgnoreTests: true,
	})
	if err != nil {
		t.Fatalf("loading without tests failed: %v", err)
	}
	hasTestFile = false
	for _, pkg := range pkgsNoTests {
		for _, f := range pkg.GoFiles {
			if filepath.Base(f) == "main_test.go" {
				hasTestFile = true
			}
		}
	}
	if hasTestFile {
		t.Error("expected main_test.go to be absent when IgnoreTests is true")
	}
}
