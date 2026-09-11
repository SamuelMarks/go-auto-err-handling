package errcheck

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAliasesAndExports(t *testing.T) {
	if ErrNoGoFiles == nil {
		t.Fatal("expected ErrNoGoFiles to be non-nil")
	}
	if len(DefaultExcludedSymbols) == 0 {
		t.Fatal("expected DefaultExcludedSymbols to be populated")
	}
	if Analyzer == nil {
		t.Fatal("expected Analyzer to be non-nil")
	}

	tmpDir := t.TempDir()
	excludeFile := filepath.Join(tmpDir, "exclude.txt")
	if err := os.WriteFile(excludeFile, []byte("fmt.Println\n"), 0644); err != nil {
		t.Fatalf("failed to write exclude file: %v", err)
	}

	excludes, err := ReadExcludes(excludeFile)
	if err != nil {
		t.Fatalf("ReadExcludes failed: %v", err)
	}
	if len(excludes) != 1 || excludes[0] != "fmt.Println" {
		t.Fatalf("unexpected excludes: %v", excludes)
	}

	_, err = ReadExcludes(filepath.Join(tmpDir, "nonexistent.txt"))
	if err == nil {
		t.Fatal("expected error reading nonexistent file")
	}

	var r1, r2 Result
	r1.Append(r2)
	resUniq := r1.Unique()
	if len(resUniq.UncheckedErrors) != 0 {
		t.Fatalf("expected 0 unchecked errors, got %d", len(resUniq.UncheckedErrors))
	}

	var c Checker
	pkgs, err := c.LoadPackages(tmpDir)
	if err != nil {
		t.Fatalf("LoadPackages failed: %v", err)
	}
	for _, pkg := range pkgs {
		pkgRes := c.CheckPackage(pkg)
		if len(pkgRes.UncheckedErrors) != 0 {
			t.Fatalf("expected 0 unchecked errors, got %d", len(pkgRes.UncheckedErrors))
		}
	}
}

func BenchmarkChecker_CheckPaths(b *testing.B) {
	var c Checker
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, err := c.CheckPaths(".")
		if err != nil {
			b.Fatalf("CheckPaths failed: %v", err)
		}
	}
}
