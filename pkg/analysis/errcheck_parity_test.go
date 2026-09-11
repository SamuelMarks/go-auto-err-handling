package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"testing"

	"github.com/SamuelMarks/go-auto-err-handling/pkg/loader"
)

// TestCustomErrorTypes verifies detection of named, pointer, and interface error types.
func TestCustomErrorTypes(t *testing.T) {
	tmpDir := t.TempDir()
	goMod := []byte("module example.com/testmod\n\ngo 1.22\n")
	if err := os.WriteFile(filepath.Join(tmpDir, "go.mod"), goMod, 0644); err != nil {
		t.Fatalf("failed to write go.mod: %v", err)
	}

	src := []byte(`package main

type MyValueErr struct{}

func (e MyValueErr) Error() string { return "val" }

type MyPtrErr struct{}

func (e *MyPtrErr) Error() string { return "ptr" }

type CustomInterface interface {
	error
	Code() int
}

type customImpl struct{}

func (c customImpl) Error() string { return "impl" }
func (c customImpl) Code() int     { return 1 }

func valFn() MyValueErr { return MyValueErr{} }
func ptrFn() *MyPtrErr { return &MyPtrErr{} }
func ifaceFn() CustomInterface { return customImpl{} }

func main() {
	valFn()
	ptrFn()
	ifaceFn()
}
`)
	if err := os.WriteFile(filepath.Join(tmpDir, "main.go"), src, 0644); err != nil {
		t.Fatalf("failed to write main.go: %v", err)
	}

	pkgs, err := loader.LoadPackages([]string{"."}, tmpDir, false)
	if err != nil {
		t.Fatalf("failed to load packages: %v", err)
	}

	points, err := Detect(pkgs, nil, false)
	if err != nil {
		t.Fatalf("detect failed: %v", err)
	}

	if len(points) != 3 {
		t.Fatalf("expected 3 points for custom error returns, got %d", len(points))
	}
	for _, pt := range points {
		if pt.Kind != KindCall {
			t.Errorf("expected KindCall, got %v", pt.Kind)
		}
	}
}

// TestTupleErrorPositions verifies error detection when errors appear at arbitrary positions.
func TestTupleErrorPositions(t *testing.T) {
	tmpDir := t.TempDir()
	goMod := []byte("module example.com/testtuple\n\ngo 1.22\n")
	if err := os.WriteFile(filepath.Join(tmpDir, "go.mod"), goMod, 0644); err != nil {
		t.Fatalf("failed to write go.mod: %v", err)
	}

	src := []byte(`package main

import "errors"

func errFirst() (error, int) {
	return errors.New("err"), 1
}

func errMiddle() (int, error, string) {
	return 1, errors.New("err"), "s"
}

func errMultiple() (error, string, error) {
	return errors.New("e1"), "s", errors.New("e2")
}

var _, _ = errFirst()

func main() {
	_, x := errFirst()
	_ = x
	_, _, _ = errMiddle()
	_, _, _ = errMultiple()
}
`)
	if err := os.WriteFile(filepath.Join(tmpDir, "main.go"), src, 0644); err != nil {
		t.Fatalf("failed to write main.go: %v", err)
	}

	pkgs, err := loader.LoadPackages([]string{"."}, tmpDir, false)
	if err != nil {
		t.Fatalf("failed to load packages: %v", err)
	}

	points, err := Detect(pkgs, nil, false)
	if err != nil {
		t.Fatalf("detect failed: %v", err)
	}

	// 1 global var + 1 errFirst + 1 errMiddle + 2 from errMultiple (idx 0 and 2) = 5
	if len(points) != 5 {
		t.Fatalf("expected 5 detected points, got %d", len(points))
	}
}

// TestRecoverDetection verifies detection of built-in recover() calls.
func TestRecoverDetection(t *testing.T) {
	tmpDir := t.TempDir()
	goMod := []byte("module example.com/testrecover\n\ngo 1.22\n")
	if err := os.WriteFile(filepath.Join(tmpDir, "go.mod"), goMod, 0644); err != nil {
		t.Fatalf("failed to write go.mod: %v", err)
	}

	src := []byte(`package main

var _ = recover()

func main() {
	recover()
	_ = recover()
	defer recover()
	go recover()
}
`)
	if err := os.WriteFile(filepath.Join(tmpDir, "main.go"), src, 0644); err != nil {
		t.Fatalf("failed to write main.go: %v", err)
	}

	pkgs, err := loader.LoadPackages([]string{"."}, tmpDir, false)
	if err != nil {
		t.Fatalf("failed to load packages: %v", err)
	}

	points, err := Detect(pkgs, nil, false)
	if err != nil {
		t.Fatalf("detect failed: %v", err)
	}

	// 1 global var + 4 in main = 5
	if len(points) != 5 {
		t.Fatalf("expected 5 recover points, got %d", len(points))
	}
	for _, pt := range points {
		if pt.Kind != KindRecover {
			t.Errorf("expected KindRecover, got %v", pt.Kind)
		}
	}
}

// TestTypeAssertDetection verifies detection of unchecked and ignored type assertions.
func TestTypeAssertDetection(t *testing.T) {
	tmpDir := t.TempDir()
	goMod := []byte("module example.com/testassert\n\ngo 1.22\n")
	if err := os.WriteFile(filepath.Join(tmpDir, "go.mod"), goMod, 0644); err != nil {
		t.Fatalf("failed to write go.mod: %v", err)
	}

	src := []byte(`package main

var anyVal interface{} = "hello"
var s1 = anyVal.(string)
var s2, _ = anyVal.(string)

func main() {
	// Unchecked assertion in ExprStmt
	_ = anyVal
	anyVal.(string)

	// Unchecked assertion in 1-var assign
	s3 := anyVal.(string)
	_ = s3

	// Ignored assertion in 2-var assign with blank
	s4, _ := anyVal.(string)
	_ = s4

	// Multi-assignment RHS
	var a, b interface{} = 1, "test"
	var x int
	var y string
	x, y = a.(int), b.(string)
	_, _ = x, y

	_, _ = a.(int), b.(string)

	// Checked assertion - should NOT be detected
	s5, ok := anyVal.(string)
	if ok {
		_ = s5
	}

	// Type switch - should NOT be detected
	switch val := anyVal.(type) {
	case string:
		_ = val
	}
}
`)
	if err := os.WriteFile(filepath.Join(tmpDir, "main.go"), src, 0644); err != nil {
		t.Fatalf("failed to write main.go: %v", err)
	}

	pkgs, err := loader.LoadPackages([]string{"."}, tmpDir, false)
	if err != nil {
		t.Fatalf("failed to load packages: %v", err)
	}

	// When CheckAsserts is false (default) -> 0 points
	ptsDisabled, err := DetectWithOptions(pkgs, DetectOptions{
		CheckBlank:   true,
		CheckAsserts: false,
	})
	if err != nil {
		t.Fatalf("detect disabled failed: %v", err)
	}
	if len(ptsDisabled) != 0 {
		t.Fatalf("expected 0 points when asserts disabled, got %d", len(ptsDisabled))
	}

	// When CheckAsserts is true:
	// - var s1 = anyVal.(string)
	// - var s2, _ = anyVal.(string)
	// - anyVal.(string) (ExprStmt)
	// - s3 := anyVal.(string)
	// - s4, _ := anyVal.(string)
	// - x, y = a.(int), b.(string) (2 points: a.(int) and b.(string))
	// - _, _ = a.(int), b.(string) (2 points: a.(int) and b.(string))
	ptsEnabled, err := DetectWithOptions(pkgs, DetectOptions{
		CheckBlank:   true,
		CheckAsserts: true,
	})
	if err != nil {
		t.Fatalf("detect enabled failed: %v", err)
	}

	if len(ptsEnabled) != 9 {
		t.Fatalf("expected 9 assert points, got %d", len(ptsEnabled))
	}
	for _, pt := range ptsEnabled {
		if pt.Kind != KindTypeAssert {
			t.Errorf("expected KindTypeAssert, got %v", pt.Kind)
		}
		if pt.TypeAssert == nil {
			t.Errorf("expected non-nil TypeAssert")
		}
	}
}

// TestCheckBlankOption verifies that CheckBlank: false ignores blank error assignments.
func TestCheckBlankOption(t *testing.T) {
	tmpDir := t.TempDir()
	goMod := []byte("module example.com/testblank\n\ngo 1.22\n")
	if err := os.WriteFile(filepath.Join(tmpDir, "go.mod"), goMod, 0644); err != nil {
		t.Fatalf("failed to write go.mod: %v", err)
	}

	src := []byte(`package main

import "errors"

func fail() error { return errors.New("err") }

var _ = fail()

func main() {
	fail()     // Always unhandled (ExprStmt)
	_ = fail() // Blank assignment
}
`)
	if err := os.WriteFile(filepath.Join(tmpDir, "main.go"), src, 0644); err != nil {
		t.Fatalf("failed to write main.go: %v", err)
	}

	pkgs, err := loader.LoadPackages([]string{"."}, tmpDir, false)
	if err != nil {
		t.Fatalf("failed to load packages: %v", err)
	}

	// With CheckBlank: true -> detects global, ExprStmt, and blank assignment = 3
	ptsBlankTrue, err := DetectWithOptions(pkgs, DetectOptions{
		CheckBlank:   true,
		CheckAsserts: false,
	})
	if err != nil {
		t.Fatalf("detect blank true failed: %v", err)
	}
	if len(ptsBlankTrue) != 3 {
		t.Fatalf("expected 3 points with CheckBlank: true, got %d", len(ptsBlankTrue))
	}

	// With CheckBlank: false -> only ExprStmt detected = 1
	ptsBlankFalse, err := DetectWithOptions(pkgs, DetectOptions{
		CheckBlank:   false,
		CheckAsserts: false,
	})
	if err != nil {
		t.Fatalf("detect blank false failed: %v", err)
	}
	if len(ptsBlankFalse) != 1 {
		t.Fatalf("expected 1 point with CheckBlank: false, got %d", len(ptsBlankFalse))
	}
}

// TestVisitorHelpersEdgeCases covers remaining nil and fallback branches.
func TestVisitorHelpersEdgeCases(t *testing.T) {
	if isErrorType(nil) {
		t.Error("expected nil type not to be error")
	}

	if isRecover(nil, nil) {
		t.Error("expected nil info/call not to be recover")
	}

	emptyCall := &ast.CallExpr{Fun: ast.NewIdent("foo")}
	if isRecover(&types.Info{}, emptyCall) {
		t.Error("expected unmapped ident not to be recover")
	}

	ok, idx := errorIndicesInCall(nil, nil)
	if ok || idx != nil {
		t.Error("expected nil info/call to return false, nil")
	}

	if isGlobalErrorIgnored(nil, &ast.ValueSpec{}, 0, nil) {
		t.Error("expected nil info to return false")
	}

	// isRecover in isGlobalErrorIgnored
	fset := token.NewFileSet()
	pkg := &types.Package{}
	info := &types.Info{
		Uses: map[*ast.Ident]types.Object{
			ast.NewIdent("recover"): types.Universe.Lookup("recover"),
		},
	}
	_ = fset
	_ = pkg
	recIdent := ast.NewIdent("recover")
	info.Uses[recIdent] = types.Universe.Lookup("recover")
	recCall := &ast.CallExpr{Fun: recIdent}

	vSpecBlank := &ast.ValueSpec{
		Names:  []*ast.Ident{ast.NewIdent("_")},
		Values: []ast.Expr{recCall},
	}
	if !isGlobalErrorIgnored(info, vSpecBlank, 0, recCall) {
		t.Error("expected isGlobalErrorIgnored to detect recover blank")
	}

	vSpecNonBlank := &ast.ValueSpec{
		Names:  []*ast.Ident{ast.NewIdent("x")},
		Values: []ast.Expr{recCall},
	}
	if isGlobalErrorIgnored(info, vSpecNonBlank, 0, recCall) {
		t.Error("expected isGlobalErrorIgnored to be false for non-blank recover")
	}
}

// TestDetectWithOptions_StrictVsSuperpower verifies that StrictErrcheck restricts detection
// to the standard 5 statement types, ignoring method chains, conditionals, and composite literals.
func TestDetectWithOptions_StrictVsSuperpower(t *testing.T) {
	tmpDir := t.TempDir()
	goMod := []byte("module example.com/strictsuper\n\ngo 1.22\n")
	if err := os.WriteFile(filepath.Join(tmpDir, "go.mod"), goMod, 0644); err != nil {
		t.Fatalf("failed to write go.mod: %v", err)
	}

	src := []byte(`package main

import "errors"

type S struct { F error }

type CustomErr struct{}
func (CustomErr) Error() string { return "custom" }
func (CustomErr) Method() {}

func fail() error { return errors.New("err") }
func failCustom() CustomErr { return CustomErr{} }

func retS() *S {
	// Return composite literal: detected in superpower mode, skipped in strict mode
	return &S{F: fail()}
}

func main() {
	// 1. Bare ExprStmt: always detected
	fail()

	// 2. Method chain: detected in superpower mode, skipped in strict mode
	failCustom().Method()
}
`)
	if err := os.WriteFile(filepath.Join(tmpDir, "main.go"), src, 0644); err != nil {
		t.Fatalf("failed to write main.go: %v", err)
	}

	pkgs, err := loader.LoadPackages([]string{"."}, tmpDir, false)
	if err != nil {
		t.Fatalf("failed to load packages: %v", err)
	}

	// In Strict mode: only the bare fail() ExprStmt should be detected (1 error)
	ptsStrict, err := DetectWithOptions(pkgs, DetectOptions{
		StrictErrcheck: true,
	})
	if err != nil {
		t.Fatalf("strict detect failed: %v", err)
	}
	if len(ptsStrict) != 1 {
		t.Fatalf("expected 1 error in strict mode (only ExprStmt fail()), got %d", len(ptsStrict))
	}

	// In Superpower mode: bare fail(), method chain, and return composite should all be detected (3 errors)
	ptsSuper, err := DetectWithOptions(pkgs, DetectOptions{
		StrictErrcheck: false,
	})
	if err != nil {
		t.Fatalf("superpower detect failed: %v", err)
	}
	if len(ptsSuper) != 3 {
		t.Fatalf("expected 3 errors in superpower mode, got %d", len(ptsSuper))
	}
}

// TestDetectWithOptions_CallLparenPosition verifies that call expressions report call.Lparen position.
func TestDetectWithOptions_CallLparenPosition(t *testing.T) {
	tmpDir := t.TempDir()
	goMod := []byte("module example.com/parenpos\n\ngo 1.22\n")
	if err := os.WriteFile(filepath.Join(tmpDir, "go.mod"), goMod, 0644); err != nil {
		t.Fatalf("failed to write go.mod: %v", err)
	}

	// fail() starts at col 2, but "(" is at col 6.
	src := []byte(`package main

import "errors"

func fail() error { return errors.New("err") }

func main() {
	fail()
}
`)
	if err := os.WriteFile(filepath.Join(tmpDir, "main.go"), src, 0644); err != nil {
		t.Fatalf("failed to write main.go: %v", err)
	}

	pkgs, err := loader.LoadPackages([]string{"."}, tmpDir, false)
	if err != nil {
		t.Fatalf("failed to load packages: %v", err)
	}

	pts, err := DetectWithOptions(pkgs, DetectOptions{})
	if err != nil {
		t.Fatalf("detect failed: %v", err)
	}
	if len(pts) != 1 {
		t.Fatalf("expected 1 point, got %d", len(pts))
	}

	pos := pkgs[0].Fset.Position(pts[0].Pos)
	if pos.Column != 6 {
		t.Errorf("expected column 6 (opening paren '(' of fail()), got %d", pos.Column)
	}
}
