package report

import (
	"bytes"
	"errors"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SamuelMarks/go-auto-err-handling/pkg/analysis"
	"golang.org/x/tools/go/packages"
)

// errWriter simulates an io.Writer that always fails.
type errWriter struct{}

func (errWriter) Write(p []byte) (int, error) {
	return 0, errors.New("write failure")
}

// TestFormatErrorLine verifies diagnostic formatting in relative, absolute, and verbose modes.
func TestFormatErrorLine(t *testing.T) {
	tmpDir := t.TempDir()
	filePath := filepath.Join(tmpDir, "sample.go")
	src := `package main

import "fmt"

func main() {
	fmt.Println("test")
}
`
	if err := os.WriteFile(filePath, []byte(src), 0644); err != nil {
		t.Fatalf("failed to write sample: %v", err)
	}

	fset := token.NewFileSet()
	parsedFile, err := parser.ParseFile(fset, filePath, src, 0)
	if err != nil {
		t.Fatalf("failed to parse: %v", err)
	}

	var call *ast.CallExpr
	ast.Inspect(parsedFile, func(n ast.Node) bool {
		if c, ok := n.(*ast.CallExpr); ok {
			call = c
		}
		return true
	})

	if call == nil {
		t.Fatal("expected call expression")
	}

	pt := analysis.InjectionPoint{
		File: parsedFile,
		Call: call,
		Kind: analysis.KindCall,
		Pos:  call.Pos(),
	}

	// 1. Relative Mode
	relLine := FormatErrorLine(fset, pt, false, false)
	if !strings.Contains(relLine, "fmt.Println") {
		t.Errorf("expected line content in output, got %q", relLine)
	}

	// 2. Absolute Mode
	absLine := FormatErrorLine(fset, pt, true, false)
	absPath, err := filepath.Abs(filePath)
	if err != nil {
		t.Fatalf("failed to resolve absolute path: %v", err)
	}
	if !strings.Contains(absLine, absPath) {
		t.Errorf("expected absolute path in output, got %q", absLine)
	}

	// 3. Verbose Mode
	verbLine := FormatErrorLine(fset, pt, false, true)
	if !strings.Contains(verbLine, "	Println	") {
		t.Errorf("expected selector name in verbose mode, got %q", verbLine)
	}

	// 4. Type assertion verbose mode
	ptAssert := analysis.InjectionPoint{
		File:       parsedFile,
		TypeAssert: &ast.TypeAssertExpr{},
		Kind:       analysis.KindTypeAssert,
		Pos:        call.Pos(),
	}
	assertVerb := FormatErrorLine(fset, ptAssert, false, true)
	if !strings.Contains(assertVerb, "(type assertion)") {
		t.Errorf("expected (type assertion) in verbose mode, got %q", assertVerb)
	}

	// 5. Invalid / nil branches
	if FormatErrorLine(nil, pt, false, false) != "" {
		t.Error("expected empty string for nil fset")
	}
	if FormatErrorLine(fset, analysis.InjectionPoint{}, false, false) != "" {
		t.Error("expected empty string for invalid pos")
	}

	// 6. Column 0 formatting (omits column number: filename:line:\t...)
	fsetNoCol := token.NewFileSet()
	fNoCol := fsetNoCol.AddFile("nocol.go", -1, 10)
	fNoCol.AddLineColumnInfo(0, "nocol.go", 1, 0)
	ptNoCol := analysis.InjectionPoint{
		Pos: fNoCol.Pos(0),
	}
	noColLine := FormatErrorLine(fsetNoCol, ptNoCol, false, false)
	if !strings.HasPrefix(noColLine, "nocol.go:1:\t") {
		t.Errorf("expected no-column format 'nocol.go:1:\\t', got %q", noColLine)
	}
}

// TestFormatErrors verifies batch writing of diagnostic output.
func TestFormatErrors(t *testing.T) {
	tmpDir := t.TempDir()
	filePath := filepath.Join(tmpDir, "sample.go")
	src := "package main\nfunc main() { panic(1) }\n"
	if err := os.WriteFile(filePath, []byte(src), 0644); err != nil {
		t.Fatalf("failed to write sample: %v", err)
	}

	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, filePath, src, 0)
	if err != nil {
		t.Fatalf("failed to parse: %v", err)
	}

	pkg := &packages.Package{
		Fset: fset,
	}

	pt := analysis.InjectionPoint{
		Pkg:  pkg,
		File: file,
		Call: &ast.CallExpr{Fun: ast.NewIdent("panic")},
		Pos:  file.Pos(),
	}

	var buf bytes.Buffer
	FormatErrors(&buf, []*packages.Package{pkg}, []analysis.InjectionPoint{pt}, false, false)
	if !strings.Contains(buf.String(), "sample.go:") {
		t.Errorf("expected output to contain sample.go, got %q", buf.String())
	}

	// Test failing writer
	FormatErrors(errWriter{}, []*packages.Package{pkg}, []analysis.InjectionPoint{pt}, false, false)

	// Nil / empty safety
	FormatErrors(&buf, nil, nil, false, false)
	FormatErrors(&buf, []*packages.Package{pkg}, []analysis.InjectionPoint{}, false, false)
	FormatErrors(nil, nil, []analysis.InjectionPoint{{Pkg: pkg}}, false, false)
	FormatErrors(&buf, []*packages.Package{nil}, []analysis.InjectionPoint{{}}, false, false)
	FormatErrors(&buf, []*packages.Package{}, []analysis.InjectionPoint{{}}, false, false)
}

// TestReadLineAtEdgeCases tests readLineAt helper.
func TestReadLineAtEdgeCases(t *testing.T) {
	ClearLineCache()
	defer ClearLineCache()

	if readLineAt("", 1) != "" {
		t.Error("expected empty string for empty filename")
	}
	if readLineAt("nonexistent.go", 1) != "" {
		t.Error("expected empty string for missing file")
	}
	if readLineAt("sample.go", 0) != "" {
		t.Error("expected empty string for line <= 0")
	}

	tmpDir := t.TempDir()
	filePath := filepath.Join(tmpDir, "short.txt")
	if err := os.WriteFile(filePath, []byte("single line\n"), 0644); err != nil {
		t.Fatalf("failed to write short.txt: %v", err)
	}
	if readLineAt(filePath, 10) != "" {
		t.Error("expected empty string for target line exceeding file lines")
	}

	// Read line 1 (cache miss then hit)
	if got := readLineAt(filePath, 1); got != "single line" {
		t.Errorf("expected 'single line', got %q", got)
	}
	// Read again to hit cache
	if got := readLineAt(filePath, 1); got != "single line" {
		t.Errorf("expected cached 'single line', got %q", got)
	}
}

// TestSelectorNameEdgeCases tests selectorName edge cases.
func TestSelectorNameEdgeCases(t *testing.T) {
	ptIdent := analysis.InjectionPoint{
		Call: &ast.CallExpr{Fun: ast.NewIdent("myFunc")},
	}
	if name := selectorName(ptIdent); name != "myFunc" {
		t.Errorf("expected myFunc, got %q", name)
	}

	ptOther := analysis.InjectionPoint{
		Call: &ast.CallExpr{Fun: &ast.CallExpr{}},
	}
	if name := selectorName(ptOther); name != "" {
		t.Errorf("expected empty string, got %q", name)
	}
}

// TestFormatErrorLine_GetwdError tests fallback when getwdHook fails.
func TestFormatErrorLine_GetwdError(t *testing.T) {
	origGetwd := getwdHook
	defer func() { getwdHook = origGetwd }()

	getwdHook = func() (string, error) {
		return "", errors.New("getwd failed")
	}

	fset := token.NewFileSet()
	parsedFile, err := parser.ParseFile(fset, "main.go", "package main\nfunc main() { panic(1) }", 0)
	if err != nil {
		t.Fatal(err)
	}
	pt := analysis.InjectionPoint{
		File: parsedFile,
		Call: &ast.CallExpr{Fun: ast.NewIdent("panic")},
		Pos:  parsedFile.Pos(),
	}
	line := FormatErrorLine(fset, pt, false, false)
	if !strings.Contains(line, "main.go:1:1") {
		t.Errorf("expected main.go:1:1, got %q", line)
	}
}

// TestFormatErrorLine_TypedFullName tests fully qualified names in verbose mode.
func TestFormatErrorLine_TypedFullName(t *testing.T) {
	fset := token.NewFileSet()
	src := "package main\nimport \"fmt\"\nfunc main() { fmt.Println(1) }\n"
	parsedFile, err := parser.ParseFile(fset, "main.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}

	conf := types.Config{Importer: importer.Default()}
	info := &types.Info{
		Defs:  make(map[*ast.Ident]types.Object),
		Uses:  make(map[*ast.Ident]types.Object),
		Types: make(map[ast.Expr]types.TypeAndValue),
	}
	pkg, err := conf.Check("main", fset, []*ast.File{parsedFile}, info)
	if err != nil {
		t.Fatal(err)
	}

	var call *ast.CallExpr
	ast.Inspect(parsedFile, func(n ast.Node) bool {
		if c, ok := n.(*ast.CallExpr); ok {
			call = c
		}
		return true
	})

	packagesPkg := &packages.Package{
		Fset:      fset,
		Types:     pkg,
		TypesInfo: info,
	}

	pt := analysis.InjectionPoint{
		Pkg:  packagesPkg,
		File: parsedFile,
		Call: call,
		Pos:  call.Pos(),
	}

	line := FormatErrorLine(fset, pt, false, true)
	if !strings.Contains(line, "fmt.Println") {
		t.Errorf("expected full name fmt.Println in verbose mode, got %q", line)
	}

	// Direct ident call with TypesInfo
	srcIdent := "package main\nfunc localFunc() {}\nfunc main() { localFunc() }\n"
	fileIdent, err := parser.ParseFile(fset, "ident.go", srcIdent, 0)
	if err != nil {
		t.Fatalf("parser.ParseFile failed: %v", err)
	}
	infoIdent := &types.Info{
		Defs: make(map[*ast.Ident]types.Object),
		Uses: make(map[*ast.Ident]types.Object),
	}
	pkgIdent, err := conf.Check("main", fset, []*ast.File{fileIdent}, infoIdent)
	if err != nil {
		t.Fatalf("conf.Check failed: %v", err)
	}
	var callIdent *ast.CallExpr
	ast.Inspect(fileIdent, func(n ast.Node) bool {
		if c, ok := n.(*ast.CallExpr); ok {
			callIdent = c
		}
		return true
	})
	ptIdent := analysis.InjectionPoint{
		Pkg: &packages.Package{
			Fset:      fset,
			Types:     pkgIdent,
			TypesInfo: infoIdent,
		},
		File: fileIdent,
		Call: callIdent,
		Pos:  callIdent.Pos(),
	}
	lineIdent := FormatErrorLine(fset, ptIdent, false, true)
	if !strings.Contains(lineIdent, "main.localFunc") {
		t.Errorf("expected main.localFunc in verbose mode, got %q", lineIdent)
	}
}

// TestSelectorName_UntypedInTypesInfo tests fallback to selector/ident name when info.ObjectOf is nil.
func TestSelectorName_UntypedInTypesInfo(t *testing.T) {
	pkg := &packages.Package{
		TypesInfo: &types.Info{
			Defs: make(map[*ast.Ident]types.Object),
			Uses: make(map[*ast.Ident]types.Object),
		},
	}
	selCall := &ast.CallExpr{
		Fun: &ast.SelectorExpr{
			X:   ast.NewIdent("pkg"),
			Sel: ast.NewIdent("Method"),
		},
	}
	name := selectorName(analysis.InjectionPoint{Pkg: pkg, Call: selCall})
	if name != "Method" {
		t.Errorf("expected Method, got %q", name)
	}

	idCall := &ast.CallExpr{
		Fun: ast.NewIdent("Local"),
	}
	nameId := selectorName(analysis.InjectionPoint{Pkg: pkg, Call: idCall})
	if nameId != "Local" {
		t.Errorf("expected Local, got %q", nameId)
	}
}
