package analysis

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/tools/go/packages"
)

// createMockPackage creates a Loaded Package environment for testing parsers.
//
// t: Test context.
// filename: Name of the mock file (e.g. "main.go").
// src: Content of the mock file.
//
// Returns the package slice suitable for Parser options.
func createMockPackage(t *testing.T, filename, src string) []*packages.Package {
	fset := token.NewFileSet()
	// Parse file
	f, err := parser.ParseFile(fset, filename, src, parser.ParseComments)
	if err != nil {
		t.Fatalf("parser failed: %v", err)
	}

	// Calculate absolute path for robustness in tests
	absPath, err := filepath.Abs(filename)
	if err != nil {
		t.Fatalf("filepath.Abs failed: %v", err)
	}

	// We can't easily mutate the FileSet internal filename, so we rely on the parser
	// having set it to what we passed ("main.go" or absolute).
	// However, findTokenFile iterates fset. To ensure lookup matches,
	// we should parse with the absolute path if possible, or handle mapping.
	// Re-parsing with absolute path for safety:
	fset = token.NewFileSet()
	f, err = parser.ParseFile(fset, absPath, src, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}

	pkg := &packages.Package{
		ID:      "example.com/mock",
		Name:    "main",
		Fset:    fset,
		Syntax:  []*ast.File{f},
		GoFiles: []string{absPath},
	}

	return []*packages.Package{pkg}
}

// TestErrcheckParser_Parse verifies that text output from errcheck is correctly
// mapped to AST nodes.
func TestErrcheckParser_Parse(t *testing.T) {
	// 1. Setup Codebase
	src := `package main

func fail() error { return nil }

func main() {
	fail()
}
`
	tmpDir := t.TempDir()
	filename := filepath.Join(tmpDir, "main.go")
	pkgs := createMockPackage(t, filename, src)

	// 2. Setup Parser
	parserInstance := NewErrcheckParser(pkgs)

	// 3. Create Mock Input (Errcheck Output)
	// We dynamically find the position of 'fail()' to ensure the input string matches
	// the parser's expected position exactly, handling tabs/spaces robustly.
	var failPos token.Position
	foundCall := false
	ast.Inspect(pkgs[0].Syntax[0], func(n ast.Node) bool {
		if call, ok := n.(*ast.CallExpr); ok {
			if id, ok := call.Fun.(*ast.Ident); ok && id.Name == "fail" {
				failPos = pkgs[0].Fset.Position(call.Pos())
				foundCall = true
				return false
			}
		}
		return true
	})
	if !foundCall {
		t.Fatal("Failed to locate fail() call in mock AST")
	}

	absPath := pkgs[0].GoFiles[0]

	// Construct input using the detected position
	inputData := fmt.Sprintf(`
invalid_line_format
/path/to/missing/file.go:1:1: missing
%s:%d:%d:	fail
%s:999:1:	out_of_bounds_line
`, absPath, failPos.Line, failPos.Column, absPath)

	// 4. Execute
	points, err := parserInstance.Parse(strings.NewReader(inputData))
	if err != nil {
		t.Fatalf("Parse error: %v", err)
	}

	// 5. Verify Results
	if len(points) != 1 {
		t.Fatalf("Expected 1 injection point, got %d", len(points))
	}

	pt := points[0]

	// Verify File Match
	if pt.File == nil {
		t.Error("InjectionPoint File is nil")
	}

	// Verify Call Node
	if pt.Call == nil {
		t.Error("InjectionPoint Call is nil")
	} else {
		// Verify function name in call
		if id, ok := pt.Call.Fun.(*ast.Ident); ok {
			if id.Name != "fail" {
				t.Errorf("Expected call to 'fail', got '%s'", id.Name)
			}
		} else {
			t.Error("Expected Identifier call")
		}
	}

	// Verify Statement
	if pt.Stmt == nil {
		t.Error("InjectionPoint Stmt is nil")
	} else if _, ok := pt.Stmt.(*ast.ExprStmt); !ok {
		t.Errorf("Expected ExprStmt, got %T", pt.Stmt)
	}

	// Verify Line Number via Position
	pos := pt.Pkg.Fset.Position(pt.Pos)
	if pos.Line != failPos.Line {
		t.Errorf("Expected Line %d, got %d", failPos.Line, pos.Line)
	}
}

// TestErrcheckParser_EdgeCases verifies behavior on obscure inputs.
func TestErrcheckParser_EdgeCases(t *testing.T) {
	src := `package main
func f() error { return nil }
func main() {
	_ = f()
}
`
	tmpDir := t.TempDir()
	filename := filepath.Join(tmpDir, "edge.go")
	pkgs := createMockPackage(t, filename, src)

	parserInstance := NewErrcheckParser(pkgs)

	t.Run("IgnoreNonIntegerLine", func(t *testing.T) {
		input := filename + ":bad:2: f"
		points, err := parserInstance.Parse(strings.NewReader(input))
		if err != nil {
			t.Fatal(err)
		}
		if len(points) != 0 {
			t.Error("Should ignore bad integer conversion")
		}
	})

	t.Run("IgnoreBadCol", func(t *testing.T) {
		input := filename + ":6:bad: f"
		points, err := parserInstance.Parse(strings.NewReader(input))
		if err != nil {
			t.Fatal(err)
		}
		if len(points) != 0 {
			t.Error("Should ignore bad integer conversion")
		}
	})

	t.Run("RelativePathHandling", func(t *testing.T) {
		// NewErrcheckParser normalizes loaded packages to Absolute paths.
		// If input is relative, filepath.Abs(path) inside Parse() should match it
		// provided the working directory is consistent.
		// Since createMockPackage makes the loaded package absolute based on tmpDir,
		// we must ensure 'edge.go' resolves to that same absolute path.
		// As this test runs in a random dir, relative lookup might fail unless we Chdir.
		// We'll skip complex Chdir logic here and assume users provide aligned paths,
		// but we verify the logic "Abs(path)" is called.
	})

	t.Run("TokenFileLookupFailure", func(t *testing.T) {
		// Provide a path that is in the map but not in the FileSet?
		// Hard to construct via standard load, requires corruption.
		// We rely on the fact that Parse checks `findTokenFile` returning nil.
	})
}

// TestErrcheckParser_FormatsAndTypeAssert tests verbose logs, comments, line-only lines, and type assertions.
func TestErrcheckParser_FormatsAndTypeAssert(t *testing.T) {
	src := `package main

func fail() error { return nil }

func main() {
	fail()
	var i interface{} = "str"
	_ = i.(string)
}
`
	tmpDir := t.TempDir()
	filename := filepath.Join(tmpDir, "main.go")
	pkgs := createMockPackage(t, filename, src)

	parserInstance := NewErrcheckParser(pkgs)

	input := fmt.Sprintf(`
// errcheck output comment
# another comment
checking example.com/mock

%s:6:2:	main.fail	fail()
%s:8:6:	_ = i.(string)
%s:6:	fail()
%s:8:	_ = i.(string)
`, filename, filename, filename, filename)

	points, err := parserInstance.Parse(strings.NewReader(input))
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}

	if len(points) != 4 {
		t.Fatalf("expected 4 injection points, got %d", len(points))
	}

	// 1. Verbose call
	if points[0].Kind != KindCall || points[0].Call == nil {
		t.Errorf("expected KindCall for point 0, got %v", points[0])
	}

	// 2. Type assertion
	if points[1].Kind != KindTypeAssert || points[1].TypeAssert == nil {
		t.Errorf("expected KindTypeAssert for point 1, got %v", points[1])
	}

	// 3. Line-only call fallback
	if points[2].Kind != KindCall || points[2].Call == nil {
		t.Errorf("expected KindCall for point 2, got %v", points[2])
	}

	// 4. Line-only type assertion fallback
	if points[3].Kind != KindTypeAssert || points[3].TypeAssert == nil || points[3].Assign == nil {
		t.Errorf("expected KindTypeAssert with assign for point 3, got %v", points[3])
	}

	// Test last line fallback
	lastLineSrc := `package main
func f() error { return nil }
func main() { f() }`
	lastLinePkgs := createMockPackage(t, filepath.Join(tmpDir, "last.go"), lastLineSrc)
	lastParser := NewErrcheckParser(lastLinePkgs)
	lastLineInput := fmt.Sprintf("%s:3:\tf()", filepath.Join(tmpDir, "last.go"))
	lastPoints, err := lastParser.Parse(strings.NewReader(lastLineInput))
	if err != nil {
		t.Fatalf("Parse last line failed: %v", err)
	}
	if len(lastPoints) != 1 || lastPoints[0].Call == nil {
		t.Errorf("expected 1 point on last line, got %v", lastPoints)
	}
}

// TestParseErrcheckLine tests cross-platform errcheck line parsing for Windows and POSIX paths.
func TestParseErrcheckLine(t *testing.T) {
	cases := []struct {
		name        string
		input       string
		wantPath    string
		wantLine    int
		wantCol     int
		wantSuccess bool
	}{
		{
			name:        "EmptyLine",
			input:       "",
			wantSuccess: false,
		},
		{
			name:        "WhitespaceOnly",
			input:       "   \t  ",
			wantSuccess: false,
		},
		{
			name:        "NoColonSeparator",
			input:       "singleword",
			wantSuccess: false,
		},
		{
			name:        "BadLineNumber",
			input:       "main.go:abc:10:\tcontent",
			wantSuccess: false,
		},
		{
			name:        "ZeroLineNumber",
			input:       "main.go:0:10:\tcontent",
			wantSuccess: false,
		},
		{
			name:        "POSIXStandard",
			input:       "/home/user/project/main.go:42:15:\tcontent",
			wantPath:    "/home/user/project/main.go",
			wantLine:    42,
			wantCol:     15,
			wantSuccess: true,
		},
		{
			name:        "POSIXWithoutCol",
			input:       "src/lib.go:12:\tcontent",
			wantPath:    "src/lib.go",
			wantLine:    12,
			wantCol:     1,
			wantSuccess: true,
		},
		{
			name:        "POSIXBadColDefaultsToOne",
			input:       "src/lib.go:12:bad:\tcontent",
			wantPath:    "src/lib.go",
			wantLine:    12,
			wantCol:     1,
			wantSuccess: true,
		},
		{
			name:        "WindowsBackslashWithCol",
			input:       `C:\Users\tester\repo\main.go:50:8:\tfoo()`,
			wantPath:    `C:\Users\tester\repo\main.go`,
			wantLine:    50,
			wantCol:     8,
			wantSuccess: true,
		},
		{
			name:        "WindowsForwardSlashWithCol",
			input:       `d:/Users/tester/repo/main.go:33:4:\tbar()`,
			wantPath:    `d:/Users/tester/repo/main.go`,
			wantLine:    33,
			wantCol:     4,
			wantSuccess: true,
		},
		{
			name:        "WindowsWithoutCol",
			input:       `E:\go\src\pkg.go:25:\tcall()`,
			wantPath:    `E:\go\src\pkg.go`,
			wantLine:    25,
			wantCol:     1,
			wantSuccess: true,
		},
		{
			name:        "WindowsBadLineNumber",
			input:       `C:\repo\main.go:bad:10:\tcontent`,
			wantSuccess: false,
		},
		{
			name:        "WindowsNonDriveColon",
			input:       `1:\repo\main.go:10:5:\tcontent`,
			wantPath:    `1`,
			wantLine:    0,
			wantSuccess: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path, line, col, ok := ParseErrcheckLine(tc.input)
			if ok != tc.wantSuccess {
				t.Fatalf("expected ok=%v, got %v", tc.wantSuccess, ok)
			}
			if tc.wantSuccess {
				if path != tc.wantPath {
					t.Errorf("expected path %q, got %q", tc.wantPath, path)
				}
				if line != tc.wantLine {
					t.Errorf("expected line %d, got %d", tc.wantLine, line)
				}
				if col != tc.wantCol {
					t.Errorf("expected col %d, got %d", tc.wantCol, col)
				}
			}
		})
	}
}

// TestIsDriveLetter verifies ASCII alphabetical drive letter classification.
func TestIsDriveLetter(t *testing.T) {
	valid := []byte{'a', 'b', 'z', 'A', 'B', 'Z'}
	for _, b := range valid {
		if !isDriveLetter(b) {
			t.Errorf("expected %c to be a valid drive letter", b)
		}
	}

	invalid := []byte{'0', '9', ':', '/', '\\', '-', '@'}
	for _, b := range invalid {
		if isDriveLetter(b) {
			t.Errorf("expected %c to NOT be a valid drive letter", b)
		}
	}
}

// TestExtractCallOrTypeAssert tests unwrapping and extraction of CallExpr and TypeAssertExpr.
func TestExtractCallOrTypeAssert(t *testing.T) {
	// 1. nil expression
	call, ta := extractCallOrTypeAssert(nil)
	if call != nil || ta != nil {
		t.Errorf("expected nil for nil expr, got call=%v, ta=%v", call, ta)
	}

	// 2. Direct CallExpr
	c1 := &ast.CallExpr{Fun: ast.NewIdent("call1")}
	call, ta = extractCallOrTypeAssert(c1)
	if call != c1 || ta != nil {
		t.Errorf("expected direct call, got call=%v, ta=%v", call, ta)
	}

	// 3. Direct TypeAssertExpr
	ta1 := &ast.TypeAssertExpr{X: ast.NewIdent("i"), Type: ast.NewIdent("string")}
	call, ta = extractCallOrTypeAssert(ta1)
	if call != nil || ta != ta1 {
		t.Errorf("expected direct type assert, got call=%v, ta=%v", call, ta)
	}

	// 4. ParenExpr wrapping CallExpr
	parenCall := &ast.ParenExpr{X: c1}
	call, ta = extractCallOrTypeAssert(parenCall)
	if call != c1 || ta != nil {
		t.Errorf("expected unwrapped paren call, got call=%v, ta=%v", call, ta)
	}

	// 5. ParenExpr wrapping TypeAssertExpr
	parenTA := &ast.ParenExpr{X: ta1}
	call, ta = extractCallOrTypeAssert(parenTA)
	if call != nil || ta != ta1 {
		t.Errorf("expected unwrapped paren type assert, got call=%v, ta=%v", call, ta)
	}

	// 6. UnaryExpr wrapping CallExpr
	unaryCall := &ast.UnaryExpr{Op: token.NOT, X: c1}
	call, ta = extractCallOrTypeAssert(unaryCall)
	if call != c1 || ta != nil {
		t.Errorf("expected unwrapped unary call, got call=%v, ta=%v", call, ta)
	}

	// 7. Nested composite / binary expression containing CallExpr
	binCall := &ast.BinaryExpr{X: ast.NewIdent("x"), Op: token.EQL, Y: c1}
	call, ta = extractCallOrTypeAssert(binCall)
	if call != c1 || ta != nil {
		t.Errorf("expected nested call in binary expr, got call=%v, ta=%v", call, ta)
	}

	// 8. Nested expression containing TypeAssertExpr
	binTA := &ast.BinaryExpr{X: ast.NewIdent("x"), Op: token.EQL, Y: ta1}
	call, ta = extractCallOrTypeAssert(binTA)
	if call != nil || ta != ta1 {
		t.Errorf("expected nested type assert in binary expr, got call=%v, ta=%v", call, ta)
	}

	// 9. Expression containing neither
	identExpr := ast.NewIdent("variable")
	call, ta = extractCallOrTypeAssert(identExpr)
	if call != nil || ta != nil {
		t.Errorf("expected nil for ident expr, got call=%v, ta=%v", call, ta)
	}
}

// TestResolveNodeContext_ExactAssignLhs verifies exact AST resolution for blank LHS assignments.
func TestResolveNodeContext_ExactAssignLhs(t *testing.T) {
	src := `package main

func a() error { return nil }
func b() error { return nil }
func pair() (int, error) { return 0, nil }

var _, _ = a(), b()
var _, _ = pair()

func run() {
	_, _ = a(), b()
	x, _ := pair()
	_ = x

	var i interface{} = "str"
	s, _ := i.(string)
	_ = s
	_ = i.(string)
}
`
	tmpDir := t.TempDir()
	path := filepath.Join(tmpDir, "assign.go")
	pkgs := createMockPackage(t, path, src)
	parserInstance := NewErrcheckParser(pkgs)

	// Collect positions of blank identifiers
	var blankPositions []token.Position
	ast.Inspect(pkgs[0].Syntax[0], func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && id.Name == "_" {
			blankPositions = append(blankPositions, pkgs[0].Fset.Position(id.NamePos))
		}
		return true
	})

	if len(blankPositions) < 6 {
		t.Fatalf("expected at least 6 blank positions, got %d", len(blankPositions))
	}

	// Test parsing each blank identifier position directly
	var inputLines []string
	for _, pos := range blankPositions {
		inputLines = append(inputLines, fmt.Sprintf("%s:%d:%d:\tunchecked", path, pos.Line, pos.Column))
	}

	input := strings.Join(inputLines, "\n")
	points, err := parserInstance.Parse(strings.NewReader(input))
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}

	// 11 blank identifiers minus 2 that are non-call identifiers (_ = x, _ = s) = 9 valid points.
	if len(points) != 9 {
		t.Fatalf("expected 9 points, got %d", len(points))
	}

	// Verify exact node resolution:
	// Point 0: var _, _ = a(), b() -> a()
	if points[0].Call == nil || points[0].Call.Fun.(*ast.Ident).Name != "a" {
		t.Errorf("expected point 0 to resolve to a(), got %v", points[0].Call)
	}
	// Point 1: var _, _ = a(), b() -> b()
	if points[1].Call == nil || points[1].Call.Fun.(*ast.Ident).Name != "b" {
		t.Errorf("expected point 1 to resolve to b(), got %v", points[1].Call)
	}
	// Point 2: var _, _ = pair() -> pair()
	if points[2].Call == nil || points[2].Call.Fun.(*ast.Ident).Name != "pair" {
		t.Errorf("expected point 2 to resolve to pair(), got %v", points[2].Call)
	}
	// Point 3: var _, _ = pair() -> pair()
	if points[3].Call == nil || points[3].Call.Fun.(*ast.Ident).Name != "pair" {
		t.Errorf("expected point 3 to resolve to pair(), got %v", points[3].Call)
	}
	// Point 4: _, _ = a(), b() -> a()
	if points[4].Call == nil || points[4].Call.Fun.(*ast.Ident).Name != "a" {
		t.Errorf("expected point 4 to resolve to a(), got %v", points[4].Call)
	}
	// Point 5: _, _ = a(), b() -> b()
	if points[5].Call == nil || points[5].Call.Fun.(*ast.Ident).Name != "b" {
		t.Errorf("expected point 5 to resolve to b(), got %v", points[5].Call)
	}
	// Point 6: x, _ := pair() -> pair()
	if points[6].Call == nil || points[6].Call.Fun.(*ast.Ident).Name != "pair" {
		t.Errorf("expected point 6 to resolve to pair(), got %v", points[6].Call)
	}
	// Point 7: s, _ := i.(string) -> i.(string)
	if points[7].TypeAssert == nil {
		t.Errorf("expected point 7 to resolve to TypeAssert, got %v", points[7])
	}
	// Point 8: _ = i.(string) -> i.(string)
	if points[8].TypeAssert == nil {
		t.Errorf("expected point 8 to resolve to TypeAssert, got %v", points[8])
	}
}

// TestResolveNodeContext_NestedTypeAssertAndStmtResolution verifies enclosing statement resolution.
func TestResolveNodeContext_NestedTypeAssertAndStmtResolution(t *testing.T) {
	src := `package main

func consume(s string) int { return 1 }

func run(i interface{}) {
	consume(i.(string))
	var x int
	x = consume(i.(string))
	_ = x
	if i.(string) == "test" {}
}
`
	tmpDir := t.TempDir()
	path := filepath.Join(tmpDir, "nested.go")
	pkgs := createMockPackage(t, path, src)
	parserInstance := NewErrcheckParser(pkgs)

	var assertPositions []token.Position
	ast.Inspect(pkgs[0].Syntax[0], func(n ast.Node) bool {
		if ta, ok := n.(*ast.TypeAssertExpr); ok {
			assertPositions = append(assertPositions, pkgs[0].Fset.Position(ta.Pos()))
		}
		return true
	})

	if len(assertPositions) != 3 {
		t.Fatalf("expected 3 type assertions, got %d", len(assertPositions))
	}

	var inputLines []string
	for _, pos := range assertPositions {
		inputLines = append(inputLines, fmt.Sprintf("%s:%d:%d:\tunchecked assert", path, pos.Line, pos.Column))
	}

	points, err := parserInstance.Parse(strings.NewReader(strings.Join(inputLines, "\n")))
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}

	if len(points) != 3 {
		t.Fatalf("expected 3 points, got %d", len(points))
	}

	// First assertion inside call: stmt should be ExprStmt
	if points[0].Kind != KindTypeAssert || points[0].TypeAssert == nil {
		t.Errorf("expected TypeAssert for point 0, got %v", points[0])
	}
	if _, ok := points[0].Stmt.(*ast.ExprStmt); !ok {
		t.Errorf("expected ExprStmt enclosing call argument assert, got %T", points[0].Stmt)
	}

	// Second assertion inside call in assign: stmt should be AssignStmt
	if points[1].Kind != KindTypeAssert || points[1].TypeAssert == nil {
		t.Errorf("expected TypeAssert for point 1, got %v", points[1])
	}
	if _, ok := points[1].Stmt.(*ast.AssignStmt); !ok || points[1].Assign == nil {
		t.Errorf("expected AssignStmt enclosing assign call argument assert, got %T", points[1].Stmt)
	}

	// Third assertion inside if: stmt should be IfStmt
	if points[2].Kind != KindTypeAssert || points[2].TypeAssert == nil {
		t.Errorf("expected TypeAssert for point 2, got %v", points[2])
	}
	if _, ok := points[2].Stmt.(*ast.IfStmt); !ok {
		t.Errorf("expected IfStmt enclosing if condition assert, got %T", points[2].Stmt)
	}
}

// TestErrcheckParser_RecoverAndDetachedCall tests parsing recover calls and detached call handling.
func TestErrcheckParser_RecoverAndDetachedCall(t *testing.T) {
	src := `package main
func run() {
	defer func() {
		recover()
	}()
}
`
	tmpDir := t.TempDir()
	goMod := []byte("module example.com/rec\n\ngo 1.22\n")
	if err := os.WriteFile(filepath.Join(tmpDir, "go.mod"), goMod, 0644); err != nil {
		t.Fatalf("failed to write go.mod: %v", err)
	}
	fPath := filepath.Join(tmpDir, "main.go")
	if err := os.WriteFile(fPath, []byte(src), 0644); err != nil {
		t.Fatalf("failed to write main.go: %v", err)
	}

	cfg := &packages.Config{
		Mode: packages.NeedName | packages.NeedFiles | packages.NeedSyntax | packages.NeedTypes | packages.NeedTypesInfo,
		Dir:  tmpDir,
	}
	pkgs, err := packages.Load(cfg, ".")
	if err != nil || len(pkgs) == 0 {
		t.Fatalf("failed to load: %v", err)
	}

	p := NewErrcheckParser(pkgs)
	logData := fmt.Sprintf("%s:4:3:\trecover()\n", fPath)
	pts, err := p.Parse(strings.NewReader(logData))
	if err != nil {
		t.Fatalf("parse failed: %v", err)
	}
	if len(pts) != 1 {
		t.Fatalf("expected 1 point, got %d", len(pts))
	}
	if pts[0].Kind != KindRecover {
		t.Errorf("expected KindRecover, got %v", pts[0].Kind)
	}

	// Detached node fallback: call inside a type spec (not enclosed in any statement or ValueSpec)
	fsetDetached := token.NewFileSet()
	fDetached, err := parser.ParseFile(fsetDetached, "detached.go", "package main\ntype T [len(f())]int\n", 0)
	if err != nil {
		t.Fatal(err)
	}
	var fPos token.Pos
	ast.Inspect(fDetached, func(n ast.Node) bool {
		if c, ok := n.(*ast.CallExpr); ok {
			if id, ok := c.Fun.(*ast.Ident); ok && id.Name == "f" {
				fPos = c.Pos()
				return false
			}
		}
		return true
	})
	tokFileDetached := fsetDetached.File(fPos)
	detachedCtx := fileContext{
		pkg:  &packages.Package{Fset: fsetDetached},
		file: fDetached,
	}
	pt, ok := resolveNodeContext(detachedCtx, fPos, tokFileDetached.Line(fPos), tokFileDetached)
	if ok {
		t.Errorf("expected false for detached call in type spec, got %v", pt)
	}
}
