package analysis

import (
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/tools/go/analysis"
)

// TestAnalyzer verifies that the Analyzer correctly executes and reports unchecked errors.
func TestAnalyzer(t *testing.T) {
	tmpDir := t.TempDir()
	filePath := filepath.Join(tmpDir, "main.go")
	src := `package main

import "errors"

func fail() error { return errors.New("err") }

func main() {
	fail()
}
`
	if err := os.WriteFile(filePath, []byte(src), 0644); err != nil {
		t.Fatalf("failed to write main.go: %v", err)
	}

	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, filePath, src, 0)
	if err != nil {
		t.Fatalf("failed to parse: %v", err)
	}

	info := &types.Info{
		Types: make(map[ast.Expr]types.TypeAndValue),
		Defs:  make(map[*ast.Ident]types.Object),
		Uses:  make(map[*ast.Ident]types.Object),
	}

	pkg := types.NewPackage("main", "main")
	conf := types.Config{
		Importer: importer.Default(),
	}
	_, err = conf.Check("main", fset, []*ast.File{file}, info)
	if err != nil {
		t.Fatalf("type check failed: %v", err)
	}

	var reported []analysis.Diagnostic
	pass := &analysis.Pass{
		Analyzer:  Analyzer,
		Fset:      fset,
		Files:     []*ast.File{file},
		Pkg:       pkg,
		TypesInfo: info,
		Report: func(d analysis.Diagnostic) {
			reported = append(reported, d)
		},
	}

	res, err := Analyzer.Run(pass)
	if err != nil {
		t.Fatalf("Analyzer.Run returned error: %v", err)
	}
	if res != nil {
		t.Errorf("expected nil result from Analyzer.Run, got %v", res)
	}

	if len(reported) != 1 {
		t.Fatalf("expected 1 diagnostic reported, got %d", len(reported))
	}
	if reported[0].Message != "unchecked error" {
		t.Errorf("expected 'unchecked error' message, got %q", reported[0].Message)
	}
}

// TestAnalyzer_Exclude verifies that exclude flags work in Analyzer.
func TestAnalyzer_Exclude(t *testing.T) {
	tmpDir := t.TempDir()
	filePath := filepath.Join(tmpDir, "main.go")
	src := "package main\nimport \"errors\"\nfunc fail() error { return errors.New(\"err\") }\nfunc main() { fail() }\n"
	if err := os.WriteFile(filePath, []byte(src), 0644); err != nil {
		t.Fatalf("failed to write main.go: %v", err)
	}

	excludePath := filepath.Join(tmpDir, "exclude.txt")
	if err := os.WriteFile(excludePath, []byte("main.fail\n"), 0644); err != nil {
		t.Fatalf("failed to write exclude.txt: %v", err)
	}

	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, filePath, src, 0)
	if err != nil {
		t.Fatalf("failed to parse: %v", err)
	}

	info := &types.Info{
		Types: make(map[ast.Expr]types.TypeAndValue),
		Defs:  make(map[*ast.Ident]types.Object),
		Uses:  make(map[*ast.Ident]types.Object),
	}

	pkg := types.NewPackage("main", "main")
	conf := types.Config{
		Importer: importer.Default(),
	}
	_, err = conf.Check("main", fset, []*ast.File{file}, info)
	if err != nil {
		t.Fatalf("type check failed: %v", err)
	}

	analyzerExclude = excludePath
	analyzerExcludeOnly = true
	defer func() {
		analyzerExclude = ""
		analyzerExcludeOnly = false
	}()

	var reported []analysis.Diagnostic
	pass := &analysis.Pass{
		Analyzer:  Analyzer,
		Fset:      fset,
		Files:     []*ast.File{file},
		Pkg:       pkg,
		TypesInfo: info,
		Report: func(d analysis.Diagnostic) {
			reported = append(reported, d)
		},
	}

	_, err = Analyzer.Run(pass)
	if err != nil {
		t.Fatalf("Analyzer.Run returned error: %v", err)
	}
	if len(reported) != 0 {
		t.Errorf("expected 0 diagnostics when excluded, got %d", len(reported))
	}

	// Non-existent exclude file returns error
	analyzerExclude = "nonexistent.txt"
	_, err = Analyzer.Run(pass)
	if err == nil {
		t.Error("expected error for missing exclude file, got nil")
	}
}
