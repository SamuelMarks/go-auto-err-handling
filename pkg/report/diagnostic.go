package report

import (
	"bufio"
	"fmt"
	"go/ast"
	"go/token"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/SamuelMarks/go-auto-err-handling/pkg/analysis"
	"golang.org/x/tools/go/packages"
)

// FormatErrorLine formats a single diagnostic error line matching errcheck output format.
//
// fset: FileSet for resolving token positions.
// point: The injection point to format.
// absPath: If true, formats with absolute file paths.
// verbose: If true, includes the function or assertion selector name.
//
// Returns the formatted diagnostic string.
func FormatErrorLine(fset *token.FileSet, point analysis.InjectionPoint, absPath, verbose bool) string {
	if fset == nil || !point.Pos.IsValid() {
		return ""
	}

	pos := fset.Position(point.Pos)
	filename := pos.Filename
	if absPath {
		if abs, err := filepath.Abs(filename); err == nil {
			filename = abs
		}
	}

	lineContent := strings.TrimSpace(readLineAt(pos.Filename, pos.Line))

	if verbose {
		selector := selectorName(point)
		if selector != "" {
			return fmt.Sprintf("%s:%d:%d:	%s	%s", filename, pos.Line, pos.Column, selector, lineContent)
		}
	}

	return fmt.Sprintf("%s:%d:%d:	%s", filename, pos.Line, pos.Column, lineContent)
}

// FormatErrors formats and writes all unhandled error diagnostic lines to the provided writer.
//
// w: Destination writer. If nil, output is written to os.Stdout.
// pkgs: List of loaded packages containing the file sets.
// points: List of unhandled error injection points.
// absPath: If true, formats with absolute file paths.
// verbose: If true, includes the function or assertion selector name.
func FormatErrors(w io.Writer, pkgs []*packages.Package, points []analysis.InjectionPoint, absPath, verbose bool) {
	if w == nil {
		w = os.Stdout
	}
	if len(points) == 0 {
		return
	}

	var fset *token.FileSet
	if len(pkgs) > 0 && pkgs[0] != nil {
		fset = pkgs[0].Fset
	}
	if fset == nil {
		for _, pt := range points {
			if pt.Pkg != nil && pt.Pkg.Fset != nil {
				fset = pt.Pkg.Fset
				break
			}
		}
	}
	if fset == nil {
		return
	}

	for _, pt := range points {
		ptFset := fset
		if pt.Pkg != nil && pt.Pkg.Fset != nil {
			ptFset = pt.Pkg.Fset
		}
		line := FormatErrorLine(ptFset, pt, absPath, verbose)
		if line != "" {
			fmt.Fprintln(w, line)
		}
	}
}

func readLineAt(filename string, targetLine int) string {
	if targetLine <= 0 || filename == "" {
		return ""
	}
	f, err := os.Open(filename)
	if err != nil {
		return ""
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	current := 1
	for scanner.Scan() {
		if current == targetLine {
			return scanner.Text()
		}
		current++
	}
	return ""
}

func selectorName(point analysis.InjectionPoint) string {
	if point.Call != nil {
		switch fun := point.Call.Fun.(type) {
		case *ast.Ident:
			return fun.Name
		case *ast.SelectorExpr:
			return fun.Sel.Name
		}
	}
	if point.TypeAssert != nil {
		return "(type assertion)"
	}
	return ""
}
