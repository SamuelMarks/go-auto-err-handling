package filter

import (
	"fmt"
	"go/ast"
	"go/types"
)

// WalkThroughEmbeddedInterfaces returns a slice of interface types that must be traversed
// to reach the actual definition of the method selected by the given selector expression.
//
// info: Type information containing AST selections.
// sel: Selector expression representing the method call.
//
// Returns a slice of traversed interface types and true if successfully resolved.
func WalkThroughEmbeddedInterfaces(info *types.Info, sel *ast.SelectorExpr) ([]types.Type, bool) {
	if info == nil || sel == nil {
		return nil, false
	}
	selection, ok := info.Selections[sel]
	if !ok {
		return nil, false
	}
	return walkThroughEmbeddedInterfaces(selection)
}

var getEmbeddedInterfaceDefiningMethodFn = getEmbeddedInterfaceDefiningMethod

// walkThroughEmbeddedInterfaces traces the embedded interfaces in a selection to find
// the complete chain of interfaces that embed and define the selected method.
//
// sel: The types.Selection describing the method receiver and path.
//
// Returns a slice of interface types and true if an interface definition was found.
func walkThroughEmbeddedInterfaces(sel *types.Selection) ([]types.Type, bool) {
	if sel == nil {
		return nil, false
	}
	fn, ok := sel.Obj().(*types.Func)
	if !ok {
		return nil, false
	}

	currentT := sel.Recv()
	indexes := sel.Index()
	if len(indexes) > 1 {
		for _, fieldIndex := range indexes[:len(indexes)-1] {
			currentT = getTypeAtFieldIndex(currentT, fieldIndex)
		}
	}

	interfaceT, ok := maybeUnname(maybeUnalias(currentT)).(*types.Interface)
	if !ok {
		return nil, false
	}

	result := []types.Type{currentT}

	for !explicitlyDefinesMethod(interfaceT, fn) {
		namedInterfaceT, found := getEmbeddedInterfaceDefiningMethodFn(interfaceT, fn)
		if !found {
			break
		}
		result = append(result, namedInterfaceT)
		interfaceT = namedInterfaceT.Underlying().(*types.Interface)
	}

	return result, true
}

// getTypeAtFieldIndex retrieves the field type at a given index from a struct type, dereferencing and unaliasing if necessary.
//
// startingAt: The base struct or pointer-to-struct type.
// fieldIndex: The index of the field to retrieve.
//
// Returns the field's types.Type.
func getTypeAtFieldIndex(startingAt types.Type, fieldIndex int) types.Type {
	t := maybeDereference(maybeUnalias(startingAt))
	t = maybeUnname(maybeUnalias(t))
	s, ok := t.(*types.Struct)
	if !ok {
		panic(fmt.Sprintf("cannot get Field of a type that is not a struct, got a %T", t))
	}

	return s.Field(fieldIndex).Type()
}

// getEmbeddedInterfaceDefiningMethod searches an interface's direct embeddings for one that defines the target method.
//
// interfaceT: The outer interface type to inspect.
// fn: The target method function to search for.
//
// Returns the named embedded interface and true if found, or nil and false otherwise.
func getEmbeddedInterfaceDefiningMethod(interfaceT *types.Interface, fn *types.Func) (*types.Named, bool) {
	for i := 0; i < interfaceT.NumEmbeddeds(); i++ {
		embedded := interfaceT.Embedded(i)
		if embedded != nil && definesMethod(embedded.Underlying().(*types.Interface), fn) {
			return embedded, true
		}
	}
	return nil, false
}

// explicitlyDefinesMethod checks whether an interface explicitly defines the method rather than inheriting it.
//
// interfaceT: The interface to inspect.
// fn: The target method.
//
// Returns true if the method is explicitly defined in interfaceT.
func explicitlyDefinesMethod(interfaceT *types.Interface, fn *types.Func) bool {
	for i := 0; i < interfaceT.NumExplicitMethods(); i++ {
		if interfaceT.ExplicitMethod(i) == fn {
			return true
		}
	}
	return false
}

// definesMethod checks whether an interface defines the given method in its complete method set.
//
// interfaceT: The interface to inspect.
// fn: The target method.
//
// Returns true if the method is part of the interface's method set.
func definesMethod(interfaceT *types.Interface, fn *types.Func) bool {
	for i := 0; i < interfaceT.NumMethods(); i++ {
		if interfaceT.Method(i) == fn {
			return true
		}
	}
	return false
}

// maybeDereference unwraps pointer types to their element type.
//
// t: The type to unwrap.
//
// Returns the element type if t is a pointer, otherwise t unchanged.
func maybeDereference(t types.Type) types.Type {
	p, ok := t.(*types.Pointer)
	if ok {
		return p.Elem()
	}
	return t
}

// maybeUnname unwraps named types to their underlying type.
//
// t: The type to unwrap.
//
// Returns the underlying type if t is named, otherwise t unchanged.
func maybeUnname(t types.Type) types.Type {
	n, ok := t.(*types.Named)
	if ok {
		return n.Underlying()
	}
	return t
}

// maybeUnalias resolves any type alias to its target type.
//
// t: The type to unalias.
//
// Returns the unaliased types.Type.
func maybeUnalias(t types.Type) types.Type {
	return types.Unalias(t)
}
