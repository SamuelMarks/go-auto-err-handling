package analysis

import (
	"github.com/SamuelMarks/go-auto-err-handling/pkg/filter"
	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/packages"
)

// Analyzer provides a standard go/analysis analyzer for checking unhandled errors and assertions.
var Analyzer = &analysis.Analyzer{
	Name: "errcheck",
	Doc:  "errcheck finds unchecked errors and type assertions in Go code",
	Run:  runAnalyzer,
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
	Analyzer.Flags.BoolVar(&analyzerAsserts, "asserts", false, "if true, check for ignored type assertion results")
	Analyzer.Flags.StringVar(&analyzerExclude, "exclude", "", "path to file containing list of functions to exclude")
	Analyzer.Flags.BoolVar(&analyzerExcludeOnly, "excludeonly", false, "use only excludes from exclude file")
}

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
		globs = append(globs, filter.GetDefaults()...)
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

	for _, pt := range points {
		pass.Report(analysis.Diagnostic{
			Pos:      pt.Pos,
			Message:  "unchecked error",
			Category: "errcheck",
		})
	}
	return nil, nil
}
