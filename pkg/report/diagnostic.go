package report

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/SamuelMarks/go-auto-err-handling/pkg/analysis"
	"github.com/SamuelMarks/go-auto-err-handling/pkg/filter"
	"golang.org/x/tools/go/packages"
)

// getwdHook allows stubbing os.Getwd in unit tests.
var getwdHook = os.Getwd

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
	} else {
		if wd, err := getwdHook(); err == nil && wd != "" {
			if rel, err := filepath.Rel(wd, filename); err == nil {
				filename = rel
			}
		}
	}

	posStr := fmt.Sprintf("%s:%d:%d", filename, pos.Line, pos.Column)
	if pos.Column == 0 {
		posStr = fmt.Sprintf("%s:%d", filename, pos.Line)
	}

	lineContent := strings.TrimSpace(readLineAt(pos.Filename, pos.Line))

	if verbose {
		selector := selectorName(point)
		if selector != "" {
			return fmt.Sprintf("%s:\t%s\t%s", posStr, selector, lineContent)
		}
	}

	return fmt.Sprintf("%s:\t%s", posStr, lineContent)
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
			if _, err := fmt.Fprintln(w, line); err != nil {
				return
			}
		}
	}
}

var (
	lineCacheMu sync.RWMutex
	lineCache   = make(map[string][]string)
)

// ClearLineCache flushes the in-memory cache of file lines used for reporting.
func ClearLineCache() {
	lineCacheMu.Lock()
	defer lineCacheMu.Unlock()
	lineCache = make(map[string][]string)
}

// readLineAt reads and returns the 1-based line text from the specified file,
// utilizing the in-memory line cache to avoid redundant disk reads.
//
// filename: The path to the source file.
// targetLine: The 1-based target line number.
//
// Returns the line content as a string, or empty string if not found.
func readLineAt(filename string, targetLine int) string {
	if targetLine <= 0 || filename == "" {
		return ""
	}

	lineCacheMu.RLock()
	lines, found := lineCache[filename]
	lineCacheMu.RUnlock()

	if !found {
		data, err := os.ReadFile(filename)
		if err != nil {
			return ""
		}
		rawLines := strings.Split(string(data), "\n")
		if len(rawLines) > 0 && rawLines[len(rawLines)-1] == "" {
			rawLines = rawLines[:len(rawLines)-1]
		}

		lineCacheMu.Lock()
		lineCache[filename] = rawLines
		lines = rawLines
		lineCacheMu.Unlock()
	}

	if targetLine-1 < len(lines) {
		return lines[targetLine-1]
	}
	return ""
}

// selectorName determines the display identifier or method signature for verbose error reporting.
//
// point: The injection point to inspect.
//
// Returns the fully qualified or short symbol name for reporting.
func selectorName(point analysis.InjectionPoint) string {
	if point.Call != nil {
		baseFun := filter.BaseCallExpr(point.Call.Fun)
		if point.Pkg != nil && point.Pkg.TypesInfo != nil {
			info := point.Pkg.TypesInfo
			switch fun := baseFun.(type) {
			case *ast.SelectorExpr:
				if obj := info.ObjectOf(fun.Sel); obj != nil {
					if fn, ok := obj.(*types.Func); ok {
						return fn.FullName()
					}
				}
				return fun.Sel.Name
			case *ast.Ident:
				if obj := info.ObjectOf(fun); obj != nil {
					if fn, ok := obj.(*types.Func); ok {
						return fn.FullName()
					}
				}
				return fun.Name
			}
		}
		switch fun := baseFun.(type) {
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
