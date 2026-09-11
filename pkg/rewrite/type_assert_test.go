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
