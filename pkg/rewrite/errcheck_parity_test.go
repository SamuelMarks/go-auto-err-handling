package rewrite

import (
	"bytes"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"strings"
	"testing"

	"github.com/SamuelMarks/go-auto-err-handling/pkg/analysis"
	"github.com/dave/dst/decorator"
	"golang.org/x/tools/go/packages"
)

func parseAndTypeCheckSource(t *testing.T, src string) (*token.FileSet, *ast.File, *packages.Package) {
	t.Helper()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "main.go", src, parser.ParseComments)
	if err != nil {
		t.Fatalf("parser failed: %v", err)
	}

	info := &types.Info{
		Types: make(map[ast.Expr]types.TypeAndValue),
		Defs:  make(map[*ast.Ident]types.Object),
		Uses:  make(map[*ast.Ident]types.Object),
	}

	pkgTypes := types.NewPackage("main", "main")
	conf := types.Config{
		Importer: importer.Default(),
	}
	_, err = conf.Check("main", fset, []*ast.File{file}, info)
	if err != nil {
		t.Fatalf("type checker failed: %v", err)
	}

	pkg := &packages.Package{
		ID:        "main",
		Name:      "main",
		PkgPath:   "main",
		Fset:      fset,
		Syntax:    []*ast.File{file},
		Types:     pkgTypes,
		TypesInfo: info,
	}

	return fset, file, pkg
}

// TestRewrite_TypeAssert verifies DST remediation for unchecked type assertions.
func TestRewrite_TypeAssert(t *testing.T) {
	src := `package main

func process(i interface{}) error {
	s := i.(string)
	_ = s
	return nil
}
`
	fset, file, pkg := parseAndTypeCheckSource(t, src)

	points, err := analysis.DetectWithOptions([]*packages.Package{pkg}, analysis.DetectOptions{
		CheckAsserts: true,
		CheckBlank:   true,
	})
	if err != nil {
		t.Fatalf("DetectWithOptions failed: %v", err)
	}
	if len(points) != 1 {
		t.Fatalf("expected 1 injection point, got %d", len(points))
	}

	dec := decorator.NewDecorator(fset)
	dstFile, err := dec.DecorateFile(file)
	if err != nil {
		t.Fatalf("DecorateFile failed: %v", err)
	}

	injector := NewInjector(pkg, "{return-zero}, err", "log-fatal", false)
	applied, err := injector.RewriteFile(dstFile, file, points)
	if err != nil {
		t.Fatalf("RewriteFile failed: %v", err)
	}
	if !applied {
		t.Fatal("expected rewrite to be applied")
	}

	var buf bytes.Buffer
	res := decorator.NewRestorer()
	if err := res.Fprint(&buf, dstFile); err != nil {
		t.Fatalf("Restorer failed: %v", err)
	}

	output := buf.String()
	if !strings.Contains(output, "s, ok := i.(string)") {
		t.Errorf("expected comma-ok assignment in output, got:\n%s", output)
	}
	if !strings.Contains(output, "if !ok") {
		t.Errorf("expected if !ok guard in output, got:\n%s", output)
	}
}

// TestRewrite_TypeAssertBlank verifies remediation of s, _ := i.(string).
func TestRewrite_TypeAssertBlank(t *testing.T) {
	src := `package main

func process(i interface{}) error {
	s, _ := i.(string)
	_ = s
	return nil
}
`
	fset, file, pkg := parseAndTypeCheckSource(t, src)

	points, err := analysis.DetectWithOptions([]*packages.Package{pkg}, analysis.DetectOptions{
		CheckAsserts: true,
		CheckBlank:   true,
	})
	if err != nil {
		t.Fatalf("DetectWithOptions failed: %v", err)
	}
	if len(points) != 1 {
		t.Fatalf("expected 1 point, got %d", len(points))
	}

	dec := decorator.NewDecorator(fset)
	dstFile, err := dec.DecorateFile(file)
	if err != nil {
		t.Fatalf("DecorateFile failed: %v", err)
	}

	injector := NewInjector(pkg, "{return-zero}, err", "log-fatal", false)
	applied, err := injector.RewriteFile(dstFile, file, points)
	if err != nil {
		t.Fatalf("RewriteFile failed: %v", err)
	}
	if !applied {
		t.Fatal("expected rewrite applied")
	}

	var buf bytes.Buffer
	res := decorator.NewRestorer()
	if err := res.Fprint(&buf, dstFile); err != nil {
		t.Fatalf("Restorer failed: %v", err)
	}

	output := buf.String()
	if !strings.Contains(output, "s, ok := i.(string)") {
		t.Errorf("expected s, ok := i.(string), got:\n%s", output)
	}
}

// TestRewrite_Recover verifies DST remediation for built-in recover() calls.
func TestRewrite_Recover(t *testing.T) {
	src := `package main

func handle() error {
	recover()
	return nil
}
`
	fset, file, pkg := parseAndTypeCheckSource(t, src)

	points, err := analysis.DetectWithOptions([]*packages.Package{pkg}, analysis.DetectOptions{
		CheckBlank: true,
	})
	if err != nil {
		t.Fatalf("DetectWithOptions failed: %v", err)
	}
	if len(points) != 1 {
		t.Fatalf("expected 1 recover point, got %d", len(points))
	}

	dec := decorator.NewDecorator(fset)
	dstFile, err := dec.DecorateFile(file)
	if err != nil {
		t.Fatalf("DecorateFile failed: %v", err)
	}

	injector := NewInjector(pkg, "{return-zero}, err", "log-fatal", false)
	applied, err := injector.RewriteFile(dstFile, file, points)
	if err != nil {
		t.Fatalf("RewriteFile failed: %v", err)
	}
	if !applied {
		t.Fatal("expected rewrite applied")
	}

	var buf bytes.Buffer
	res := decorator.NewRestorer()
	if err := res.Fprint(&buf, dstFile); err != nil {
		t.Fatalf("Restorer failed: %v", err)
	}

	output := buf.String()
	if !strings.Contains(output, "if r := recover(); r != nil") {
		t.Errorf("expected if r := recover(); r != nil in output, got:\n%s", output)
	}
}
