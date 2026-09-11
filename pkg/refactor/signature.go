package refactor

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"

	"github.com/dave/dst"
	"golang.org/x/tools/go/ast/astutil"
)

// AddErrorToSignature modifies a function declaration signature to include an error return type.
//
// fset: The file set associated with the declaration.
// decl: The function declaration to modify.
//
// Returns true if the signature was changed.
func AddErrorToSignature(fset *token.FileSet, decl *ast.FuncDecl) (bool, error) {
	if decl == nil {
		return false, fmt.Errorf("function declaration is nil")
	}

	if decl.Type.Results == nil {
		decl.Type.Results = &ast.FieldList{}
	}

	decl.Type.Results.Opening = token.NoPos
	decl.Type.Results.Closing = token.NoPos

	hasNamedReturns := false
	for _, field := range decl.Type.Results.List {
		if len(field.Names) > 0 {
			hasNamedReturns = true
			break
		}
	}

	hasNakedReturns := false
	if hasNamedReturns {
		hasNakedReturns = scanForNakedReturns(decl.Body)
	}

	preserveNames := hasNakedReturns
	wasVoid := len(decl.Type.Results.List) == 0

	var injectedStmts []ast.Stmt

	if hasNamedReturns && !preserveNames {
		var newResultList []*ast.Field

		for _, field := range decl.Type.Results.List {
			typeExpr := field.Type
			for _, name := range field.Names {
				if isNameUsed(decl.Body, name.Name) {
					declStmt := &ast.DeclStmt{
						Decl: &ast.GenDecl{
							Tok: token.VAR,
							Specs: []ast.Spec{
								&ast.ValueSpec{
									Names: []*ast.Ident{{Name: name.Name}},
									Type:  typeExpr,
								},
							},
						},
					}
					injectedStmts = append(injectedStmts, declStmt)
				}
				newResultList = append(newResultList, &ast.Field{
					Type: typeExpr,
				})
			}
		}

		decl.Type.Results.List = newResultList
		hasNamedReturns = false
	}

	if len(injectedStmts) > 0 {
		decl.Body.List = append(injectedStmts, decl.Body.List...)
	}

	errorType := &ast.Ident{Name: "error"}
	var newField *ast.Field

	if hasNamedReturns {
		usedNames := make(map[string]bool)
		if decl.Type.Params != nil {
			for _, f := range decl.Type.Params.List {
				for _, n := range f.Names {
					usedNames[n.Name] = true
				}
			}
		}
		for _, f := range decl.Type.Results.List {
			for _, n := range f.Names {
				usedNames[n.Name] = true
			}
		}

		baseName := "err"
		name := baseName
		count := 1
		for usedNames[name] {
			name = fmt.Sprintf("%s%d", baseName, count)
			count++
		}

		newField = &ast.Field{
			Names: []*ast.Ident{{Name: name}},
			Type:  errorType,
		}
	} else {
		newField = &ast.Field{
			Type: errorType,
		}
	}

	decl.Type.Results.List = append(decl.Type.Results.List, newField)

	astutil.Apply(decl.Body, func(c *astutil.Cursor) bool {
		node := c.Node()
		if _, isFuncLit := node.(*ast.FuncLit); isFuncLit {
			return false
		}
		if _, isFuncDecl := node.(*ast.FuncDecl); isFuncDecl {
			return false
		}
		if ret, isRet := node.(*ast.ReturnStmt); isRet {
			isNaked := hasNamedReturns && len(ret.Results) == 0
			if !isNaked && (len(ret.Results) > 0 || wasVoid) {
				ret.Results = append(ret.Results, &ast.Ident{Name: "nil"})
			}
			return false
		}
		return true
	}, nil)

	if wasVoid {
		needsAppend := true
		if len(decl.Body.List) > 0 {
			if _, ok := decl.Body.List[len(decl.Body.List)-1].(*ast.ReturnStmt); ok {
				needsAppend = false
			}
		}
		if needsAppend {
			decl.Body.List = append(decl.Body.List, &ast.ReturnStmt{
				Results: []ast.Expr{&ast.Ident{Name: "nil"}},
			})
		}
	}

	return true, nil
}

// AddErrorToSignatureDST modifies a DST function declaration signature to include an error return type.
//
// decl: The DST function declaration to modify.
//
// Returns true if the signature was changed.
func AddErrorToSignatureDST(decl *dst.FuncDecl) (bool, error) {
	if decl == nil {
		return false, fmt.Errorf("function declaration is nil")
	}

	if decl.Type.Results == nil {
		decl.Type.Results = &dst.FieldList{}
	}

	hasNamedReturns := false
	for _, field := range decl.Type.Results.List {
		if len(field.Names) > 0 {
			hasNamedReturns = true
			break
		}
	}

	hasNakedReturns := false
	if hasNamedReturns {
		hasNakedReturns = scanForNakedReturnsDST(decl.Body)
	}

	preserveNames := hasNakedReturns
	wasVoid := len(decl.Type.Results.List) == 0

	var injectedStmts []dst.Stmt

	if hasNamedReturns && !preserveNames {
		var newResultList []*dst.Field

		for _, field := range decl.Type.Results.List {
			typeExpr := field.Type
			for _, name := range field.Names {
				if isNameUsedDST(decl.Body, name.Name) {
					declStmt := &dst.DeclStmt{
						Decl: &dst.GenDecl{
							Tok: token.VAR,
							Specs: []dst.Spec{
								&dst.ValueSpec{
									Names: []*dst.Ident{dst.NewIdent(name.Name)},
									Type:  dst.Clone(typeExpr).(dst.Expr),
								},
							},
						},
					}
					injectedStmts = append(injectedStmts, declStmt)
				}
				newResultList = append(newResultList, &dst.Field{
					Type: dst.Clone(typeExpr).(dst.Expr),
				})
			}
		}
		decl.Type.Results.List = newResultList
		hasNamedReturns = false
	}

	if len(injectedStmts) > 0 {
		decl.Body.List = append(injectedStmts, decl.Body.List...)
	}

	errorType := dst.NewIdent("error")
	var newField *dst.Field

	if hasNamedReturns {
		usedNames := make(map[string]bool)
		for _, f := range decl.Type.Params.List {
			for _, n := range f.Names {
				usedNames[n.Name] = true
			}
		}
		for _, f := range decl.Type.Results.List {
			for _, n := range f.Names {
				usedNames[n.Name] = true
			}
		}

		baseName := "err"
		name := baseName
		count := 1
		for usedNames[name] {
			name = fmt.Sprintf("%s%d", baseName, count)
			count++
		}

		newField = &dst.Field{
			Names: []*dst.Ident{dst.NewIdent(name)},
			Type:  errorType,
		}
	} else {
		newField = &dst.Field{
			Type: errorType,
		}
	}

	decl.Type.Results.List = append(decl.Type.Results.List, newField)

	dst.Inspect(decl.Body, func(n dst.Node) bool {
		if _, isFuncLit := n.(*dst.FuncLit); isFuncLit {
			return false
		}
		if ret, ok := n.(*dst.ReturnStmt); ok {
			isNaked := hasNamedReturns && len(ret.Results) == 0
			if !isNaked && (len(ret.Results) > 0 || wasVoid) {
				ret.Results = append(ret.Results, dst.NewIdent("nil"))
			}
			return false
		}
		return true
	})

	if wasVoid {
		needsAppend := true
		if len(decl.Body.List) > 0 {
			if _, ok := decl.Body.List[len(decl.Body.List)-1].(*dst.ReturnStmt); ok {
				needsAppend = false
			}
		}
		if needsAppend {
			decl.Body.List = append(decl.Body.List, &dst.ReturnStmt{
				Results: []dst.Expr{dst.NewIdent("nil")},
			})
		}
	}

	return true, nil
}

// AddErrorToFuncTypeDST modifies a standalone DST function type signature by appending an error return.
//
// ft: The function type to modify.
//
// Returns true if modified, or false if ft is nil.
func AddErrorToFuncTypeDST(ft *dst.FuncType) bool {
	if ft == nil {
		return false
	}
	if ft.Results == nil {
		ft.Results = &dst.FieldList{}
	}
	ft.Results.List = append(ft.Results.List, &dst.Field{
		Type: dst.NewIdent("error"),
	})
	return true
}

// EnsureNamedReturns checks AST function declarations for unnamed return values and names them.
//
// fset: The file set.
// decl: The function declaration.
// info: The type info (optional, used for improved naming).
//
// Returns true if changes were made.
func EnsureNamedReturns(fset *token.FileSet, decl *ast.FuncDecl, info *types.Info) (bool, error) {
	if decl == nil {
		return false, fmt.Errorf("function declaration is nil")
	}
	if decl.Type.Results == nil || len(decl.Type.Results.List) == 0 {
		return false, nil
	}

	results := decl.Type.Results.List
	if len(results[0].Names) > 0 {
		return false, nil
	}

	changeMade := false
	nameCounts := make(map[string]int)
	total := len(results)

	for i, field := range results {
		if len(field.Names) == 0 {
			var baseName string
			if info != nil {
				if t, ok := info.Types[field.Type]; ok {
					baseName = NameForType(t.Type)
				}
			}
			if baseName == "" || baseName == "v" {
				baseName = NameForExpr(field.Type)
			}

			isLast := i == total-1
			if isLast && isErrorExpr(field.Type) {
				baseName = "err"
			}

			name := baseName
			if count, seen := nameCounts[baseName]; seen {
				name = fmt.Sprintf("%s%d", baseName, count)
				nameCounts[baseName] = count + 1
			} else {
				nameCounts[baseName] = 1
			}

			field.Names = []*ast.Ident{{Name: name}}
			changeMade = true
		}
	}
	return changeMade, nil
}

// EnsureNamedReturnsDST checks DST function declarations for unnamed return values and names them.
//
// decl: The DST function declaration.
//
// Returns true if changes were made.
func EnsureNamedReturnsDST(decl *dst.FuncDecl) (bool, error) {
	if decl == nil {
		return false, fmt.Errorf("function declaration is nil")
	}
	if decl.Type.Results == nil || len(decl.Type.Results.List) == 0 {
		return false, nil
	}

	results := decl.Type.Results.List
	if len(results[0].Names) > 0 {
		return false, nil
	}

	changeMade := false
	nameCounts := make(map[string]int)
	total := len(results)

	for i, field := range results {
		if len(field.Names) == 0 {
			baseName := nameForDstExpr(field.Type)

			isLast := i == total-1
			if isLast && isErrorDstExpr(field.Type) {
				baseName = "err"
			}

			name := baseName
			if count, seen := nameCounts[baseName]; seen {
				name = fmt.Sprintf("%s%d", baseName, count)
				nameCounts[baseName] = count + 1
			} else {
				nameCounts[baseName] = 1
			}

			field.Names = []*dst.Ident{dst.NewIdent(name)}
			changeMade = true
		}
	}
	return changeMade, nil
}

// Helpers

func scanForNakedReturns(body *ast.BlockStmt) bool {
	if body == nil {
		return false
	}
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		if found {
			return false
		}
		if _, ok := n.(*ast.FuncLit); ok {
			return false
		}
		if _, ok := n.(*ast.FuncDecl); ok {
			return false
		}
		if ret, ok := n.(*ast.ReturnStmt); ok {
			if len(ret.Results) == 0 {
				found = true
				return false
			}
		}
		return true
	})
	return found
}

// scanForNakedReturnsDST checks if a function body contains any naked return statements in DST.
//
// body: The function body to inspect.
//
// Returns true if a naked return statement is present.
func scanForNakedReturnsDST(body *dst.BlockStmt) bool {
	if body == nil {
		return false
	}
	found := false
	dst.Inspect(body, func(n dst.Node) bool {
		if found {
			return false
		}
		if _, ok := n.(*dst.FuncLit); ok {
			return false
		}
		if ret, ok := n.(*dst.ReturnStmt); ok {
			if len(ret.Results) == 0 {
				found = true
				return false
			}
		}
		return true
	})
	return found
}

// isNameUsed checks if an identifier with the given name exists in the AST block.
//
// body: The AST block to search.
// name: The identifier name to look for.
//
// Returns true if the identifier is used.
func isNameUsed(body *ast.BlockStmt, name string) bool {
	if body == nil {
		return false
	}
	used := false
	ast.Inspect(body, func(n ast.Node) bool {
		if used {
			return false
		}
		if _, ok := n.(*ast.FuncLit); ok {
			return false
		}
		if _, ok := n.(*ast.FuncDecl); ok {
			return false
		}
		if id, ok := n.(*ast.Ident); ok {
			if id.Name == name {
				used = true
				return false
			}
		}
		return true
	})
	return used
}

// isNameUsedDST checks if an identifier with the given name exists in the DST block.
//
// body: The DST block to search.
// name: The identifier name to look for.
//
// Returns true if the identifier is used.
func isNameUsedDST(body *dst.BlockStmt, name string) bool {
	if body == nil {
		return false
	}
	used := false
	dst.Inspect(body, func(n dst.Node) bool {
		if used {
			return false
		}
		if _, ok := n.(*dst.FuncLit); ok {
			return false
		}
		if id, ok := n.(*dst.Ident); ok {
			if id.Name == name {
				used = true
				return false
			}
		}
		return true
	})
	return used
}

// isErrorExpr tests whether an AST expression represents the standard error type identifier.
//
// expr: The AST expression.
//
// Returns true if expr is an identifier named "error".
func isErrorExpr(expr ast.Expr) bool {
	if ident, ok := expr.(*ast.Ident); ok {
		return ident.Name == "error"
	}
	return false
}

// isErrorDstExpr tests whether a DST expression represents the standard error type identifier.
//
// expr: The DST expression.
//
// Returns true if expr is an identifier named "error".
func isErrorDstExpr(expr dst.Expr) bool {
	if ident, ok := expr.(*dst.Ident); ok {
		return ident.Name == "error"
	}
	return false
}

// nameForDstExpr generates an idiomatic variable name for a given DST type expression.
//
// expr: The DST type expression.
//
// Returns an idiomatic parameter name.
func nameForDstExpr(expr dst.Expr) string {
	if expr == nil {
		return "v"
	}
	core := unwrapDstExpr(expr)
	var typeName string
	switch t := core.(type) {
	case *dst.Ident:
		typeName = t.Name
	case *dst.SelectorExpr:
		typeName = t.Sel.Name
		if x, ok := t.X.(*dst.Ident); ok {
			full := x.Name + "." + t.Sel.Name
			if val, ok := defaultTypeMap[full]; ok {
				return val
			}
		}
	default:
		return "v"
	}
	if val, ok := defaultTypeMap[typeName]; ok {
		return val
	}
	return toVariableName(typeName)
}

// unwrapDstExpr unwraps star and array expressions from a DST type expression.
//
// e: The DST expression to unwrap.
//
// Returns the inner expression.
func unwrapDstExpr(e dst.Expr) dst.Expr {
	switch u := e.(type) {
	case *dst.StarExpr:
		return unwrapDstExpr(u.X)
	case *dst.ArrayType:
		return unwrapDstExpr(u.Elt)
	}
	return e
}
