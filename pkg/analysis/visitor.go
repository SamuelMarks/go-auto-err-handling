package analysis

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"log"
	"strings"

	"github.com/SamuelMarks/go-auto-err-handling/pkg/filter"
	"golang.org/x/tools/go/ast/astutil"
	"golang.org/x/tools/go/packages"
)

// errorType caches the universe error interface for Implements checks.
var errorType *types.Interface

func init() {
	errorType = types.Universe.Lookup("error").Type().Underlying().(*types.Interface)
}

// InjectionPointKind categorizes the nature of an unhandled error or assertion site.
type InjectionPointKind int

const (
	// KindCall indicates an error-returning function or method call.
	KindCall InjectionPointKind = iota
	// KindTypeAssert indicates an unchecked type assertion.
	KindTypeAssert
	// KindRecover indicates an unhandled call to built-in recover().
	KindRecover
)

// InjectionPoint represents a location in the code where an error is unhandled.
type InjectionPoint struct {
	// Pkg is the package containing the code.
	Pkg *packages.Package
	// File is the AST file containing the statement.
	File *ast.File
	// Call is the function call expression returning the error. Nil for type assertions.
	Call *ast.CallExpr
	// TypeAssert is the type assertion expression. Nil for call expressions.
	TypeAssert *ast.TypeAssertExpr
	// Kind classifies the site as a call, type assertion, or recover invocation.
	Kind InjectionPointKind
	// Assign is the assignment statement (e.g., "_ = foo()"). Nil if it's a bare expression, defer, go, or gen decl.
	// If the call is inside a composite literal, Assign points to the statement holding the literal (if AssignStmt).
	Assign *ast.AssignStmt
	// Stmt is the statement wrapping the call.
	// Can be *ast.ExprStmt, *ast.AssignStmt, *ast.DeferStmt, *ast.GoStmt, *ast.IfStmt, *ast.SwitchStmt, *ast.ReturnStmt, or nil for Global Decls.
	Stmt ast.Stmt
	// Pos is the position of the error return or assertion (usually the call or assertion site).
	Pos token.Pos
}

// DetectOptions controls detection behavior for unhandled errors and type assertions.
type DetectOptions struct {
	// Filter defines file and symbol exclusion rules.
	Filter *filter.Filter
	// Debug enables verbose debug logging.
	Debug bool
	// CheckBlank enables checking for errors assigned to the blank identifier.
	CheckBlank bool
	// CheckAsserts enables checking for unchecked type assertions.
	CheckAsserts bool
	// StrictErrcheck restricts detection strictly to the 5 AST statement types checked by errcheck
	// (ExprStmt, GoStmt, DeferStmt, AssignStmt, GenDecl), disabling superpowers like method chains,
	// composite literals, and if/switch conditionals.
	StrictErrcheck bool
}

// Detect scans the provided packages for unhandled errors with default settings.
// It detects calls processing errors that are ignored via blank identifier,
// treated as expression statements, ignored in defer/go statements,
// embedded in control structures, ignored in global variable initializers,
// hidden within method chains (`foo().bar()`), or embedded in composite literals.
//
// It respects the "// go-auto-err-handling:ignore" (or legacy "// auto-err:ignore") directive.
// If this text appears in comments associated with the statement, the injection point is skipped.
//
// pkgs: The list of packages to analyze.
// flt: The filter rules to exclude specific files or symbols.
// debug: If true, prints verbose reasons why calls are ignored.
//
// Returns a slice of detected points where error handling is missing.
func Detect(pkgs []*packages.Package, flt *filter.Filter, debug bool) ([]InjectionPoint, error) {
	return DetectWithOptions(pkgs, DetectOptions{
		Filter:       flt,
		Debug:        debug,
		CheckBlank:   true,
		CheckAsserts: false,
	})
}

// DetectWithOptions scans the provided packages for unhandled errors using custom options.
//
// pkgs: The list of packages to analyze.
// opts: Detection configuration options.
//
// Returns a slice of detected points where error handling is missing.
func DetectWithOptions(pkgs []*packages.Package, opts DetectOptions) ([]InjectionPoint, error) {
	var injectionPoints []InjectionPoint

	for _, pkg := range pkgs {
		for _, file := range pkg.Syntax {
			// generate comment map for this file to support directives
			cmap := ast.NewCommentMap(pkg.Fset, file, file.Comments)
			handledAsserts := make(map[*ast.TypeAssertExpr]bool)

			ast.Inspect(file, func(node ast.Node) bool {
				// Helper to register points
				addPoint := func(call *ast.CallExpr, ta *ast.TypeAssertExpr, kind InjectionPointKind, stmt ast.Stmt, assign *ast.AssignStmt, pos token.Pos) {
					if shouldIncludePos(pkg, file, pos, call, stmt, cmap, opts.Filter, opts.Debug) {
						injectionPoints = append(injectionPoints, InjectionPoint{
							Pkg:        pkg,
							File:       file,
							Call:       call,
							TypeAssert: ta,
							Kind:       kind,
							Stmt:       stmt,
							Assign:     assign,
							Pos:        pos,
						})
					}
				}

				callKind := func(c *ast.CallExpr) InjectionPointKind {
					if isRecover(pkg.TypesInfo, c) {
						return KindRecover
					}
					return KindCall
				}

				callPos := func(c *ast.CallExpr) token.Pos {
					if c.Lparen != token.NoPos {
						return c.Lparen
					}
					return c.Pos()
				}

				// Helper to scan CompositeLiterals
				scanComposite := func(root ast.Expr, stmt ast.Stmt, assign *ast.AssignStmt) {
					checkForCompositeLit(pkg.TypesInfo, root, func(c *ast.CallExpr) {
						addPoint(c, nil, callKind(c), stmt, assign, callPos(c))
					})
				}

				// Case 1: Expression Statement (Bare call or assertion)
				if exprStmt, ok := node.(*ast.ExprStmt); ok {
					// Check root call
					if call, ok := exprStmt.X.(*ast.CallExpr); ok {
						if isUnhandledError(pkg.TypesInfo, call) {
							addPoint(call, nil, callKind(call), exprStmt, nil, callPos(call))
						} else if opts.Debug {
							logDebug(pkg, call, "ExprStmt call does not return error")
						}
					} else if opts.CheckAsserts {
						if ta, ok := exprStmt.X.(*ast.TypeAssertExpr); ok && ta.Type != nil {
							handledAsserts[ta] = true
							addPoint(nil, ta, KindTypeAssert, exprStmt, nil, ta.Pos())
						}
					}
					if !opts.StrictErrcheck {
						// Check chains (e.g. foo().bar())
						checkForChains(pkg.TypesInfo, exprStmt.X, func(c *ast.CallExpr) {
							addPoint(c, nil, callKind(c), exprStmt, nil, callPos(c))
						})
						// Check CompositeLit inside ExprStmt (e.g. &S{f()})
						scanComposite(exprStmt.X, exprStmt, nil)
					}

					// Continue descent to find nested errors (e.g. in function arguments)
					return true
				}

				// Case 2: Assignment Statement (Assigned to _ or type assertion)
				if assignStmt, ok := node.(*ast.AssignStmt); ok {
					// Type Assertions in assignment
					if opts.CheckAsserts {
						if len(assignStmt.Rhs) == 1 {
							if ta, ok := assignStmt.Rhs[0].(*ast.TypeAssertExpr); ok && ta.Type != nil {
								handledAsserts[ta] = true
								if len(assignStmt.Lhs) < 2 {
									// s := i.(string)
									addPoint(nil, ta, KindTypeAssert, assignStmt, assignStmt, ta.Pos())
								} else if opts.CheckBlank && isBlankIdentifier(assignStmt.Lhs[1]) {
									// s, _ := i.(string)
									addPoint(nil, ta, KindTypeAssert, assignStmt, assignStmt, assignStmt.Lhs[1].Pos())
								}
							}
						} else {
							for i, rhsExpr := range assignStmt.Rhs {
								if ta, ok := rhsExpr.(*ast.TypeAssertExpr); ok && ta.Type != nil {
									handledAsserts[ta] = true
									if i < len(assignStmt.Lhs) {
										pos := ta.Pos()
										if id, ok := assignStmt.Lhs[i].(*ast.Ident); ok {
											pos = id.NamePos
										}
										addPoint(nil, ta, KindTypeAssert, assignStmt, assignStmt, pos)
									}
								}
							}
						}
					}

					// Iterate over RHS to handle N:N or 1:N cases
					for i, rhs := range assignStmt.Rhs {
						if call, ok := rhs.(*ast.CallExpr); ok {
							if isRecover(pkg.TypesInfo, call) {
								if opts.CheckBlank {
									if i < len(assignStmt.Lhs) && isBlankIdentifier(assignStmt.Lhs[i]) {
										pos := assignStmt.Lhs[i].Pos()
										addPoint(call, nil, KindRecover, assignStmt, assignStmt, pos)
									}
								}
							} else if checksOut, errorIndices := errorIndicesInCall(pkg.TypesInfo, call); checksOut {
								if opts.CheckBlank {
									if len(assignStmt.Lhs) == len(assignStmt.Rhs) {
										// N:N Case. e.g. x, y = a(), b()
										if i < len(assignStmt.Lhs) && isBlankIdentifier(assignStmt.Lhs[i]) {
											pos := assignStmt.Lhs[i].Pos()
											addPoint(call, nil, KindCall, assignStmt, assignStmt, pos)
										} else if opts.Debug {
											logDebug(pkg, call, "Error not assigned to blank identifier")
										}
									} else {
										// 1:N Case (Tuple). e.g. x, y = f()
										for _, errorIndex := range errorIndices {
											if errorIndex < len(assignStmt.Lhs) && isBlankIdentifier(assignStmt.Lhs[errorIndex]) {
												pos := assignStmt.Lhs[errorIndex].Pos()
												addPoint(call, nil, KindCall, assignStmt, assignStmt, pos)
											} else if opts.Debug {
												logDebug(pkg, call, "Error not assigned to blank identifier")
											}
										}
									}
								}
							}
						}

						if !opts.StrictErrcheck {
							// Check chains in RHS
							checkForChains(pkg.TypesInfo, rhs, func(c *ast.CallExpr) {
								addPoint(c, nil, callKind(c), assignStmt, assignStmt, callPos(c))
							})

							// Check CompositeLit in RHS
							scanComposite(rhs, assignStmt, assignStmt)
						}
					}
					return true
				}

				// Case 3: Defer Statement
				if deferStmt, ok := node.(*ast.DeferStmt); ok {
					if isUnhandledError(pkg.TypesInfo, deferStmt.Call) {
						addPoint(deferStmt.Call, nil, callKind(deferStmt.Call), deferStmt, nil, callPos(deferStmt.Call))
					} else if opts.Debug {
						logDebug(pkg, deferStmt.Call, "Defer statement does not return error")
					}
					if !opts.StrictErrcheck {
						// Check chains in defer
						checkForChains(pkg.TypesInfo, deferStmt.Call, func(c *ast.CallExpr) {
							addPoint(c, nil, callKind(c), deferStmt, nil, callPos(c))
						})
					}
					return true
				}

				// Case 4: Go Statement
				if goStmt, ok := node.(*ast.GoStmt); ok {
					if isUnhandledError(pkg.TypesInfo, goStmt.Call) {
						addPoint(goStmt.Call, nil, callKind(goStmt.Call), goStmt, nil, callPos(goStmt.Call))
					} else if opts.Debug {
						logDebug(pkg, goStmt.Call, "Go statement call does not return error")
					}
					if !opts.StrictErrcheck {
						// Check chains in go stmt
						checkForChains(pkg.TypesInfo, goStmt.Call, func(c *ast.CallExpr) {
							addPoint(c, nil, callKind(c), goStmt, nil, callPos(c))
						})
					}
					return true
				}

				// Case 5: If Statement (Embedded call in condition)
				if !opts.StrictErrcheck {
					if ifStmt, ok := node.(*ast.IfStmt); ok {
						if call := findSafeEmbeddedCall(ifStmt.Cond); call != nil {
							if isUnhandledError(pkg.TypesInfo, call) {
								addPoint(call, nil, callKind(call), ifStmt, nil, callPos(call))
							} else if opts.Debug {
								logDebug(pkg, call, "Embedded if-condition call does not return error")
							}
						}
						return true
					}
				}

				// Case 6: Switch Statement (Embedded call in tag)
				if !opts.StrictErrcheck {
					if switchStmt, ok := node.(*ast.SwitchStmt); ok {
						if call := findSafeEmbeddedCall(switchStmt.Tag); call != nil {
							if isUnhandledError(pkg.TypesInfo, call) {
								addPoint(call, nil, callKind(call), switchStmt, nil, callPos(call))
							}
						}
						return true
					}
				}

				// Case 7: Return Statement
				// Returning a struct containing a failing call: return &S{F: fail()}
				if !opts.StrictErrcheck {
					if retStmt, ok := node.(*ast.ReturnStmt); ok {
						for _, res := range retStmt.Results {
							scanComposite(res, retStmt, nil)
						}
						return true
					}
				}

				// Case 8: GenDecl (Global Variable Init)
				if genDecl, ok := node.(*ast.GenDecl); ok && genDecl.Tok == token.VAR {
					for _, spec := range genDecl.Specs {
						if vSpec, ok := spec.(*ast.ValueSpec); ok {
							if opts.CheckAsserts && len(vSpec.Values) == 1 {
								if ta, ok := vSpec.Values[0].(*ast.TypeAssertExpr); ok && ta.Type != nil {
									handledAsserts[ta] = true
									if len(vSpec.Names) < 2 {
										addPoint(nil, ta, KindTypeAssert, nil, nil, ta.Pos())
									} else if opts.CheckBlank && isBlankIdentifier(vSpec.Names[1]) {
										addPoint(nil, ta, KindTypeAssert, nil, nil, vSpec.Names[1].Pos())
									}
								}
							} else if opts.CheckAsserts && len(vSpec.Values) > 1 {
								for i, val := range vSpec.Values {
									if ta, ok := val.(*ast.TypeAssertExpr); ok && ta.Type != nil {
										handledAsserts[ta] = true
										pos := ta.Pos()
										if i < len(vSpec.Names) {
											pos = vSpec.Names[i].Pos()
										}
										addPoint(nil, ta, KindTypeAssert, nil, nil, pos)
									}
								}
							}
							for i, rhs := range vSpec.Values {
								// Check Root Call
								if call, ok := rhs.(*ast.CallExpr); ok {
									if isGlobalErrorIgnored(pkg.TypesInfo, vSpec, i, call) {
										if opts.CheckBlank {
											pos := callPos(call)
											if i < len(vSpec.Names) {
												pos = vSpec.Names[i].Pos()
											}
											addPoint(call, nil, callKind(call), nil, nil, pos)
										}
									}
								}
								if !opts.StrictErrcheck {
									// Check Chains in Global Init
									checkForChains(pkg.TypesInfo, rhs, func(c *ast.CallExpr) {
										addPoint(c, nil, callKind(c), nil, nil, callPos(c))
									})
									// Composite Global Init? var x = S{F: fail()}
									checkForCompositeLit(pkg.TypesInfo, rhs, func(c *ast.CallExpr) {
										addPoint(c, nil, callKind(c), nil, nil, callPos(c))
									})
								}
							}
						}
					}
					return true
				}

				// Case 9: Standalone Type Assertions anywhere in expressions (e.g. fn(i.(T)), return i.(T))
				if ta, ok := node.(*ast.TypeAssertExpr); ok {
					if opts.CheckAsserts && ta.Type != nil && !handledAsserts[ta] {
						handledAsserts[ta] = true
						stmt := findEnclosingStmt(file, ta.Pos())
						addPoint(nil, ta, KindTypeAssert, stmt, nil, ta.Pos())
					}
					return true
				}

				return true
			})
		}
	}

	var fset *token.FileSet
	if len(pkgs) > 0 && pkgs[0] != nil {
		fset = pkgs[0].Fset
	}
	SortPoints(fset, injectionPoints)
	injectionPoints = UniquePoints(injectionPoints)

	return injectionPoints, nil
}

// findEnclosingStmt locates the nearest enclosing AST statement containing the given position.
//
// file: The AST file being inspected.
// pos: The target position.
//
// Returns the enclosing ast.Stmt, or nil if none found.
func findEnclosingStmt(file *ast.File, pos token.Pos) ast.Stmt {
	if file == nil || !pos.IsValid() {
		return nil
	}
	path, _ := astutil.PathEnclosingInterval(file, pos, pos)
	for _, n := range path {
		if s, ok := n.(ast.Stmt); ok {
			return s
		}
	}
	return nil
}

// checkForChains inspects an expression tree for SelectorExpr nodes where the X (receiver)
// is a CallExpr that returns an error. This identifies `foo().bar()` where `foo()` needs handling.
//
// info: Type info.
// root: The expression to inspect.
// callback: Function to invoke when a broken chain call is found.
func checkForChains(info *types.Info, root ast.Expr, callback func(*ast.CallExpr)) {
	ast.Inspect(root, func(n ast.Node) bool {
		// Stop if we hit a different expression root (block execution order complexity)
		// but SelectorExpr/CallExpr/IndexExpr etc are fine to traverse.
		if sel, ok := n.(*ast.SelectorExpr); ok {
			// Check if X is a CallExpr
			if call, ok := sel.X.(*ast.CallExpr); ok {
				if isUnhandledError(info, call) {
					callback(call)
				}
			}
		}
		return true
	})
}

// checkForCompositeLit recursively scans composite literals for embedded error calls.
//
// info: Type info.
// root: The expression to inspect.
// callback: Function to invoke when a call returning an unhandled error is found.
func checkForCompositeLit(info *types.Info, root ast.Expr, callback func(*ast.CallExpr)) {
	if root == nil {
		return
	}
	// We only start if the root itself is a CompositeLit, or we traverse into one.
	ast.Inspect(root, func(n ast.Node) bool {
		// Stop if we hit a node that introduces a new function scope.
		if _, ok := n.(*ast.FuncLit); ok {
			return false
		}

		if lit, ok := n.(*ast.CompositeLit); ok {
			for _, elt := range lit.Elts {
				// Elt can be `Expr` (array/slice) or `KeyValueExpr` (struct/map)
				var valueExpr ast.Expr
				if kv, ok := elt.(*ast.KeyValueExpr); ok {
					valueExpr = kv.Value
				} else {
					valueExpr = elt
				}

				// Check if value is a direct call
				if call, ok := valueExpr.(*ast.CallExpr); ok {
					if isUnhandledError(info, call) {
						callback(call)
					}
				}
				// Recursion happens naturally as Inspect continues
			}
		}
		return true
	})
}

// findSafeEmbeddedCall recursively inspects an expression to find a function call
// that is safe to extract (lift) out of the expression.
// expr: The expression to inspect.
// Returns the CallExpr if found and safe, otherwise nil.
func findSafeEmbeddedCall(expr ast.Expr) *ast.CallExpr {
	if expr == nil {
		return nil
	}
	switch e := expr.(type) {
	case *ast.CallExpr:
		return e
	case *ast.UnaryExpr:
		return findSafeEmbeddedCall(e.X)
	case *ast.ParenExpr:
		return findSafeEmbeddedCall(e.X)
	}
	return nil
}

// isGlobalErrorIgnored logic mirrors checks for AssignStmt but for ValueSpec.
func isGlobalErrorIgnored(info *types.Info, vSpec *ast.ValueSpec, rhsIndex int, call *ast.CallExpr) bool {
	if isRecover(info, call) {
		return rhsIndex < len(vSpec.Names) && isBlankIdentifier(vSpec.Names[rhsIndex])
	}

	checksOut, errorIndices := errorIndicesInCall(info, call)
	if !checksOut {
		return false
	}

	if len(vSpec.Names) == len(vSpec.Values) {
		// 1-to-1 assignment
		return rhsIndex < len(vSpec.Names) && isBlankIdentifier(vSpec.Names[rhsIndex])
	}
	if len(vSpec.Values) == 1 {
		// Multi-return function call is the single RHS
		for _, errIdx := range errorIndices {
			if errIdx < len(vSpec.Names) && isBlankIdentifier(vSpec.Names[errIdx]) {
				return true
			}
		}
	}

	return false
}

// shouldInclude checks if the detected call satisfies the filter and directives.
//
// pkg: Package info.
// file: AST File.
// call: The call expression.
// stmt: The statement wrapping the call (used for comment lookups).
// cmap: The comment map for the file.
// flt: Filter object.
// debug: Enable verbose logging.
//
// Returns true if the call should be processed.
func shouldInclude(pkg *packages.Package, file *ast.File, call *ast.CallExpr, stmt ast.Stmt, cmap ast.CommentMap, flt *filter.Filter, debug bool) bool {
	var pos token.Pos
	if call != nil {
		pos = call.Pos()
	}
	return shouldIncludePos(pkg, file, pos, call, stmt, cmap, flt, debug)
}

// shouldIncludePos checks if the detected site at pos satisfies the filter and directives.
//
// pkg: Package info.
// file: AST File.
// pos: Target position.
// call: The call expression (may be nil).
// stmt: The statement wrapping the site.
// cmap: The comment map for the file.
// flt: Filter object.
// debug: Enable verbose logging.
//
// Returns true if the site should be processed.
func shouldIncludePos(pkg *packages.Package, file *ast.File, pos token.Pos, call *ast.CallExpr, stmt ast.Stmt, cmap ast.CommentMap, flt *filter.Filter, debug bool) bool {
	// 1. Check Filters
	if flt != nil {
		if flt.MatchesASTFile(file) {
			if debug {
				logDebugPos(pkg, pos, fmt.Sprintf("Filtered by generated file comment: %s", pkg.Fset.Position(pos).Filename))
			}
			return false
		}

		// Update: Handle error-returning MatchesFile
		matchedFile, err := flt.MatchesFile(pkg.Fset, pos)
		if err != nil {
			if debug {
				logDebugPos(pkg, pos, fmt.Sprintf("Error checking file filter: %v", err))
			}
			// If we can't check file (permission?), skipping usually safer or better to fail?
			// We skip to be safe.
			return false
		}
		if matchedFile {
			if debug {
				logDebugPos(pkg, pos, fmt.Sprintf("Filtered by file glob: %s", pkg.Fset.Position(pos).Filename))
			}
			return false
		}

		if call != nil {
			if flt.MatchesCall(pkg.TypesInfo, call) {
				if debug {
					logDebugPos(pkg, pos, fmt.Sprintf("Filtered by symbol/call exclusion: %s", pkg.Fset.Position(pos).Filename))
				}
				return false
			}
			if fn := getCalledFunction(pkg.TypesInfo, call); fn != nil {
				if flt.MatchesSymbol(fn) {
					if debug {
						logDebugPos(pkg, pos, fmt.Sprintf("Filtered by symbol glob: %s.%s", fn.Pkg().Path(), fn.Name()))
					}
					return false
				}
			}
		}
	}

	// 2. Check Directives (// go-auto-err-handling:ignore or // auto-err:ignore)
	// Stmt might be nil for global vars logic
	if stmt != nil && hasIgnoreDirective(stmt, cmap) {
		if debug {
			logDebugPos(pkg, pos, "Skipped by directive 'go-auto-err-handling:ignore'")
		}
		return false
	}

	return true
}

// hasIgnoreDirective checks if the AST node has an associated comment containing
// "go-auto-err-handling:ignore" or "auto-err:ignore".
//
// node: The AST node to check (typically the statement).
// cmap: The comment map for the file.
//
// Returns true if the directive is found.
func hasIgnoreDirective(node ast.Node, cmap ast.CommentMap) bool {
	if cmap == nil {
		return false
	}
	comments, ok := cmap[node]
	if !ok {
		return false
	}
	for _, cg := range comments {
		for _, c := range cg.List {
			if strings.Contains(c.Text, "go-auto-err-handling:ignore") || strings.Contains(c.Text, "auto-err:ignore") {
				return true
			}
		}
	}
	return false
}

// logDebug prints a formatted debug message explaining why a call was skipped.
//
// pkg: Context package.
// call: The call node.
// reason: The explanation.
func logDebug(pkg *packages.Package, call *ast.CallExpr, reason string) {
	var pos token.Pos
	if call != nil {
		pos = call.Pos()
	}
	logDebugPos(pkg, pos, reason)
}

// logDebugPos prints a formatted debug message explaining why a site was skipped.
//
// pkg: Context package.
// pos: The position.
// reason: The explanation.
func logDebugPos(pkg *packages.Package, pos token.Pos, reason string) {
	position := pkg.Fset.Position(pos)
	log.Printf("[DEBUG] Skipped call at %s:%d: %s", position.Filename, position.Line, reason)
}

// isUnhandledError checks if the call is an error returning function or recover.
//
// info: Type info.
// call: Call expression.
//
// Returns true if unhandled.
func isUnhandledError(info *types.Info, call *ast.CallExpr) bool {
	if isRecover(info, call) {
		return true
	}
	ok, _ := isErrorReturningCall(info, call)
	return ok
}

// isRecover returns true if the call is to the built-in recover() function.
//
// info: Type info.
// call: Call expression.
//
// Returns true if recover() call.
func isRecover(info *types.Info, call *ast.CallExpr) bool {
	if info == nil || call == nil {
		return false
	}
	if fun, ok := filter.BaseCallExpr(call.Fun).(*ast.Ident); ok {
		if _, ok := info.Uses[fun].(*types.Builtin); ok {
			return fun.Name == "recover"
		}
	}
	return false
}

// errorIndicesInCall checks return types and returns all indices containing errors.
//
// info: Type info.
// call: Call expr.
//
// Returns true if any error returned, and list of indices.
func errorIndicesInCall(info *types.Info, call *ast.CallExpr) (bool, []int) {
	if info == nil || call == nil {
		return false, nil
	}
	tv, ok := info.Types[call]
	if !ok || tv.IsVoid() {
		return false, nil
	}

	tuple, isTuple := tv.Type.(*types.Tuple)
	if !isTuple {
		if isErrorType(tv.Type) {
			return true, []int{0}
		}
		return false, nil
	}

	var indices []int
	for i := 0; i < tuple.Len(); i++ {
		if isErrorType(tuple.At(i).Type()) {
			indices = append(indices, i)
		}
	}
	return len(indices) > 0, indices
}

// isErrorReturningCall checks return types.
//
// info: Type info.
// call: Call expr.
//
// Returns true if error is returned, and its last index.
func isErrorReturningCall(info *types.Info, call *ast.CallExpr) (bool, int) {
	ok, indices := errorIndicesInCall(info, call)
	if !ok || len(indices) == 0 {
		return false, -1
	}
	return true, indices[len(indices)-1]
}

// isErrorType robust check against universe error and types implementing error.
//
// t: Type to check.
//
// Returns true if type is effectively 'error' or implements error.
func isErrorType(t types.Type) bool {
	if t == nil {
		return false
	}
	t = types.Unalias(t)
	if t.String() == "error" || t.String() == "builtin.error" ||
		types.Identical(t, types.Universe.Lookup("error").Type()) {
		return true
	}
	return types.Implements(t, errorType)
}

// isBlankIdentifier checks for "_".
//
// expr: AST expression.
//
// Returns true if identifier is blank.
func isBlankIdentifier(expr ast.Expr) bool {
	if expr == nil {
		return false
	}
	if id, ok := expr.(*ast.Ident); ok {
		return id.Name == "_"
	}
	return false
}

// getCalledFunction resolves the function object from the call expression.
// It handles direct function calls and calls to variables (local closures or function fields),
// returning a *types.Func object representing the symbol.
//
// If the call target is a variable (e.g. `myFunc()` where `myFunc` is a var), it synthesizes via
// types.NewFunc to ensure filters work against the variable name.
//
// info: Type info.
// call: Call expression.
//
// Returns the function symbol object or nil.
func getCalledFunction(info *types.Info, call *ast.CallExpr) *types.Func {
	var obj types.Object

	switch fun := filter.BaseCallExpr(call.Fun).(type) {
	// Direct Identifier call: foo()
	case *ast.Ident:
		obj = info.ObjectOf(fun)
	// Selector call: pkg.Foo() or struct.Field()
	case *ast.SelectorExpr:
		obj = info.ObjectOf(fun.Sel)
	}

	if obj == nil {
		return nil
	}

	// Case 1: Properly typed function/method (e.g. func Foo() {})
	if fn, ok := obj.(*types.Func); ok {
		return fn
	}

	// Case 2: Variable of function type (e.g. var f func(), or local closure)
	// We want to return a symbol so the user can filter by the variable name.
	if v, ok := obj.(*types.Var); ok {
		// Check if the variable holds a function signature
		if _, isSig := v.Type().Underlying().(*types.Signature); isSig {
			// Create a synthetic types.Func reusing the variables Pos, Pkg and Name.
			// Using nil for signature is safe for current filtering logic which only uses Pkg/Name.
			return types.NewFunc(v.Pos(), v.Pkg(), v.Name(), nil)
		}
	}

	return nil
}

// pathEnclosing extracts AST path (helper).
//
// file: File.
// start: Start pos.
// end: End pos.
//
// Returns the node path.
func pathEnclosing(file *ast.File, start, end token.Pos) []ast.Node {
	path, _ := astutil.PathEnclosingInterval(file, start, end)
	return path
}
