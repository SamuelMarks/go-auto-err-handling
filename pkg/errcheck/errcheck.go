package errcheck

import (
	"errors"
	"fmt"
	"go/token"
	"io"
	"os"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"

	analysisPkg "github.com/SamuelMarks/go-auto-err-handling/pkg/analysis"
	"github.com/SamuelMarks/go-auto-err-handling/pkg/filter"
	"golang.org/x/tools/go/packages"
)

// ErrNoGoFiles is returned when a package contains no Go source files.
var ErrNoGoFiles = errors.New("package contains no go source files")

// DefaultExcludedSymbols is the canonical list of standard library functions and methods
// excluded by default to avoid noise (e.g. fmt.Println, bytes.Buffer.Write).
var DefaultExcludedSymbols = filter.GetDefaultExcludedSymbols()

// ReadExcludes reads an exclude file containing function and method signatures,
// ignoring lines that start with // comments or empty lines.
//
// path: The filesystem path to the exclude file.
//
// Returns the slice of excluded signatures, or an error if reading fails.
func ReadExcludes(path string) ([]string, error) {
	return filter.ReadExcludes(path)
}

// Analyzer is the go/analysis Analyzer for errcheck.
var Analyzer = analysisPkg.Analyzer

// UncheckedError describes an unhandled error or type assertion location.
type UncheckedError struct {
	// Pos is the file, line, and column position.
	Pos token.Position
	// Line is the trimmed source code line text.
	Line string
	// FuncName is the fully qualified name of the unhandled function or method.
	FuncName string
	// SelectorName is the identifier name of the call or assertion.
	SelectorName string
}

// Result contains all unchecked errors discovered by the Checker.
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

// Exclusions defines the exclusion criteria for the Checker.
type Exclusions struct {
	// Packages lists package import paths to ignore entirely.
	Packages []string
	// SymbolRegexpsByPackage maps package paths to regexes for ignoring symbol names.
	SymbolRegexpsByPackage map[string]*regexp.Regexp
	// Symbols lists exact fully qualified symbol signatures to exclude.
	Symbols []string
	// TestFiles disables checking of *_test.go files when true.
	TestFiles bool
	// GeneratedFiles disables checking of generated Go files when true.
	GeneratedFiles bool
	// BlankAssignments disables checking of errors assigned to the blank identifier '_' when true.
	BlankAssignments bool
	// TypeAssertions disables checking of unchecked type assertions when true.
	TypeAssertions bool
}

// Checker coordinates package loading and static error checking matching errcheck.
type Checker struct {
	// Exclusions holds the active exclusion configurations.
	Exclusions Exclusions
	// Tags lists build tags to include when loading packages.
	Tags []string
	// Mod specifies the module download mode (e.g., "readonly", "vendor").
	Mod string
	// LogWriter specifies an optional destination writer for verbose progress logging.
	LogWriter io.Writer
}

// loadPackagesFn is a package-level hook for stubbing packages.Load in tests.
var loadPackagesFn = packages.Load

// numCPUFn is a package-level hook for stubbing runtime.NumCPU in tests.
var numCPUFn = runtime.NumCPU

// detectWithOptionsFn is a package-level hook for stubbing analysis.DetectWithOptions in tests.
var detectWithOptionsFn = analysisPkg.DetectWithOptions

// LoadPackages loads packages matching the specified import paths or patterns using the Checker's configuration.
//
// paths: Package paths or patterns (e.g., ".", "./...").
//
// Returns loaded packages or an error if loading fails.
func (c *Checker) LoadPackages(paths ...string) ([]*packages.Package, error) {
	cfg := &packages.Config{
		Mode: packages.NeedName | packages.NeedFiles | packages.NeedCompiledGoFiles |
			packages.NeedImports | packages.NeedDeps | packages.NeedTypes | packages.NeedTypesSizes |
			packages.NeedSyntax | packages.NeedTypesInfo,
		Tests: !c.Exclusions.TestFiles,
	}
	if len(c.Tags) > 0 {
		cfg.BuildFlags = append(cfg.BuildFlags, "-tags="+strings.Join(c.Tags, ","))
	}
	if c.Mod != "" {
		cfg.BuildFlags = append(cfg.BuildFlags, "-mod="+c.Mod)
	}

	pkgs, err := loadPackagesFn(cfg, paths...)
	if err != nil {
		return nil, err
	}
	return pkgs, nil
}

// CheckPackage analyzes a single loaded package and returns all discovered unchecked errors.
//
// pkg: The loaded package to inspect.
//
// Returns a Result containing unchecked errors found in pkg.
func (c *Checker) CheckPackage(pkg *packages.Package) Result {
	if pkg == nil {
		return Result{}
	}

	flt := filter.New(nil, nil)
	flt.SetExactSymbols(c.Exclusions.Symbols)
	flt.SetIgnoreTests(c.Exclusions.TestFiles)
	flt.SetIgnoreGenerated(c.Exclusions.GeneratedFiles)

	ignoreMap := make(map[string]*regexp.Regexp)
	for p, re := range c.Exclusions.SymbolRegexpsByPackage {
		ignoreMap[p] = re
	}
	dotStar := regexp.MustCompile(".*")
	for _, p := range c.Exclusions.Packages {
		ignoreMap[p] = dotStar
	}
	flt.SetIgnorePackages(ignoreMap)

	points, err := detectWithOptionsFn([]*packages.Package{pkg}, analysisPkg.DetectOptions{
		Filter:         flt,
		CheckBlank:     !c.Exclusions.BlankAssignments,
		CheckAsserts:   !c.Exclusions.TypeAssertions,
		StrictErrcheck: true,
	})
	if err != nil {
		return Result{}
	}

	lineCache := make(map[string][]string)
	var allErrors []UncheckedError
	for _, pt := range points {
		var pos token.Position
		if pkg.Fset != nil {
			pos = pkg.Fset.Position(pt.Pos)
		}

		var funcName, selName string
		if pt.Call != nil {
			funcName = analysisPkg.FullName(pkg.TypesInfo, pt.Call)
			selName = analysisPkg.SelectorName(pkg.TypesInfo, pt.Call)
		}

		line := readSourceLineWithCache(lineCache, pos.Filename, pos.Line)
		uerr := UncheckedError{
			Pos:          pos,
			Line:         line,
			FuncName:     funcName,
			SelectorName: selName,
		}
		allErrors = append(allErrors, uerr)
	}

	return Result{UncheckedErrors: allErrors}
}

// CheckPaths loads and checks packages concurrently across CPU workers, deduplicating errors.
//
// paths: The package paths or patterns to check.
//
// Returns the aggregate deduplicated Result or an error if loading fails.
func (c *Checker) CheckPaths(paths ...string) (Result, error) {
	pkgs, err := c.LoadPackages(paths...)
	if err != nil {
		return Result{}, err
	}

	for _, pkg := range pkgs {
		if len(pkg.Errors) > 0 {
			return Result{}, fmt.Errorf("errors while loading package %s: %v", pkg.ID, pkg.Errors)
		}
	}

	work := make(chan *packages.Package, len(pkgs))
	for _, pkg := range pkgs {
		work <- pkg
	}
	close(work)

	numWorkers := numCPUFn()
	if numWorkers < 1 {
		numWorkers = 1
	}

	var wg sync.WaitGroup
	var mu sync.Mutex
	var aggregate Result

	for i := 0; i < numWorkers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for p := range work {
				if c.LogWriter != nil && p.Types != nil {
					mu.Lock()
					if _, pErr := fmt.Fprintf(c.LogWriter, "checking %s\n", p.Types.Path()); pErr != nil {
						mu.Unlock()
						return
					}
					mu.Unlock()
				}
				r := c.CheckPackage(p)
				mu.Lock()
				aggregate.Append(r)
				mu.Unlock()
			}
		}()
	}

	wg.Wait()
	return aggregate.Unique(), nil
}

// readSourceLine retrieves the trimmed text of the source line at the specified 1-based line number.
//
// filename: The path to the source file.
// lineNum: The 1-based target line number.
//
// Returns the trimmed line text, or "??" if unreadable or out of bounds.
func readSourceLine(filename string, lineNum int) string {
	return readSourceLineWithCache(nil, filename, lineNum)
}

// readSourceLineWithCache retrieves the trimmed text of the source line using a filename cache.
//
// cache: Cache map of filenames to parsed file lines.
// filename: The path to the source file.
// lineNum: The 1-based target line number.
//
// Returns the trimmed line text, or "??" if unreadable or out of bounds.
func readSourceLineWithCache(cache map[string][]string, filename string, lineNum int) string {
	if lineNum <= 0 || filename == "" {
		return "??"
	}
	var lines []string
	if cache != nil {
		cached, ok := cache[filename]
		if ok {
			lines = cached
		} else {
			lines = readFileLines(filename)
			cache[filename] = lines
		}
	} else {
		lines = readFileLines(filename)
	}

	if lineNum-1 >= 0 && lineNum-1 < len(lines) {
		return strings.TrimSpace(lines[lineNum-1])
	}
	return "??"
}

// readFileLines reads all lines from the specified file into a string slice.
//
// filename: The path to the file to read.
//
// Returns a slice of lines, or nil if reading fails or file is empty.
func readFileLines(filename string) []string {
	data, err := os.ReadFile(filename)
	if err != nil {
		return nil
	}
	content := strings.TrimSuffix(string(data), "\n")
	if len(content) == 0 {
		return nil
	}
	return strings.Split(content, "\n")
}
