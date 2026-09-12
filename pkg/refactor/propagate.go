package refactor

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"reflect"
	"strings"

	"github.com/SamuelMarks/go-auto-err-handling/pkg/analysis"
	"github.com/SamuelMarks/go-auto-err-handling/pkg/astgen"
	"github.com/SamuelMarks/go-auto-err-handling/pkg/filter"
	"github.com/dave/dst"
	"golang.org/x/tools/go/ast/astutil"
	"golang.org/x/tools/go/packages"
)

// MainHandlerStrategy defines how errors should be handled in entry points like main or init.
type MainHandlerStrategy string

const (
	// HandlerLogFatal uses log.Fatal(err).
	HandlerLogFatal MainHandlerStrategy = "log-fatal"
	// HandlerOsExit uses fmt.Println(err) followed by os.Exit(1).
	HandlerOsExit MainHandlerStrategy = "os-exit"
	// HandlerPanic uses panic(err).
	HandlerPanic MainHandlerStrategy = "panic"
)

// DstProvider abstracts the management of DST files.
type DstProvider interface {
	// Get retrieves the DST file corresponding to the given AST file.
	// pkg: The package containing the file.
	// file: The AST file map key.
	Get(pkg *packages.Package, file *ast.File) (*dst.File, error)

	// MarkModified marks a file as modified to ensure it is saved back to disk.
	// file: The AST file associated with the modified DST.
	MarkModified(file *ast.File)
}

var (
	addErrorToSignatureDSTFn = AddErrorToSignatureDST
	patchSignatureFn         = PatchSignature
	patchVarTypeFn           = PatchVarType
	ensureNamedReturnsDSTFn  = EnsureNamedReturnsDST
	determineTraversalStepFn = determineTraversalStep
)

// PropagateCallers updates all call sites (and value assignments) of a modified object.
//
// pkgs: The list of loaded packages to search for usages.
// provider: The provider for retrieving DST files.
// initialTarget: The object (function or variable) whose signature changed.
// strategy: The strategy to use for terminal functions (e.g. main) if encountered.
//
// Returns the number of call sites updated.
func PropagateCallers(pkgs []*packages.Package, provider DstProvider, initialTarget types.Object, strategy string) (int, error) {
	if initialTarget == nil {
		return 0, fmt.Errorf("target object is nil")
	}

	queue := []types.Object{initialTarget}
	visited := make(map[types.Object]bool)
	visited[initialTarget] = true

	totalUpdates := 0

	for len(queue) > 0 {
		target := queue[0]
		queue = queue[1:]

		for _, pkg := range pkgs {
			var uses []*ast.Ident
			for id, obj := range pkg.TypesInfo.Uses {
				if obj == target {
					uses = append(uses, id)
				}
			}

			for _, id := range uses {
				file := findFile(pkg, id.Pos())
				if file == nil {
					continue
				}

				dstFile, err := provider.Get(pkg, file)
				if err != nil {
					return totalUpdates, fmt.Errorf("failed to get DST: %w", err)
				}

				path, _ := astutil.PathEnclosingInterval(file, id.Pos(), id.Pos())
				isCall := false
				var callExpr *ast.CallExpr

				for _, node := range path {
					if c, ok := node.(*ast.CallExpr); ok {
						if isIdentFunctionInCall(c, id) {
							isCall = true
							callExpr = c
							break
						}
					}
				}

				var nextObj types.Object
				var updated int
				var procErr error

				if isCall {
					updated, nextObj, procErr = processCallSiteDST(pkg, file, dstFile, id, target, strategy)
					// Manually patch Types Info for call if updated so subsequent checks on this call see the tuple return
					if updated > 0 && callExpr != nil {
						if sig := getSignature(target); sig != nil {
							pkg.TypesInfo.Types[callExpr] = types.TypeAndValue{Type: sig, Value: nil}
						}
					}
				} else {
					updated, nextObj, procErr = processVarPropagationDST(pkg, provider, file, dstFile, id, target)
				}

				if procErr != nil {
					return totalUpdates, fmt.Errorf("failed to process propagation at %s: %w", pkg.Fset.Position(id.Pos()), procErr)
				}

				if updated > 0 {
					totalUpdates++
					provider.MarkModified(file)
				}

				if nextObj != nil {
					if !visited[nextObj] {
						visited[nextObj] = true
						queue = append(queue, nextObj)
					}
				}
			}
		}
	}
	return totalUpdates, nil
}

// processVarPropagationDST propagates updated return signatures to variable assignments.
//
// pkg: The package containing the AST file.
// provider: The DST file provider.
// astFile: The AST file being processed.
// dstFile: The corresponding DST file.
// id: The identifier at the assignment site.
// target: The target object being updated.
//
// Returns the count of changes, any newly defined object, and any error.
func processVarPropagationDST(pkg *packages.Package, provider DstProvider, astFile *ast.File, dstFile *dst.File, id *ast.Ident, target types.Object) (int, types.Object, error) {
	path, _ := astutil.PathEnclosingInterval(astFile, id.Pos(), id.Pos())
	var definedVar types.Object
	var definingIdent *ast.Ident
	var explicitTypeNode ast.Node

	// Check if this use maps to an assignment/definition of another variable
	// e.g. "var f = target" (ValueSpec) or "f := target" (AssignStmt)
	for _, node := range path {
		if vs, ok := node.(*ast.ValueSpec); ok {
			for i, val := range vs.Values {
				if containsNode(val, id) {
					if i < len(vs.Names) {
						if def := pkg.TypesInfo.ObjectOf(vs.Names[i]); def != nil {
							definedVar = def
							definingIdent = vs.Names[i]
							if vs.Type != nil {
								explicitTypeNode = vs.Type
							}
						}
					}
				}
			}
			break
		}
		if as, ok := node.(*ast.AssignStmt); ok {
			for i, rhs := range as.Rhs {
				if containsNode(rhs, id) {
					if i < len(as.Lhs) {
						// Need to handle if LHS is Ident
						if lhsId, ok := as.Lhs[i].(*ast.Ident); ok {
							if def := pkg.TypesInfo.ObjectOf(lhsId); def != nil {
								definedVar = def
								definingIdent = lhsId
							}
						}
					}
				}
			}
			break
		}
	}

	if definedVar == nil {
		return 0, nil, nil
	}

	targetSig := getSignature(target)
	if targetSig == nil {
		return 0, nil, fmt.Errorf("could not resolve signature for propagated target")
	}

	// 1. Rewrite explicit type if present.
	// This requires mapping to the *definition* file, which might be different from the *assignment* file.
	defFile := findFile(pkg, definedVar.Pos())
	if defFile != nil {
		// Get DST for definition file
		defDstFile, err := provider.Get(pkg, defFile)
		if err != nil {
			return 0, nil, err
		}

		// Locate type node within definition file if we identified it via ValueSpec
		// Note: explicitlyTypeNode collected above is from the *current* path traversal.
		// If definition is in current file (likely for ValueSpec/ShortAssign usage), we can use it.
		// If used in AssignStmt (=) where declared elsewhere, explicitTypeNode is nil here.
		if explicitTypeNode != nil && defFile == astFile {
			// Local modification
			dstTypeNode, _, err := mapAstToDst(astFile, dstFile, explicitTypeNode)
			if err == nil {
				if dstFuncType, ok := dstTypeNode.(*dst.FuncType); ok {
					if !hasTrailingErrorReturnDST(dstFuncType) {
						if AddErrorToFuncTypeDST(dstFuncType) {
							provider.MarkModified(defFile)
						}
					}
				}
			}
		} else if defFile != astFile {
			// Variable defined elsewhere (e.g. 'var f func()' in other file).
			// We need to look up the definition AST node.
			defIdent := findIdentForObj(defFile, definedVar)
			if defIdent != nil {
				// Find Decl
				declPath, _ := astutil.PathEnclosingInterval(defFile, defIdent.Pos(), defIdent.Pos())
				for _, n := range declPath {
					if vs, ok := n.(*ast.ValueSpec); ok && vs.Type != nil {
						// Map to proper DST
						dstTypeNode, _, err := mapAstToDst(defFile, defDstFile, vs.Type)
						if err == nil {
							if dstFuncType, ok := dstTypeNode.(*dst.FuncType); ok {
								if !hasTrailingErrorReturnDST(dstFuncType) {
									if AddErrorToFuncTypeDST(dstFuncType) {
										provider.MarkModified(defFile)
									}
								}
							}
						}
						break
					}
				}
			}
		}
	}

	// 2. Patch type object in go/types
	// Only if the current type differs from target type
	varSig := getSignature(definedVar)
	if !signaturesEquivalent(varSig, targetSig) {
		var newObj types.Object
		// Prefer updating the definition ident if it lives in a different file.
		if defFile != nil && defFile != astFile {
			if varIdent := findIdentForObj(defFile, definedVar); varIdent != nil {
				var err error
				newObj, err = patchVarTypeFn(pkg.TypesInfo, varIdent, targetSig)
				if err != nil {
					return 0, nil, err
				}
			}
		}
		if newObj == nil && definingIdent != nil {
			var err error
			newObj, err = patchVarTypeFn(pkg.TypesInfo, definingIdent, targetSig)
			if err != nil {
				return 0, nil, err
			}
		}
		if newObj != nil {
			return 1, newObj, nil
		}
	}

	return 0, nil, nil
}

// containsNode checks recursively whether an AST subtree contains the target node.
//
// root: The root AST node of the subtree.
// target: The node to search for.
//
// Returns true if target is within root.
func containsNode(root, target ast.Node) bool {
	found := false
	ast.Inspect(root, func(n ast.Node) bool {
		if n == target {
			found = true
			return false
		}
		return true
	})
	return found
}

// hasTrailingErrorReturnDST checks whether a DST function type has an error as its last return value.
//
// fn: The DST function type to inspect.
//
// Returns true if the trailing result is error.
func hasTrailingErrorReturnDST(fn *dst.FuncType) bool {
	if fn.Results == nil || len(fn.Results.List) == 0 {
		return false
	}
	lastField := fn.Results.List[len(fn.Results.List)-1]
	if id, ok := lastField.Type.(*dst.Ident); ok {
		return id.Name == "error"
	}
	return false
}

// processCallSiteDST rewrites a specific call site in DST to handle newly propagated error returns.
//
// pkg: The package containing the AST file.
// astFile: The AST file containing the call.
// dstFile: The corresponding DST file.
// id: The identifier representing the call target.
// target: The target function object being called.
// strategy: The main handler error strategy.
//
// Returns the number of applied changes, any next target function needing signature updates, and any error.
func processCallSiteDST(pkg *packages.Package, astFile *ast.File, dstFile *dst.File, id *ast.Ident, target types.Object, strategy string) (int, *types.Func, error) {
	if astFile == nil || dstFile == nil || id == nil {
		return 0, nil, fmt.Errorf("nil args")
	}

	path, _ := astutil.PathEnclosingInterval(astFile, id.Pos(), id.Pos())
	var call *ast.CallExpr
	var enclosingStmt ast.Stmt

	for i, node := range path {
		if c, ok := node.(*ast.CallExpr); ok && call == nil {
			if isIdentFunctionInCall(c, id) {
				call = c
			}
		}
		if stmt, ok := node.(ast.Stmt); ok && call != nil {
			if i+1 < len(path) {
				switch path[i+1].(type) {
				case *ast.IfStmt, *ast.SwitchStmt, *ast.TypeSwitchStmt:
					// These compound statements are handled specially.
					// Skip the inner init/assign statement so the compound statement becomes the enclosingStmt.
					continue
				}
			}
			enclosingStmt = stmt
			break
		}
	}

	if call == nil || enclosingStmt == nil {
		return 0, nil, nil
	}

	dstStmt, dstParent, err := mapAstToDst(astFile, dstFile, enclosingStmt)
	if err != nil {
		return 0, nil, fmt.Errorf("failed to map stmt: %w", err)
	}

	// Also map the call, needed for precise replacement in complex statements (e.g. if/switch)
	dstCallNode, _, mapErr := mapAstToDst(astFile, dstFile, call)
	var dstCall *dst.CallExpr
	if mapErr == nil {
		if c, ok := dstCallNode.(*dst.CallExpr); ok {
			dstCall = c
		}
	}

	sig, funcObj, decl := findEnclosingFuncDetails(path, pkg.TypesInfo)
	isTerminal := false
	testParam := ""

	if funcObj != nil {
		isTerminal = IsEntryPoint(funcObj)
	}

	if !isTerminal && decl != nil {
		if filter.IsTestHandler(decl) {
			testParam = filter.GetTestingParamName(decl)
		} else if isHelper, param := filter.IsTestHelper(decl); isHelper {
			testParam = param
		}
		if testParam != "" {
			isTerminal = true
		}
	}

	var nextTarget *types.Func
	var dstDecl *dst.FuncDecl

	// if this function isn't terminal and returns void, update its signature
	if decl != nil {
		res, _, declMapErr := mapAstToDst(astFile, dstFile, decl)
		if declMapErr == nil {
			if f, ok := res.(*dst.FuncDecl); ok {
				dstDecl = f
			}
		}
	}

	if !isTerminal && decl != nil && funcObj != nil {
		canReturn := canReturnError(sig)
		if !canReturn {
			if dstDecl != nil {
				changed, err := addErrorToSignatureDSTFn(dstDecl)
				if err != nil {
					return 0, nil, err
				}
				if changed {
					// Update AST signature object
					if err := patchSignatureFn(pkg.TypesInfo, decl, pkg.Types); err != nil {
						return 0, nil, err
					}
					// Update local context
					obj := pkg.TypesInfo.ObjectOf(decl.Name)
					if fn, ok := obj.(*types.Func); ok {
						funcObj = fn
						sig = fn.Type().(*types.Signature)
						nextTarget = fn
					}
				}
			}
		}
	}

	targetSig := getSignature(target)
	context := rewriteContext{
		dstFile:        dstFile,
		stmt:           dstStmt,
		parent:         dstParent,
		call:           dstCall,
		enclosingSig:   sig,
		enclosingFnDst: dstDecl,
		isTerminal:     isTerminal,
		strategy:       MainHandlerStrategy(strategy),
		testParam:      testParam,
		targetSig:      targetSig,
		scope:          getScope(pkg, enclosingStmt),
		pos:            enclosingStmt.Pos(),
	}

	if err := refactorCallSiteDST(context); err != nil {
		return 0, nil, err
	}

	return 1, nextTarget, nil
}

// HandleEntryPoint handles errors in entry points like main() or init().
// It injects a terminal handler (log.Fatal/panic/os.Exit) instead of returning the error.
//
// pkg: The package info.
// dstFile: The DST file.
// call: The AST call expression (used to locate the call DST node via mapping).
// stmt: The AST statement enclosing the call.
// strategy: The terminal handling strategy ("log-fatal", "panic", "os-exit").
func HandleEntryPoint(pkg *packages.Package, dstFile *dst.File, call *ast.CallExpr, stmt ast.Stmt, strategy string) error {
	astFile := findFile(pkg, stmt.Pos())
	if astFile == nil {
		return fmt.Errorf("could not locate AST file")
	}

	dstStmt, dstParent, err := mapAstToDst(astFile, dstFile, stmt)
	if err != nil {
		return fmt.Errorf("failed to map statement to DST: %w", err)
	}

	dstCallNode, _, err := mapAstToDst(astFile, dstFile, call)
	if err != nil {
		return fmt.Errorf("failed to map call to DST: %w", err)
	}
	var dstCall *dst.CallExpr
	if c, ok := dstCallNode.(*dst.CallExpr); ok {
		dstCall = c
	}

	ctx := rewriteContext{
		dstFile:    dstFile,
		stmt:       dstStmt,
		parent:     dstParent,
		call:       dstCall,
		isTerminal: true,
		strategy:   MainHandlerStrategy(strategy),
		scope:      getScope(pkg, stmt),
		pos:        stmt.Pos(),
	}

	return refactorCallSiteDST(ctx)
}

// HandleTestError handles errors within testing functions (TestXxx).
// It injects `t.Fatal(err)` calls.
//
// pkg: The package info.
// dstFile: The DST file.
// call: The AST call expression.
// stmt: The AST statement enclosing the call.
// testParamName: The name of the testing parameter (e.g., "t", "b").
func HandleTestError(pkg *packages.Package, dstFile *dst.File, call *ast.CallExpr, stmt ast.Stmt, testParamName string) error {
	astFile := findFile(pkg, stmt.Pos())
	if astFile == nil {
		return fmt.Errorf("could not locate AST file")
	}

	dstStmt, dstParent, err := mapAstToDst(astFile, dstFile, stmt)
	if err != nil {
		return fmt.Errorf("failed to map statement to DST: %w", err)
	}

	dstCallNode, _, err := mapAstToDst(astFile, dstFile, call)
	if err != nil {
		return fmt.Errorf("failed to map call to DST: %w", err)
	}
	var dstCall *dst.CallExpr
	if c, ok := dstCallNode.(*dst.CallExpr); ok {
		dstCall = c
	}

	var callType types.Type
	if pkg != nil && pkg.TypesInfo != nil && call != nil {
		if tv, ok := pkg.TypesInfo.Types[call]; ok {
			callType = tv.Type
		}
	}

	ctx := rewriteContext{
		dstFile:    dstFile,
		stmt:       dstStmt,
		parent:     dstParent,
		call:       dstCall,
		isTerminal: true,
		testParam:  testParamName,
		scope:      getScope(pkg, stmt),
		pos:        stmt.Pos(),
		callType:   callType,
	}

	return refactorCallSiteDST(ctx)
}

// rewriteContext bundles AST/DST context for call site error handling rewriting.
type rewriteContext struct {
	dstFile        *dst.File
	stmt           dst.Node
	parent         dst.Node
	call           dst.Expr
	enclosingSig   *types.Signature
	enclosingFnDst *dst.FuncDecl
	isTerminal     bool
	strategy       MainHandlerStrategy
	testParam      string
	targetSig      *types.Signature
	scope          *types.Scope
	pos            token.Pos
	callType       types.Type
}

// enclosing returns the enclosing signature from the rewrite context.
func (r *rewriteContext) enclosing() *types.Signature { return r.enclosingSig }

// refactorCallSiteDST transforms an AST/DST call site statement to check errors according to the statement type.
//
// ctx: The statement rewrite context.
//
// Returns any error during refactoring.
func refactorCallSiteDST(ctx rewriteContext) error {
	stmt := ctx.stmt.(dst.Stmt)

	switch s := stmt.(type) {
	case *dst.ExprStmt:
		call := s.X
		if ctx.call != nil {
			call = ctx.call
		}

		// PASSTHROUGH OPTIMIZATION
		isTail := false
		if block, ok := ctx.parent.(*dst.BlockStmt); ok {
			for i, st := range block.List {
				if st == stmt {
					if i == len(block.List)-1 {
						isTail = true
					}
					break
				}
			}
		}

		if isTail && !ctx.isTerminal && ctx.enclosingSig != nil && ctx.targetSig != nil {
			if types.Identical(ctx.enclosingSig.Results(), ctx.targetSig.Results()) {
				ret := &dst.ReturnStmt{
					Results: []dst.Expr{dst.Clone(call).(dst.Expr)},
				}
				replaceInParent(ctx.parent, stmt, ret)
				return nil
			}
		}

		block := generateCheckBlock(call, ctx)
		replaceInParent(ctx.parent, stmt, block)

	case *dst.AssignStmt:
		s.Lhs = append(s.Lhs, dst.NewIdent("err"))
		check := generateBasicCheck(ctx)
		insertAfterInParent(ctx.parent, stmt, check)

	case *dst.GoStmt:
		return refactorGoStmt(ctx, s)

	case *dst.DeferStmt:
		return refactorDeferStmt(ctx, s)

	case *dst.ReturnStmt:
		return refactorReturnStmt(ctx, s)

	case *dst.IfStmt:
		return refactorIfStmt(ctx, s)

	case *dst.SwitchStmt:
		return refactorSwitchStmt(ctx, s)

	case *dst.TypeSwitchStmt:
		return refactorTypeSwitchStmt(ctx, s)

	default:
		return fmt.Errorf("unsupported stmt type for refactor: %T", stmt)
	}

	return nil
}

// refactorGoStmt rewrites a goroutine call to safely capture and handle errors inside an anonymous closure.
//
// ctx: The statement rewrite context.
// gs: The original Go statement.
//
// Returns any error encountered during rewriting.
func refactorGoStmt(ctx rewriteContext, gs *dst.GoStmt) error {
	// Wrap in closure: go func() { if err := call(); err != nil ... }()
	call := dst.Clone(gs.Call).(*dst.CallExpr)
	if ctx.call != nil {
		if c, ok := ctx.call.(*dst.CallExpr); ok {
			call = dst.Clone(c).(*dst.CallExpr)
		}
	}

	subCtx := ctx
	subCtx.isTerminal = true // Go routines always terminal handling
	// Don't pass testing params into goroutines (safety)
	if subCtx.testParam != "" {
		subCtx.testParam = ""
	}

	checkStmt := generateCheckBlock(call, subCtx)
	fnLit := &dst.FuncLit{
		Type: &dst.FuncType{
			Params:  &dst.FieldList{},
			Results: nil,
		},
		Body: &dst.BlockStmt{
			List: []dst.Stmt{checkStmt},
		},
	}

	newGo := &dst.GoStmt{
		Call: &dst.CallExpr{
			Fun: fnLit,
		},
	}

	replaceInParent(ctx.parent, gs, newGo)
	return nil
}

// refactorDeferStmt rewrites a defer statement to join errors or log fallback.
//
// ctx: The statement rewrite context.
// ds: The original defer statement.
//
// Returns any error encountered during rewriting.
func refactorDeferStmt(ctx rewriteContext, ds *dst.DeferStmt) error {
	if ds == nil || ds.Call == nil {
		return nil
	}
	if _, isLit := ds.Call.Fun.(*dst.FuncLit); isLit {
		return nil
	}
	call := dst.Clone(ds.Call).(*dst.CallExpr)
	parentCanReturnErr := canReturnError(ctx.enclosing())
	var body *dst.BlockStmt

	// If parent returns error, we can try to join
	if parentCanReturnErr && ctx.enclosingFnDst != nil {
		_, err := ensureNamedReturnsDSTFn(ctx.enclosingFnDst)
		if err != nil {
			return err
		}
		errVar := getErrorReturnNameDST(ctx.enclosingFnDst.Type)
		if errVar == "" {
			return refactorDeferLogFallback(ctx, call, ds)
		}

		ensureImportDST(ctx.dstFile, "errors")
		// errors.Join(errVar, call())
		assign := &dst.AssignStmt{
			Lhs: []dst.Expr{dst.NewIdent(errVar)},
			Tok: token.ASSIGN,
			Rhs: []dst.Expr{
				&dst.CallExpr{
					Fun: &dst.SelectorExpr{
						X:   dst.NewIdent("errors"),
						Sel: dst.NewIdent("Join"),
					},
					Args: []dst.Expr{
						dst.NewIdent(errVar),
						call,
					},
				},
			},
		}
		body = &dst.BlockStmt{List: []dst.Stmt{assign}}
	} else {
		// Log fallback
		return refactorDeferLogFallback(ctx, call, ds)
	}

	fnLit := &dst.FuncLit{
		Type: &dst.FuncType{Params: &dst.FieldList{}},
		Body: body,
	}

	newDefer := &dst.DeferStmt{Call: &dst.CallExpr{Fun: fnLit}}
	replaceInParent(ctx.parent, ds, newDefer)
	return nil
}

// refactorDeferLogFallback rewrites a defer call to log errors via log.Printf if enclosing function cannot return error.
//
// ctx: The statement rewrite context.
// call: The deferred call expression.
// ds: The defer statement.
//
// Returns any error encountered during rewriting.
func refactorDeferLogFallback(ctx rewriteContext, call *dst.CallExpr, ds *dst.DeferStmt) error {
	ensureImportDST(ctx.dstFile, "log")
	// if err := call(); err != nil { log.Printf(...) }
	assign := &dst.AssignStmt{
		Lhs: []dst.Expr{dst.NewIdent("err")},
		Tok: token.DEFINE,
		Rhs: []dst.Expr{call},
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

	fnLit := &dst.FuncLit{
		Type: &dst.FuncType{Params: &dst.FieldList{}},
		Body: &dst.BlockStmt{List: []dst.Stmt{ifStmt}},
	}

	newDefer := &dst.DeferStmt{Call: &dst.CallExpr{Fun: fnLit}}
	replaceInParent(ctx.parent, ds, newDefer)
	return nil
}

// refactorReturnStmt rewrites a return statement that returns a newly error-returning function.
//
// ctx: The statement rewrite context.
// ret: The original return statement.
//
// Returns any error encountered during rewriting.
func refactorReturnStmt(ctx rewriteContext, ret *dst.ReturnStmt) error {
	if !ctx.isTerminal && ctx.enclosingSig != nil && ctx.targetSig != nil {
		if types.Identical(ctx.enclosingSig.Results(), ctx.targetSig.Results()) {
			return nil
		}
	}

	stmts := liftCallAndCheck(ctx, ctx.call, true)

	assign := stmts[0].(*dst.AssignStmt)
	var newResults []dst.Expr
	for _, lhs := range assign.Lhs {
		if id, ok := lhs.(*dst.Ident); ok {
			if id.Name != "err" && !strings.HasPrefix(id.Name, "_") {
				newResults = append(newResults, dst.NewIdent(id.Name))
			}
		}
	}

	if ctx.enclosingSig != nil {
		res := ctx.enclosingSig.Results()
		if res.Len() > 0 {
			last := res.At(res.Len() - 1)
			if last.Type().String() == "error" || last.Type().String() == "builtin.error" {
				newResults = append(newResults, dst.NewIdent("nil"))
			}
		}
	}

	finalReturn := &dst.ReturnStmt{Results: newResults}
	replaceInParent(ctx.parent, ret, &dst.BlockStmt{List: append(stmts, finalReturn)})
	return nil
}

// refactorIfStmt lifts an error-returning call embedded in an if condition or init to preceding statements.
//
// ctx: The statement rewrite context.
// s: The if statement.
//
// Returns any error encountered during rewriting.
func refactorIfStmt(ctx rewriteContext, s *dst.IfStmt) error {
	var target dst.Node
	if s.Init != nil && containsDstNode(s.Init, ctx.call) {
		target = s.Init
	} else if containsDstNode(s.Cond, ctx.call) {
		target = s.Cond
	} else {
		return fmt.Errorf("call not found in if stmt components")
	}

	stmts := liftCallAndCheck(ctx, ctx.call, false)

	if target == s.Cond {
		assign := stmts[0].(*dst.AssignStmt)
		var valVar dst.Expr
		if len(assign.Lhs) > 1 {
			valVar = assign.Lhs[0]
		} else {
			valVar = assign.Lhs[0]
		}
		s.Cond = dst.Clone(valVar).(dst.Expr)
	} else {
		s.Init = nil
	}

	block := &dst.BlockStmt{List: append(stmts, s)}
	replaceInParent(ctx.parent, s, block)
	return nil
}

// refactorSwitchStmt lifts an error-returning call embedded in a switch statement tag or init.
//
// ctx: The statement rewrite context.
// s: The switch statement.
//
// Returns any error encountered during rewriting.
func refactorSwitchStmt(ctx rewriteContext, s *dst.SwitchStmt) error {
	var target dst.Node
	if s.Init != nil && containsDstNode(s.Init, ctx.call) {
		target = s.Init
	} else if s.Tag != nil && containsDstNode(s.Tag, ctx.call) {
		target = s.Tag
	} else {
		return fmt.Errorf("call not found in switch stmt")
	}

	stmts := liftCallAndCheck(ctx, ctx.call, false)

	if target == s.Tag {
		assign := stmts[0].(*dst.AssignStmt)
		valVar := assign.Lhs[0]
		s.Tag = dst.Clone(valVar).(dst.Expr)
	} else {
		s.Init = nil
	}

	block := &dst.BlockStmt{List: append(stmts, s)}
	replaceInParent(ctx.parent, s, block)
	return nil
}

// refactorTypeSwitchStmt lifts an error-returning call embedded in a type switch statement assign or init.
//
// ctx: The statement rewrite context.
// s: The type switch statement.
//
// Returns any error encountered during rewriting.
func refactorTypeSwitchStmt(ctx rewriteContext, s *dst.TypeSwitchStmt) error {
	var target dst.Node
	if s.Init != nil && containsDstNode(s.Init, ctx.call) {
		target = s.Init
	} else if s.Assign != nil && containsDstNode(s.Assign, ctx.call) {
		target = s.Assign
	} else {
		return fmt.Errorf("call not found in type switch")
	}

	stmts := liftCallAndCheck(ctx, ctx.call, false)

	if target == s.Assign {
		assign := stmts[0].(*dst.AssignStmt)
		valVar := assign.Lhs[0]
		if as, ok := s.Assign.(*dst.AssignStmt); ok {
			if ta, ok := as.Rhs[0].(*dst.TypeAssertExpr); ok {
				ta.X = dst.Clone(valVar).(dst.Expr)
			}
		} else if es, ok := s.Assign.(*dst.ExprStmt); ok {
			if ta, ok := es.X.(*dst.TypeAssertExpr); ok {
				ta.X = dst.Clone(valVar).(dst.Expr)
			}
		}
	} else {
		s.Init = nil
	}

	block := &dst.BlockStmt{List: append(stmts, s)}
	replaceInParent(ctx.parent, s, block)
	return nil
}

// determineTupleLen computes the number of return values for a call.
//
// callType: The type of the call expression.
// targetSig: The signature of the target function if available.
//
// Returns the number of result values.
func determineTupleLen(callType types.Type, targetSig *types.Signature) int {
	if tuple, ok := callType.(*types.Tuple); ok {
		return tuple.Len()
	}
	if targetSig != nil && targetSig.Results() != nil {
		return targetSig.Results().Len()
	}
	return 1
}

// extractErrorTypeFromCall retrieves the error return type from the call's type or target signature.
//
// callType: The type of the call expression.
// targetSig: The signature of the target function if available.
//
// Returns the error return type, or nil if none found.
func extractErrorTypeFromCall(callType types.Type, targetSig *types.Signature) types.Type {
	if tuple, ok := callType.(*types.Tuple); ok && tuple.Len() > 0 {
		return tuple.At(tuple.Len() - 1).Type()
	}
	if callType != nil {
		return callType
	}
	if targetSig != nil && targetSig.Results() != nil && targetSig.Results().Len() > 0 {
		res := targetSig.Results()
		return res.At(res.Len() - 1).Type()
	}
	return nil
}

// liftCallAndCheck creates assignment and error-checking statements for a call lifted out of an expression.
//
// ctx: The statement rewrite context.
// call: The call expression being lifted.
// useExistingVars: Whether to reuse existing variable names.
//
// Returns a slice of statements representing the assignment and error check.
func liftCallAndCheck(ctx rewriteContext, call dst.Expr, useExistingVars bool) []dst.Stmt {
	callClone := dst.Clone(call).(dst.Expr)
	astgen.ClearDecorations(callClone)

	errName := "err"
	if ctx.scope != nil {
		errName = analysis.GenerateUniqueName(ctx.scope, "err")
	}

	tupleLen := determineTupleLen(ctx.callType, ctx.targetSig)

	var lhs []dst.Expr
	for k := 0; k < tupleLen-1; k++ {
		valName := "val"
		if tupleLen > 2 {
			valName = fmt.Sprintf("val%d", k+1)
		}
		if ctx.scope != nil {
			valName = analysis.GenerateUniqueName(ctx.scope, valName)
		}
		lhs = append(lhs, dst.NewIdent(valName))
	}
	lhs = append(lhs, dst.NewIdent(errName))

	assign := &dst.AssignStmt{
		Lhs: lhs,
		Tok: token.DEFINE,
		Rhs: []dst.Expr{callClone},
	}

	zeroCtx := astgen.ZeroCtx{
		IsNameSafe: func(name string, expected types.Object) bool {
			if ctx.scope == nil {
				return true
			}
			_, obj := ctx.scope.LookupParent(name, ctx.pos)
			if obj == nil {
				return true
			}
			return obj == expected
		},
	}

	var zeroY dst.Expr = dst.NewIdent("nil")
	errType := extractErrorTypeFromCall(ctx.callType, ctx.targetSig)
	if errType != nil {
		if zy, err := astgen.ZeroExprDST(errType, zeroCtx); err == nil && zy != nil {
			zeroY = zy
		}
	}

	cond := &dst.BinaryExpr{
		X:  dst.NewIdent(errName),
		Op: token.NEQ,
		Y:  zeroY,
	}

	var body *dst.BlockStmt
	if ctx.isTerminal {
		body = generateDstTerminalBody(ctx.strategy, ctx.testParam, ctx.dstFile)
	} else {
		body = generateDstReturnBody(ctx.enclosingSig, zeroCtx, ctx.dstFile)
	}

	check := &dst.IfStmt{
		Cond: cond,
		Body: body,
	}

	return []dst.Stmt{assign, check}
}

// replaceInParent replaces an old child statement with a new statement inside a block or case clause.
//
// parent: The enclosing block or case clause node.
// oldNode: The statement being replaced.
// newNode: The replacement statement.
func replaceInParent(parent, oldNode, newNode dst.Node) {
	if b, ok := parent.(*dst.BlockStmt); ok {
		for i, stmt := range b.List {
			if stmt == oldNode {
				b.List[i] = newNode.(dst.Stmt)
				return
			}
		}
	}
	if cc, ok := parent.(*dst.CaseClause); ok {
		for i, stmt := range cc.Body {
			if stmt == oldNode {
				cc.Body[i] = newNode.(dst.Stmt)
				return
			}
		}
	}
}

// insertAfterInParent inserts a statement immediately after a target statement inside a parent block.
//
// parent: The enclosing block statement.
// target: The existing statement to insert after.
// toInsert: The new statement to insert.
func insertAfterInParent(parent, target, toInsert dst.Node) {
	if b, ok := parent.(*dst.BlockStmt); ok {
		newList := make([]dst.Stmt, 0, len(b.List)+1)
		for _, stmt := range b.List {
			newList = append(newList, stmt)
			if stmt == target {
				newList = append(newList, toInsert.(dst.Stmt))
			}
		}
		b.List = newList
	}
}

// generateBasicCheck creates an if err != nil check statement.
//
// ctx: The statement rewrite context.
//
// Returns the initialized if statement.
func generateBasicCheck(ctx rewriteContext) *dst.IfStmt {
	zeroCtx := astgen.ZeroCtx{
		IsNameSafe: func(name string, expected types.Object) bool {
			if ctx.scope == nil {
				return true
			}
			_, obj := ctx.scope.LookupParent(name, ctx.pos)
			if obj == nil {
				return true
			}
			return obj == expected
		},
	}

	var zeroY dst.Expr = dst.NewIdent("nil")
	errType := extractErrorTypeFromCall(ctx.callType, ctx.targetSig)
	if errType != nil {
		if zy, err := astgen.ZeroExprDST(errType, zeroCtx); err == nil && zy != nil {
			zeroY = zy
		}
	}

	cond := &dst.BinaryExpr{
		X:  dst.NewIdent("err"),
		Op: token.NEQ,
		Y:  zeroY,
	}

	var body *dst.BlockStmt
	if ctx.isTerminal {
		body = generateDstTerminalBody(ctx.strategy, ctx.testParam, ctx.dstFile)
	} else {
		body = generateDstReturnBody(ctx.enclosingSig, zeroCtx, ctx.dstFile)
	}

	return &dst.IfStmt{Cond: cond, Body: body}
}

// generateCheckBlock creates an if err := call(); err != nil check block statement.
//
// callExpr: The call expression to execute and check.
// ctx: The statement rewrite context.
//
// Returns the initialized if statement with assignment init.
func generateCheckBlock(callExpr dst.Expr, ctx rewriteContext) *dst.IfStmt {
	tupleLen := determineTupleLen(ctx.callType, ctx.targetSig)

	var lhs []dst.Expr
	for k := 0; k < tupleLen-1; k++ {
		lhs = append(lhs, dst.NewIdent("_"))
	}
	lhs = append(lhs, dst.NewIdent("err"))

	assign := &dst.AssignStmt{
		Lhs: lhs,
		Tok: token.DEFINE,
		Rhs: []dst.Expr{dst.Clone(callExpr).(dst.Expr)},
	}
	ifStmt := generateBasicCheck(ctx)
	ifStmt.Init = assign
	return ifStmt
}

// generateDstTerminalBody constructs the error handling body for terminal contexts (panic, os.Exit, log.Fatal, or t.Fatal).
//
// strategy: The main handler strategy.
// testParam: The testing.T parameter name if in test context.
// dstFile: The destination DST file.
//
// Returns the block statement containing the terminal error handler.
func generateDstTerminalBody(strategy MainHandlerStrategy, testParam string, dstFile *dst.File) *dst.BlockStmt {
	var stmts []dst.Stmt
	arg := dst.NewIdent("err")

	if testParam != "" {
		stmts = append(stmts, &dst.ExprStmt{
			X: &dst.CallExpr{
				Fun: &dst.SelectorExpr{
					X:   dst.NewIdent(testParam),
					Sel: dst.NewIdent("Fatal"),
				},
				Args: []dst.Expr{arg},
			},
		})
	} else {
		switch strategy {
		case HandlerPanic:
			stmts = []dst.Stmt{&dst.ExprStmt{X: &dst.CallExpr{Fun: dst.NewIdent("panic"), Args: []dst.Expr{arg}}}}
		case HandlerOsExit:
			ensureImportDST(dstFile, "fmt")
			ensureImportDST(dstFile, "os")
			stmts = []dst.Stmt{
				&dst.ExprStmt{X: &dst.CallExpr{Fun: &dst.SelectorExpr{X: dst.NewIdent("fmt"), Sel: dst.NewIdent("Println")}, Args: []dst.Expr{arg}}},
				&dst.ExprStmt{X: &dst.CallExpr{Fun: &dst.SelectorExpr{X: dst.NewIdent("os"), Sel: dst.NewIdent("Exit")}, Args: []dst.Expr{&dst.BasicLit{Kind: token.INT, Value: "1"}}}},
			}
		default:
			ensureImportDST(dstFile, "log")
			stmts = []dst.Stmt{&dst.ExprStmt{X: &dst.CallExpr{Fun: &dst.SelectorExpr{X: dst.NewIdent("log"), Sel: dst.NewIdent("Fatal")}, Args: []dst.Expr{arg}}}}
		}
	}
	return &dst.BlockStmt{List: stmts}
}

// generateDstReturnBody constructs a return statement returning zero values for preceding results and err.
//
// sig: The enclosing function signature.
// zeroCtx: The zero generation context.
// dstFile: The destination DST file.
//
// Returns the block statement containing the return statement.
func generateDstReturnBody(sig *types.Signature, zeroCtx astgen.ZeroCtx, dstFile *dst.File) *dst.BlockStmt {
	var results []dst.Expr
	if sig != nil {
		limit := sig.Results().Len()
		limit--
		for i := 0; i < limit; i++ {
			t := sig.Results().At(i).Type()
			z, err := astgen.ZeroExprDST(t, zeroCtx)
			if err != nil {
				z = dst.NewIdent("nil")
			}
			results = append(results, z)
		}
	}
	results = append(results, dst.NewIdent("err"))
	return &dst.BlockStmt{List: []dst.Stmt{&dst.ReturnStmt{Results: results}}}
}

// mapAstToDst locates the corresponding DST node and its parent for a given AST node.
//
// astFile: The parsed AST file.
// dstFile: The corresponding decorated DST file.
// targetNode: The target AST node to resolve.
//
// Returns the matching DST node, its parent DST node, and any error.
func mapAstToDst(astFile *ast.File, dstFile *dst.File, targetNode ast.Node) (dst.Node, dst.Node, error) {
	start := targetNode.Pos()
	end := targetNode.End()
	path, _ := astutil.PathEnclosingInterval(astFile, start, end)

	if len(path) == 0 || path[len(path)-1] != astFile || start < astFile.Pos() || end > astFile.End() {
		return nil, nil, fmt.Errorf("node not found in file path")
	}

	startIndex := -1
	for i, n := range path {
		if n == targetNode {
			startIndex = i
			break
		}
	}

	if startIndex == -1 {
		return nil, nil, fmt.Errorf("target node not found in enclosing path")
	}

	var currentDst dst.Node = dstFile
	var parentDst dst.Node = nil

	for i := len(path) - 2; i >= startIndex; i-- {
		step, err := determineTraversalStepFn(path[i+1], path[i])
		if err != nil {
			return nil, nil, err
		}
		nextDst, err := applyTraversalStep(currentDst, step)
		if err != nil {
			return nil, nil, err
		}
		parentDst = currentDst
		currentDst = nextDst
	}

	return currentDst, parentDst, nil
}

// tStep captures a single AST/DST traversal transition step across struct fields or slice indices.
type tStep struct {
	// FieldName is the struct field name.
	FieldName string
	// Index is the slice index (-1 for scalar fields).
	Index int
}

// determineTraversalStep identifies the struct field or slice index connecting a parent AST node to its child.
//
// parent: The parent AST node.
// child: The child AST node within parent.
//
// Returns the traversal step, or an error if child is not found in parent.
func determineTraversalStep(parent, child ast.Node) (tStep, error) {
	val := reflect.ValueOf(parent)
	if val.Kind() == reflect.Ptr {
		val = val.Elem()
	}

	for i := 0; i < val.NumField(); i++ {
		fieldVal := val.Field(i)
		fieldType := val.Type().Field(i)
		name := fieldType.Name
		if fieldType.PkgPath != "" {
			continue
		}

		if fieldVal.Kind() == reflect.Slice {
			for idx := 0; idx < fieldVal.Len(); idx++ {
				if fieldVal.Index(idx).Interface() == child {
					return tStep{FieldName: name, Index: idx}, nil
				}
			}
		}

		if fieldVal.Kind() == reflect.Ptr || fieldVal.Kind() == reflect.Interface {
			if !fieldVal.IsNil() && fieldVal.Interface() == child {
				return tStep{FieldName: name, Index: -1}, nil
			}
		}
	}
	return tStep{}, fmt.Errorf("child not found in parent")
}

// applyTraversalStep navigates a DST node along the specified field and index step.
//
// node: The starting DST node.
// step: The transition step to follow.
//
// Returns the resulting DST child node, or an error if the step cannot be followed.
func applyTraversalStep(node dst.Node, step tStep) (dst.Node, error) {
	val := reflect.ValueOf(node)
	if val.Kind() == reflect.Ptr {
		val = val.Elem()
	}

	fieldVal := val.FieldByName(step.FieldName)
	if !fieldVal.IsValid() {
		return nil, fmt.Errorf("invalid field %s on type %T", step.FieldName, node)
	}

	if step.Index >= 0 {
		if fieldVal.Kind() != reflect.Slice || step.Index >= fieldVal.Len() {
			return nil, fmt.Errorf("dst slice index out of bounds")
		}
		if res, ok := fieldVal.Index(step.Index).Interface().(dst.Node); ok {
			return res, nil
		}
	} else {
		if res, ok := fieldVal.Interface().(dst.Node); ok {
			return res, nil
		}
	}

	return nil, fmt.Errorf("failed to extract node")
}

// ------------------------------------------------------------------------------------------------
// Utilities
// ------------------------------------------------------------------------------------------------

// findFile locates the AST file in a package containing the given token position.
//
// pkg: The package to search.
// pos: The target position.
//
// Returns the enclosing AST file, or nil if not found.
func findFile(pkg *packages.Package, pos token.Pos) *ast.File {
	for _, f := range pkg.Syntax {
		if f.Pos() <= pos && pos < f.End() {
			return f
		}
	}
	return nil
}

// isIdentFunctionInCall checks whether the given identifier is the callee of the call expression.
//
// call: The call expression.
// id: The identifier to check.
//
// Returns true if id is the called function.
func isIdentFunctionInCall(call *ast.CallExpr, id *ast.Ident) bool {
	switch fun := call.Fun.(type) {
	case *ast.Ident:
		return fun == id
	case *ast.SelectorExpr:
		return fun.Sel == id
	}
	return false
}

// findEnclosingFuncDetails extracts signature, object, and declaration information for an enclosing function.
//
// path: The AST node path enclosing the site.
// info: The package type information.
//
// Returns the signature, function object, and function declaration (if named).
func findEnclosingFuncDetails(path []ast.Node, info *types.Info) (*types.Signature, *types.Func, *ast.FuncDecl) {
	for _, node := range path {
		if fn, ok := node.(*ast.FuncDecl); ok {
			if obj := info.ObjectOf(fn.Name); obj != nil {
				if sig, ok := obj.Type().(*types.Signature); ok {
					if funcObj, isFunc := obj.(*types.Func); isFunc {
						return sig, funcObj, fn
					}
					return sig, nil, fn
				}
			}
			return nil, nil, fn
		}
		if lit, ok := node.(*ast.FuncLit); ok {
			if tv, ok := info.Types[lit]; ok {
				if sig, ok := tv.Type.(*types.Signature); ok {
					return sig, nil, nil
				}
			}
		}
	}
	return nil, nil, nil
}

// IsEntryPoint checks if the function is main() or init().
//
// fn: The function object.
//
// Returns true if fn is an entry point.
func IsEntryPoint(fn *types.Func) bool {
	if fn.Name() == "init" {
		return true
	}
	if fn.Name() == "main" && fn.Pkg() != nil && fn.Pkg().Name() == "main" {
		return true
	}
	return false
}

// canReturnError checks whether the signature has an error as its last return value.
//
// sig: The function signature.
//
// Returns true if the trailing result is error.
func canReturnError(sig *types.Signature) bool {
	if sig == nil || sig.Results().Len() == 0 {
		return false
	}
	last := sig.Results().At(sig.Results().Len() - 1)
	return last.Type().String() == "error" || last.Type().String() == "builtin.error"
}

// getErrorReturnNameDST finds the name of the error return variable in named returns, defaulting to "err".
//
// ft: The DST function type.
//
// Returns the error variable name, or empty string if anonymous.
func getErrorReturnNameDST(ft *dst.FuncType) string {
	if ft.Results == nil {
		return ""
	}
	for _, field := range ft.Results.List {
		if isErrorDstExprWrapper(field.Type) {
			for _, name := range field.Names {
				if name.Name == "err" {
					return "err"
				}
				return name.Name
			}
		}
	}
	return ""
}

// isErrorDstExprWrapper tests whether a DST expression represents an error type.
//
// expr: The DST expression.
//
// Returns true if expr represents an error.
func isErrorDstExprWrapper(expr dst.Expr) bool {
	if id, ok := expr.(*dst.Ident); ok {
		return id.Name == "error"
	}
	return false
}

// ensureImportDST ensures that the specified package path is imported in the DST file.
//
// file: The DST file.
// path: The import path (e.g. "errors", "log").
func ensureImportDST(file *dst.File, path string) {
	pathStr := fmt.Sprintf(`"%s"`, path)
	for _, imp := range file.Imports {
		if imp.Path != nil && imp.Path.Value == pathStr {
			return
		}
	}
	spec := &dst.ImportSpec{Path: &dst.BasicLit{Kind: token.STRING, Value: pathStr}}
	decl := &dst.GenDecl{Tok: token.IMPORT, Specs: []dst.Spec{spec}}
	file.Decls = append([]dst.Decl{decl}, file.Decls...)
	file.Imports = append(file.Imports, spec)
}

// getScope resolves the innermost types.Scope containing an AST node.
//
// pkg: The package containing the node.
// node: The AST node.
//
// Returns the resolved types.Scope.
func getScope(pkg *packages.Package, node ast.Node) *types.Scope {
	if pkg == nil || pkg.TypesInfo == nil {
		return nil
	}
	if s := pkg.TypesInfo.Scopes[node]; s != nil {
		return s
	}
	path, _ := astutil.PathEnclosingInterval(findFile(pkg, node.Pos()), node.Pos(), node.End())
	for _, n := range path {
		if s := pkg.TypesInfo.Scopes[n]; s != nil {
			return s
		}
		if fn, ok := n.(*ast.FuncDecl); ok && fn.Type != nil {
			if s := pkg.TypesInfo.Scopes[fn.Type]; s != nil {
				return s
			}
		}
		if lit, ok := n.(*ast.FuncLit); ok && lit.Type != nil {
			if s := pkg.TypesInfo.Scopes[lit.Type]; s != nil {
				return s
			}
		}
	}
	return pkg.Types.Scope()
}

// getSignature retrieves the function signature from a Func or Var object.
//
// obj: The types.Object to inspect.
//
// Returns the types.Signature, or nil if not a callable signature.
func getSignature(obj types.Object) *types.Signature {
	if f, ok := obj.(*types.Func); ok {
		if sig, ok := f.Type().(*types.Signature); ok {
			return sig
		}
	}
	if v, ok := obj.(*types.Var); ok {
		if sig, ok := v.Type().(*types.Signature); ok {
			return sig
		}
	}
	return nil
}

// signaturesEquivalent checks if two signatures have identical return types.
//
// a: The first signature.
// b: The second signature.
//
// Returns true if return types match.
func signaturesEquivalent(a, b *types.Signature) bool {
	if a == nil || b == nil {
		return false
	}
	aRes := a.Results()
	bRes := b.Results()
	if aRes.Len() != bRes.Len() {
		return false
	}
	for i := 0; i < aRes.Len(); i++ {
		t1 := aRes.At(i).Type()
		t2 := bRes.At(i).Type()
		if t1.String() != t2.String() {
			return false
		}
	}
	return true
}

// findIdentForObj locates the AST identifier corresponding to the given types.Object in a file.
//
// f: The AST file to search.
// obj: The target types.Object.
//
// Returns the matching ast.Ident, or nil if not found.
func findIdentForObj(f *ast.File, obj types.Object) *ast.Ident {
	var match *ast.Ident
	ast.Inspect(f, func(n ast.Node) bool {
		if match != nil {
			return false
		}
		if id, ok := n.(*ast.Ident); ok {
			if id.Pos() == obj.Pos() && id.Name == obj.Name() {
				match = id
				return false
			}
		}
		return true
	})
	return match
}

// containsDstNode checks recursively whether a DST subtree contains the target node.
//
// root: The root DST node.
// target: The node to find.
//
// Returns true if target is within root.
func containsDstNode(root dst.Node, target dst.Node) bool {
	if root == nil || target == nil {
		return false
	}
	found := false
	dst.Inspect(root, func(n dst.Node) bool {
		if found {
			return false
		}
		if n == target {
			found = true
			return false
		}
		return true
	})
	return found
}
