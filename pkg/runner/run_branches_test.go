package runner

import (
	"bytes"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"strings"
	"testing"

	"github.com/SamuelMarks/go-auto-err-handling/pkg/analysis"
	"github.com/SamuelMarks/go-auto-err-handling/pkg/filter"
	"github.com/SamuelMarks/go-auto-err-handling/pkg/rewrite"
	"github.com/dave/dst"
	"golang.org/x/tools/go/packages"
)

func TestRun_LoadFailed(t *testing.T) {
	hooks := saveRunnerHooks()
	defer hooks.restore()

	loadPackagesFn = func([]string, string, bool) ([]*packages.Package, error) {
		return nil, errors.New("load error")
	}

	err := Run(Options{})
	if err == nil || err.Error() != "load failed: load error" {
		t.Fatalf("expected load error, got %v", err)
	}
}

func TestRun_NoPackages(t *testing.T) {
	hooks := saveRunnerHooks()
	defer hooks.restore()

	loadPackagesFn = func([]string, string, bool) ([]*packages.Package, error) {
		return nil, nil
	}

	err := Run(Options{})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
}

func TestRun_DetectFailed(t *testing.T) {
	hooks := saveRunnerHooks()
	defer hooks.restore()

	loadPackagesFn = func([]string, string, bool) ([]*packages.Package, error) {
		return []*packages.Package{{}}, nil
	}
	detectFn = func([]*packages.Package, *filter.Filter, bool) ([]analysis.InjectionPoint, error) {
		return nil, errors.New("detect error")
	}

	err := Run(Options{})
	if err == nil || err.Error() != "analysis failed: detect error" {
		t.Fatalf("expected detect error, got %v", err)
	}
}

func TestRun_ApplyRefactorsFailed(t *testing.T) {
	hooks := saveRunnerHooks()
	defer hooks.restore()

	loadPackagesFn = func([]string, string, bool) ([]*packages.Package, error) {
		return []*packages.Package{{}}, nil
	}
	detectFn = func([]*packages.Package, *filter.Filter, bool) ([]analysis.InjectionPoint, error) {
		return []analysis.InjectionPoint{{}}, nil
	}
	applyRefactorsFn = func(mgr *dstManager, points []analysis.InjectionPoint, opts Options, registry *analysis.InterfaceRegistry) (int, error) {
		return 0, errors.New("apply error")
	}

	err := Run(Options{})
	if err == nil || err.Error() != "apply error" {
		t.Fatalf("expected apply error, got %v", err)
	}
}

func TestRun_SaveFailed(t *testing.T) {
	hooks := saveRunnerHooks()
	defer hooks.restore()

	loadPackagesFn = func([]string, string, bool) ([]*packages.Package, error) {
		return []*packages.Package{{}}, nil
	}
	detectFn = func([]*packages.Package, *filter.Filter, bool) ([]analysis.InjectionPoint, error) {
		return []analysis.InjectionPoint{{}}, nil
	}
	applyRefactorsFn = func(mgr *dstManager, points []analysis.InjectionPoint, opts Options, registry *analysis.InterfaceRegistry) (int, error) {
		mgr.modified["test.go"] = true
		return 1, nil // return 1 change to bypass count == 0
	}
	createFileFn = func(path string) (*os.File, error) {
		return nil, errors.New("save error")
	}

	err := Run(Options{}) // DryRun is false by default, will call Save()
	if err == nil || err.Error() != "save error" {
		t.Fatalf("expected save error, got %v", err)
	}
}

func TestRun_PrintDiffsFailed(t *testing.T) {
	hooks := saveRunnerHooks()
	defer hooks.restore()

	loadPackagesFn = func([]string, string, bool) ([]*packages.Package, error) {
		return []*packages.Package{{}}, nil
	}
	detectFn = func([]*packages.Package, *filter.Filter, bool) ([]analysis.InjectionPoint, error) {
		return []analysis.InjectionPoint{{}}, nil
	}
	applyRefactorsFn = func(mgr *dstManager, points []analysis.InjectionPoint, opts Options, registry *analysis.InterfaceRegistry) (int, error) {
		mgr.cache["test.go"] = nil
		mgr.modified["test.go"] = true
		return 1, nil
	}

	err := Run(Options{DryRun: true})
	if err == nil || !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected file not found error, got %v", err)
	}
}

func TestRun_ExcludeReadError(t *testing.T) {
	hooks := saveRunnerHooks()
	defer hooks.restore()

	loadPackagesFn = func([]string, string, bool) ([]*packages.Package, error) {
		return []*packages.Package{{}}, nil
	}

	err := Run(Options{Exclude: "nonexistent_excludes_file.txt"})
	if err == nil || !strings.Contains(err.Error(), "failed to read excludes file") {
		t.Fatalf("expected failed to read excludes file, got %v", err)
	}
}

func TestRun_IgnorePackages(t *testing.T) {
	hooks := saveRunnerHooks()
	defer hooks.restore()

	loadPackagesFn = func([]string, string, bool) ([]*packages.Package, error) {
		return []*packages.Package{{}}, nil
	}
	detectFn = func([]*packages.Package, *filter.Filter, bool) ([]analysis.InjectionPoint, error) {
		return nil, nil
	}

	// Valid ignore and ignorePkg
	err := Run(Options{Ignore: "fmt:.*", IgnorePkg: "os"})
	if err != nil {
		t.Fatalf("expected nil error, got %v", err)
	}

	// Bad ignore regex
	err = Run(Options{Ignore: "fmt:[a-z"})
	if err == nil || !strings.Contains(err.Error(), "failed to parse ignore packages") {
		t.Fatalf("expected parse ignore packages error, got %v", err)
	}
}

func TestRun_BlankAndAsserts(t *testing.T) {
	hooks := saveRunnerHooks()
	defer hooks.restore()

	loadPackagesFn = func([]string, string, bool) ([]*packages.Package, error) {
		return []*packages.Package{{}}, nil
	}
	detectWithOptionsFn = func([]*packages.Package, analysis.DetectOptions) ([]analysis.InjectionPoint, error) {
		return nil, nil
	}

	err := Run(Options{Blank: true, Asserts: true})
	if err != nil {
		t.Fatalf("expected nil error, got %v", err)
	}
}

func TestHasErrorReturn_And_IsError(t *testing.T) {
	// nil sig
	if hasErrorReturn(nil) {
		t.Error("expected false for nil sig")
	}

	// func() (int, string)
	sigNoErr := types.NewSignatureType(nil, nil, nil, nil, types.NewTuple(
		types.NewVar(token.NoPos, nil, "a", types.Typ[types.Int]),
		types.NewVar(token.NoPos, nil, "b", types.Typ[types.String]),
	), false)
	if hasErrorReturn(sigNoErr) {
		t.Error("expected false for sig without error")
	}

	// isError(nil)
	if isError(nil) {
		t.Error("expected false for nil type")
	}

	// isError on custom named error type
	pkg := types.NewPackage("p", "p")
	named := types.NewNamed(types.NewTypeName(token.NoPos, pkg, "MyErr", nil), types.NewStruct(nil, nil), nil)
	recv := types.NewVar(token.NoPos, pkg, "e", types.NewPointer(named))
	errorMethod := types.NewFunc(token.NoPos, pkg, "Error", types.NewSignatureType(recv, nil, nil, nil, types.NewTuple(types.NewVar(token.NoPos, nil, "", types.Typ[types.String])), false))
	named.AddMethod(errorMethod)

	if !isError(types.NewPointer(named)) {
		t.Error("expected true for *MyErr implementing error")
	}

	nonErr := types.Typ[types.Int]
	if isError(nonErr) {
		t.Error("expected false for int")
	}
}

func TestRun_StrictErrcheck(t *testing.T) {
	hooks := saveRunnerHooks()
	defer hooks.restore()

	var detectedFilter *filter.Filter
	loadPackagesFn = func([]string, string, bool) ([]*packages.Package, error) {
		return []*packages.Package{{}}, nil
	}
	detectWithOptionsFn = func(pkgs []*packages.Package, opts analysis.DetectOptions) ([]analysis.InjectionPoint, error) {
		detectedFilter = opts.Filter
		return nil, nil
	}

	err := Run(Options{
		UseDefaultExclusions: true,
		StrictErrcheck:       true,
	})
	if err != nil {
		t.Fatalf("expected nil error, got %v", err)
	}
	if detectedFilter == nil {
		t.Fatal("expected filter to be passed to detectWithOptionsFn")
	}
}

func TestRun_ApplyRefactorsHookErrors(t *testing.T) {
	hooks := saveRunnerHooks()
	defer hooks.restore()

	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "main.go", "package main\nfunc foo() {}\n", 0)
	if err != nil {
		t.Fatal(err)
	}

	fnObj := types.NewFunc(f.Decls[0].Pos(), types.NewPackage("main", "main"), "foo", types.NewSignatureType(nil, nil, nil, nil, nil, false))
	info := &types.Info{
		Types: make(map[ast.Expr]types.TypeAndValue),
		Defs: map[*ast.Ident]types.Object{
			f.Decls[0].(*ast.FuncDecl).Name: fnObj,
		},
	}

	loadPackagesFn = func([]string, string, bool) ([]*packages.Package, error) {
		return []*packages.Package{{
			Fset:      fset,
			Syntax:    []*ast.File{f},
			TypesInfo: info,
		}}, nil
	}

	call := &ast.CallExpr{Fun: ast.NewIdent("foo")}
	detectFn = func([]*packages.Package, *filter.Filter, bool) ([]analysis.InjectionPoint, error) {
		return []analysis.InjectionPoint{
			{
				Pkg:  &packages.Package{Fset: fset, TypesInfo: info},
				File: f,
				Call: call,
				Pos:  f.Decls[0].Pos(),
				Stmt: &ast.ExprStmt{X: call},
			},
		}, nil
	}

	// 1. checkComplianceFn error
	checkComplianceFn = func(*analysis.InterfaceRegistry, *types.Func) ([]analysis.InterfaceConflict, error) {
		return nil, errors.New("compliance error")
	}
	if err := Run(Options{EnableNonExistingErr: true}); err == nil {
		t.Error("expected compliance error")
	}

	// 2. addErrorToSignatureFn error
	checkComplianceFn = func(*analysis.InterfaceRegistry, *types.Func) ([]analysis.InterfaceConflict, error) {
		return nil, nil
	}
	addErrorToSignatureFn = func(*token.FileSet, *ast.FuncDecl) (bool, error) {
		return false, errors.New("signature error")
	}
	if err := Run(Options{EnableNonExistingErr: true}); err == nil {
		t.Error("expected signature error")
	}

	// 3. addErrorToSignatureDSTFn error
	addErrorToSignatureFn = func(*token.FileSet, *ast.FuncDecl) (bool, error) {
		return true, nil
	}
	findDstNodeFn = func(*token.FileSet, *dst.File, *ast.File, ast.Node) (rewrite.DstMapResult, error) {
		return rewrite.DstMapResult{Node: &dst.FuncDecl{}}, nil
	}
	addErrorToSignatureDSTFn = func(*dst.FuncDecl) (bool, error) {
		return false, errors.New("dst sig error")
	}
	if err := Run(Options{EnableNonExistingErr: true}); err == nil {
		t.Error("expected dst sig error")
	}

	// 4. logFallbackFn error when conflicts exist
	f, _ = parser.ParseFile(fset, "main.go", "package main\nfunc custom() {}\n", 0)
	sig := types.NewSignatureType(nil, nil, nil, nil, nil, false)
	fnObj = types.NewFunc(token.NoPos, types.NewPackage("main", "main"), "custom", sig)
	info.Defs = map[*ast.Ident]types.Object{
		f.Decls[0].(*ast.FuncDecl).Name: fnObj,
	}
	checkComplianceFn = func(*analysis.InterfaceRegistry, *types.Func) ([]analysis.InterfaceConflict, error) {
		return []analysis.InterfaceConflict{{}}, nil
	}
	logFallbackFn = func(*rewrite.Injector, *dst.File, *ast.File, analysis.InjectionPoint) (bool, error) {
		return false, errors.New("log fallback error")
	}
	if err := Run(Options{EnableNonExistingErr: true}); err == nil {
		t.Error("expected log fallback error")
	}
}

// TestRun_FromErrcheckAndReader_Errors tests error branches in reading and parsing errcheck input.
func TestRun_FromErrcheckAndReader_Errors(t *testing.T) {
	hooks := saveRunnerHooks()
	defer hooks.restore()

	// 1. ErrcheckReader read error
	err := Run(Options{
		ErrcheckReader: &failReader{},
	})
	if err == nil || !strings.Contains(err.Error(), "failed to read errcheck input") {
		t.Errorf("expected failed to read errcheck input error, got %v", err)
	}

	// 2. FromErrcheck open error
	err = Run(Options{
		FromErrcheck: "nonexistent_file_that_fails.txt",
	})
	if err == nil || !strings.Contains(err.Error(), "failed to open errcheck file") {
		t.Errorf("expected failed to open errcheck file error, got %v", err)
	}

	// 3. parser.Parse token too long error
	fset := token.NewFileSet()
	f, _ := parser.ParseFile(fset, "main.go", "package main\nfunc main() {}\n", 0)
	loadPackagesFn = func([]string, string, bool) ([]*packages.Package, error) {
		return []*packages.Package{{
			ID:        "main",
			Fset:      fset,
			Syntax:    []*ast.File{f},
			Types:     types.NewPackage("main", "main"),
			TypesInfo: &types.Info{},
		}}, nil
	}

	tooLong := bytes.Repeat([]byte("a"), 70000)
	err = Run(Options{
		ErrcheckReader: bytes.NewReader(tooLong),
	})
	if err == nil || !strings.Contains(err.Error(), "parsing errcheck input failed") {
		t.Errorf("expected parsing errcheck input failed error, got %v", err)
	}
}
