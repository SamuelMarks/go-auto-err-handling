package runner

import (
	"bytes"
	"errors"
	"fmt"
	"go/ast"
	"go/format"
	"go/token"
	"go/types"
	"io"
	"log"
	"os"
	"sort"

	"github.com/SamuelMarks/go-auto-err-handling/pkg/analysis"
	"github.com/SamuelMarks/go-auto-err-handling/pkg/filter"
	"github.com/SamuelMarks/go-auto-err-handling/pkg/loader"
	"github.com/SamuelMarks/go-auto-err-handling/pkg/report"
	"github.com/SamuelMarks/go-auto-err-handling/pkg/rewrite"
	"github.com/dave/dst"
	"github.com/hexops/gotextdiff"
	"github.com/hexops/gotextdiff/myers"
	"github.com/hexops/gotextdiff/span"
	"golang.org/x/tools/go/packages"
	"golang.org/x/tools/imports" // Added for imports.Process
)

// Options configuration for the runner.
type Options struct {
	// EnablePreexistingErr enables fixes for functions that already return an error.
	EnablePreexistingErr bool

	// EnableNonExistingErr enables changing function signatures to add error returns.
	EnableNonExistingErr bool

	// EnableThirdPartyErr enables checking errors from third-party libraries.
	EnableThirdPartyErr bool

	// EnableTestRefactor allows modification of test function bodies.
	EnableTestRefactor bool

	// Check enables CI mode (exit 1 on issues).
	Check bool

	// ExcludeGlob is a list of file glob patterns to exclude.
	ExcludeGlob []string

	// ExcludeSymbolGlob is a list of symbol glob patterns to exclude.
	ExcludeSymbolGlob []string

	// DryRun enables preview mode.
	DryRun bool

	// UseDefaultExclusions applies the default list of ignored symbols.
	UseDefaultExclusions bool

	// PanicToReturn enables rewriting of explicit panic() calls.
	PanicToReturn bool

	// RetainPanics restricts panic replacement to only those wrapping errors.
	RetainPanics bool

	// Recursive enables recursive directory scanning.
	Recursive bool

	// Paths to analyze.
	Paths []string

	// MainHandler strategy for entry points.
	MainHandler string

	// NonErrorFallback strategy for functions that do not return error.
	NonErrorFallback string

	// ErrorTemplate template for return statements.
	ErrorTemplate string

	// Blank enables checking for errors assigned to blank identifier.
	Blank bool

	// Asserts enables checking for ignored type assertion results.
	Asserts bool

	// StrictErrcheck enforces strict errcheck parity (exact default exclusions, strict flags).
	StrictErrcheck bool

	// IgnoreTests disables checking of _test.go files.
	IgnoreTests bool

	// IgnoreGenerated disables checking of files with generated code headers.
	IgnoreGenerated bool

	// Exclude specifies path to file containing list of functions to exclude.
	Exclude string

	// ExcludeOnly specifies that only exclusions from the exclude file should be used.
	ExcludeOnly bool

	// Tags specifies build tags to include.
	Tags []string

	// Mod specifies module download mode (readonly or vendor).
	Mod string

	// AbsPath specifies printing absolute paths to files in reports.
	AbsPath bool

	// Verbose specifies printing verbose output with selector names.
	Verbose bool

	// Ignore specifies legacy comma-separated pkg:regex pairs.
	Ignore string

	// IgnorePkg specifies legacy comma-separated list of package paths to ignore.
	IgnorePkg string

	// Stdout writer for diagnostic output in check mode.
	Stdout io.Writer

	// FromErrcheck specifies a file path containing errcheck stdout to auto-fix.
	FromErrcheck string

	// ErrcheckReader provides an io.Reader containing errcheck stdout to auto-fix.
	ErrcheckReader io.Reader

	// Reporter collects statistics.
	Reporter *report.Reporter
}

// Run executes analysis and rewrites based on the provided options.
//
// opts: The configuration options.
//
// Returns failure if analysis or rewriting fails.
func Run(opts Options) error {
	if opts.Check {
		opts.DryRun = true
	}

	if opts.Reporter == nil {
		opts.Reporter = report.New()
	}

	var errcheckBytes []byte
	if opts.FromErrcheck != "" && opts.ErrcheckReader == nil {
		data, oErr := readFileFn(opts.FromErrcheck)
		if oErr != nil {
			return NewFatalError(fmt.Errorf("failed to open errcheck file: %w", oErr))
		}
		errcheckBytes = data
	} else if opts.ErrcheckReader != nil {
		data, rErr := io.ReadAll(opts.ErrcheckReader)
		if rErr != nil {
			return NewFatalError(fmt.Errorf("failed to read errcheck input: %w", rErr))
		}
		errcheckBytes = data
	}

	const maxIterations = 5

	for i := 0; i < maxIterations; i++ {
		prefix := fmt.Sprintf("[%d/%d]", i+1, maxIterations)

		if opts.Check {
			log.Printf("%s Analysis mode...", prefix)
		} else {
			log.Printf("%s Loading packages...", prefix)
		}

		var pkgs []*packages.Package
		var err error
		if len(opts.Tags) > 0 || opts.Mod != "" || opts.IgnoreTests || opts.Check || opts.StrictErrcheck {
			pkgs, err = loadPackagesWithOptionsFn(loader.LoadOptions{
				Patterns:             opts.Paths,
				Dir:                  ".",
				Recursive:            opts.Recursive,
				Tags:                 opts.Tags,
				Mod:                  opts.Mod,
				IgnoreTests:          opts.IgnoreTests,
				FatalOnPackageErrors: opts.Check || opts.StrictErrcheck,
			})
		} else {
			pkgs, err = loadPackagesFn(opts.Paths, ".", opts.Recursive)
		}
		if err != nil {
			return NewFatalError(fmt.Errorf("load failed: %w", err))
		}

		if len(pkgs) == 0 {
			log.Println("No packages found.")
			return nil
		}

		globs := opts.ExcludeSymbolGlob
		var exactSymbols []string
		if !opts.ExcludeOnly && opts.UseDefaultExclusions {
			exactSymbols = append(exactSymbols, filter.GetDefaultExcludedSymbols()...)
			if !opts.StrictErrcheck && !opts.Check {
				globs = append(globs, filter.GetDefaults()...)
			}
		}

		if opts.Exclude != "" {
			fileExcludes, err := filter.ReadExcludes(opts.Exclude)
			if err != nil {
				return NewFatalError(fmt.Errorf("failed to read excludes file: %w", err))
			}
			exactSymbols = append(exactSymbols, fileExcludes...)
		}

		flt := filter.New(opts.ExcludeGlob, globs)
		flt.SetExactSymbols(exactSymbols)
		flt.SetIgnoreGenerated(opts.IgnoreGenerated)
		flt.SetIgnoreTests(opts.IgnoreTests)

		if opts.Ignore != "" || opts.IgnorePkg != "" {
			ignoreMap, err := filter.ParseIgnorePackages(opts.Ignore, opts.IgnorePkg)
			if err != nil {
				return NewFatalError(fmt.Errorf("failed to parse ignore packages: %w", err))
			}
			flt.SetIgnorePackages(ignoreMap)
		}

		registry := newInterfaceRegistryFn(pkgs)

		var points []analysis.InjectionPoint
		if len(errcheckBytes) > 0 {
			parser := newErrcheckParserFn(pkgs)
			pts, pErr := parser.Parse(bytes.NewReader(errcheckBytes))
			if pErr != nil {
				return NewFatalError(fmt.Errorf("parsing errcheck input failed: %w", pErr))
			}
			points = pts
			errcheckBytes = nil
		} else if opts.Blank || opts.Asserts || opts.StrictErrcheck || opts.Check {
			points, err = detectWithOptionsFn(pkgs, analysis.DetectOptions{
				Filter:         flt,
				Debug:          opts.DryRun || opts.Verbose,
				CheckBlank:     opts.Blank,
				CheckAsserts:   opts.Asserts,
				StrictErrcheck: opts.StrictErrcheck,
			})
		} else {
			points, err = detectFn(pkgs, flt, opts.DryRun)
		}
		if err != nil {
			return NewFatalError(fmt.Errorf("analysis failed: %w", err))
		}

		if opts.Check {
			if len(points) > 0 {
				log.Printf("[FAIL] Found %d unhandled errors.", len(points))
				report.FormatErrors(opts.Stdout, pkgs, points, opts.AbsPath, opts.Verbose)
				return NewCheckError(len(points))
			}
			log.Println("[PASS] No unhandled errors.")
			return nil
		}

		hasPanics := false
		if opts.PanicToReturn {
			hasPanics = true
		}

		if len(points) == 0 && !hasPanics {
			log.Println("Codebase is stable.")
			break
		}

		log.Printf("Found %d unhandled errors.", len(points))

		mgr := newDstManagerFn(pkgs)
		count, err := applyRefactorsFn(mgr, points, opts, registry)
		if err != nil {
			return err
		}

		if count == 0 {
			log.Println("No changes applied (filtered or stable).")
			break
		}

		if opts.DryRun {
			if err := mgr.PrintDiffs(os.Stdout); err != nil {
				return err
			}
			break
		} else {
			if err := mgr.Save(); err != nil {
				return err
			}
		}
	}

	return nil
}

// dstManager coordinates DST file decorations, caching, and modifications.
type dstManager struct {
	pkgs     map[string]*packages.Package
	cache    map[string]*dst.File
	fset     *token.FileSet
	modified map[string]bool
}

// newDstManager initializes a new dstManager tracking parsed DST files and modifications.
//
// pkgs: The loaded packages to track.
//
// Returns the initialized dstManager.
func newDstManager(pkgs []*packages.Package) *dstManager {
	m := &dstManager{
		pkgs:     make(map[string]*packages.Package),
		cache:    make(map[string]*dst.File),
		modified: make(map[string]bool),
	}
	if len(pkgs) > 0 {
		m.fset = pkgs[0].Fset
	}
	for _, p := range pkgs {
		m.pkgs[p.ID] = p
	}
	return m
}

// Get returns the decorated DST file for the given AST file, caching it on first use.
func (m *dstManager) Get(pkg *packages.Package, astFile *ast.File) (*dst.File, error) {
	tokFile := m.fset.File(astFile.Pos())
	if tokFile == nil {
		return nil, fmt.Errorf("file not found in fset")
	}
	name := tokFile.Name()

	if d, ok := m.cache[name]; ok {
		return d, nil
	}

	d, err := decorateFileFn(m.fset, astFile)
	if err != nil {
		return nil, err
	}
	m.cache[name] = d
	return d, nil
}

// MarkModified records that the given AST file was modified.
func (m *dstManager) MarkModified(astFile *ast.File) {
	tokFile := m.fset.File(astFile.Pos())
	if tokFile != nil {
		m.modified[tokFile.Name()] = true
	}
}

// PrintDiffs writes diffs for modified files to the provided writer.
func (m *dstManager) PrintDiffs(w *os.File) error {
	paths := make([]string, 0, len(m.modified))
	for k := range m.modified {
		paths = append(paths, k)
	}
	sort.Strings(paths)

	for _, path := range paths {
		orig, err := readFileFn(path)
		if err != nil {
			return err
		}

		d := m.cache[path]
		var buf bytes.Buffer
		if err := restorerFprintFn(&buf, d); err != nil {
			return err
		}

		edits := myers.ComputeEdits(span.URIFromPath(path), string(orig), buf.String())
		unified := gotextdiff.ToUnified(path, path, string(orig), edits)
		if _, err := fmt.Fprint(w, unified); err != nil {
			return err
		}
	}
	return nil
}

// Save writes modified files back to disk.
func (m *dstManager) Save() error {
	for path := range m.modified {
		d := m.cache[path]
		f, err := createFileFn(path)
		if err != nil {
			return err
		}
		writeErr := restorerFprintFn(f, d)
		closeErr := f.Close()
		if writeErr != nil {
			return errors.Join(writeErr, closeErr)
		}
		if closeErr != nil {
			return closeErr
		}
	}
	return nil
}

// applyRefactors executes code rewrites across all discovered injection points according to runner options.
//
// mgr: The DST manager tracking AST-to-DST file transformations.
// points: The injection points to remediate.
// opts: The runner configuration options.
// registry: The interface compliance registry.
//
// Returns the total number of applied modifications and any error encountered.
func applyRefactors(mgr *dstManager, points []analysis.InjectionPoint, opts Options, registry *analysis.InterfaceRegistry) (int, error) {
	totalChanges := 0

	for _, p := range points {
		if !opts.EnableThirdPartyErr && isThirdParty(p) {
			continue
		}

		dstFile, err := mgr.Get(p.Pkg, p.File)
		if err != nil {
			// If we can't get DST, we can't refactor this file.
			// Propagate error to avoid silent failures in test mode.
			return totalChanges, err
		}

		ctx := findEnclosingFuncFn(p.Pkg, p.File, p.Pos)
		if ctx == nil {
			continue
		}

		// Respect test refactoring flag.
		// If disable flag is set, skip any test handling.
		if !opts.EnableTestRefactor {
			if ctx.TestParam != "" {
				continue
			}
		}

		hasErr := hasErrorReturn(ctx.Sig)
		injector := rewrite.NewInjector(p.Pkg, opts.ErrorTemplate, opts.MainHandler, opts.RetainPanics)
		injector.NonErrorFallback = opts.NonErrorFallback

		if hasErr {
			if opts.EnablePreexistingErr {
				if ctx.TestParam != "" {
					injector.TestParam = ctx.TestParam
				}

				applied, err := rewriteFileFn(injector, dstFile, p.File, []analysis.InjectionPoint{p})
				if err != nil {
					return totalChanges, err
				}
				if applied {
					totalChanges++
					mgr.MarkModified(p.File)
					opts.Reporter.IncHandled()
					opts.Reporter.AddFile(mgr.fset.Position(p.File.Pos()).Filename)
				}
			}
		} else if opts.EnableNonExistingErr {
			// If it's a Closure literal without a test param context, skip it.
			if ctx.IsLiteral() && ctx.TestParam == "" {
				continue
			}

			// Test Handler Handling (inject t.Fatal instead of signature change)
			if ctx.TestParam != "" {
				if err := handleTestErrorFn(p.Pkg, dstFile, p.Call, p.Stmt, ctx.TestParam); err == nil {
					totalChanges++
					mgr.MarkModified(p.File)
					opts.Reporter.IncHandled()
				}
				continue
			}

			// Main/Init Entry Point Handling
			if ctx.Decl != nil {
				if isEntryPointFn(p.Pkg.TypesInfo.ObjectOf(ctx.Decl.Name).(*types.Func)) {
					if err := handleEntryPointFn(p.Pkg, dstFile, p.Call, p.Stmt, opts.MainHandler); err == nil {
						totalChanges++
						mgr.MarkModified(p.File)
						opts.Reporter.IncHandled()
					}
					continue
				}
			}

			if ctx.Decl == nil {
				continue
			}

			fnObj := p.Pkg.TypesInfo.ObjectOf(ctx.Decl.Name).(*types.Func)
			conflicts, err := checkComplianceFn(registry, fnObj)
			if err != nil {
				return totalChanges, err
			}
			if len(conflicts) > 0 {
				applied, err := logFallbackFn(injector, dstFile, p.File, p)
				if err != nil {
					return totalChanges, err
				}
				if applied {
					totalChanges++
					mgr.MarkModified(p.File)
				}
				continue
			}

			changed, err := addErrorToSignatureFn(p.Pkg.Fset, ctx.Decl)
			if err != nil {
				return totalChanges, err
			}
			if changed {
				if err := patchSignatureFn(p.Pkg.TypesInfo, ctx.Decl, fnObj.Pkg()); err != nil {
					return totalChanges, err
				}
				res, err := findDstNodeFn(mgr.fset, dstFile, p.File, ctx.Decl)
				if err == nil {
					if dstDecl, ok := res.Node.(*dst.FuncDecl); ok {
						if _, err := addErrorToSignatureDSTFn(dstDecl); err != nil {
							return totalChanges, err
						}
					}
				}

				applied, err := rewriteFileFn(injector, dstFile, p.File, []analysis.InjectionPoint{p})
				if err != nil {
					return totalChanges, err
				}
				if applied {
					totalChanges++
					mgr.MarkModified(p.File)
					// Trigger recursive propagation
					newObj := p.Pkg.TypesInfo.ObjectOf(ctx.Decl.Name)
					propCount, err := propagateCallersFn([]*packages.Package{p.Pkg}, mgr, newObj, opts.MainHandler)
					if err != nil {
						// Return error to avoid silent failure on partial refactor.
						return totalChanges, err
					}
					totalChanges += propCount
				}
			}
		}
	}

	if opts.PanicToReturn {
		for id, pkg := range mgr.pkgs {
			_ = id
			inj := rewrite.NewInjector(pkg, opts.ErrorTemplate, opts.MainHandler, opts.RetainPanics)
			inj.NonErrorFallback = opts.NonErrorFallback

			for _, f := range pkg.Syntax {
				dstFile, err := mgr.Get(pkg, f)
				if err != nil {
					continue
				}
				applied, err := rewritePanicsFn(inj, dstFile, f)
				if err != nil {
					log.Printf("Panic rewrite warning: %v", err)
				}
				if applied {
					totalChanges++
					mgr.MarkModified(f)
				}
			}
		}
	}

	return totalChanges, nil
}

// isThirdParty tests whether an injection point's target function originates from an external package.
//
// p: The injection point to inspect.
//
// Returns true if the call targets an external third-party package.
func isThirdParty(p analysis.InjectionPoint) bool {
	if p.Call == nil || p.Call.Fun == nil {
		return false
	}
	if p.Pkg == nil || p.Pkg.TypesInfo == nil {
		return false
	}
	info := p.Pkg.TypesInfo
	var obj types.Object

	switch fun := p.Call.Fun.(type) {
	case *ast.Ident:
		obj = info.ObjectOf(fun)
	case *ast.SelectorExpr:
		obj = info.ObjectOf(fun.Sel)
	}

	if obj == nil || obj.Pkg() == nil || p.Pkg.Types == nil {
		return false
	}

	return obj.Pkg().Path() != p.Pkg.Types.Path()
}

var errorInterface *types.Interface

func init() {
	errorInterface = types.Universe.Lookup("error").Type().Underlying().(*types.Interface)
}

// hasErrorReturn checks if any of the signature's return values implements the error interface.
//
// sig: The function or method signature.
//
// Returns true if at least one return value is an error type.
func hasErrorReturn(sig *types.Signature) bool {
	if sig == nil {
		return false
	}
	res := sig.Results()
	if res.Len() == 0 {
		return false
	}
	for i := 0; i < res.Len(); i++ {
		if isError(res.At(i).Type()) {
			return true
		}
	}
	return false
}

// isError checks if the given type is or implements the standard error interface.
//
// t: The type to check.
//
// Returns true if t represents an error.
func isError(t types.Type) bool {
	if t == nil {
		return false
	}
	if t.String() == "error" || t.String() == "builtin.error" ||
		types.Identical(t, types.Universe.Lookup("error").Type()) {
		return true
	}
	return types.Implements(t, errorInterface)
}

// formatAST formats the AST node and runs import processing.
// Use for tests requiring manual invocation of formatting logic.
func formatAST(fset *token.FileSet, node interface{}, filename string) ([]byte, error) {
	var buf bytes.Buffer
	if err := format.Node(&buf, fset, node); err != nil {
		return nil, err
	}
	// Use imports process to fix missing imports like "fmt"
	return imports.Process(filename, buf.Bytes(), nil)
}
