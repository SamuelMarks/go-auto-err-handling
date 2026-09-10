package report

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SamuelMarks/go-auto-err-handling/pkg/analysis"
	"golang.org/x/tools/go/packages"
)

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
	absPath, _ := filepath.Abs(filePath)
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

	// Nil / empty safety
	FormatErrors(&buf, nil, nil, false, false)
	FormatErrors(&buf, []*packages.Package{pkg}, []analysis.InjectionPoint{}, false, false)
	FormatErrors(nil, nil, []analysis.InjectionPoint{{Pkg: pkg}}, false, false)
	FormatErrors(&buf, []*packages.Package{nil}, []analysis.InjectionPoint{{}}, false, false)
	FormatErrors(&buf, []*packages.Package{}, []analysis.InjectionPoint{{}}, false, false)
}

// TestReadLineAtEdgeCases tests readLineAt helper.
func TestReadLineAtEdgeCases(t *testing.T) {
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
