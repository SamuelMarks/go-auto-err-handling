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
	"golang.org/x/tools/go/analysis/analysistest"
	"golang.org/x/tools/go/packages"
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
	result, ok := res.(Result)
	if !ok {
		t.Fatalf("expected Result from Analyzer.Run, got %T", res)
	}
	if len(result.UncheckedErrors) != 1 {
		t.Errorf("expected 1 unchecked error in result, got %d", len(result.UncheckedErrors))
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

// TestAnalyzer_SelectorAndTypeAssert verifies selector calls and type assertions in Analyzer.
func TestAnalyzer_SelectorAndTypeAssert(t *testing.T) {
	origDetect := detectWithOptionsFn
	origAsserts := analyzerAsserts
	defer func() {
		detectWithOptionsFn = origDetect
		analyzerAsserts = origAsserts
	}()

	analyzerAsserts = true

	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "main.go", "package main\nfunc main() {}\n", 0)
	if err != nil {
		t.Fatal(err)
	}

	selCall := &ast.CallExpr{
		Fun: &ast.SelectorExpr{
			X:   ast.NewIdent("pkg"),
			Sel: ast.NewIdent("Method"),
		},
	}
	idCall := &ast.CallExpr{
		Fun: ast.NewIdent("fail"),
	}
	ta := &ast.TypeAssertExpr{}

	sig := types.NewSignatureType(nil, nil, nil, nil, nil, false)
	pkgP := types.NewPackage("example.com/p", "p")
	idObj := types.NewFunc(token.NoPos, pkgP, "fail", sig)
	selObj := types.NewFunc(token.NoPos, pkgP, "Method", sig)
	info := &types.Info{
		Uses: map[*ast.Ident]types.Object{
			idCall.Fun.(*ast.Ident):             idObj,
			selCall.Fun.(*ast.SelectorExpr).Sel: selObj,
		},
	}

	detectWithOptionsFn = func(_ []*packages.Package, _ DetectOptions) ([]InjectionPoint, error) {
		return []InjectionPoint{
			{Call: selCall, Pos: f.Pos()},
			{Call: idCall, Pos: f.Pos()},
			{TypeAssert: ta, Pos: f.Pos()},
		}, nil
	}

	pass := &analysis.Pass{
		Analyzer:  Analyzer,
		Fset:      fset,
		Files:     []*ast.File{f},
		Pkg:       types.NewPackage("example.com/p", "p"),
		TypesInfo: info,
		Report:    func(_ analysis.Diagnostic) {},
	}

	res, err := Analyzer.Run(pass)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	result := res.(Result)
	if len(result.UncheckedErrors) != 3 {
		t.Fatalf("expected 3 errors, got %d", len(result.UncheckedErrors))
	}
	if result.UncheckedErrors[0].SelectorName != "pkg.Method" || result.UncheckedErrors[0].FuncName != "example.com/p.Method" {
		t.Errorf("expected pkg.Method / example.com/p.Method, got %q / %q", result.UncheckedErrors[0].SelectorName, result.UncheckedErrors[0].FuncName)
	}
	if result.UncheckedErrors[1].FuncName != "" || result.UncheckedErrors[1].SelectorName != "" {
		t.Errorf("expected empty func and selector name for bare call, got %q / %q", result.UncheckedErrors[1].FuncName, result.UncheckedErrors[1].SelectorName)
	}
	if result.UncheckedErrors[2].SelectorName != "" || result.UncheckedErrors[2].FuncName != "" {
		t.Errorf("expected empty func and selector name for type assertion, got %q / %q", result.UncheckedErrors[2].SelectorName, result.UncheckedErrors[2].FuncName)
	}
}

// TestAnalyzer_DefaultExclusionsParity verifies that the Analyzer by default excludes
// fmt.Println, but does not exclude writes to os.Stdout.
func TestAnalyzer_DefaultExclusionsParity(t *testing.T) {
	tmpDir := t.TempDir()
	filePath := filepath.Join(tmpDir, "main.go")
	src := `package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Println("excluded")
	fmt.Fprintln(os.Stdout, "checked")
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
		Types:      make(map[ast.Expr]types.TypeAndValue),
		Defs:       make(map[*ast.Ident]types.Object),
		Uses:       make(map[*ast.Ident]types.Object),
		Selections: make(map[*ast.SelectorExpr]*types.Selection),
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
		t.Fatalf("Analyzer.Run error: %v", err)
	}
	result, ok := res.(Result)
	if !ok {
		t.Fatalf("expected Result from Analyzer.Run, got %T", res)
	}

	// Only fmt.Fprintln(os.Stdout) should be reported; fmt.Println should be excluded.
	if len(result.UncheckedErrors) != 1 {
		t.Fatalf("expected exactly 1 error (os.Stdout), got %d", len(result.UncheckedErrors))
	}
	if len(reported) != 1 {
		t.Fatalf("expected 1 diagnostic, got %d", len(reported))
	}
}

// TestResult_AppendAndUnique verifies that Result Append and Unique methods function as expected.
func TestResult_AppendAndUnique(t *testing.T) {
	e1 := UncheckedError{
		Pos:  token.Position{Filename: "b.go", Line: 10, Column: 2},
		Line: "err := f()",
	}
	e2 := UncheckedError{
		Pos:  token.Position{Filename: "a.go", Line: 5, Column: 4},
		Line: "g()",
	}
	e3 := UncheckedError{
		Pos:  token.Position{Filename: "a.go", Line: 5, Column: 1},
		Line: "h()",
	}
	e4 := UncheckedError{
		Pos:  token.Position{Filename: "a.go", Line: 8, Column: 1},
		Line: "i()",
	}
	e5 := UncheckedError{
		Pos:  token.Position{Filename: "a.go", Line: 5, Column: 1},
		Line: "a()", // different line content
	}

	r1 := Result{UncheckedErrors: []UncheckedError{e1, e2}}
	r2 := Result{UncheckedErrors: []UncheckedError{e3, e1, e4, e5}}

	r1.Append(r2)
	if len(r1.UncheckedErrors) != 6 {
		t.Fatalf("expected 6 errors after Append, got %d", len(r1.UncheckedErrors))
	}

	uniq := r1.Unique()
	// e1 appears twice, so after deduplication we should have 5 unique items
	if len(uniq.UncheckedErrors) != 5 {
		t.Fatalf("expected 5 unique errors, got %d", len(uniq.UncheckedErrors))
	}

	// Verify sorting: "a.go:5:1" comes before "a.go:5:4" comes before "a.go:8:1" comes before "b.go:10:2"
	if uniq.UncheckedErrors[0].Pos.Filename != "a.go" || uniq.UncheckedErrors[0].Pos.Line != 5 {
		t.Errorf("unexpected first sorted error: %v", uniq.UncheckedErrors[0])
	}
}

// TestReadSourceLine_EdgeCases verifies edge cases in reading source lines.
func TestReadSourceLine_EdgeCases(t *testing.T) {
	if got := readSourceLine("", 1); got != "??" {
		t.Errorf("expected '??' for empty filename, got %q", got)
	}
	if got := readSourceLine("nonexistent.go", 1); got != "??" {
		t.Errorf("expected '??' for nonexistent file, got %q", got)
	}
	if got := readSourceLine("sample.go", 0); got != "??" {
		t.Errorf("expected '??' for line <= 0, got %q", got)
	}

	tmpDir := t.TempDir()
	sampleFile := filepath.Join(tmpDir, "sample.txt")
	if err := os.WriteFile(sampleFile, []byte("line1\nline2\n"), 0644); err != nil {
		t.Fatalf("failed to write sample.txt: %v", err)
	}

	if got := readSourceLine(sampleFile, 1); got != "line1" {
		t.Errorf("expected line1, got %q", got)
	}
	if got := readSourceLine(sampleFile, 2); got != "line2" {
		t.Errorf("expected line2, got %q", got)
	}
	if got := readSourceLine(sampleFile, 5); got != "??" {
		t.Errorf("expected '??' for line beyond EOF, got %q", got)
	}

	// Cache hit branch
	cache := map[string][]string{
		"cached.txt": {"l1", "l2"},
	}
	if got := readSourceLineWithCache(cache, "cached.txt", 1); got != "l1" {
		t.Errorf("expected l1 from cache, got %q", got)
	}

	// Cache population branch
	if got := readSourceLineWithCache(cache, sampleFile, 1); got != "line1" {
		t.Errorf("expected line1 from readSourceLineWithCache, got %q", got)
	}
	if _, ok := cache[sampleFile]; !ok {
		t.Errorf("expected file %q to be cached", sampleFile)
	}

	// readFileLines tests
	if got := readFileLines("nonexistent.txt"); got != nil {
		t.Errorf("expected nil for nonexistent file, got %v", got)
	}
	emptyFile := filepath.Join(tmpDir, "empty.txt")
	if err := os.WriteFile(emptyFile, []byte(""), 0644); err != nil {
		t.Fatalf("failed to write empty.txt: %v", err)
	}
	if got := readFileLines(emptyFile); got != nil {
		t.Errorf("expected nil for empty file, got %v", got)
	}
	lines := readFileLines(sampleFile)
	if len(lines) != 2 || lines[0] != "line1" || lines[1] != "line2" {
		t.Errorf("unexpected readFileLines result: %v", lines)
	}
}

// TestFullNameAndSelectorName_Branches tests all edge cases and branches for FullName and SelectorName.
func TestFullNameAndSelectorName_Branches(t *testing.T) {
	// 1. Nil safety
	if got := FullName(nil, nil); got != "" {
		t.Errorf("expected empty string for nil typesInfo/call, got %q", got)
	}
	if got := SelectorName(nil, nil); got != "" {
		t.Errorf("expected empty string for nil typesInfo/call, got %q", got)
	}

	callIdent := &ast.CallExpr{Fun: ast.NewIdent("localFn")}
	infoEmpty := &types.Info{
		Uses: make(map[*ast.Ident]types.Object),
	}
	if got := FullName(infoEmpty, callIdent); got != "" {
		t.Errorf("expected empty string for non-selector call, got %q", got)
	}
	if got := SelectorName(infoEmpty, callIdent); got != "" {
		t.Errorf("expected empty string for non-selector call, got %q", got)
	}

	// 2. Unmapped selector obj
	callUnmapped := &ast.CallExpr{
		Fun: &ast.SelectorExpr{
			X:   ast.NewIdent("pkg"),
			Sel: ast.NewIdent("Unmapped"),
		},
	}
	if got := FullName(infoEmpty, callUnmapped); got != "" {
		t.Errorf("expected empty string for unmapped selector, got %q", got)
	}

	// 3. Selector obj is not a *types.Func (e.g., *types.Var)
	infoVar := &types.Info{
		Uses: map[*ast.Ident]types.Object{
			callUnmapped.Fun.(*ast.SelectorExpr).Sel: types.NewVar(token.NoPos, nil, "Unmapped", types.Typ[types.Int]),
		},
	}
	if got := FullName(infoVar, callUnmapped); got != "" {
		t.Errorf("expected empty string for non-func selector obj, got %q", got)
	}

	// 4. getSelectorName branches
	if got := getSelectorName(nil); got != "" {
		t.Errorf("expected empty string for nil selector, got %q", got)
	}
	if got := getSelectorName(&ast.SelectorExpr{}); got != "" {
		t.Errorf("expected empty string for selector with nil Sel, got %q", got)
	}

	// Non-ident, non-selector X e.g. (T{}).Method
	callLit := &ast.SelectorExpr{
		X:   &ast.CompositeLit{},
		Sel: ast.NewIdent("Method"),
	}
	if got := getSelectorName(callLit); got != "" {
		t.Errorf("expected empty string for composite lit receiver, got %q", got)
	}

	// Chained selector: a.b.c
	selChained := &ast.SelectorExpr{
		X: &ast.SelectorExpr{
			X:   ast.NewIdent("a"),
			Sel: ast.NewIdent("b"),
		},
		Sel: ast.NewIdent("c"),
	}
	if got := getSelectorName(selChained); got != "a.b.c" {
		t.Errorf("expected a.b.c, got %q", got)
	}

	// Chained selector where inner selector has non-ident/non-selector X: (T{}).b.c
	selChainedLit := &ast.SelectorExpr{
		X: &ast.SelectorExpr{
			X:   &ast.CompositeLit{},
			Sel: ast.NewIdent("b"),
		},
		Sel: ast.NewIdent("c"),
	}
	if got := getSelectorName(selChainedLit); got != "" {
		t.Errorf("expected empty string for non-ident rooted selector, got %q", got)
	}
}

// TestAnalyzerUpstreamTestData runs the full upstream analysistest suite against pkg/analysis/testdata.
//
// t: The testing context.
func TestAnalyzerUpstreamTestData(t *testing.T) {
	testDataDir, err := filepath.Abs("testdata")
	if err != nil {
		t.Fatalf("failed to resolve testdata path: %v", err)
	}

	t.Run("default flags", func(t *testing.T) {
		_ = analysistest.Run(t, testDataDir, Analyzer, "a")
	})

	t.Run("check blanks", func(t *testing.T) {
		if err := Analyzer.Flags.Set("blank", "true"); err != nil {
			t.Fatalf("failed to set blank flag: %v", err)
		}
		_ = analysistest.Run(t, testDataDir, Analyzer, "blank")
		if err := Analyzer.Flags.Set("blank", "false"); err != nil {
			t.Fatalf("failed to reset blank flag: %v", err)
		}
	})

	t.Run("check asserts", func(t *testing.T) {
		if err := Analyzer.Flags.Set("assert", "true"); err != nil {
			t.Fatalf("failed to set assert flag: %v", err)
		}
		_ = analysistest.Run(t, testDataDir, Analyzer, "assert")
		if err := Analyzer.Flags.Set("assert", "false"); err != nil {
			t.Fatalf("failed to reset assert flag: %v", err)
		}
	})

	t.Run("custom exclude", func(t *testing.T) {
		excludeFile := filepath.Join(testDataDir, "custom_exclude.txt")
		if err := Analyzer.Flags.Set("exclude", excludeFile); err != nil {
			t.Fatalf("failed to set exclude flag: %v", err)
		}
		_ = analysistest.Run(t, testDataDir, Analyzer, "custom_exclude")
		if err := Analyzer.Flags.Set("exclude", ""); err != nil {
			t.Fatalf("failed to reset exclude flag: %v", err)
		}
	})
}

// TestAnalysistestCompatibility runs analysistest.Run against Analyzer to verify go/analysis compatibility.
//
// t: The testing context.
func TestAnalysistestCompatibility(t *testing.T) {
	tmpDir := t.TempDir()
	srcA := filepath.Join(tmpDir, "src", "a")
	if err := os.MkdirAll(srcA, 0755); err != nil {
		t.Fatalf("failed to create src/a: %v", err)
	}
	aContent := `package a

import "errors"

func fail() error { return errors.New("fail") }

func Main() {
	fail() // want "unchecked error"
}
`
	if err := os.WriteFile(filepath.Join(srcA, "a.go"), []byte(aContent), 0644); err != nil {
		t.Fatalf("failed to write a.go: %v", err)
	}

	t.Run("default flags", func(t *testing.T) {
		_ = analysistest.Run(t, tmpDir, Analyzer, "a")
	})

	srcBlank := filepath.Join(tmpDir, "src", "blank")
	if err := os.MkdirAll(srcBlank, 0755); err != nil {
		t.Fatalf("failed to create src/blank: %v", err)
	}
	blankContent := `package blank

import "errors"

func fail() error { return errors.New("fail") }

func Main() {
	_ = fail() // want "unchecked error"
}
`
	if err := os.WriteFile(filepath.Join(srcBlank, "blank.go"), []byte(blankContent), 0644); err != nil {
		t.Fatalf("failed to write blank.go: %v", err)
	}

	t.Run("check blanks", func(t *testing.T) {
		if err := Analyzer.Flags.Set("blank", "true"); err != nil {
			t.Fatalf("failed to set blank flag: %v", err)
		}
		defer func() {
			_ = Analyzer.Flags.Set("blank", "false")
		}()
		_ = analysistest.Run(t, tmpDir, Analyzer, "blank")
	})

	srcAssert := filepath.Join(tmpDir, "src", "assert")
	if err := os.MkdirAll(srcAssert, 0755); err != nil {
		t.Fatalf("failed to create src/assert: %v", err)
	}
	assertContent := `package assert

func Main() {
	var i interface{} = "test"
	_ = i.(string) // want "unchecked error"
}
`
	if err := os.WriteFile(filepath.Join(srcAssert, "assert.go"), []byte(assertContent), 0644); err != nil {
		t.Fatalf("failed to write assert.go: %v", err)
	}

	t.Run("check asserts", func(t *testing.T) {
		if err := Analyzer.Flags.Set("assert", "true"); err != nil {
			t.Fatalf("failed to set assert flag: %v", err)
		}
		defer func() {
			_ = Analyzer.Flags.Set("assert", "false")
		}()
		_ = analysistest.Run(t, tmpDir, Analyzer, "assert")
	})
}
