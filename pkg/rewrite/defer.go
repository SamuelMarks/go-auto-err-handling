// Package rewrite injects error handling into AST/DST nodes.
package rewrite

import (
	"fmt"
	"go/ast"
	"go/token"

	"github.com/SamuelMarks/go-auto-err-handling/pkg/astgen"
	"github.com/SamuelMarks/go-auto-err-handling/pkg/refactor"
	"github.com/dave/dst"
	"github.com/dave/dst/dstutil"
	"golang.org/x/tools/go/ast/astutil"
)

// ensureNamedReturnsDST is a test hook for forcing EnsureNamedReturnsDST errors.
var ensureNamedReturnsDST = refactor.EnsureNamedReturnsDST

// RewriteDefers scans the file for defer statements (including inside closures).
// It converts defers that ignore errors into a pattern using errors.Join.
//
// If rewrite forces named returns in the function signature, it also performs normalization
// of return statements to "naked" returns (assignment + return) to ensure consistency and correctness
// with the deferred error masking.
//
// dstFile: The DST file to rewrite.
// astFile: The AST file corresponding to the DST file.
//
// Returns true if changes were applied.
func (i *Injector) RewriteDefers(dstFile *dst.File, astFile *ast.File) (bool, error) {
	if dstFile == nil || astFile == nil {
		return false, fmt.Errorf("files cannot be nil")
	}

	// Phase 1: Scan AST to find candidates.
	astTargets := make(map[*ast.FuncDecl][]*ast.DeferStmt)
	astLitTargets := make(map[*ast.FuncLit][]*ast.DeferStmt)

	type scopeCtx struct {
		decl *ast.FuncDecl
		lit  *ast.FuncLit
	}
	var stack []scopeCtx

	astutil.Apply(astFile, func(c *astutil.Cursor) bool {
		node := c.Node()
		if decl, ok := node.(*ast.FuncDecl); ok {
			stack = append(stack, scopeCtx{decl: decl})
		}
		if lit, ok := node.(*ast.FuncLit); ok {
			stack = append(stack, scopeCtx{lit: lit})
		}
		if deferStmt, ok := node.(*ast.DeferStmt); ok {
			if i.isErrorReturningCall(deferStmt.Call) {
				if len(stack) > 0 {
					current := stack[len(stack)-1]
					if current.decl != nil {
						astTargets[current.decl] = append(astTargets[current.decl], deferStmt)
					} else if current.lit != nil {
						astLitTargets[current.lit] = append(astLitTargets[current.lit], deferStmt)
					}
				}
			}
		}
		return true
	}, func(c *astutil.Cursor) bool {
		node := c.Node()
		if _, ok := node.(*ast.FuncDecl); ok {
			stack = stack[:len(stack)-1]
		}
		if _, ok := node.(*ast.FuncLit); ok {
			stack = stack[:len(stack)-1]
		}
		return true
	})

	applied := false

	// Phase 2: Pre-resolve AST nodes to DST nodes.
	// We MUST do this before any mutation (like adding imports or modifying signatures)
	// because structural mutations can invalidate the index-based mapping FindDstNode relies on.

	type resolvedDecl struct {
		dstDecl   *dst.FuncDecl
		dstDefers []*dst.DeferStmt
	}
	type resolvedLit struct {
		dstLit    *dst.FuncLit
		dstDefers []*dst.DeferStmt
	}

	mappedDecls := make(map[*ast.FuncDecl]resolvedDecl)
	mappedLits := make(map[*ast.FuncLit]resolvedLit)

	// Map FuncDecls
	for astDecl, defers := range astTargets {
		res, err := findDstNodeFunc(i.Fset, dstFile, astFile, astDecl)
		if err != nil {
			return applied, err
		}
		dstDecl, ok := res.Node.(*dst.FuncDecl)
		if !ok {
			continue
		}

		var dstDefers []*dst.DeferStmt
		for _, astDefer := range defers {
			resDefer, err := findDstNodeFunc(i.Fset, dstFile, astFile, astDefer)
			if err != nil {
				continue
			}
			if dstDefer, ok := resDefer.Node.(*dst.DeferStmt); ok {
				dstDefers = append(dstDefers, dstDefer)
			}
		}
		mappedDecls[astDecl] = resolvedDecl{dstDecl, dstDefers}
	}

	// Map FuncLits
	for astLit, defers := range astLitTargets {
		res, err := findDstNodeFunc(i.Fset, dstFile, astFile, astLit)
		if err != nil {
			return applied, err
		}
		dstLit, ok := res.Node.(*dst.FuncLit)
		if !ok {
			continue
		}

		var dstDefers []*dst.DeferStmt
		for _, astDefer := range defers {
			resDefer, err := findDstNodeFunc(i.Fset, dstFile, astFile, astDefer)
			if err != nil {
				continue
			}
			if dstDefer, ok := resDefer.Node.(*dst.DeferStmt); ok {
				dstDefers = append(dstDefers, dstDefer)
			}
		}
		mappedLits[astLit] = resolvedLit{dstLit, dstDefers}
	}

	// Phase 3: Apply optimizations and rewrites using DST pointers.

	// Process FuncDecls
	for _, data := range mappedDecls {
		dstDecl := data.dstDecl
		if len(data.dstDefers) == 0 {
			continue
		}

		changed, err := ensureNamedReturnsDST(dstDecl)
		if err != nil {
			return applied, err
		}
		if changed {
			applied = true
			i.normalizeToNakedReturns(dstDecl.Body, dstDecl.Type.Results)
		}

		errName := i.getErrorReturnNameDST(dstDecl.Type)
		if errName == "" {
			if i.rewriteDstDefersFallback(dstDecl.Body, data.dstDefers, dstFile) {
				applied = true
			}
			continue
		}

		if i.rewriteDstDefersList(dstDecl.Body, data.dstDefers, dstFile, errName) {
			applied = true
		}
	}

	// Process FuncLits
	for _, data := range mappedLits {
		dstLit := data.dstLit
		if len(data.dstDefers) == 0 {
			continue
		}

		// FuncLit doesn't have a Decl wrapper for EnsureNamedReturnsDST which takes *FuncDecl
		// We wrap it temporarily as EnsureNamedReturnsDST only inspects Type field.
		wrapperDecl := &dst.FuncDecl{Type: dstLit.Type}
		changed, err := ensureNamedReturnsDST(wrapperDecl)
		if err != nil {
			return applied, err
		}
		if changed {
			applied = true
			i.normalizeToNakedReturns(dstLit.Body, dstLit.Type.Results)
		}

		errName := i.getErrorReturnNameDST(dstLit.Type)
		if errName == "" {
			if i.rewriteDstDefersFallback(dstLit.Body, data.dstDefers, dstFile) {
				applied = true
			}
			continue
		}

		if i.rewriteDstDefersList(dstLit.Body, data.dstDefers, dstFile, errName) {
			applied = true
		}
	}

	return applied, nil
}

// rewriteDefersInDST is kept for legacy/internal compatibility if used elsewhere,
// but RewriteDefers above is the main entry point.
func (i *Injector) rewriteDefersInDST(body *dst.BlockStmt, astDefers []*ast.DeferStmt, astFile *ast.File, dstFile *dst.File, errName string) bool {
	// Fallback to on-the-fly resolution for legacy calls
	var dstDefers []*dst.DeferStmt
	for _, astDefer := range astDefers {
		res, err := findDstNodeFunc(i.Fset, dstFile, astFile, astDefer)
		if err == nil {
			if dstDefer, ok := res.Node.(*dst.DeferStmt); ok {
				dstDefers = append(dstDefers, dstDefer)
			}
		}
	}
	return i.rewriteDstDefersList(body, dstDefers, dstFile, errName)
}

// rewriteDstDefersList rewrites a list of defer statements in a function body to use errors.Join.
//
// body: The function block statement.
// dstDefers: The defer statements to rewrite.
// dstFile: The DST file receiving imports.
// errName: The error variable name.
//
// Returns true if any statement was modified.
func (i *Injector) rewriteDstDefersList(body *dst.BlockStmt, dstDefers []*dst.DeferStmt, dstFile *dst.File, errName string) bool {
	changed := false
	for _, dstDefer := range dstDefers {
		if dstDefer == nil || dstDefer.Call == nil {
			continue
		}
		if _, isLit := dstDefer.Call.Fun.(*dst.FuncLit); isLit {
			continue
		}
		newDefer := i.generateDeferRewriteDST(dstDefer.Call, errName)
		if replaceDstStmt(body, dstDefer, newDefer) {
			changed = true
		}
	}

	if changed {
		i.addImportDST(dstFile, "errors")
	}

	return changed
}

// normalizeToNakedReturns converts explicit return statements into assignments to named result variables
// followed by a naked return. This ensures style consistency and that deferred modifiers act on the
// intended variables.
func (i *Injector) normalizeToNakedReturns(body *dst.BlockStmt, results *dst.FieldList) {
	if body == nil || results == nil {
		return
	}

	// 1. Collect declared return names
	var names []string
	for _, field := range results.List {
		for _, name := range field.Names {
			names = append(names, name.Name)
		}
	}

	if len(names) == 0 {
		return
	}

	// 2. Scan and rewrite ReturnStmts
	dstutil.Apply(body, func(c *dstutil.Cursor) bool {
		stmt := c.Node()

		// Don't recurse into nested functions
		if _, ok := stmt.(*dst.FuncLit); ok {
			return false
		}

		ret, ok := stmt.(*dst.ReturnStmt)
		if !ok {
			return true
		}

		// Try to normalize explicit returns.
		// If return is already naked (Results == 0), skip.
		if len(ret.Results) == 0 {
			return false
		}

		// Create LHS identifiers for assignment
		var lhs []dst.Expr
		for _, name := range names {
			lhs = append(lhs, dst.NewIdent(name))
		}

		// Create Assignment
		// Note: Supports tuple returns implicitly (e.g. return call()) since AssignStmt does too.
		assign := &dst.AssignStmt{
			Lhs: lhs,
			Tok: token.ASSIGN,
			Rhs: ret.Results,
		}

		// Preserve Comments/Spacing
		assign.Decorations().Before = ret.Decorations().Before
		assign.Decorations().Start = ret.Decorations().Start

		// Create Naked Return
		nakedRet := &dst.ReturnStmt{}
		// If there were extensive comments on the original return logic, they now belong to assign usually.
		nakedRet.Decorations().After = ret.Decorations().After

		c.InsertBefore(assign)
		c.Replace(nakedRet)

		return false
	}, nil)
}

// hasAnonymousReturnsDST checks if a function has unnamed return values.
//
// ft: The DST function type to inspect.
//
// Returns true if any return parameter is unnamed.
func hasAnonymousReturnsDST(ft *dst.FuncType) bool {
	if ft.Results == nil {
		return false
	}
	for _, field := range ft.Results.List {
		if len(field.Names) == 0 {
			return true
		}
	}
	return false
}

// getErrorReturnNameDST retrieves the identifier name of the error return variable.
//
// ft: The DST function type.
//
// Returns the error parameter name, or empty string if not found.
func (i *Injector) getErrorReturnNameDST(ft *dst.FuncType) string {
	if ft.Results == nil {
		return ""
	}
	var lastErrName string
	for _, field := range ft.Results.List {
		if isErrorDstExpr(field.Type) {
			for _, name := range field.Names {
				if name.Name == "err" {
					return "err"
				}
				lastErrName = name.Name
			}
		}
	}
	return lastErrName
}

// isErrorDstExpr checks if a DST expression represents the standard error type.
//
// expr: The DST expression to inspect.
//
// Returns true if expr is an identifier named "error".
func isErrorDstExpr(expr dst.Expr) bool {
	if id, ok := expr.(*dst.Ident); ok {
		return id.Name == "error"
	}
	return false
}

// generateDeferRewriteDST creates a new defer statement that joins errors via errors.Join.
//
// originalCall: The call expression being deferred.
// errName: The error variable name.
//
// Returns the newly constructed defer statement.
func (i *Injector) generateDeferRewriteDST(originalCall *dst.CallExpr, errName string) *dst.DeferStmt {
	callClone := dst.Clone(originalCall).(*dst.CallExpr)

	assign := &dst.AssignStmt{
		Lhs: []dst.Expr{dst.NewIdent(errName)},
		Tok: token.ASSIGN,
		Rhs: []dst.Expr{
			&dst.CallExpr{
				Fun: &dst.SelectorExpr{
					X:   dst.NewIdent("errors"),
					Sel: dst.NewIdent("Join"),
				},
				Args: []dst.Expr{
					dst.NewIdent(errName),
					callClone,
				},
			},
		},
	}

	funcLit := &dst.FuncLit{
		Type: &dst.FuncType{
			Params:  &dst.FieldList{},
			Results: nil,
		},
		Body: &dst.BlockStmt{
			List: []dst.Stmt{assign},
		},
	}

	return &dst.DeferStmt{
		Call: &dst.CallExpr{
			Fun: funcLit,
		},
	}
}

// generateDeferFallbackDST creates a new defer statement wrapping the call in an if err != nil check with logging.
//
// originalCall: The call expression being deferred.
//
// Returns the newly constructed defer statement.
func (i *Injector) generateDeferFallbackDST(originalCall *dst.CallExpr) *dst.DeferStmt {
	callClone := dst.Clone(originalCall).(*dst.CallExpr)
	astgen.ClearDecorations(callClone)

	assign := &dst.AssignStmt{
		Lhs: []dst.Expr{dst.NewIdent("err")},
		Tok: token.DEFINE,
		Rhs: []dst.Expr{callClone},
	}

	cond := &dst.BinaryExpr{
		X:  dst.NewIdent("err"),
		Op: token.NEQ,
		Y:  dst.NewIdent("nil"),
	}

	logCall := &dst.CallExpr{
		Fun: &dst.SelectorExpr{X: dst.NewIdent("log"), Sel: dst.NewIdent("Printf")},
		Args: []dst.Expr{
			&dst.BasicLit{Kind: token.STRING, Value: `"deferred error: %v"`},
			dst.NewIdent("err"),
		},
	}

	ifStmt := &dst.IfStmt{
		Init: assign,
		Cond: cond,
		Body: &dst.BlockStmt{List: []dst.Stmt{&dst.ExprStmt{X: logCall}}},
	}

	funcLit := &dst.FuncLit{
		Type: &dst.FuncType{
			Params:  &dst.FieldList{},
			Results: nil,
		},
		Body: &dst.BlockStmt{
			List: []dst.Stmt{ifStmt},
		},
	}

	return &dst.DeferStmt{
		Call: &dst.CallExpr{
			Fun: funcLit,
		},
	}
}

// rewriteDstDefersFallback rewrites a list of defer statements in a function body that does not return an error,
// wrapping them in an anonymous function that executes and checks the call with logging.
//
// body: The function block statement.
// dstDefers: The defer statements to rewrite.
// dstFile: The destination DST file.
//
// Returns true if any statement was modified.
func (i *Injector) rewriteDstDefersFallback(body *dst.BlockStmt, dstDefers []*dst.DeferStmt, dstFile *dst.File) bool {
	changed := false
	for _, dstDefer := range dstDefers {
		if dstDefer == nil || dstDefer.Call == nil {
			continue
		}
		if _, isLit := dstDefer.Call.Fun.(*dst.FuncLit); isLit {
			continue
		}
		newDefer := i.generateDeferFallbackDST(dstDefer.Call)
		if replaceDstStmt(body, dstDefer, newDefer) {
			changed = true
		}
	}

	if changed {
		i.addImportDST(dstFile, "log")
	}

	return changed
}

// isErrorReturningCall determines whether a call expression returns an error type.
//
// call: The AST call expression to inspect.
//
// Returns true if the call's type implements error or is a tuple ending in error.
func (i *Injector) isErrorReturningCall(call *ast.CallExpr) bool {
	if i.Pkg == nil || i.Pkg.TypesInfo == nil || call == nil {
		return false
	}
	tv, ok := i.Pkg.TypesInfo.Types[call]
	if !ok {
		return false
	}
	if i.isErrorType(tv.Type) {
		return true
	}
	return false
}
