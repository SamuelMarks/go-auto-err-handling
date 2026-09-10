package runner

import (
	"errors"
	"go/token"
	"go/types"
	"os"
	"strings"
	"testing"

	"github.com/SamuelMarks/go-auto-err-handling/pkg/analysis"
	"github.com/SamuelMarks/go-auto-err-handling/pkg/filter"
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
