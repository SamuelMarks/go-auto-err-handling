package rewrite

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"strings"
	"testing"

	"github.com/SamuelMarks/go-auto-err-handling/pkg/analysis"
	"github.com/dave/dst"
	"golang.org/x/tools/go/packages"
)

func TestRewriteFile_Branches(t *testing.T) {
	pkg := &packages.Package{
		TypesInfo: &types.Info{
			Defs: make(map[*ast.Ident]types.Object),
			Uses: make(map[*ast.Ident]types.Object),
		},
		Fset: token.NewFileSet(),
	}
	injector := NewInjector(pkg, "", "panic", false)
	dstFile := &dst.File{}
	astFile := &ast.File{Name: &ast.Ident{Name: "test", NamePos: 2}}

	// Mock FindDstNode temporarily
	oldFindDstNode := findDstNodeFunc
	defer func() { findDstNodeFunc = oldFindDstNode }()
	findDstNodeFunc = func(fset *token.FileSet, dstFile *dst.File, astFile *ast.File, targetNode ast.Node) (DstMapResult, error) {
		if _, ok := targetNode.(*ast.EmptyStmt); ok {
			// Return a non-stmt node
			return DstMapResult{Node: &dst.Ident{}}, nil
		}
		if _, ok := targetNode.(*ast.IncDecStmt); ok {
			return DstMapResult{Node: &dst.IncDecStmt{}}, nil
		}
		if ident, ok := targetNode.(*ast.Ident); ok && ident.Name == "trigger_err" {
			return DstMapResult{}, fmt.Errorf("mock error")
		}
		if ident, ok := targetNode.(*ast.Ident); ok && ident.Name == "trigger_not_ok" {
			return DstMapResult{Node: &dst.Ident{}}, nil // not a CallExpr
		}
		return oldFindDstNode(fset, dstFile, astFile, targetNode)
	}

	points := []analysis.InjectionPoint{
		{Stmt: nil},
		{Stmt: &ast.DeferStmt{}},
		{Stmt: &ast.ExprStmt{X: &ast.CallExpr{Fun: &ast.Ident{NamePos: 1}}}}, // Can't be mapped
		{Stmt: &ast.EmptyStmt{}}, // Triggers !ok for stmt
		{Stmt: &ast.IncDecStmt{}, Call: &ast.CallExpr{Fun: &ast.Ident{Name: "trigger_err", NamePos: 1}}},
		{Stmt: &ast.IncDecStmt{}, Call: &ast.CallExpr{Fun: &ast.Ident{Name: "trigger_not_ok", NamePos: 1}}},
	}

	_, err := injector.RewriteFile(dstFile, astFile, points)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestRewriteFile_NilFiles_And_EmptyTargets(t *testing.T) {
	inj := &Injector{}
	astFile := &ast.File{Name: &ast.Ident{Name: "test"}}
	dstFile := &dst.File{}

	// 1. RewriteFile with nil dstFile triggers deferErr
	if _, err := inj.RewriteFile(nil, astFile, nil); err == nil {
		t.Error("expected error when dstFile is nil")
	}

	// 2. RewriteFile with empty targetMap returns defersApplied, nil
	if applied, err := inj.RewriteFile(dstFile, astFile, nil); err != nil || applied {
		t.Errorf("expected false, nil for empty targets, got %v, %v", applied, err)
	}
}

func TestTryLiftControl_Fallbacks(t *testing.T) {
	inj := &Injector{}
	astFile := &ast.File{Name: &ast.Ident{Name: "test"}}
	dstFile := &dst.File{}
	call := &ast.CallExpr{Fun: ast.NewIdent("f")}
	entry := targetEntry{
		point: analysis.InjectionPoint{Call: call, Stmt: &ast.ExprStmt{X: call}},
	}

	// tryLiftIf with non-if statement in point.Stmt
	if handled, _, _ := inj.tryLiftIf(&dst.IfStmt{}, entry, astFile, dstFile); handled {
		t.Error("expected false for mismatched stmt")
	}

	// tryLiftSwitch with mismatched stmt
	if handled, _, _ := inj.tryLiftSwitch(&dst.SwitchStmt{}, entry, astFile, dstFile); handled {
		t.Error("expected false for mismatched stmt")
	}

	// tryLiftTypeSwitch with mismatched stmt
	if handled, _, _ := inj.tryLiftTypeSwitch(&dst.TypeSwitchStmt{}, entry, astFile, dstFile); handled {
		t.Error("expected false for mismatched stmt")
	}

	// tryLiftIf where call is not in init or cond
	entryIf := targetEntry{
		point: analysis.InjectionPoint{Call: call, Stmt: &ast.IfStmt{}},
	}
	if handled, _, _ := inj.tryLiftIf(&dst.IfStmt{}, entryIf, astFile, dstFile); handled {
		t.Error("expected false when call not in if")
	}

	// tryLiftSwitch where call is not in init or tag
	entrySw := targetEntry{
		point: analysis.InjectionPoint{Call: call, Stmt: &ast.SwitchStmt{}},
	}
	if handled, _, _ := inj.tryLiftSwitch(&dst.SwitchStmt{}, entrySw, astFile, dstFile); handled {
		t.Error("expected false when call not in switch")
	}

	// tryLiftTypeSwitch where call is not in init or assign
	entryTs := targetEntry{
		point: analysis.InjectionPoint{Call: call, Stmt: &ast.TypeSwitchStmt{}},
	}
	if handled, _, _ := inj.tryLiftTypeSwitch(&dst.TypeSwitchStmt{}, entryTs, astFile, dstFile); handled {
		t.Error("expected false when call not in type switch")
	}
}

func TestLogFallback_Branches(t *testing.T) {
	inj := &Injector{NonErrorFallback: "log"}
	dstFile := &dst.File{}
	astFile := &ast.File{Name: &ast.Ident{Name: "test"}}

	// 1. point.Stmt == nil
	if applied, err := inj.LogFallback(dstFile, astFile, analysis.InjectionPoint{}); applied || err != nil {
		t.Error("expected false, nil for nil Stmt")
	}

	// 2. findDstNodeFunc error
	oldFind := findDstNodeFunc
	defer func() { findDstNodeFunc = oldFind }()
	findDstNodeFunc = func(*token.FileSet, *dst.File, *ast.File, ast.Node) (DstMapResult, error) {
		return DstMapResult{}, fmt.Errorf("find error")
	}
	if _, err := inj.LogFallback(dstFile, astFile, analysis.InjectionPoint{Stmt: &ast.EmptyStmt{}}); err == nil {
		t.Error("expected error from findDstNodeFunc")
	}

	// 3. findDstNodeFunc returns non-stmt
	findDstNodeFunc = func(*token.FileSet, *dst.File, *ast.File, ast.Node) (DstMapResult, error) {
		return DstMapResult{Node: &dst.Ident{}}, nil
	}
	if applied, err := inj.LogFallback(dstFile, astFile, analysis.InjectionPoint{Stmt: &ast.EmptyStmt{}}); applied || err != nil {
		t.Error("expected false, nil for non-stmt Node")
	}
}

func TestLiftTypeSwitchAssign_Branches(t *testing.T) {
	pkg := &packages.Package{
		Types: types.NewPackage("p", "p"),
		TypesInfo: &types.Info{
			Defs: make(map[*ast.Ident]types.Object),
			Uses: make(map[*ast.Ident]types.Object),
		},
		Fset: token.NewFileSet(),
	}
	inj := NewInjector(pkg, "", "panic", false)
	ts := &dst.TypeSwitchStmt{
		Assign: &dst.ExprStmt{
			X: &dst.TypeAssertExpr{
				X: dst.NewIdent("i"),
			},
		},
	}
	// 1. nil dstCall
	if _, err := inj.liftTypeSwitchAssign(ts, targetEntry{}, nil, nil); err == nil {
		t.Error("expected error for nil dstCall")
	}

	// 2. ExprStmt assign in type switch with TestParam
	injTest := NewInjector(pkg, "", "panic", false)
	injTest.TestParam = "t"
	astFile := &ast.File{Name: &ast.Ident{Name: "p"}}
	entry := targetEntry{
		dstCall: &dst.CallExpr{Fun: dst.NewIdent("fail")},
		point:   analysis.InjectionPoint{File: astFile},
	}
	stmts, err := injTest.liftTypeSwitchAssign(ts, entry, astFile, &dst.File{})
	if err != nil || len(stmts) != 1 {
		t.Fatalf("expected 1 block stmt, got %v, err: %v", stmts, err)
	}

	// 3. Template with imports in liftTypeSwitchAssign
	injTemplate := NewInjector(pkg, "", "panic", false)
	injTemplate.ErrorTemplate = `fmt.Errorf("failed")`
	dstFile := &dst.File{}
	stmts, err = injTemplate.liftTypeSwitchAssign(ts, entry, astFile, dstFile)
	if err != nil || len(stmts) != 1 {
		t.Fatalf("expected 1 block stmt with template imports, got %v, err: %v", stmts, err)
	}

	// 4. TypeSwitchStmt where Assign is wrapped in ParenExpr (lines 733-739)
	tsWrapped := &dst.TypeSwitchStmt{
		Assign: &dst.ExprStmt{
			X: &dst.ParenExpr{
				X: &dst.TypeAssertExpr{X: dst.NewIdent("i")},
			},
		},
	}
	stmts, err = injTest.liftTypeSwitchAssign(tsWrapped, entry, astFile, &dst.File{})
	if err != nil || len(stmts) != 1 {
		t.Fatalf("expected 1 block stmt for wrapped type assert, got %v, err: %v", stmts, err)
	}

	// 5. Bad ErrorTemplate in liftTypeSwitchAssign
	injBad := NewInjector(pkg, "invalid {{ template", "panic", false)
	if _, err := injBad.liftTypeSwitchAssign(ts, entry, astFile, dstFile); err == nil {
		t.Error("expected error for bad ErrorTemplate in liftTypeSwitchAssign")
	}

	// 6. Shadowed type -> generateZeroReturns error
	srcShadow := `package main
type Shadowed struct{}
var s Shadowed
func fail() error { return nil }
func run() (Shadowed, error) {
	var Shadowed int
	_ = Shadowed
	var i interface{}
	switch i.(type) {
	case int:
		_ = fail()
	}
	return s, nil
}
`
	injShadow, dstFileShadow, astFileShadow := setupInjectorTest(t, srcShadow)
	ptShadow := findPointCtx(t, astFileShadow, "run", "fail")
	entryWithShadow := targetEntry{
		dstCall: &dst.CallExpr{Fun: dst.NewIdent("fail")},
		point:   ptShadow,
	}
	if _, err := injShadow.liftTypeSwitchAssign(ts, entryWithShadow, astFileShadow, dstFileShadow); err == nil {
		t.Error("expected generateZeroReturns error for shadowed type in liftTypeSwitchAssign")
	}
}

func TestTypeAssertAndRecover_RewriteBranches(t *testing.T) {
	pkg := &packages.Package{
		Types: types.NewPackage("p", "p"),
		TypesInfo: &types.Info{
			Defs:   make(map[*ast.Ident]types.Object),
			Uses:   make(map[*ast.Ident]types.Object),
			Scopes: make(map[ast.Node]*types.Scope),
		},
		Fset: token.NewFileSet(),
	}
	inj := NewInjector(pkg, "", "panic", false)
	dstFile := &dst.File{}
	astFile := &ast.File{Name: ast.NewIdent("p")}
	point := analysis.InjectionPoint{File: astFile}

	// 1. generateTypeAssertRewriteDST with assignStmt == nil
	res, err := inj.generateTypeAssertRewriteDST(point, &dst.EmptyStmt{}, nil, nil, nil, dstFile)
	if err != nil || res != nil {
		t.Errorf("expected nil, nil for unhandled stmt type")
	}

	// 2. generateTypeAssertRewriteDST with TestParam != ""
	injTest := NewInjector(pkg, "", "panic", false)
	injTest.TestParam = "t"
	ta := &dst.TypeAssertExpr{X: dst.NewIdent("i"), Type: dst.NewIdent("string")}
	res, err = injTest.generateTypeAssertRewriteDST(point, &dst.ExprStmt{X: ta}, ta, nil, nil, dstFile)
	if err != nil || len(res) != 2 {
		t.Fatalf("expected 2 stmts with TestParam, got %v, err: %v", res, err)
	}

	// 2b. generateTypeAssertRewriteDST with 2 LHS variables (s, _)
	assign2 := &dst.AssignStmt{
		Lhs: []dst.Expr{dst.NewIdent("s"), dst.NewIdent("_")},
		Rhs: []dst.Expr{ta},
	}
	res, err = injTest.generateTypeAssertRewriteDST(point, assign2, ta, nil, nil, dstFile)
	if err != nil || len(res) != 2 {
		t.Fatalf("expected 2 stmts with 2 LHS vars, got %v, err: %v", res, err)
	}

	// 2c. generateTypeAssertRewriteDST with error-returning signature
	sigErr := types.NewSignatureType(nil, nil, nil, nil, types.NewTuple(
		types.NewVar(token.NoPos, nil, "", types.Universe.Lookup("error").Type()),
	), false)
	res, err = inj.generateTypeAssertRewriteDST(point, &dst.ExprStmt{X: ta}, ta, sigErr, nil, dstFile)
	if err != nil || len(res) != 2 {
		t.Fatalf("expected 2 stmts with error-returning signature, got %v, err: %v", res, err)
	}

	// 3. generateTypeAssertRewriteDST fallback to log.Printf when not supporting error return
	injLog := NewInjector(pkg, "", "panic", false)
	res, err = injLog.generateTypeAssertRewriteDST(point, &dst.ExprStmt{X: ta}, ta, nil, nil, dstFile)
	if err != nil || len(res) != 2 {
		t.Fatalf("expected 2 stmts with log fallback, got %v, err: %v", res, err)
	}

	// 4. generateRecoverRewriteDST with TestParam != ""
	res, err = injTest.generateRecoverRewriteDST(point, &dst.ExprStmt{}, &dst.CallExpr{}, nil, nil, dstFile)
	if err != nil || len(res) != 1 {
		t.Fatalf("expected 1 stmt for recover with TestParam, got %v, err: %v", res, err)
	}

	// 4b. generateRecoverRewriteDST with error-returning signature
	res, err = inj.generateRecoverRewriteDST(point, &dst.ExprStmt{}, &dst.CallExpr{}, sigErr, nil, dstFile)
	if err != nil || len(res) != 1 {
		t.Fatalf("expected 1 stmt for recover with error signature, got %v, err: %v", res, err)
	}

	// 5. generateRecoverRewriteDST fallback to log.Printf
	res, err = injLog.generateRecoverRewriteDST(point, &dst.ExprStmt{}, &dst.CallExpr{}, nil, nil, dstFile)
	if err != nil || len(res) != 1 {
		t.Fatalf("expected 1 stmt for recover with log fallback, got %v, err: %v", res, err)
	}
}

func TestInjector_ZeroReturns_And_VarScopeBranches(t *testing.T) {
	pkg := &packages.Package{
		Types: types.NewPackage("p", "p"),
		TypesInfo: &types.Info{
			Defs:   make(map[*ast.Ident]types.Object),
			Uses:   make(map[*ast.Ident]types.Object),
			Scopes: make(map[ast.Node]*types.Scope),
		},
		Fset: token.NewFileSet(),
	}
	inj := NewInjector(pkg, "", "panic", false)
	astFile := &ast.File{Name: ast.NewIdent("p")}
	point := analysis.InjectionPoint{File: astFile, Pos: 10}

	// isErrorType(nil)
	if inj.isErrorType(nil) {
		t.Error("expected false for nil type")
	}

	// isInsideLoop on point without loop
	if inj.isInsideLoop(point) {
		t.Error("expected false for point outside loop")
	}

	// isGlobal with nil Pkg
	obj := types.NewVar(token.NoPos, nil, "v", types.Typ[types.Int])
	injNilPkg := &Injector{}
	if injNilPkg.isGlobal(obj) {
		t.Error("expected false for nil Pkg and nil parent")
	}

	// isGlobal when obj.Parent().Parent() == types.Universe
	univChild := types.NewScope(types.Universe, token.NoPos, token.NoPos, "univChild")
	univObj := types.NewVar(token.NoPos, nil, "u", types.Typ[types.Int])
	univChild.Insert(univObj)
	if !injNilPkg.isGlobal(univObj) {
		t.Error("expected true when obj parent parent is types.Universe")
	}

	// isVarUsedAfter with nil Pkg
	if injNilPkg.isVarUsedAfter(obj, token.NoPos) {
		t.Error("expected false for nil Pkg")
	}

	// resolveErrorVar with nil scope
	name, tok, decl := inj.resolveErrorVar(point, nil)
	if name != "err" || tok != token.DEFINE || decl != nil {
		t.Errorf("expected err, DEFINE, nil for nil scope")
	}

	// resolveErrorVar with global err variable in package scope
	errVar := types.NewVar(token.NoPos, pkg.Types, "err", types.Universe.Lookup("error").Type())
	pkg.Types.Scope().Insert(errVar)
	scope := types.NewScope(pkg.Types.Scope(), token.NoPos, token.NoPos, "local")
	name, tok, _ = inj.resolveErrorVar(point, scope)
	if name != "err" || tok != token.DEFINE {
		t.Errorf("expected DEFINE when err is global, got %v, %v", name, tok)
	}

	// resolveErrorVar when isInScope is true
	localVar := types.NewVar(token.NoPos, nil, "err", types.Universe.Lookup("error").Type())
	scope.Insert(localVar)
	name, tok, _ = inj.resolveErrorVar(point, scope)
	if name != "err" || tok != token.ASSIGN {
		t.Errorf("expected ASSIGN when err is in scope, got %v, %v", name, tok)
	}

	// resolveErrorVar when isVarUsedAfter is true
	childScope := types.NewScope(scope, token.NoPos, token.NoPos, "child")
	identLater := &ast.Ident{Name: "err", NamePos: 20}
	pkg.TypesInfo.Uses[identLater] = localVar
	name, tok, _ = inj.resolveErrorVar(point, childScope)
	if name != "err" || tok != token.ASSIGN {
		t.Errorf("expected ASSIGN when err is used after, got %v, %v", name, tok)
	}

	// generateZeroReturns with IsNameSafe branches using a Named type
	namedT := types.NewNamed(types.NewTypeName(token.NoPos, nil, "MyType", nil), types.NewStruct(nil, nil), nil)
	sigNamed := types.NewSignatureType(nil, nil, nil, nil, types.NewTuple(
		types.NewVar(token.NoPos, nil, "", namedT),
	), false)

	// Case A: scope == nil -> true
	injNoPkg := &Injector{}
	zeros, err := injNoPkg.generateZeroReturns(point, sigNamed, nil)
	if err != nil || len(zeros) != 1 {
		t.Fatalf("expected zero for nil scope: %v", err)
	}

	// Case B: scope != nil, obj == nil -> true
	zeros, err = inj.generateZeroReturns(point, sigNamed, nil)
	if err != nil || len(zeros) != 1 {
		t.Fatalf("expected zero for obj == nil: %v", err)
	}

	// Case C: scope != nil, obj == expected -> true
	pkg.Types.Scope().Insert(namedT.Obj())
	zeros, err = inj.generateZeroReturns(point, sigNamed, nil)
	if err != nil || len(zeros) != 1 {
		t.Fatalf("expected zero for obj == expected: %v", err)
	}

	// Case D: scope != nil, obj != expected (shadowed) -> error
	astFileD := &ast.File{
		Package: 1,
		Name:    &ast.Ident{NamePos: 1, Name: "p"},
	}
	blockStmt := &ast.BlockStmt{Lbrace: 5, Rbrace: 100}
	fnDecl := &ast.FuncDecl{
		Name: &ast.Ident{NamePos: 2, Name: "fn"},
		Type: &ast.FuncType{Func: 2, Params: &ast.FieldList{Opening: 3, Closing: 4}},
		Body: blockStmt,
	}
	astFileD.Decls = []ast.Decl{fnDecl}

	pkgD := &packages.Package{
		Fset:      token.NewFileSet(),
		Types:     types.NewPackage("p", "p"),
		TypesInfo: &types.Info{Scopes: make(map[ast.Node]*types.Scope)},
	}
	scopeShadow := types.NewScope(pkgD.Types.Scope(), 5, 101, "shadow")
	scopeShadow.Insert(types.NewVar(6, nil, "MyType", types.Typ[types.Int]))
	pkgD.TypesInfo.Scopes[blockStmt] = scopeShadow

	injD := NewInjector(pkgD, "", "panic", false)
	pointShadow := analysis.InjectionPoint{File: astFileD, Pos: 10}

	zeros, err = injD.generateZeroReturns(pointShadow, sigNamed, nil)
	if err == nil {
		t.Fatalf("expected shadowing error for MyType, got zeros: %v", zeros)
	}
}

func TestRewriteFile_LiftCompositeLitError(t *testing.T) {
	pkg := &packages.Package{Fset: token.NewFileSet(), TypesInfo: &types.Info{Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}}}
	inj := NewInjector(pkg, "", "panic", false)
	astCall := &ast.CallExpr{Fun: ast.NewIdent("fail")}
	comp := &ast.CompositeLit{Elts: []ast.Expr{astCall}}
	astStmt := &ast.ExprStmt{X: comp}
	astFile := &ast.File{Name: ast.NewIdent("p"), Decls: []ast.Decl{&ast.FuncDecl{Name: ast.NewIdent("f"), Body: &ast.BlockStmt{List: []ast.Stmt{astStmt}}}}}

	dstCall := &dst.CallExpr{Fun: dst.NewIdent("fail")}
	dstComp := &dst.CompositeLit{Elts: []dst.Expr{dstCall}}
	dstStmt := &dst.ExprStmt{X: dstComp}
	dstFile := &dst.File{Decls: []dst.Decl{&dst.FuncDecl{Name: dst.NewIdent("f"), Body: &dst.BlockStmt{List: []dst.Stmt{dstStmt}}}}}

	oldFind := findDstNodeFunc
	findDstNodeFunc = func(_ *token.FileSet, _ *dst.File, _ *ast.File, targetNode ast.Node) (DstMapResult, error) {
		if targetNode == astStmt {
			return DstMapResult{Node: dstStmt}, nil
		}
		if targetNode == astCall {
			return DstMapResult{Node: dstCall}, nil
		}
		return DstMapResult{}, nil
	}
	defer func() { findDstNodeFunc = oldFind }()

	oldLift := liftCompositeLitFunc
	liftCompositeLitFunc = func(*Injector, dst.Stmt, targetEntry, *ast.File, *dst.File) ([]dst.Stmt, error) {
		return nil, fmt.Errorf("mock lift error")
	}
	defer func() { liftCompositeLitFunc = oldLift }()

	points := []analysis.InjectionPoint{{Stmt: astStmt, Call: astCall, File: astFile}}
	_, err := inj.RewriteFile(dstFile, astFile, points)
	if err == nil || !strings.Contains(err.Error(), "mock lift error") {
		t.Fatalf("expected mock lift error, got %v", err)
	}
}

func TestLogFallback_NeedsLogImport(t *testing.T) {
	astCall := &ast.CallExpr{Fun: ast.NewIdent("fail")}
	astStmt := &ast.ExprStmt{X: astCall}
	astFile := &ast.File{Name: ast.NewIdent("p"), Decls: []ast.Decl{&ast.FuncDecl{Name: ast.NewIdent("f"), Body: &ast.BlockStmt{List: []ast.Stmt{astStmt}}}}}

	pkg := &packages.Package{
		Fset: token.NewFileSet(),
		TypesInfo: &types.Info{
			Defs: map[*ast.Ident]types.Object{},
			Uses: map[*ast.Ident]types.Object{},
			Types: map[ast.Expr]types.TypeAndValue{
				astCall: {Type: types.Universe.Lookup("error").Type()},
			},
		},
	}
	inj := NewInjector(pkg, "", "panic", false)
	inj.NonErrorFallback = "log"
	dstStmt := &dst.ExprStmt{X: &dst.CallExpr{Fun: dst.NewIdent("fail")}}
	dstFile := &dst.File{Decls: []dst.Decl{&dst.FuncDecl{Name: dst.NewIdent("f"), Body: &dst.BlockStmt{List: []dst.Stmt{dstStmt}}}}}

	oldFind := findDstNodeFunc
	defer func() { findDstNodeFunc = oldFind }()
	findDstNodeFunc = func(*token.FileSet, *dst.File, *ast.File, ast.Node) (DstMapResult, error) {
		return DstMapResult{Node: dstStmt}, nil
	}

	applied, err := inj.LogFallback(dstFile, astFile, analysis.InjectionPoint{Stmt: astStmt, Call: astCall, File: astFile})
	if err != nil || !applied {
		t.Fatalf("expected true, nil for LogFallback, got %v, %v", applied, err)
	}
}

func TestLiftControlExpr_Imports(t *testing.T) {
	pkg := &packages.Package{Fset: token.NewFileSet(), Types: types.NewPackage("p", "p"), TypesInfo: &types.Info{Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}}}
	inj := NewInjector(pkg, `fmt.Errorf("err")`, "panic", false)
	astCall := &ast.CallExpr{Fun: ast.NewIdent("fail")}
	astFile := &ast.File{Name: ast.NewIdent("p")}
	dstCall := &dst.CallExpr{Fun: dst.NewIdent("fail")}
	dstFile := &dst.File{}

	entry := targetEntry{
		dstCall: dstCall,
		point:   analysis.InjectionPoint{Call: astCall, File: astFile},
	}
	controlStmt := &dst.IfStmt{Cond: dstCall, Body: &dst.BlockStmt{}}
	stmts, err := inj.liftControlExpr(controlStmt, dstCall, entry, "cond", astFile, dstFile, func(n dst.Node, e dst.Expr) {
		n.(*dst.IfStmt).Cond = e
	})
	if err != nil || len(stmts) != 1 {
		t.Fatalf("expected 1 stmt, got %v, err: %v", stmts, err)
	}
}

func TestLogFallback_MultiStmtAndError(t *testing.T) {
	astCall := &ast.CallExpr{Fun: ast.NewIdent("fail")}
	astStmt := &ast.ExprStmt{X: astCall}
	astFile := &ast.File{Name: ast.NewIdent("p"), Decls: []ast.Decl{&ast.FuncDecl{Name: ast.NewIdent("f"), Body: &ast.BlockStmt{List: []ast.Stmt{astStmt}}}}}
	pkg := &packages.Package{Fset: token.NewFileSet(), TypesInfo: &types.Info{Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}, Types: map[ast.Expr]types.TypeAndValue{astCall: {Type: types.Universe.Lookup("error").Type()}}}}
	inj := NewInjector(pkg, "", "panic", false)
	inj.NonErrorFallback = "log"
	dstStmt := &dst.ExprStmt{X: &dst.CallExpr{Fun: dst.NewIdent("fail")}}
	dstFile := &dst.File{Decls: []dst.Decl{&dst.FuncDecl{Name: dst.NewIdent("f"), Body: &dst.BlockStmt{List: []dst.Stmt{dstStmt}}}}}

	oldFind := findDstNodeFunc
	findDstNodeFunc = func(*token.FileSet, *dst.File, *ast.File, ast.Node) (DstMapResult, error) {
		return DstMapResult{Node: dstStmt}, nil
	}
	defer func() { findDstNodeFunc = oldFind }()

	// Mock resolveErrorVarFunc to return declStmt != nil so len(stmts) > 1
	oldResolve := resolveErrorVarFunc
	resolveErrorVarFunc = func(*Injector, analysis.InjectionPoint, *types.Scope) (string, token.Token, *dst.DeclStmt) {
		return "err", token.ASSIGN, &dst.DeclStmt{Decl: &dst.GenDecl{Tok: token.VAR}}
	}
	defer func() { resolveErrorVarFunc = oldResolve }()

	applied, err := inj.LogFallback(dstFile, astFile, analysis.InjectionPoint{Stmt: astStmt, Call: astCall, File: astFile})
	if err != nil || !applied {
		t.Fatalf("expected true, nil for multi-stmt LogFallback, got %v, %v", applied, err)
	}

	// Error in generateNonErrorFallbackDST (when dstStmt has no call)
	dstStmtNoCall := &dst.EmptyStmt{}
	findDstNodeFunc = func(*token.FileSet, *dst.File, *ast.File, ast.Node) (DstMapResult, error) {
		return DstMapResult{Node: dstStmtNoCall}, nil
	}
	dstFileEmpty := &dst.File{Decls: []dst.Decl{&dst.FuncDecl{Name: dst.NewIdent("f"), Body: &dst.BlockStmt{List: []dst.Stmt{dstStmtNoCall}}}}}
	applied, err = inj.LogFallback(dstFileEmpty, astFile, analysis.InjectionPoint{Stmt: astStmt, Call: astCall, File: astFile})
	if err == nil || applied {
		t.Fatalf("expected error from LogFallback with no call in stmt")
	}
}

func TestTypeAssertAndRecover_ErrorsAndImports(t *testing.T) {
	pkg := &packages.Package{
		Types: types.NewPackage("p", "p"),
		TypesInfo: &types.Info{
			Defs:   make(map[*ast.Ident]types.Object),
			Uses:   make(map[*ast.Ident]types.Object),
			Scopes: make(map[ast.Node]*types.Scope),
		},
		Fset: token.NewFileSet(),
	}
	inj := NewInjector(pkg, `fmt.Errorf("boom")`, "panic", false)
	dstFile := &dst.File{}
	astFile := &ast.File{Name: ast.NewIdent("p")}
	point := analysis.InjectionPoint{File: astFile}
	ta := &dst.TypeAssertExpr{X: dst.NewIdent("i"), Type: dst.NewIdent("string")}

	sigErr := types.NewSignatureType(nil, nil, nil, nil, types.NewTuple(
		types.NewVar(token.NoPos, nil, "", types.Universe.Lookup("error").Type()),
	), false)

	// 1. dstTA == nil in ExprStmt
	res, err := inj.generateTypeAssertRewriteDST(point, &dst.ExprStmt{X: ta}, nil, sigErr, nil, dstFile)
	if err != nil || len(res) != 2 {
		t.Fatalf("expected 2 stmts with dstTA == nil and template imports, got %v, err: %v", res, err)
	}

	// 2. recover rewrite with template imports
	res, err = inj.generateRecoverRewriteDST(point, &dst.ExprStmt{}, &dst.CallExpr{}, sigErr, nil, dstFile)
	if err != nil || len(res) != 1 {
		t.Fatalf("expected 1 stmt with template imports for recover, got %v, err: %v", res, err)
	}

	// 3. RenderTemplateDST error in generateTypeAssertRewriteDST and generateRecoverRewriteDST
	injBadTmpl := NewInjector(pkg, "invalid {{ template", "panic", false)
	_, err = injBadTmpl.generateTypeAssertRewriteDST(point, &dst.ExprStmt{X: ta}, ta, sigErr, nil, dstFile)
	if err == nil {
		t.Fatal("expected RenderTemplateDST error in generateTypeAssertRewriteDST")
	}
	_, err = injBadTmpl.generateRecoverRewriteDST(point, &dst.ExprStmt{}, &dst.CallExpr{}, sigErr, nil, dstFile)
	if err == nil {
		t.Fatal("expected RenderTemplateDST error in generateRecoverRewriteDST")
	}

	// 4. Shadowed error in generateTypeAssertRewriteDST and generateRecoverRewriteDST (lines 966, 1052)
	namedT := types.NewNamed(types.NewTypeName(token.NoPos, nil, "MyType", nil), types.NewStruct(nil, nil), nil)
	sigNamed := types.NewSignatureType(nil, nil, nil, nil, types.NewTuple(
		types.NewVar(token.NoPos, nil, "", namedT),
		types.NewVar(token.NoPos, nil, "", types.Universe.Lookup("error").Type()),
	), false)
	astFileD := &ast.File{
		Package: 1,
		Name:    &ast.Ident{NamePos: 1, Name: "p"},
	}
	blockStmt := &ast.BlockStmt{Lbrace: 5, Rbrace: 100}
	fnDecl := &ast.FuncDecl{
		Name: &ast.Ident{NamePos: 2, Name: "fn"},
		Type: &ast.FuncType{Func: 2, Params: &ast.FieldList{Opening: 3, Closing: 4}},
		Body: blockStmt,
	}
	astFileD.Decls = []ast.Decl{fnDecl}
	pkgD := &packages.Package{
		Fset:      token.NewFileSet(),
		Types:     types.NewPackage("p", "p"),
		TypesInfo: &types.Info{Scopes: make(map[ast.Node]*types.Scope)},
	}
	scopeShadow := types.NewScope(pkgD.Types.Scope(), 5, 101, "shadow")
	scopeShadow.Insert(types.NewVar(6, nil, "MyType", types.Typ[types.Int]))
	pkgD.TypesInfo.Scopes[blockStmt] = scopeShadow
	injD := NewInjector(pkgD, "", "panic", false)
	pointShadow := analysis.InjectionPoint{File: astFileD, Pos: 10}

	_, err = injD.generateTypeAssertRewriteDST(pointShadow, &dst.ExprStmt{X: ta}, ta, sigNamed, nil, dstFile)
	if err == nil {
		t.Fatal("expected shadowing error in generateTypeAssertRewriteDST")
	}
	_, err = injD.generateRecoverRewriteDST(pointShadow, &dst.ExprStmt{}, &dst.CallExpr{}, sigNamed, nil, dstFile)
	if err == nil {
		t.Fatal("expected shadowing error in generateRecoverRewriteDST")
	}
}

func TestRewriteFile_LiftSwitchAndTypeSwitchErrors(t *testing.T) {
	pkg := &packages.Package{Fset: token.NewFileSet(), TypesInfo: &types.Info{Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}}}
	inj := NewInjector(pkg, "", "panic", false)
	inj.TestParam = "t"

	astCall := &ast.CallExpr{Fun: ast.NewIdent("fail")}
	astInit := &ast.ExprStmt{X: astCall}
	astIf := &ast.IfStmt{Init: astInit, Body: &ast.BlockStmt{}}
	astFile := &ast.File{Name: ast.NewIdent("p"), Decls: []ast.Decl{&ast.FuncDecl{Name: ast.NewIdent("f"), Body: &ast.BlockStmt{List: []ast.Stmt{astIf}}}}}

	dstCall := &dst.CallExpr{Fun: dst.NewIdent("fail")}
	dstInit := &dst.ExprStmt{X: dstCall}
	dstIf := &dst.IfStmt{Init: dstInit, Body: &dst.BlockStmt{}}
	dstFile := &dst.File{Decls: []dst.Decl{&dst.FuncDecl{Name: dst.NewIdent("f"), Body: &dst.BlockStmt{List: []dst.Stmt{dstIf, &dst.EmptyStmt{}}}}}}

	oldFind := findDstNodeFunc
	findDstNodeFunc = func(_ *token.FileSet, _ *dst.File, _ *ast.File, targetNode ast.Node) (DstMapResult, error) {
		if targetNode == astIf {
			return DstMapResult{Node: dstIf}, nil
		}
		if targetNode == astCall {
			return DstMapResult{Node: dstCall}, nil
		}
		return DstMapResult{}, nil
	}
	defer func() { findDstNodeFunc = oldFind }()

	oldGen := generateAssignmentDSTFunc
	generateAssignmentDSTFunc = func(*Injector, analysis.InjectionPoint, *dst.CallExpr, string, token.Token) (dst.Stmt, error) {
		return nil, fmt.Errorf("mock gen assign error")
	}
	defer func() { generateAssignmentDSTFunc = oldGen }()

	// 1. tryLiftIf error in RewriteFile (line 171) & line 151 on second statement
	points := []analysis.InjectionPoint{{Stmt: astIf, Call: astCall, File: astFile}}
	_, err := inj.RewriteFile(dstFile, astFile, points)
	if err == nil || !strings.Contains(err.Error(), "mock gen assign error") {
		t.Fatalf("expected mock gen assign error from if lifting, got %v", err)
	}

	// 1b. tryLiftSwitch error in RewriteFile (line 185)
	astSw := &ast.SwitchStmt{Init: astInit, Body: &ast.BlockStmt{}}
	dstSw := &dst.SwitchStmt{Init: dstInit, Body: &dst.BlockStmt{}}
	dstFileSw := &dst.File{Decls: []dst.Decl{&dst.FuncDecl{Name: dst.NewIdent("f"), Body: &dst.BlockStmt{List: []dst.Stmt{dstSw}}}}}
	pointsSw := []analysis.InjectionPoint{{Stmt: astSw, Call: astCall, File: astFile}}
	findDstNodeFunc = func(_ *token.FileSet, _ *dst.File, _ *ast.File, targetNode ast.Node) (DstMapResult, error) {
		if targetNode == astSw {
			return DstMapResult{Node: dstSw}, nil
		}
		if targetNode == astCall {
			return DstMapResult{Node: dstCall}, nil
		}
		return DstMapResult{}, nil
	}
	_, err = inj.RewriteFile(dstFileSw, astFile, pointsSw)
	if err == nil || !strings.Contains(err.Error(), "mock gen assign error") {
		t.Fatalf("expected mock gen assign error from switch lifting, got %v", err)
	}

	// 2. tryLiftTypeSwitch error in RewriteFile (line 185)
	astTs := &ast.TypeSwitchStmt{Assign: &ast.ExprStmt{X: astCall}, Body: &ast.BlockStmt{}}
	dstTs := &dst.TypeSwitchStmt{Assign: &dst.ExprStmt{X: dstCall}, Body: &dst.BlockStmt{}}
	findDstNodeFunc = func(_ *token.FileSet, _ *dst.File, _ *ast.File, targetNode ast.Node) (DstMapResult, error) {
		if targetNode == astTs {
			return DstMapResult{Node: dstTs}, nil
		}
		return DstMapResult{}, nil // dstCall is nil so liftTypeSwitchAssign fails
	}
	astFileTs := &ast.File{Name: ast.NewIdent("p"), Decls: []ast.Decl{&ast.FuncDecl{Name: ast.NewIdent("f"), Body: &ast.BlockStmt{List: []ast.Stmt{astTs}}}}}
	dstFileTs := &dst.File{Decls: []dst.Decl{&dst.FuncDecl{Name: dst.NewIdent("f"), Body: &dst.BlockStmt{List: []dst.Stmt{dstTs}}}}}
	pointsTs := []analysis.InjectionPoint{{Stmt: astTs, Call: astCall, File: astFileTs}}
	_, err = inj.RewriteFile(dstFileTs, astFileTs, pointsTs)
	if err == nil || !strings.Contains(err.Error(), "failed to map call in type switch") {
		t.Fatalf("expected failed to map call in type switch error, got %v", err)
	}

	// 3. standard rewrite error in RewriteFile (line 282)
	astExpr := &ast.ExprStmt{X: astCall}
	dstExpr := &dst.ExprStmt{X: dstCall}
	findDstNodeFunc = func(_ *token.FileSet, _ *dst.File, _ *ast.File, targetNode ast.Node) (DstMapResult, error) {
		if targetNode == astExpr {
			return DstMapResult{Node: dstExpr}, nil
		}
		if targetNode == astCall {
			return DstMapResult{Node: dstCall}, nil
		}
		return DstMapResult{}, nil
	}
	astFileExpr := &ast.File{Name: ast.NewIdent("p"), Decls: []ast.Decl{&ast.FuncDecl{Name: ast.NewIdent("f"), Body: &ast.BlockStmt{List: []ast.Stmt{astExpr}}}}}
	dstFileExpr := &dst.File{Decls: []dst.Decl{&dst.FuncDecl{Name: dst.NewIdent("f"), Body: &dst.BlockStmt{List: []dst.Stmt{dstExpr}}}}}
	pointsExpr := []analysis.InjectionPoint{{Stmt: astExpr, Call: astCall, File: astFileExpr}}
	_, err = inj.RewriteFile(dstFileExpr, astFileExpr, pointsExpr)
	if err == nil || !strings.Contains(err.Error(), "mock gen assign error") {
		t.Fatalf("expected mock gen assign error from standard rewrite, got %v", err)
	}

	// 4. Successful tryLiftTypeSwitch in RewriteFile (lines 202-206)
	generateAssignmentDSTFunc = oldGen
	injSuccess := NewInjector(pkg, "", "panic", false)
	injSuccess.TestParam = "t"
	dstTsGood := &dst.TypeSwitchStmt{Assign: &dst.ExprStmt{X: dstCall}, Body: &dst.BlockStmt{}}
	dstFileGood := &dst.File{Decls: []dst.Decl{&dst.FuncDecl{Name: dst.NewIdent("f"), Body: &dst.BlockStmt{List: []dst.Stmt{dstTsGood}}}}}
	findDstNodeFunc = func(_ *token.FileSet, _ *dst.File, _ *ast.File, targetNode ast.Node) (DstMapResult, error) {
		if targetNode == astTs {
			return DstMapResult{Node: dstTsGood}, nil
		}
		if targetNode == astCall {
			return DstMapResult{Node: dstCall}, nil
		}
		return DstMapResult{}, nil
	}
	appliedGood, errGood := injSuccess.RewriteFile(dstFileGood, astFileTs, pointsTs)
	if errGood != nil || !appliedGood {
		t.Fatalf("expected true, nil for successful type switch lift, got %v, %v", appliedGood, errGood)
	}
}

func TestImportsInLiftCompositeAndGenerateRewrite(t *testing.T) {
	astCall := &ast.CallExpr{Fun: ast.NewIdent("fail")}
	pkg := &packages.Package{
		Fset:  token.NewFileSet(),
		Types: types.NewPackage("p", "p"),
		TypesInfo: &types.Info{
			Defs: make(map[*ast.Ident]types.Object),
			Uses: make(map[*ast.Ident]types.Object),
			Types: map[ast.Expr]types.TypeAndValue{
				astCall: {Type: types.Universe.Lookup("error").Type()},
			},
		},
	}
	inj := NewInjector(pkg, `fmt.Errorf("test")`, "panic", false)
	dstFile := &dst.File{}
	astFile := &ast.File{Name: ast.NewIdent("p")}
	point := analysis.InjectionPoint{File: astFile, Call: astCall}
	call := &dst.CallExpr{Fun: dst.NewIdent("fail")}
	sigErr := types.NewSignatureType(nil, nil, nil, nil, types.NewTuple(
		types.NewVar(token.NoPos, nil, "", types.Universe.Lookup("error").Type()),
	), false)

	// 1. generateRewriteDST with template imports (line 830)
	res, err := inj.generateRewriteDST(point, &dst.ExprStmt{X: call}, call, sigErr, nil, false, false, dstFile)
	if err != nil || len(res) == 0 {
		t.Fatalf("expected stmts with imports from generateRewriteDST, got %v, %v", res, err)
	}

	// 2. liftCompositeLit with template imports (line 421)
	compStmt := &dst.ExprStmt{X: &dst.CompositeLit{Elts: []dst.Expr{call}}}
	entry := targetEntry{dstCall: call, point: point}
	lifts, err := inj.liftCompositeLit(compStmt, entry, astFile, dstFile)
	if err != nil || len(lifts) == 0 {
		t.Fatalf("expected lifts with imports from liftCompositeLit, got %v, %v", lifts, err)
	}
}
