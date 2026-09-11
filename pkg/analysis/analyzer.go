package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
	"os"
	"reflect"
	"sort"
	"strings"

	"github.com/SamuelMarks/go-auto-err-handling/pkg/filter"
	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/packages"
)

// UncheckedError describes an unchecked error or type assertion location.
type UncheckedError struct {
	// Pos is the file, line, and column position.
	Pos token.Position
	// Line is the source line text.
	Line string
	// FuncName is the fully qualified name of the unhandled function or method.
	FuncName string
	// SelectorName is the identifier name of the call or assertion.
	SelectorName string
}

// Result contains all unchecked errors discovered by the Analyzer.
type Result struct {
	// UncheckedErrors is the slice of unhandled error occurrences.
	UncheckedErrors []UncheckedError
}

// Append adds unchecked errors from another Result into r without deduplication.
//
// other: The other Result to append into this Result.
func (r *Result) Append(other Result) {
	r.UncheckedErrors = append(r.UncheckedErrors, other.UncheckedErrors...)
}

// Unique returns a new Result with deduplicated unchecked errors, sorted deterministically.
//
// Returns a Result containing unique unchecked errors.
func (r Result) Unique() Result {
	result := make([]UncheckedError, len(r.UncheckedErrors))
	copy(result, r.UncheckedErrors)
	sort.Sort(byName(result))
	uniq := result[:0]
	for i, err := range result {
		if i == 0 || err != result[i-1] {
			uniq = append(uniq, err)
		}
	}
	return Result{UncheckedErrors: uniq}
}

// byName implements sort.Interface for sorting UncheckedError slices by file, line, column, and line text.
type byName []UncheckedError

// Less reports whether element i should sort before element j.
func (b byName) Less(i, j int) bool {
	ei, ej := b[i], b[j]
	pi, pj := ei.Pos, ej.Pos

	if pi.Filename != pj.Filename {
		return pi.Filename < pj.Filename
	}
	if pi.Line != pj.Line {
		return pi.Line < pj.Line
	}
	if pi.Column != pj.Column {
		return pi.Column < pj.Column
	}
	return ei.Line < ej.Line
}

// Swap swaps the elements with indexes i and j.
func (b byName) Swap(i, j int) {
	b[i], b[j] = b[j], b[i]
}

// Len returns the number of elements in the slice.
func (b byName) Len() int {
	return len(b)
}

// Analyzer provides a standard go/analysis analyzer for checking unhandled errors and assertions.
var Analyzer = &analysis.Analyzer{
	Name:       "errcheck",
	Doc:        "errcheck finds unchecked errors and type assertions in Go code",
	Run:        runAnalyzer,
	ResultType: reflect.TypeOf(Result{}),
}

var (
	analyzerBlank       bool
	analyzerAsserts     bool
	analyzerExclude     string
	analyzerExcludeOnly bool

	detectWithOptionsFn = DetectWithOptions
)

func init() {
	Analyzer.Flags.BoolVar(&analyzerBlank, "blank", false, "if true, check for errors assigned to blank identifier")
	Analyzer.Flags.BoolVar(&analyzerAsserts, "assert", false, "if true, check for ignored type assertion results")
	Analyzer.Flags.BoolVar(&analyzerAsserts, "asserts", false, "alias for -assert")
	Analyzer.Flags.StringVar(&analyzerExclude, "exclude", "", "path to file containing list of functions to exclude")
	Analyzer.Flags.BoolVar(&analyzerExcludeOnly, "excludeonly", false, "use only excludes from exclude file")
}

// readSourceLine retrieves the trimmed text of the source line at the specified 1-based line number.
//
// filename: The path to the source file.
// lineNum: The 1-based target line number.
//
// Returns the trimmed line text, or empty string if unreadable or out of bounds.
func readSourceLine(filename string, lineNum int) string {
	if lineNum <= 0 || filename == "" {
		return ""
	}
	data, err := os.ReadFile(filename)
	if err != nil {
		return ""
	}
	lines := strings.Split(string(data), "\n")
	if lineNum-1 < len(lines) {
		return strings.TrimSpace(lines[lineNum-1])
	}
	return ""
}

// runAnalyzer executes the errcheck static analysis pass.
//
// pass: The analysis pass context.
//
// Returns the Result containing unchecked errors, or an error if pass execution fails.
func runAnalyzer(pass *analysis.Pass) (any, error) {
	syntheticPkg := &packages.Package{
		ID:        pass.Pkg.Path(),
		Name:      pass.Pkg.Name(),
		PkgPath:   pass.Pkg.Path(),
		Fset:      pass.Fset,
		Syntax:    pass.Files,
		Types:     pass.Pkg,
		TypesInfo: pass.TypesInfo,
	}

	var globs []string
	var exactSymbols []string
	if !analyzerExcludeOnly {
		exactSymbols = append(exactSymbols, filter.GetDefaultExcludedSymbols()...)
	}
	if analyzerExclude != "" {
		fileExcludes, err := filter.ReadExcludes(analyzerExclude)
		if err != nil {
			return nil, err
		}
		exactSymbols = append(exactSymbols, fileExcludes...)
	}

	flt := filter.New(nil, globs)
	flt.SetExactSymbols(exactSymbols)

	points, err := detectWithOptionsFn([]*packages.Package{syntheticPkg}, DetectOptions{
		Filter:       flt,
		CheckBlank:   analyzerBlank,
		CheckAsserts: analyzerAsserts,
	})
	if err != nil {
		return nil, err
	}

	var allErrors []UncheckedError
	for _, pt := range points {
		pos := pass.Fset.Position(pt.Pos)
		var funcName, selName string
		if pt.Call != nil {
			fun := filter.BaseCallExpr(pt.Call.Fun)
			if sel, ok := fun.(*ast.SelectorExpr); ok {
				selName = sel.Sel.Name
				if obj := pass.TypesInfo.ObjectOf(sel.Sel); obj != nil {
					if fn, ok := obj.(*types.Func); ok {
						funcName = fn.FullName()
					}
				}
			} else if id, ok := fun.(*ast.Ident); ok {
				selName = id.Name
				if obj := pass.TypesInfo.ObjectOf(id); obj != nil {
					if fn, ok := obj.(*types.Func); ok {
						funcName = fn.FullName()
					}
				}
			}
		} else if pt.TypeAssert != nil {
			selName = "(type assertion)"
		}

		line := readSourceLine(pos.Filename, pos.Line)
		uerr := UncheckedError{
			Pos:          pos,
			Line:         line,
			FuncName:     funcName,
			SelectorName: selName,
		}
		allErrors = append(allErrors, uerr)

		pass.Report(analysis.Diagnostic{
			Pos:      pt.Pos,
			Message:  "unchecked error",
			Category: "errcheck",
		})
	}
	return Result{UncheckedErrors: allErrors}, nil
}
