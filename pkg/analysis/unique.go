// Package analysis performs AST inspection, type checking, and injection point detection.
package analysis

import (
	"go/token"
	"sort"
)

// SortPoints sorts a slice of InjectionPoints deterministically by file, line, column, and position.
//
// fset: FileSet used to resolve positions. If nil, positions are compared by token.Pos.
// points: Slice of injection points to sort in-place.
func SortPoints(fset *token.FileSet, points []InjectionPoint) {
	if len(points) <= 1 {
		return
	}
	sort.SliceStable(points, func(i, j int) bool {
		p1 := points[i]
		p2 := points[j]
		if fset != nil && p1.Pos.IsValid() && p2.Pos.IsValid() {
			pos1 := fset.Position(p1.Pos)
			pos2 := fset.Position(p2.Pos)
			if pos1.Filename != pos2.Filename {
				return pos1.Filename < pos2.Filename
			}
			if pos1.Line != pos2.Line {
				return pos1.Line < pos2.Line
			}
			if pos1.Column != pos2.Column {
				return pos1.Column < pos2.Column
			}
		}
		if p1.Pos != p2.Pos {
			return p1.Pos < p2.Pos
		}
		return p1.Kind < p2.Kind
	})
}

// UniquePoints deduplicates adjacent identical injection points in-place, assuming the slice is sorted.
//
// points: Slice of sorted injection points.
//
// Returns the compacted slice with duplicates removed.
func UniquePoints(points []InjectionPoint) []InjectionPoint {
	if len(points) <= 1 {
		return points
	}
	result := make([]InjectionPoint, 1, len(points))
	result[0] = points[0]
	for _, pt := range points[1:] {
		prev := result[len(result)-1]
		if pt.Pos == prev.Pos && pt.Kind == prev.Kind && pt.Call == prev.Call && pt.TypeAssert == prev.TypeAssert {
			continue
		}
		result = append(result, pt)
	}
	return result
}
