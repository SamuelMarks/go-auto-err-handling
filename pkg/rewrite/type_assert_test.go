package rewrite

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"testing"

	"github.com/SamuelMarks/go-auto-err-handling/pkg/analysis"
	"github.com/dave/dst"
	"github.com/dave/dst/decorator"
	"golang.org/x/tools/go/packages"
)

// TestTypeAssert_RemediateReturnAndDecl verifies rewriting of type assertions in ReturnStmt and DeclStmt.
func TestTypeAssert_RemediateReturnAndDecl(t *testing.T) {
	src := `package main

func getStr(i interface{}) string {
	return i.(string)
}

func declStr(i interface{}) {
	var s = i.(string)
	_ = s
}
`
	fset := token.NewFileSet()
	astFile, err := parser.ParseFile(fset, "main.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}

	dec := decorator.NewDecorator(fset)
	dstFile, err := dec.DecorateFile(astFile)
	if err != nil {
		t.Fatal(err)
	}

	inj := &Injector{
		Pkg: &packages.Package{
			Fset:      fset,
			TypesInfo: &types.Info{Scopes: make(map[ast.Node]*types.Scope)},
		},
	}

	// 1. Test ReturnStmt type assertion remediation
	var fnGet, fnDecl *dst.FuncDecl
	for _, d := range dstFile.Decls {
		if fn, ok := d.(*dst.FuncDecl); ok {
			switch fn.Name.Name {
			case "getStr":
				fnGet = fn
			case "declStr":
				fnDecl = fn
			}
		}
	}
	if fnGet == nil || fnDecl == nil {
		t.Fatal("expected getStr and declStr declarations")
	}

	retStmt := fnGet.Body.List[0].(*dst.ReturnStmt)
	taExpr := retStmt.Results[0].(*dst.TypeAssertExpr)

	ptReturn := analysis.InjectionPoint{
		File:       astFile,
		Pos:        astFile.Decls[0].Pos(),
		TypeAssert: &ast.TypeAssertExpr{},
		Kind:       analysis.KindTypeAssert,
	}

	stmtsRet, err := inj.generateTypeAssertRewriteDST(ptReturn, retStmt, taExpr, nil, nil, dstFile)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(stmtsRet) != 3 {
		t.Fatalf("expected 3 statements (assign, if-check, return), got %d", len(stmtsRet))
	}

	// 2. Test DeclStmt type assertion remediation
	declStmt := fnDecl.Body.List[0].(*dst.DeclStmt)
	vSpec := declStmt.Decl.(*dst.GenDecl).Specs[0].(*dst.ValueSpec)
	taDecl := vSpec.Values[0].(*dst.TypeAssertExpr)

	ptDecl := analysis.InjectionPoint{
		File: astFile,
		Pos:  astFile.Decls[1].Pos(),
		Kind: analysis.KindTypeAssert,
	}

	stmtsDecl, err := inj.generateTypeAssertRewriteDST(ptDecl, declStmt, taDecl, nil, nil, dstFile)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(stmtsDecl) != 2 {
		t.Fatalf("expected 2 statements (assign, if-check), got %d", len(stmtsDecl))
	}
}

// TestTypeAssert_RemediateCallArg verifies rewriting of type assertion passed as function argument.
func TestTypeAssert_RemediateCallArg(t *testing.T) {
	src := `package main

func callMe(prefix string, s string) {}

func run(i interface{}) {
	callMe("prefix", i.(string))
}
`
	fset := token.NewFileSet()
	astFile, err := parser.ParseFile(fset, "main.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}

	dec := decorator.NewDecorator(fset)
	dstFile, err := dec.DecorateFile(astFile)
	if err != nil {
		t.Fatal(err)
	}

	inj := &Injector{
		Pkg: &packages.Package{
			Fset:      fset,
			TypesInfo: &types.Info{Scopes: make(map[ast.Node]*types.Scope)},
		},
	}

	var fnRun *dst.FuncDecl
	for _, d := range dstFile.Decls {
		if fn, ok := d.(*dst.FuncDecl); ok && fn.Name.Name == "run" {
			fnRun = fn
			break
		}
	}
	if fnRun == nil {
		t.Fatal("expected run func")
	}

	exprStmt := fnRun.Body.List[0].(*dst.ExprStmt)
	callExpr := exprStmt.X.(*dst.CallExpr)
	taArg := callExpr.Args[1].(*dst.TypeAssertExpr)

	ptArg := analysis.InjectionPoint{
		File: astFile,
		Pos:  astFile.Decls[1].Pos(),
		Kind: analysis.KindTypeAssert,
	}

	stmts, err := inj.generateTypeAssertRewriteDST(ptArg, exprStmt, taArg, nil, nil, dstFile)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(stmts) != 3 {
		t.Fatalf("expected 3 statements (assign, check, call), got %d", len(stmts))
	}

	// Also directly test replaceDSTExpr with multi-result return
	retStmt := &dst.ReturnStmt{
		Results: []dst.Expr{
			dst.NewIdent("first"),
			taArg,
		},
	}
	replaceDSTExpr(retStmt, taArg, dst.NewIdent("replaced"))
	if id, ok := retStmt.Results[1].(*dst.Ident); !ok || id.Name != "replaced" {
		t.Errorf("expected replaced ident in return results")
	}

	// Non-matching calls and returns to test full loop continuation
	nonMatchingCall := &dst.CallExpr{Fun: dst.NewIdent("f"), Args: []dst.Expr{dst.NewIdent("only")}}
	replaceDSTExpr(nonMatchingCall, taArg, dst.NewIdent("noop"))
	nonMatchingRet := &dst.ReturnStmt{Results: []dst.Expr{dst.NewIdent("only")}}
	replaceDSTExpr(nonMatchingRet, taArg, dst.NewIdent("noop"))

	// isTargetAssert nil checks
	if isTargetAssert(nil, nil) || isTargetAssert(nil, taArg) || isTargetAssert(taArg, nil) {
		t.Error("expected false when either argument is nil")
	}
}

// TestTypeAssert_MultiVariableAssign verifies rewriting of multi-variable assignments containing type assertions.
func TestTypeAssert_MultiVariableAssign(t *testing.T) {
	src := `package main

func run(a, b interface{}) {
	x, y := a.(int), b.(string)
	_, _ = x, y
}
`
	fset := token.NewFileSet()
	astFile, err := parser.ParseFile(fset, "main.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}

	dec := decorator.NewDecorator(fset)
	dstFile, err := dec.DecorateFile(astFile)
	if err != nil {
		t.Fatal(err)
	}

	inj := &Injector{
		Pkg: &packages.Package{
			Fset:      fset,
			TypesInfo: &types.Info{Scopes: make(map[ast.Node]*types.Scope)},
		},
	}

	fnRun := dstFile.Decls[0].(*dst.FuncDecl)
	assignStmt := fnRun.Body.List[0].(*dst.AssignStmt)
	taA := assignStmt.Rhs[0].(*dst.TypeAssertExpr)

	ptA := analysis.InjectionPoint{
		File: astFile,
		Pos:  astFile.Decls[0].Pos(),
		Kind: analysis.KindTypeAssert,
	}

	stmts, err := inj.generateTypeAssertRewriteDST(ptA, assignStmt, taA, nil, nil, dstFile)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Should produce:
	// 1. x, ok := a.(int)
	// 2. if !ok { log.Printf(...) }
	// 3. y := b.(string) (remaining assignment)
	if len(stmts) != 3 {
		t.Fatalf("expected 3 statements (assign, if-check, remaining assign), got %d", len(stmts))
	}

	// Verify the extracted assign statement
	extractedAssign := stmts[0].(*dst.AssignStmt)
	if len(extractedAssign.Lhs) != 2 || extractedAssign.Lhs[0].(*dst.Ident).Name != "x" {
		t.Errorf("expected LHS [x, ok], got %v", extractedAssign.Lhs)
	}

	// Verify the remaining assign statement
	remAssign := stmts[2].(*dst.AssignStmt)
	if len(remAssign.Lhs) != 1 || remAssign.Lhs[0].(*dst.Ident).Name != "y" {
		t.Errorf("expected remaining LHS [y], got %v", remAssign.Lhs)
	}

	// Test fallback when dstTA does not match any RHS expression (targetIdx == -1 -> 0)
	stmtsFallback, err := inj.generateTypeAssertRewriteDST(ptA, assignStmt, nil, nil, nil, dstFile)
	if err != nil {
		t.Fatalf("unexpected error with nil dstTA: %v", err)
	}
	if len(stmtsFallback) != 3 {
		t.Fatalf("expected 3 statements for fallback, got %d", len(stmtsFallback))
	}
}

// TestTypeAssert_IfAndSwitchStmt verifies rewriting of type assertions inside if and switch statements.
func TestTypeAssert_IfAndSwitchStmt(t *testing.T) {
	src := `package main

func run(i interface{}) {
	if i.(string) == "test" {}
	switch i.(string) {
	case "test":
	}
}
`
	fset := token.NewFileSet()
	astFile, err := parser.ParseFile(fset, "main.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}

	dec := decorator.NewDecorator(fset)
	dstFile, err := dec.DecorateFile(astFile)
	if err != nil {
		t.Fatal(err)
	}

	inj := &Injector{
		Pkg: &packages.Package{
			Fset:      fset,
			TypesInfo: &types.Info{Scopes: make(map[ast.Node]*types.Scope)},
		},
	}

	fnRun := dstFile.Decls[0].(*dst.FuncDecl)

	// 1. If statement
	ifStmt := fnRun.Body.List[0].(*dst.IfStmt)
	binExpr := ifStmt.Cond.(*dst.BinaryExpr)
	taIf := binExpr.X.(*dst.TypeAssertExpr)

	ptIf := analysis.InjectionPoint{
		File: astFile,
		Pos:  astFile.Decls[0].Pos(),
		Kind: analysis.KindTypeAssert,
	}

	stmtsIf, err := inj.generateTypeAssertRewriteDST(ptIf, ifStmt, taIf, nil, nil, dstFile)
	if err != nil {
		t.Fatalf("unexpected error for IfStmt: %v", err)
	}
	if len(stmtsIf) != 3 {
		t.Fatalf("expected 3 statements for IfStmt rewrite (assign, check, trailing if), got %d", len(stmtsIf))
	}

	// 2. Switch statement
	switchStmt := fnRun.Body.List[1].(*dst.SwitchStmt)
	taSwitch := switchStmt.Tag.(*dst.TypeAssertExpr)

	ptSwitch := analysis.InjectionPoint{
		File: astFile,
		Pos:  astFile.Decls[0].Pos(),
		Kind: analysis.KindTypeAssert,
	}

	stmtsSwitch, err := inj.generateTypeAssertRewriteDST(ptSwitch, switchStmt, taSwitch, nil, nil, dstFile)
	if err != nil {
		t.Fatalf("unexpected error for SwitchStmt: %v", err)
	}
	if len(stmtsSwitch) != 3 {
		t.Fatalf("expected 3 statements for SwitchStmt rewrite (assign, check, trailing switch), got %d", len(stmtsSwitch))
	}

	// Also directly test replaceDSTExpr with IfStmt, BinaryExpr, SwitchStmt, and AssignStmt
	testIf := &dst.IfStmt{Cond: taIf}
	replaceDSTExpr(testIf, taIf, dst.NewIdent("val"))
	if id, ok := testIf.Cond.(*dst.Ident); !ok || id.Name != "val" {
		t.Errorf("expected replaced ident in IfStmt cond")
	}

	testBin := &dst.BinaryExpr{X: taIf, Y: taIf}
	replaceDSTExpr(testBin, taIf, dst.NewIdent("val"))
	if id, ok := testBin.X.(*dst.Ident); !ok || id.Name != "val" {
		t.Errorf("expected replaced ident in BinaryExpr X")
	}
	if id, ok := testBin.Y.(*dst.Ident); !ok || id.Name != "val" {
		t.Errorf("expected replaced ident in BinaryExpr Y")
	}

	testSwitch := &dst.SwitchStmt{Tag: taIf}
	replaceDSTExpr(testSwitch, taIf, dst.NewIdent("val"))
	if id, ok := testSwitch.Tag.(*dst.Ident); !ok || id.Name != "val" {
		t.Errorf("expected replaced ident in SwitchStmt tag")
	}

	testAssign := &dst.AssignStmt{Rhs: []dst.Expr{taIf}}
	replaceDSTExpr(testAssign, taIf, dst.NewIdent("val"))
	if id, ok := testAssign.Rhs[0].(*dst.Ident); !ok || id.Name != "val" {
		t.Errorf("expected replaced ident in AssignStmt rhs")
	}
}

// TestRecover_BlankAssignment verifies rewriting of recover in blank assignments.
func TestRecover_BlankAssignment(t *testing.T) {
	src := `package main

func run() {
	_ = recover()
}
`
	fset := token.NewFileSet()
	astFile, err := parser.ParseFile(fset, "main.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}

	dec := decorator.NewDecorator(fset)
	dstFile, err := dec.DecorateFile(astFile)
	if err != nil {
		t.Fatal(err)
	}

	inj := &Injector{
		Pkg: &packages.Package{
			Fset:      fset,
			TypesInfo: &types.Info{Scopes: make(map[ast.Node]*types.Scope)},
		},
	}

	fnRun := dstFile.Decls[0].(*dst.FuncDecl)
	assignStmt := fnRun.Body.List[0].(*dst.AssignStmt)
	callExpr := assignStmt.Rhs[0].(*dst.CallExpr)

	ptRecover := analysis.InjectionPoint{
		File: astFile,
		Pos:  astFile.Decls[0].Pos(),
		Kind: analysis.KindRecover,
	}

	stmts, err := inj.generateRecoverRewriteDST(ptRecover, assignStmt, callExpr, nil, nil, dstFile)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(stmts) != 1 {
		t.Fatalf("expected 1 statement (if r := recover(); r != nil), got %d", len(stmts))
	}

	ifStmt, ok := stmts[0].(*dst.IfStmt)
	if !ok {
		t.Fatalf("expected IfStmt, got %T", stmts[0])
	}
	if ifStmt.Init == nil {
		t.Errorf("expected non-nil Init in recover IfStmt")
	}
}
