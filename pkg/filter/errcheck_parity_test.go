package filter

import (
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"testing"
)

func parseAndTypeCheck(t *testing.T, src string) (*token.FileSet, *ast.File, *types.Info) {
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

	conf := types.Config{
		Importer: importer.Default(),
	}
	_, err = conf.Check("main", fset, []*ast.File{file}, info)
	if err != nil {
		t.Fatalf("type check error: %v", err)
	}

	return fset, file, info
}

// TestReadExcludes verifies parsing of exclusion files.
func TestReadExcludes(t *testing.T) {
	tmpDir := t.TempDir()
	path := filepath.Join(tmpDir, "excludes.txt")

	content := `
// Comment line
# Another comment
fmt.Fprintf(os.Stderr)

(*bytes.Buffer).Write
`
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatalf("failed to write excludes: %v", err)
	}

	excludes, err := ReadExcludes(path)
	if err != nil {
		t.Fatalf("ReadExcludes failed: %v", err)
	}

	expected := []string{"fmt.Fprintf(os.Stderr)", "(*bytes.Buffer).Write"}
	if len(excludes) != len(expected) {
		t.Fatalf("expected %d excludes, got %d", len(expected), len(excludes))
	}
	for i, exp := range expected {
		if excludes[i] != exp {
			t.Errorf("expected %q, got %q", exp, excludes[i])
		}
	}

	// Missing file returns error
	if _, err := ReadExcludes(filepath.Join(tmpDir, "nonexistent.txt")); err == nil {
		t.Error("expected error for missing file, got nil")
	}
}

// TestParseIgnorePackages verifies legacy ignore flag parsing.
func TestParseIgnorePackages(t *testing.T) {
	ignore := "fmt:Print.*, bytes:"
	ignorePkg := "os, io"

	m, err := ParseIgnorePackages(ignore, ignorePkg)
	if err != nil {
		t.Fatalf("ParseIgnorePackages failed: %v", err)
	}

	if _, ok := m["os"]; !ok || m["os"] != nil {
		t.Errorf("expected os to be nil regex, got %v", m["os"])
	}
	if _, ok := m["io"]; !ok || m["io"] != nil {
		t.Errorf("expected io to be nil regex, got %v", m["io"])
	}
	if re, ok := m["fmt"]; !ok || re == nil || !re.MatchString("Println") {
		t.Errorf("expected fmt to match Println")
	}
	if re, ok := m["bytes"]; !ok || re == nil || !re.MatchString("Anything") {
		t.Errorf("expected bytes to match wildcard")
	}

	// Bad regex returns error
	if _, err := ParseIgnorePackages("bad:[a-z", ""); err == nil {
		t.Error("expected error for invalid regex, got nil")
	}
}

// TestFilter_ArgumentAwareExclusions verifies first argument matching.
func TestFilter_ArgumentAwareExclusions(t *testing.T) {
	src := `package main

import (
	"bytes"
	"fmt"
	"os"
)

func run() {
	var buf bytes.Buffer
	fmt.Fprintf(os.Stderr, "err")
	fmt.Fprintf(&buf, "buf")
	fmt.Fprintf(os.Stdout, "out")
}
`
	_, file, info := parseAndTypeCheck(t, src)

	flt := New(nil, nil)
	flt.SetExactSymbols([]string{
		"fmt.Fprintf(os.Stderr)",
		"fmt.Fprintf(*bytes.Buffer)",
	})

	var calls []*ast.CallExpr
	ast.Inspect(file, func(n ast.Node) bool {
		if c, ok := n.(*ast.CallExpr); ok {
			calls = append(calls, c)
		}
		return true
	})

	if len(calls) != 3 {
		t.Fatalf("expected 3 calls, got %d", len(calls))
	}

	// Call 1: fmt.Fprintf(os.Stderr) -> should be excluded
	if !flt.MatchesCall(info, calls[0]) {
		t.Error("expected fmt.Fprintf(os.Stderr) to be excluded")
	}

	// Call 2: fmt.Fprintf(&buf) -> should be excluded
	if !flt.MatchesCall(info, calls[1]) {
		t.Error("expected fmt.Fprintf(&buf) to be excluded")
	}

	// Call 3: fmt.Fprintf(os.Stdout) -> should NOT be excluded
	if flt.MatchesCall(info, calls[2]) {
		t.Error("expected fmt.Fprintf(os.Stdout) NOT to be excluded")
	}
}

// TestFilter_EmbeddedInterfaces verifies matching through embedded interfaces.
func TestFilter_EmbeddedInterfaces(t *testing.T) {
	src := `package main

import (
	"crypto/sha256"
)

func run() {
	h := sha256.New()
	h.Write([]byte("data"))
}
`
	_, file, info := parseAndTypeCheck(t, src)

	flt := New(nil, nil)
	flt.SetExactSymbols([]string{
		"(hash.Hash).Write",
	})

	var writeCall *ast.CallExpr
	ast.Inspect(file, func(n ast.Node) bool {
		if c, ok := n.(*ast.CallExpr); ok {
			if sel, ok := c.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Write" {
				writeCall = c
			}
		}
		return true
	})

	if writeCall == nil {
		t.Fatal("expected writeCall to be found")
	}

	if !flt.MatchesCall(info, writeCall) {
		t.Error("expected (hash.Hash).Write to match through embedded interface")
	}

	// Test public WalkThroughEmbeddedInterfaces wrapper
	sel := writeCall.Fun.(*ast.SelectorExpr)
	ifaceTypes, ok := WalkThroughEmbeddedInterfaces(info, sel)
	if !ok || len(ifaceTypes) == 0 {
		t.Errorf("expected WalkThroughEmbeddedInterfaces to return types, got %v, %v", ifaceTypes, ok)
	}

	// Nil / non-selection safety
	if _, ok := WalkThroughEmbeddedInterfaces(nil, nil); ok {
		t.Error("expected false for nil WalkThroughEmbeddedInterfaces")
	}
	if _, ok := WalkThroughEmbeddedInterfaces(info, &ast.SelectorExpr{}); ok {
		t.Error("expected false for unmapped selector")
	}
}

// TestFilter_ConcreteStructEmbeddingInterface verifies that both concrete struct names
// and embedded interface names match when a struct embeds an interface.
func TestFilter_ConcreteStructEmbeddingInterface(t *testing.T) {
	src := `package main

import "io"

type MyWriter struct {
	io.Writer
}

func run(mw *MyWriter) {
	mw.Write([]byte("data"))
}
`
	_, file, info := parseAndTypeCheck(t, src)

	var writeCall *ast.CallExpr
	ast.Inspect(file, func(n ast.Node) bool {
		if c, ok := n.(*ast.CallExpr); ok {
			if sel, ok := c.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Write" {
				writeCall = c
			}
		}
		return true
	})

	if writeCall == nil {
		t.Fatal("expected writeCall to be found")
	}

	// 1. Match by concrete struct method name
	fltConcrete := New(nil, nil)
	fltConcrete.SetExactSymbols([]string{"(*main.MyWriter).Write"})
	if !fltConcrete.MatchesCall(info, writeCall) {
		t.Error("expected (*main.MyWriter).Write to match through exact concrete symbol")
	}

	// 2. Match by embedded interface method name
	fltIface := New(nil, nil)
	fltIface.SetExactSymbols([]string{"(io.Writer).Write"})
	if !fltIface.MatchesCall(info, writeCall) {
		t.Error("expected (io.Writer).Write to match through embedded interface symbol")
	}
}

// TestFilter_MethodWithArgMatching verifies method receiver exclusion with argument type matching.
func TestFilter_MethodWithArgMatching(t *testing.T) {
	src := `package main

import (
	"bytes"
	"io"
)

type CustomWriter struct{}

func (cw *CustomWriter) WriteTo(w io.Writer) error {
	return nil
}

func run() {
	var cw CustomWriter
	var buf bytes.Buffer
	cw.WriteTo(&buf)
}
`
	_, file, info := parseAndTypeCheck(t, src)

	var call *ast.CallExpr
	ast.Inspect(file, func(n ast.Node) bool {
		if c, ok := n.(*ast.CallExpr); ok {
			if sel, ok := c.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "WriteTo" {
				call = c
			}
		}
		return true
	})

	if call == nil {
		t.Fatal("expected WriteTo call to be found")
	}

	flt := New(nil, nil)
	flt.SetExactSymbols([]string{"(*main.CustomWriter).WriteTo(*bytes.Buffer)"})
	if !flt.MatchesCall(info, call) {
		t.Error("expected (*main.CustomWriter).WriteTo(*bytes.Buffer) to match")
	}

	fltDifferentArg := New(nil, nil)
	fltDifferentArg.SetExactSymbols([]string{"(*main.CustomWriter).WriteTo(*strings.Builder)"})
	if fltDifferentArg.MatchesCall(info, call) {
		t.Error("expected (*main.CustomWriter).WriteTo(*strings.Builder) NOT to match")
	}
}

// TestFilter_ArgNameIdent verifies argName with dot-imported or direct ident for os.Stdout.
func TestFilter_ArgNameIdent(t *testing.T) {
	src := `package main

import . "os"
import "fmt"

func run() {
	fmt.Fprintln(Stdout, "data")
}
`
	_, file, info := parseAndTypeCheck(t, src)

	var call *ast.CallExpr
	ast.Inspect(file, func(n ast.Node) bool {
		if c, ok := n.(*ast.CallExpr); ok {
			if sel, ok := c.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Fprintln" {
				call = c
			}
		}
		return true
	})

	if call == nil {
		t.Fatal("expected Fprintln call to be found")
	}

	flt := New(nil, nil)
	flt.SetExactSymbols([]string{"fmt.Fprintln(os.Stdout)"})
	if !flt.MatchesCall(info, call) {
		t.Error("expected fmt.Fprintln(os.Stdout) to match with dot-imported Stdout")
	}
}

// TestFilter_IgnoreTestsAndGenerated verifies test and generated file flags.
func TestFilter_IgnoreTestsAndGenerated(t *testing.T) {
	tmpDir := t.TempDir()
	fset := token.NewFileSet()

	testFile := filepath.Join(tmpDir, "example_test.go")
	if err := os.WriteFile(testFile, []byte("package p\n"), 0644); err != nil {
		t.Fatalf("failed to write test file: %v", err)
	}
	f1 := fset.AddFile(testFile, -1, 100)

	genFile := filepath.Join(tmpDir, "gen.go")
	if err := os.WriteFile(genFile, []byte("// Code generated by tool. DO NOT EDIT.\npackage p\n"), 0644); err != nil {
		t.Fatalf("failed to write gen file: %v", err)
	}
	f2 := fset.AddFile(genFile, -1, 100)

	flt := New(nil, nil)
	flt.SetIgnoreTests(false)
	flt.SetIgnoreGenerated(false)

	// With ignoreTests = false: test file is not skipped
	match, err := flt.MatchesFile(fset, f1.Pos(1))
	if err != nil || match {
		t.Errorf("expected test file not skipped when ignoreTests is false, got match=%v err=%v", match, err)
	}

	// With ignoreTests = true: test file is skipped
	flt.SetIgnoreTests(true)
	match, err = flt.MatchesFile(fset, f1.Pos(1))
	if err != nil || !match {
		t.Errorf("expected test file skipped when ignoreTests is true, got match=%v err=%v", match, err)
	}

	// With ignoreGenerated = false: gen file is not skipped
	flt.SetIgnoreGenerated(false)
	match, err = flt.MatchesFile(fset, f2.Pos(1))
	if err != nil || match {
		t.Errorf("expected gen file not skipped when ignoreGenerated is false, got match=%v err=%v", match, err)
	}

	// With ignoreGenerated = true: gen file is skipped
	flt.SetIgnoreGenerated(true)
	match, err = flt.MatchesFile(fset, f2.Pos(1))
	if err != nil || !match {
		t.Errorf("expected gen file skipped when ignoreGenerated is true, got match=%v err=%v", match, err)
	}
}

// TestGetDefaultExcludedSymbols verifies that default excluded symbols match expected.
func TestGetDefaultExcludedSymbols(t *testing.T) {
	symbols := GetDefaultExcludedSymbols()
	if len(symbols) == 0 {
		t.Fatal("expected non-empty default excluded symbols")
	}

	// Mutate to test copy safety
	symbols[0] = "mutated"
	symbols2 := GetDefaultExcludedSymbols()
	if symbols2[0] == "mutated" {
		t.Error("expected GetDefaultExcludedSymbols to return a copy")
	}
}

// TestFilter_NilAndFallbackBranches tests nil and edge conditions.
func TestFilter_NilAndFallbackBranches(t *testing.T) {
	flt := New(nil, nil)
	if flt.MatchesCall(nil, nil) {
		t.Error("expected false for nil call")
	}

	flt.SetIgnorePackages(nil)
	if len(flt.ignorePackages) != 0 {
		t.Error("expected empty map for nil SetIgnorePackages")
	}

	if nonVendoredPkgPath("a/vendor/b") != "b" {
		t.Errorf("expected b, got %s", nonVendoredPkgPath("a/vendor/b"))
	}
	if nonVendoredPkgPath("a/b") != "a/b" {
		t.Errorf("expected a/b, got %s", nonVendoredPkgPath("a/b"))
	}

	parenCall := &ast.ParenExpr{X: ast.NewIdent("foo")}
	if baseCallExpr(parenCall) == nil {
		t.Error("expected baseCallExpr not nil")
	}

	idxCall := &ast.IndexExpr{X: ast.NewIdent("foo")}
	if baseCallExpr(idxCall) == nil {
		t.Error("expected baseCallExpr not nil for IndexExpr")
	}

	idxListCall := &ast.IndexListExpr{X: ast.NewIdent("foo")}
	if baseCallExpr(idxListCall) == nil {
		t.Error("expected baseCallExpr not nil for IndexListExpr")
	}
}

// TestEmbeddedHelpers_Direct tests the helper functions in embedded.go directly.
func TestEmbeddedHelpers_Direct(t *testing.T) {
	ptrType := types.NewPointer(types.Typ[types.Int])
	if maybeDereference(ptrType) != types.Typ[types.Int] {
		t.Errorf("expected dereference to int")
	}
	if maybeDereference(types.Typ[types.Int]) != types.Typ[types.Int] {
		t.Errorf("expected non-pointer to remain int")
	}

	namedType := types.NewNamed(types.NewTypeName(token.NoPos, nil, "MyInt", nil), types.Typ[types.Int], nil)
	if maybeUnname(namedType) != types.Typ[types.Int] {
		t.Errorf("expected unname to return underlying type")
	}
	if maybeUnname(types.Typ[types.Int]) != types.Typ[types.Int] {
		t.Errorf("expected basic type to remain basic")
	}

	if maybeUnalias(types.Typ[types.String]) != types.Typ[types.String] {
		t.Errorf("expected string after unalias")
	}

	// getTypeAtFieldIndex on a struct
	field := types.NewField(token.NoPos, nil, "F", types.Typ[types.Bool], false)
	st := types.NewStruct([]*types.Var{field}, nil)
	if getTypeAtFieldIndex(st, 0) != types.Typ[types.Bool] {
		t.Errorf("expected field type bool")
	}

	defer func() {
		if r := recover(); r == nil {
			t.Error("expected panic when getTypeAtFieldIndex called on non-struct")
		}
	}()
	getTypeAtFieldIndex(types.Typ[types.Int], 0)
}

// TestFilter_PackageIgnoreMatch tests matchesPackageIgnore.
func TestFilter_PackageIgnoreMatch(t *testing.T) {
	flt := New(nil, nil)
	re, _ := ParseIgnorePackages("my/pkg:Special.*", "")
	flt.SetIgnorePackages(re)

	pkg := types.NewPackage("my/pkg", "pkg")
	fnSpecial := types.NewFunc(token.NoPos, pkg, "SpecialFunc", nil)
	fnNormal := types.NewFunc(token.NoPos, pkg, "NormalFunc", nil)

	if !flt.matchesPackageIgnore(fnSpecial) {
		t.Error("expected fnSpecial to be ignored by regex")
	}
	if flt.matchesPackageIgnore(fnNormal) {
		t.Error("expected fnNormal not to be ignored")
	}

	// Nil func
	if flt.matchesPackageIgnore(nil) {
		t.Error("expected false for nil func")
	}

	// Nil pkg on func
	fnNoPkg := types.NewFunc(token.NoPos, nil, "NoPkg", nil)
	if flt.matchesPackageIgnore(fnNoPkg) {
		t.Error("expected false for func without package")
	}
}

// TestFilter_PackageAgnosticIgnore tests -ignore regex without package colon.
func TestFilter_PackageAgnosticIgnore(t *testing.T) {
	flt := New(nil, nil)
	re, err := ParseIgnorePackages("Close.*", "")
	if err != nil {
		t.Fatalf("unexpected parse error: %v", err)
	}
	flt.SetIgnorePackages(re)

	pkg1 := types.NewPackage("net/http", "http")
	fnClose := types.NewFunc(token.NoPos, pkg1, "CloseIdleConnections", nil)
	fnDo := types.NewFunc(token.NoPos, pkg1, "Do", nil)

	if !flt.matchesPackageIgnore(fnClose) {
		t.Error("expected CloseIdleConnections to be ignored by package-agnostic regex")
	}
	if flt.matchesPackageIgnore(fnDo) {
		t.Error("expected Do not to be ignored")
	}
}

// TestFilter_MatchesASTFile tests MatchesASTFile with nil, unignored, and generated comments.
func TestFilter_MatchesASTFile(t *testing.T) {
	flt := New(nil, nil)

	// nil file
	if flt.MatchesASTFile(nil) {
		t.Error("expected false for nil file")
	}

	f := &ast.File{
		Comments: []*ast.CommentGroup{
			{
				List: []*ast.Comment{
					{Text: "// Code generated by protoc-gen-go. DO NOT EDIT."},
				},
			},
		},
	}

	// ignoreGenerated is false
	flt.SetIgnoreGenerated(false)
	if flt.MatchesASTFile(f) {
		t.Error("expected false when ignoreGenerated is false")
	}

	// ignoreGenerated is true
	flt.SetIgnoreGenerated(true)
	if !flt.MatchesASTFile(f) {
		t.Error("expected true when ignoreGenerated is true and generated header present")
	}

	// Normal comment
	fNormal := &ast.File{
		Comments: []*ast.CommentGroup{
			{
				List: []*ast.Comment{
					{Text: "// Just a normal comment"},
				},
			},
		},
	}
	if flt.MatchesASTFile(fNormal) {
		t.Error("expected false for normal file comment")
	}
}

// TestWalkThroughEmbeddedInterfaces_FullUpstreamTable ports the exact test table from upstream errcheck.
func TestWalkThroughEmbeddedInterfaces_FullUpstreamTable(t *testing.T) {
	const commonSrc = `package test

type Inner struct {}
func (Inner) Method()

type Outer struct {Inner}
type OuterP struct {*Inner}

type InnerInterface interface {
	Method()
}

type OuterInterface interface {InnerInterface}
type MiddleInterfaceStruct struct {OuterInterface}
type OuterInterfaceStruct struct {MiddleInterfaceStruct}
type AliasInterface = InnerInterface

var c = `

	type testCase struct {
		selector   string
		expectedOk bool
		expected   []string
	}

	cases := []testCase{
		{"Inner{}.Method", false, nil},
		{"(&Inner{}).Method", false, nil},
		{"Outer{}.Method", false, nil},
		{"InnerInterface.Method", true, []string{"test.InnerInterface"}},
		{"AliasInterface.Method", true, []string{"test.AliasInterface"}},
		{"OuterInterface.Method", true, []string{"test.OuterInterface", "test.InnerInterface"}},
		{"OuterInterfaceStruct.Method", true, []string{"test.OuterInterface", "test.InnerInterface"}},
	}

	for _, c := range cases {
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, "test", commonSrc+c.selector, 0)
		if err != nil {
			t.Fatal(err)
		}

		conf := types.Config{}
		info := types.Info{
			Selections: make(map[*ast.SelectorExpr]*types.Selection),
		}
		_, err = conf.Check("test", fset, []*ast.File{f}, &info)
		if err != nil {
			t.Fatal(err)
		}

		ast.Inspect(f, func(n ast.Node) bool {
			s, ok := n.(*ast.SelectorExpr)
			if ok {
				ts, ok := WalkThroughEmbeddedInterfaces(&info, s)
				if ok != c.expectedOk {
					t.Errorf("%s: expected ok %v got %v", c.selector, c.expectedOk, ok)
					return false
				}
				if !ok {
					return false
				}

				if len(ts) != len(c.expected) {
					t.Fatalf("%s: expected %d types, got %d", c.selector, len(c.expected), len(ts))
				}

				for i, e := range c.expected {
					if e != ts[i].String() {
						t.Errorf("%s [%d]: expected %s, got %s", c.selector, i, e, ts[i])
					}
				}
			}

			return true
		})
	}
}

// TestDefaultExclusions_All32Symbols verifies all 32 default excluded symbols are present.
func TestDefaultExclusions_All32Symbols(t *testing.T) {
	symbols := GetDefaultExcludedSymbols()
	if len(symbols) != 32 {
		t.Errorf("expected exactly 32 default symbols, got %d", len(symbols))
	}

	expectedSymbols := map[string]bool{
		"(*bytes.Buffer).Write":            true,
		"(*bytes.Buffer).WriteByte":        true,
		"(*bytes.Buffer).WriteRune":        true,
		"(*bytes.Buffer).WriteString":      true,
		"crypto/rand.Read":                 true,
		"fmt.Print":                        true,
		"fmt.Printf":                       true,
		"fmt.Println":                      true,
		"fmt.Fprint(*bytes.Buffer)":        true,
		"fmt.Fprintf(*bytes.Buffer)":       true,
		"fmt.Fprintln(*bytes.Buffer)":      true,
		"fmt.Fprint(*strings.Builder)":     true,
		"fmt.Fprintf(*strings.Builder)":    true,
		"fmt.Fprintln(*strings.Builder)":   true,
		"fmt.Fprint(os.Stderr)":            true,
		"fmt.Fprintf(os.Stderr)":           true,
		"fmt.Fprintln(os.Stderr)":          true,
		"(*io.PipeReader).CloseWithError":  true,
		"(*io.PipeWriter).CloseWithError":  true,
		"math/rand.Read":                   true,
		"(*math/rand.Rand).Read":           true,
		"(*strings.Builder).Write":         true,
		"(*strings.Builder).WriteByte":     true,
		"(*strings.Builder).WriteRune":     true,
		"(*strings.Builder).WriteString":   true,
		"(hash.Hash).Write":                true,
		"(*crypto/sha3.SHA3).Write":        true,
		"(*crypto/sha3.SHAKE).Read":        true,
		"(*crypto/sha3.SHAKE).Write":       true,
		"(*hash/maphash.Hash).Write":       true,
		"(*hash/maphash.Hash).WriteByte":   true,
		"(*hash/maphash.Hash).WriteString": true,
	}

	for _, s := range symbols {
		if !expectedSymbols[s] {
			t.Errorf("unexpected symbol in default excludes: %s", s)
		}
	}
}
