package errcheck

import (
	"bytes"
	"errors"
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	analysisPkg "github.com/SamuelMarks/go-auto-err-handling/pkg/analysis"
	"github.com/SamuelMarks/go-auto-err-handling/pkg/runner"
	"golang.org/x/tools/go/packages"
)

// TestReadExcludes verifies ReadExcludes reads file exclusions properly and returns errors on missing files.
func TestReadExcludes(t *testing.T) {
	tmpDir := t.TempDir()
	excludeFile := filepath.Join(tmpDir, "excludes.txt")
	content := "// comment\n\nfmt.Println\n"
	if err := os.WriteFile(excludeFile, []byte(content), 0644); err != nil {
		t.Fatalf("failed to write excludeFile: %v", err)
	}

	syms, err := ReadExcludes(excludeFile)
	if err != nil {
		t.Fatalf("ReadExcludes failed: %v", err)
	}
	if len(syms) != 1 || syms[0] != "fmt.Println" {
		t.Errorf("unexpected symbols: %v", syms)
	}

	if _, err := ReadExcludes(filepath.Join(tmpDir, "missing.txt")); err == nil {
		t.Error("expected error for missing exclude file")
	}
}

// TestResult_AppendUniqueAndSort verifies Result Append, Unique, and byName sort implementation.
func TestResult_AppendUniqueAndSort(t *testing.T) {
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
		Line: "a()",
	}

	r1 := Result{UncheckedErrors: []UncheckedError{e1, e2}}
	r2 := Result{UncheckedErrors: []UncheckedError{e3, e1, e4, e5}}

	r1.Append(r2)
	if len(r1.UncheckedErrors) != 6 {
		t.Fatalf("expected 6 errors after Append, got %d", len(r1.UncheckedErrors))
	}

	uniq := r1.Unique()
	if len(uniq.UncheckedErrors) != 5 {
		t.Fatalf("expected 5 unique errors, got %d", len(uniq.UncheckedErrors))
	}

	if uniq.UncheckedErrors[0].Pos.Filename != "a.go" || uniq.UncheckedErrors[0].Pos.Line != 5 {
		t.Errorf("unexpected first sorted error: %v", uniq.UncheckedErrors[0])
	}
}

// TestChecker_LoadPackages tests Checker.LoadPackages and its configuration flags.
func TestChecker_LoadPackages(t *testing.T) {
	c := &Checker{
		Exclusions: Exclusions{TestFiles: true},
		Tags:       []string{"tag1", "tag2"},
		Mod:        "readonly",
	}

	origLoad := loadPackagesFn
	defer func() { loadPackagesFn = origLoad }()

	var capturedCfg *packages.Config
	loadPackagesFn = func(cfg *packages.Config, paths ...string) ([]*packages.Package, error) {
		capturedCfg = cfg
		return []*packages.Package{{ID: "sample"}}, nil
	}

	pkgs, err := c.LoadPackages("pattern/...")
	if err != nil {
		t.Fatalf("LoadPackages failed: %v", err)
	}
	if len(pkgs) != 1 || pkgs[0].ID != "sample" {
		t.Fatalf("unexpected packages: %v", pkgs)
	}
	if capturedCfg == nil || capturedCfg.Tests != false {
		t.Errorf("expected Tests: false in cfg, got: %v", capturedCfg)
	}

	// Error path
	loadPackagesFn = func(cfg *packages.Config, paths ...string) ([]*packages.Package, error) {
		return nil, errors.New("load failure")
	}
	if _, err := c.LoadPackages("fail"); err == nil {
		t.Error("expected error from LoadPackages")
	}
}

// TestChecker_CheckPackage verifies CheckPackage detection, filters, and edge cases.
func TestChecker_CheckPackage(t *testing.T) {
	c := &Checker{
		Exclusions: Exclusions{
			BlankAssignments:       false,
			TypeAssertions:         false,
			Symbols:                []string{"main.IgnoredFunc"},
			Packages:               []string{"ignored/pkg"},
			SymbolRegexpsByPackage: map[string]*regexp.Regexp{"": regexp.MustCompile("^RegexIgnored$")},
		},
	}

	// Nil safety
	if res := c.CheckPackage(nil); len(res.UncheckedErrors) != 0 {
		t.Errorf("expected empty result for nil pkg, got: %v", res)
	}

	tmpDir := t.TempDir()
	filePath := filepath.Join(tmpDir, "main.go")
	src := `package main

import "errors"

type Service struct{}
func (s Service) Do() error { return errors.New("svc") }
func fail() error { return errors.New("fail") }
func IgnoredFunc() error { return errors.New("ignored") }

func main() {
	fail()
	s := Service{}
	s.Do()
	IgnoredFunc()
	var i interface{} = "str"
	_ = i.(string)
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

	pkgTypes := types.NewPackage("main", "main")
	conf := types.Config{
		Importer: importer.Default(),
	}
	if _, err := conf.Check("main", fset, []*ast.File{file}, info); err != nil {
		t.Fatalf("type check failed: %v", err)
	}

	pkg := &packages.Package{
		ID:        "main",
		Name:      "main",
		PkgPath:   "main",
		Fset:      fset,
		Syntax:    []*ast.File{file},
		Types:     pkgTypes,
		TypesInfo: info,
	}

	res := c.CheckPackage(pkg)
	if len(res.UncheckedErrors) == 0 {
		t.Fatal("expected at least 1 unchecked error found")
	}

	// Verify fail() was found and IgnoredFunc was skipped
	foundFail := false
	foundSelector := false
	for _, e := range res.UncheckedErrors {
		if strings.Contains(e.Line, "fail()") && e.SelectorName == "" {
			foundFail = true
		}
		if e.SelectorName == "s.Do" {
			foundSelector = true
		}
		if strings.Contains(e.Line, "IgnoredFunc") {
			t.Error("IgnoredFunc should have been excluded")
		}
	}
	if !foundFail {
		t.Error("expected fail() to be reported with empty SelectorName")
	}
	if !foundSelector {
		t.Error("expected s.Do selector call to be reported with SelectorName s.Do")
	}

	// Test detectWithOptions error
	origDetect := detectWithOptionsFn
	defer func() { detectWithOptionsFn = origDetect }()
	detectWithOptionsFn = func(pkgs []*packages.Package, opts analysisPkg.DetectOptions) ([]analysisPkg.InjectionPoint, error) {
		return nil, errors.New("detect error")
	}
	if errRes := c.CheckPackage(pkg); len(errRes.UncheckedErrors) != 0 {
		t.Errorf("expected empty result on detect error, got: %v", errRes)
	}
}

// TestChecker_CheckPaths verifies concurrent CheckPaths execution and error handling.
func TestChecker_CheckPaths(t *testing.T) {
	c := &Checker{}

	origLoad := loadPackagesFn
	origNumCPU := numCPUFn
	defer func() {
		loadPackagesFn = origLoad
		numCPUFn = origNumCPU
	}()

	// 1. Load failure
	loadPackagesFn = func(cfg *packages.Config, paths ...string) ([]*packages.Package, error) {
		return nil, errors.New("load error")
	}
	if _, err := c.CheckPaths("."); err == nil {
		t.Error("expected error on load failure")
	}

	// 2. Package loading error in package.Errors
	loadPackagesFn = func(cfg *packages.Config, paths ...string) ([]*packages.Package, error) {
		return []*packages.Package{
			{ID: "bad", Errors: []packages.Error{{Msg: "syntax error"}}},
		}, nil
	}
	if _, err := c.CheckPaths("."); err == nil {
		t.Error("expected error on package with Errors")
	}

	// 3. Successful multi-package run with single CPU hook and LogWriter
	numCPUFn = func() int { return 0 } // tests numWorkers < 1 branch
	var logBuf bytes.Buffer
	c.LogWriter = &logBuf
	loadPackagesFn = func(cfg *packages.Config, paths ...string) ([]*packages.Package, error) {
		return []*packages.Package{
			{ID: "p1", Name: "p1", PkgPath: "p1", Types: types.NewPackage("p1", "p1")},
			{ID: "p2", Name: "p2", PkgPath: "p2", Types: types.NewPackage("p2", "p2")},
		}, nil
	}
	res, err := c.CheckPaths("p1", "p2")
	if err != nil {
		t.Fatalf("CheckPaths failed: %v", err)
	}
	if len(res.UncheckedErrors) != 0 {
		t.Errorf("expected 0 errors for empty packages, got: %d", len(res.UncheckedErrors))
	}
	if !strings.Contains(logBuf.String(), "checking p1\n") {
		t.Errorf("expected LogWriter to contain checking p1, got %q", logBuf.String())
	}

	// 4. LogWriter with write failure
	c.LogWriter = errWriter{}
	resErr, err := c.CheckPaths("p1")
	if err != nil {
		t.Fatalf("CheckPaths failed: %v", err)
	}
	if len(resErr.UncheckedErrors) != 0 {
		t.Errorf("expected 0 errors, got: %d", len(resErr.UncheckedErrors))
	}
}

// errWriter simulates an io.Writer that always fails.
type errWriter struct{}

func (errWriter) Write(p []byte) (int, error) {
	return 0, errors.New("write failure")
}

// TestReadSourceLine_Coverage tests readSourceLine branches in errcheck package.
func TestReadSourceLine_Coverage(t *testing.T) {
	if got := readSourceLine("", 1); got != "??" {
		t.Errorf("expected '??' for empty filename, got %q", got)
	}
	if got := readSourceLine("missing.txt", 1); got != "??" {
		t.Errorf("expected '??' for missing file, got %q", got)
	}
	if got := readSourceLine("a.txt", 0); got != "??" {
		t.Errorf("expected '??' for line <= 0, got %q", got)
	}

	tmpDir := t.TempDir()
	f := filepath.Join(tmpDir, "file.txt")
	if err := os.WriteFile(f, []byte("first\nsecond\n"), 0644); err != nil {
		t.Fatalf("failed to write file.txt: %v", err)
	}
	if got := readSourceLine(f, 1); got != "first" {
		t.Errorf("expected first, got %q", got)
	}
	if got := readSourceLine(f, 10); got != "??" {
		t.Errorf("expected '??' for out-of-range line, got %q", got)
	}

	// Cache hit branch
	cache := map[string][]string{
		"cached.txt": {"line1", "line2"},
	}
	if got := readSourceLineWithCache(cache, "cached.txt", 2); got != "line2" {
		t.Errorf("expected line2 from cache, got %q", got)
	}

	// Cache population branch
	if got := readSourceLineWithCache(cache, f, 2); got != "second" {
		t.Errorf("expected second from readSourceLineWithCache, got %q", got)
	}
	if _, ok := cache[f]; !ok {
		t.Errorf("expected file %q to be cached", f)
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
	lines := readFileLines(f)
	if len(lines) != 2 || lines[0] != "first" || lines[1] != "second" {
		t.Errorf("unexpected readFileLines result: %v", lines)
	}
}

// TestErrNoGoFilesAndDefaultExcludedSymbols verifies exported variables.
func TestErrNoGoFilesAndDefaultExcludedSymbols(t *testing.T) {
	if ErrNoGoFiles == nil {
		t.Fatal("ErrNoGoFiles must not be nil")
	}
	if len(DefaultExcludedSymbols) == 0 {
		t.Fatal("DefaultExcludedSymbols must not be empty")
	}
	if Analyzer == nil {
		t.Fatal("Analyzer must not be nil")
	}
}

// TestE2E_ErrcheckAndAutoFixerLoop tests the full end-to-end loop:
// 1. errcheck detects unhandled error sites.
// 2. auto-fixer ingests errcheck output and remediates the code.
// 3. errcheck re-runs on the remediated code and reports 0 errors.
func TestE2E_ErrcheckAndAutoFixerLoop(t *testing.T) {
	tmpDir := t.TempDir()
	goMod := []byte("module example.com/e2eloop\n\ngo 1.22\n")
	if err := os.WriteFile(filepath.Join(tmpDir, "go.mod"), goMod, 0644); err != nil {
		t.Fatalf("failed to write go.mod: %v", err)
	}

	mainPath := filepath.Join(tmpDir, "main.go")
	src := `package main

import "errors"

func mayFail() error {
	return errors.New("something went wrong")
}

func main() {
	mayFail()
}
`
	if err := os.WriteFile(mainPath, []byte(src), 0644); err != nil {
		t.Fatalf("failed to write main.go: %v", err)
	}

	origWd, err := os.Getwd()
	if err != nil {
		t.Fatalf("failed to getwd: %v", err)
	}
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatalf("failed to chdir: %v", err)
	}
	defer func() {
		if cErr := os.Chdir(origWd); cErr != nil {
			t.Errorf("failed to restore working dir: %v", cErr)
		}
	}()

	checker := &Checker{}
	initialResult, err := checker.CheckPaths(".")
	if err != nil {
		t.Fatalf("initial CheckPaths failed: %v", err)
	}
	if len(initialResult.UncheckedErrors) != 1 {
		t.Fatalf("expected 1 unhandled error initially, got %d", len(initialResult.UncheckedErrors))
	}

	// 2. Pipe errcheck finding into auto-fixer via ErrcheckReader
	uerr := initialResult.UncheckedErrors[0]
	errcheckOutput := fmt.Sprintf("%s:%d:%d:\t%s\n", uerr.Pos.Filename, uerr.Pos.Line, uerr.Pos.Column, uerr.Line)

	runnerOpts := runner.Options{
		Paths:                []string{"."},
		ErrcheckReader:       strings.NewReader(errcheckOutput),
		MainHandler:          "log-fatal",
		EnablePreexistingErr: true,
		EnableNonExistingErr: true,
		UseDefaultExclusions: true,
	}
	if err := runner.Run(runnerOpts); err != nil {
		t.Fatalf("runner.Run failed to fix error: %v", err)
	}

	// 3. Re-run checker: must find 0 errors
	cleanResult, err := checker.CheckPaths(".")
	if err != nil {
		t.Fatalf("subsequent CheckPaths failed: %v", err)
	}
	if len(cleanResult.UncheckedErrors) != 0 {
		t.Fatalf("expected 0 unhandled errors after auto-fix, got %d: %+v", len(cleanResult.UncheckedErrors), cleanResult.UncheckedErrors)
	}
}
