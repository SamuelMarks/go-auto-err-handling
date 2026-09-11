package analysis

import (
	"go/token"
	"testing"
)

// TestSortPointsAndUniquePoints tests sorting and deduplication of InjectionPoints.
func TestSortPointsAndUniquePoints(t *testing.T) {
	// Empty and single element checks
	SortPoints(nil, nil)
	SortPoints(nil, []InjectionPoint{{}})

	if len(UniquePoints(nil)) != 0 {
		t.Error("expected 0 for nil")
	}
	single := []InjectionPoint{{Pos: 1}}
	if len(UniquePoints(single)) != 1 {
		t.Error("expected 1 for single")
	}

	// Setup FileSet with multiple files and lines
	fset := token.NewFileSet()
	f1 := fset.AddFile("a.go", -1, 100)
	f1.AddLine(10)
	f2 := fset.AddFile("b.go", -1, 100)
	f2.AddLine(20)

	pt1 := InjectionPoint{Pos: f1.Pos(5), Kind: KindCall}
	pt2 := InjectionPoint{Pos: f1.Pos(15), Kind: KindCall}
	pt3 := InjectionPoint{Pos: f2.Pos(5), Kind: KindCall}
	ptDuplicate := InjectionPoint{Pos: f1.Pos(5), Kind: KindCall}
	ptDifferentKind := InjectionPoint{Pos: f1.Pos(5), Kind: KindTypeAssert}

	points := []InjectionPoint{pt3, pt2, pt1, ptDuplicate, ptDifferentKind}

	SortPoints(fset, points)

	// After sorting:
	// a.go pos 5 KindCall (first of duplicates)
	// a.go pos 5 KindTypeAssert
	// a.go pos 15 KindCall
	// b.go pos 5 KindCall

	unique := UniquePoints(points)
	if len(unique) != 4 {
		t.Fatalf("expected 4 unique points after deduplication, got %d", len(unique))
	}

	// Test sort without fset (fallback to raw Pos)
	rawPoints := []InjectionPoint{
		{Pos: 20, Kind: KindCall},
		{Pos: 10, Kind: KindCall},
	}
	SortPoints(nil, rawPoints)
	if rawPoints[0].Pos != 10 || rawPoints[1].Pos != 20 {
		t.Errorf("expected raw pos sort order 10, 20, got %d, %d", rawPoints[0].Pos, rawPoints[1].Pos)
	}

	// Test sort with same line, different column
	fCol := fset.AddFile("col.go", -1, 100)
	ptCol1 := InjectionPoint{Pos: fCol.Pos(2)}
	ptCol2 := InjectionPoint{Pos: fCol.Pos(5)}
	colPoints := []InjectionPoint{ptCol2, ptCol1}
	SortPoints(fset, colPoints)
	if colPoints[0].Pos != ptCol1.Pos {
		t.Error("expected column-based sort")
	}
}
