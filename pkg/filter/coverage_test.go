package filter

import (
	"bufio"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"testing"
)

func TestMatchesFile_ReadError(t *testing.T) {
	fset := token.NewFileSet()
	f := fset.AddFile("/path/does/not/exist.go", -1, 1)
	pos := f.Pos(1)
	flt := New(nil, nil)
	if _, err := flt.MatchesFile(fset, pos); err == nil {
		t.Fatal("expected error for missing file")
	}
}

func TestMatchesFile_FileNotInFset(t *testing.T) {
	fset := token.NewFileSet()
	other := token.NewFileSet()
	f := other.AddFile("/tmp/other.go", -1, 1)
	pos := f.Pos(1)
	flt := New(nil, nil)
	if ok, err := flt.MatchesFile(fset, pos); err != nil || ok {
		t.Fatalf("expected false/nil when file not in fset, got ok=%v err=%v", ok, err)
	}
}

func TestIsGeneratedFile_ScannerErr(t *testing.T) {
	tmpDir := t.TempDir()
	path := tmpDir + "/long.go"
	longLine := make([]byte, bufio.MaxScanTokenSize+10)
	for i := range longLine {
		longLine[i] = 'a'
	}
	if err := os.WriteFile(path, longLine, 0644); err != nil {
		t.Fatalf("write file: %v", err)
	}
	if _, err := isGeneratedFile(path); err == nil {
		t.Fatal("expected scanner error for long line")
	}
}

func TestIsTestingTypeBranches(t *testing.T) {
	cases := []struct {
		name string
		expr ast.Expr
		want bool
	}{
		{name: "NotStar", expr: &ast.Ident{Name: "testing"}, want: false},
		{name: "StarNonSelector", expr: &ast.StarExpr{X: &ast.Ident{Name: "T"}}, want: false},
		{name: "SelectorNonIdent", expr: &ast.StarExpr{X: &ast.SelectorExpr{X: &ast.BasicLit{}, Sel: &ast.Ident{Name: "T"}}}, want: false},
		{name: "WrongPkg", expr: &ast.StarExpr{X: &ast.SelectorExpr{X: &ast.Ident{Name: "other"}, Sel: &ast.Ident{Name: "T"}}}, want: false},
		{name: "WrongType", expr: &ast.StarExpr{X: &ast.SelectorExpr{X: &ast.Ident{Name: "testing"}, Sel: &ast.Ident{Name: "M"}}}, want: false},
		{name: "CorrectType", expr: &ast.StarExpr{X: &ast.SelectorExpr{X: &ast.Ident{Name: "testing"}, Sel: &ast.Ident{Name: "T"}}}, want: true},
	}

	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			if got := isTestingType(tt.expr); got != tt.want {
				t.Fatalf("isTestingType()=%v, want %v", got, tt.want)
			}
		})
	}
}

func TestIsHelperMethodCallBranches(t *testing.T) {
	cases := []struct {
		name  string
		call  *ast.CallExpr
		param string
		want  bool
	}{
		{name: "NonSelector", call: &ast.CallExpr{Fun: &ast.Ident{Name: "Helper"}}, param: "t", want: false},
		{name: "WrongMethod", call: &ast.CallExpr{Fun: &ast.SelectorExpr{X: &ast.Ident{Name: "t"}, Sel: &ast.Ident{Name: "Other"}}}, param: "t", want: false},
		{name: "NonIdentReceiver", call: &ast.CallExpr{Fun: &ast.SelectorExpr{X: &ast.BasicLit{}, Sel: &ast.Ident{Name: "Helper"}}}, param: "t", want: false},
		{name: "WrongReceiver", call: &ast.CallExpr{Fun: &ast.SelectorExpr{X: &ast.Ident{Name: "x"}, Sel: &ast.Ident{Name: "Helper"}}}, param: "t", want: false},
		{name: "Match", call: &ast.CallExpr{Fun: &ast.SelectorExpr{X: &ast.Ident{Name: "t"}, Sel: &ast.Ident{Name: "Helper"}}}, param: "t", want: true},
	}

	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			if got := isHelperMethodCall(tt.call, tt.param); got != tt.want {
				t.Fatalf("isHelperMethodCall()=%v, want %v", got, tt.want)
			}
		})
	}
}

func TestIsTestingFunc_MultiNames(t *testing.T) {
	src := `package p
func TestFoo(t, u *testing.T) {}`
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "", src, 0)
	if err != nil {
		t.Fatalf("parse error: %v", err)
	}
	var decl *ast.FuncDecl
	for _, d := range file.Decls {
		if fd, ok := d.(*ast.FuncDecl); ok {
			decl = fd
			break
		}
	}
	if decl == nil {
		t.Fatal("missing func decl")
	}
	if got := isTestingFunc(decl, "T"); got {
		t.Fatal("expected false for multiple names")
	}
}

func TestIsTestingFunc_Branches(t *testing.T) {
	cases := []struct {
		name string
		decl *ast.FuncDecl
		want bool
	}{
		{name: "NoParams", decl: &ast.FuncDecl{Type: &ast.FuncType{Params: &ast.FieldList{}}}, want: false},
		{name: "NonStar", decl: &ast.FuncDecl{Type: &ast.FuncType{Params: &ast.FieldList{List: []*ast.Field{{Names: []*ast.Ident{ast.NewIdent("t")}, Type: ast.NewIdent("testing.T")}}}}}, want: false},
		{name: "NonSelector", decl: &ast.FuncDecl{Type: &ast.FuncType{Params: &ast.FieldList{List: []*ast.Field{{Names: []*ast.Ident{ast.NewIdent("t")}, Type: &ast.StarExpr{X: ast.NewIdent("T")}}}}}}, want: false},
		{name: "PkgNotIdent", decl: &ast.FuncDecl{Type: &ast.FuncType{Params: &ast.FieldList{List: []*ast.Field{{Names: []*ast.Ident{ast.NewIdent("t")}, Type: &ast.StarExpr{X: &ast.SelectorExpr{X: &ast.BasicLit{}, Sel: ast.NewIdent("T")}}}}}}}, want: false},
		{name: "WrongPkg", decl: &ast.FuncDecl{Type: &ast.FuncType{Params: &ast.FieldList{List: []*ast.Field{{Names: []*ast.Ident{ast.NewIdent("t")}, Type: &ast.StarExpr{X: &ast.SelectorExpr{X: ast.NewIdent("other"), Sel: ast.NewIdent("T")}}}}}}}, want: false},
		{name: "WrongTypeName", decl: &ast.FuncDecl{Type: &ast.FuncType{Params: &ast.FieldList{List: []*ast.Field{{Names: []*ast.Ident{ast.NewIdent("t")}, Type: &ast.StarExpr{X: &ast.SelectorExpr{X: ast.NewIdent("testing"), Sel: ast.NewIdent("X")}}}}}}}, want: false},
		{name: "Valid", decl: &ast.FuncDecl{Type: &ast.FuncType{Params: &ast.FieldList{List: []*ast.Field{{Names: []*ast.Ident{ast.NewIdent("t")}, Type: &ast.StarExpr{X: &ast.SelectorExpr{X: ast.NewIdent("testing"), Sel: ast.NewIdent("T")}}}}}}}, want: true},
	}

	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			if got := isTestingFunc(tt.decl, "T"); got != tt.want {
				t.Fatalf("isTestingFunc()=%v, want %v", got, tt.want)
			}
		})
	}
}

func parseTypesHelper(t *testing.T, src string) (*token.FileSet, *ast.File, *types.Info) {
	t.Helper()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "main.go", src, 0)
	if err != nil {
		t.Fatalf("parser error: %v", err)
	}
	info := &types.Info{
		Types:      make(map[ast.Expr]types.TypeAndValue),
		Defs:       make(map[*ast.Ident]types.Object),
		Uses:       make(map[*ast.Ident]types.Object),
		Selections: make(map[*ast.SelectorExpr]*types.Selection),
	}
	conf := types.Config{Importer: importer.Default()}
	if _, err := conf.Check("main", fset, []*ast.File{file}, info); err != nil {
		t.Fatalf("type check error: %v", err)
	}
	return fset, file, info
}

func TestReadExcludes_TooLongLine(t *testing.T) {
	tmpDir := t.TempDir()
	path := filepath.Join(tmpDir, "long.txt")
	longLine := make([]byte, bufio.MaxScanTokenSize+10)
	for i := range longLine {
		longLine[i] = 'a'
	}
	if err := os.WriteFile(path, longLine, 0644); err != nil {
		t.Fatalf("failed to write long file: %v", err)
	}
	if _, err := ReadExcludes(path); err == nil {
		t.Error("expected error for line exceeding max token size")
	}
}

func TestParseIgnorePackages_EmptyPattern(t *testing.T) {
	m, err := ParseIgnorePackages(",my/pkg:, ,other,", "")
	if err != nil {
		t.Fatalf("ParseIgnorePackages failed: %v", err)
	}
	if re, ok := m["my/pkg"]; !ok || re == nil || !re.MatchString("Any") {
		t.Errorf("expected wildcard match for empty pattern after colon")
	}
}

func TestEmbedded_EdgeBranches(t *testing.T) {
	if ts, ok := walkThroughEmbeddedInterfaces(nil); ok || ts != nil {
		t.Error("expected nil, false for nil selection")
	}

	src := `package main

import "io"

type S struct { F int }
func (S) M() {}

type Outer struct { io.Reader }

type Sub interface { M2() }
type Super interface { Sub }

func run() {
	s := S{}
	_ = s.F
	s.M()

	var o Outer
	o.Read(nil)

	var sup Super
	sup.M2()
}
`
	_, file, info := parseTypesHelper(t, src)

	var selF, selM, selRead, selM2 *ast.SelectorExpr
	ast.Inspect(file, func(n ast.Node) bool {
		if sel, ok := n.(*ast.SelectorExpr); ok {
			switch sel.Sel.Name {
			case "F":
				selF = sel
			case "M":
				selM = sel
			case "Read":
				selRead = sel
			case "M2":
				selM2 = sel
			}
		}
		return true
	})

	if selF == nil || selM == nil || selRead == nil || selM2 == nil {
		t.Fatal("expected selections not found")
	}

	// 1. Selection on field (not a func)
	selectionF := info.Selections[selF]
	if ts, ok := walkThroughEmbeddedInterfaces(selectionF); ok || ts != nil {
		t.Error("expected false for field selection")
	}

	// 2. Selection on struct method (not an interface receiver)
	selectionM := info.Selections[selM]
	if ts, ok := walkThroughEmbeddedInterfaces(selectionM); ok || ts != nil {
		t.Error("expected false for struct method selection")
	}

	// 3. Selection on embedded interface in struct (indexes > 1)
	selectionRead := info.Selections[selRead]
	if ts, ok := walkThroughEmbeddedInterfaces(selectionRead); !ok || len(ts) == 0 {
		t.Errorf("expected true for embedded interface selection, got %v, %v", ts, ok)
	}

	// 4. Break branch when getEmbeddedInterfaceDefiningMethodFn returns not found
	selectionM2 := info.Selections[selM2]
	origEmbedFn := getEmbeddedInterfaceDefiningMethodFn
	getEmbeddedInterfaceDefiningMethodFn = func(*types.Interface, *types.Func) (*types.Named, bool) {
		return nil, false
	}
	if ts, ok := walkThroughEmbeddedInterfaces(selectionM2); !ok || len(ts) != 1 {
		t.Errorf("expected break and return 1 type when not found, got %v, %v", ts, ok)
	}
	getEmbeddedInterfaceDefiningMethodFn = origEmbedFn

	// Direct tests on definesMethod and getEmbeddedInterfaceDefiningMethod
	pkg := types.NewPackage("p", "p")
	fnA := types.NewFunc(token.NoPos, pkg, "A", types.NewSignatureType(nil, nil, nil, nil, nil, false))
	fnB := types.NewFunc(token.NoPos, pkg, "B", types.NewSignatureType(nil, nil, nil, nil, nil, false))
	ifaceA := types.NewInterfaceType([]*types.Func{fnA}, nil)
	ifaceA.Complete()

	if definesMethod(ifaceA, fnB) {
		t.Error("expected definesMethod to return false for non-member func")
	}
	if named, found := getEmbeddedInterfaceDefiningMethod(ifaceA, fnB); found || named != nil {
		t.Error("expected getEmbeddedInterfaceDefiningMethod to return false when no embedded matches")
	}
}

func TestMatchesCall_EdgeBranches(t *testing.T) {
	src := `package main

import (
	"bytes"
)

func myFunc() error { return nil }

type S struct {
	fn func()
}

func (S) Method() error { return nil }

func run() {
	myFunc()
	(func() {})()

	var s S
	s.fn()
	s.Method()

	var buf bytes.Buffer
	buf.Write([]byte("data"))
}
`
	_, file, info := parseTypesHelper(t, src)

	var callMyFunc, callAnon, callSfn, callMethod, callBufWrite *ast.CallExpr
	ast.Inspect(file, func(n ast.Node) bool {
		if c, ok := n.(*ast.CallExpr); ok {
			switch fn := c.Fun.(type) {
			case *ast.Ident:
				if fn.Name == "myFunc" {
					callMyFunc = c
				}
			case *ast.ParenExpr:
				callAnon = c
			case *ast.SelectorExpr:
				switch fn.Sel.Name {
				case "fn":
					callSfn = c
				case "Method":
					callMethod = c
				case "Write":
					callBufWrite = c
				}
			}
		}
		return true
	})

	if callMyFunc == nil || callAnon == nil || callSfn == nil || callMethod == nil || callBufWrite == nil {
		t.Fatal("calls not found")
	}

	flt := New(nil, nil)

	// 1. MatchesSymbol(fn) branch
	fltSym := New(nil, []string{"main.myFunc"})
	if !fltSym.MatchesCall(info, callMyFunc) {
		t.Error("expected MatchesCall to return true for symbol match")
	}

	// 2. matchesPackageIgnore(fn) branch
	re, err := ParseIgnorePackages("main:.*", "")
	if err != nil {
		t.Fatalf("ParseIgnorePackages failed: %v", err)
	}
	fltPkg := New(nil, nil)
	fltPkg.SetIgnorePackages(re)
	if !fltPkg.MatchesCall(info, callMyFunc) {
		t.Error("expected MatchesCall to return true for package ignore match")
	}

	// 3. Anonymous call (len(names) == 0)
	if flt.MatchesCall(info, callAnon) {
		t.Error("expected MatchesCall to return false for anonymous func")
	}

	// 4. selectorAndFunc where obj is *types.Var (s.fn())
	if flt.MatchesCall(info, callSfn) {
		t.Error("expected MatchesCall false for s.fn() without exclusions")
	}

	// 5. namesForExcludeCheck with !hasSel (callMyFunc)
	fltExact := New(nil, nil)
	fltExact.SetExactSymbols([]string{"main.myFunc"})
	if !fltExact.MatchesCall(info, callMyFunc) {
		t.Error("expected direct ident call to match exact symbol")
	}

	// 6. namesForExcludeCheck where walkThroughEmbeddedInterfaces returns false (concrete method s.Method())
	fltMethod := New(nil, nil)
	fltMethod.SetExactSymbols([]string{"(main.S).Method"})
	if !fltMethod.MatchesCall(info, callMethod) {
		t.Error("expected concrete method to match exact symbol")
	}

	// 7. Glob pattern match in symbolGlobs for method
	fltGlob := New(nil, []string{"(*bytes.Buffer).*"})
	if !fltGlob.MatchesCall(info, callBufWrite) {
		t.Error("expected buf.Write to match glob pattern")
	}

	// 8. fullName with nil fn
	if flt.fullName(info, nil, nil, nil) != "" {
		t.Error("expected empty string for nil fn in fullName")
	}

	// 9. namesForExcludeCheck with nil fn
	if names := flt.namesForExcludeCheck(info, nil, nil, nil, false); names != nil {
		t.Error("expected nil names when fn is nil")
	}

	// 10. argName with nil TypeOf
	if flt.argName(info, &ast.Ident{Name: "untyped"}) != "" {
		t.Error("expected empty string for untyped expression in argName")
	}

	// 11. selectorAndFunc where obj is nil or fun is non-ident/non-selector
	selNil := &ast.SelectorExpr{X: ast.NewIdent("x"), Sel: ast.NewIdent("y")}
	if _, _, ok := flt.selectorAndFunc(info, &ast.CallExpr{Fun: selNil}); ok {
		t.Error("expected false for unmapped selector")
	}
	idNil := ast.NewIdent("unmapped")
	if _, _, ok := flt.selectorAndFunc(info, &ast.CallExpr{Fun: idNil}); ok {
		t.Error("expected false for unmapped ident")
	}
}
