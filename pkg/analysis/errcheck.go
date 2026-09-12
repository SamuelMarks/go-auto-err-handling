package analysis

import (
	"bufio"
	"fmt"
	"go/ast"
	"go/token"
	"io"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/tools/go/ast/astutil"
	"golang.org/x/tools/go/packages"
)

// ErrcheckParser provides functionality to parse text output from the 'errcheck' tool
// and convert it into structured InjectionPoints for refactoring.
type ErrcheckParser struct {
	// fileMap maps absolute file paths to a context struct containing the Package and AST File.
	// This enables O(1) lookup when processing file paths from log output.
	fileMap map[string]fileContext
}

// fileContext internal holder for quick lookups.
type fileContext struct {
	pkg  *packages.Package
	file *ast.File
}

// filepathAbs is a test hook for stubbing filepath.Abs.
var filepathAbs = filepath.Abs

// NewErrcheckParser initializes a parser by indexing the provided loaded packages.
//
// pkgs: The packages loaded by the loader that correspond to the analysis target.
func NewErrcheckParser(pkgs []*packages.Package) *ErrcheckParser {
	fm := make(map[string]fileContext)
	for _, pkg := range pkgs {
		for _, syntax := range pkg.Syntax {
			if pos := pkg.Fset.Position(syntax.Pos()); pos.Filename != "" {
				// We normalize to absolute path to ensure matching works regardless of
				// how errcheck reports paths (relative vs abs).
				abs, err := filepathAbs(pos.Filename)
				if err == nil {
					fm[abs] = fileContext{pkg: pkg, file: syntax}
				}
			}
		}
	}
	return &ErrcheckParser{fileMap: fm}
}

// ParseErrcheckLine decomposes a line of errcheck output into its constituent path, line, and column.
//
// line: A line from errcheck stdout.
//
// Returns the extracted file path, 1-based line number, 1-based column number (defaulting to 1 if absent),
// and true if the line matches valid errcheck diagnostic format.
func ParseErrcheckLine(line string) (string, int, int, bool) {
	trimmed := strings.TrimSpace(line)
	if len(trimmed) == 0 {
		return "", 0, 0, false
	}

	var pathPrefix string
	rem := trimmed

	// Handle Windows drive letter prefix (e.g. "C:\..." or "d:/...")
	if len(trimmed) >= 3 && isDriveLetter(trimmed[0]) && trimmed[1] == ':' && (trimmed[2] == '\\' || trimmed[2] == '/') {
		pathPrefix = trimmed[:2]
		rem = trimmed[2:]
	}

	parts := strings.SplitN(rem, ":", 4)
	if len(parts) < 2 {
		return "", 0, 0, false
	}

	filePath := pathPrefix + parts[0]
	lineNum, err := strconv.Atoi(parts[1])
	if err != nil || lineNum <= 0 {
		return "", 0, 0, false
	}

	colNum := 1
	if len(parts) >= 3 {
		if parsedCol, err := strconv.Atoi(parts[2]); err == nil && parsedCol > 0 {
			colNum = parsedCol
		}
	}

	return filePath, lineNum, colNum, true
}

// isDriveLetter checks if a byte represents an ASCII alphabetical drive letter.
//
// b: The byte to check.
//
// Returns true if b is an ASCII letter 'a'-'z' or 'A'-'Z'.
func isDriveLetter(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

// Parse reads the errcheck output from the provided reader and generates injection points.
//
// reader: Source of the errcheck stdout (e.g. strings.NewReader or os.Stdin).
//
// Returns a slice of valid InjectionPoints where unhandled errors were reported.
// Lines that cannot be parsed or point to files not currently loaded are skipped silently.
func (p *ErrcheckParser) Parse(reader io.Reader) ([]InjectionPoint, error) {
	var points []InjectionPoint
	scanner := bufio.NewScanner(reader)

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "//") || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "checking ") {
			continue
		}

		path, lineNum, colNum, ok := ParseErrcheckLine(line)
		if !ok {
			continue
		}

		// Resolve File
		absPath, err := filepathAbs(path)
		if err != nil {
			continue
		}

		ctx, ok := p.fileMap[absPath]
		if !ok {
			// File reported by errcheck is not in the loaded package set.
			continue
		}

		// Locate the exact AST node and create the InjectionPoint
		// errcheck reports the position of the identifier being called.
		// We need to resolve that position to a token.Pos in our FileSet.
		tokenFile := findTokenFile(ctx.pkg.Fset, absPath)
		if tokenFile == nil {
			continue
		}

		// Calculate Pos from line/col
		if lineNum > tokenFile.LineCount() {
			continue
		}
		lineStart := tokenFile.LineStart(lineNum)
		pos := lineStart + token.Pos(colNum-1)

		point, found := resolveNodeContext(ctx, pos, lineNum, tokenFile)
		if found {
			points = append(points, point)
		}
	}

	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("error reading errcheck output: %w", err)
	}

	return points, nil
}

// findTokenFile locates the token.File correspondence for a filename in a FileSet.
//
// fset: The file set.
// name: The absolute path of the file.
func findTokenFile(fset *token.FileSet, name string) *token.File {
	var found *token.File
	fset.Iterate(func(f *token.File) bool {
		if f.Name() == name {
			found = f
			return false
		}
		return true
	})
	return found
}

// extractCallOrTypeAssert extracts a CallExpr or TypeAssertExpr from an expression, unwrapping parentheses and unary operators.
//
// expr: The AST expression to unwrap and inspect.
//
// Returns the resolved *ast.CallExpr, *ast.TypeAssertExpr, or nil for both if neither is present.
func extractCallOrTypeAssert(expr ast.Expr) (*ast.CallExpr, *ast.TypeAssertExpr) {
	if expr == nil {
		return nil, nil
	}
	switch e := expr.(type) {
	case *ast.CallExpr:
		return e, nil
	case *ast.TypeAssertExpr:
		return nil, e
	case *ast.ParenExpr:
		return extractCallOrTypeAssert(e.X)
	case *ast.UnaryExpr:
		return extractCallOrTypeAssert(e.X)
	default:
		var foundCall *ast.CallExpr
		var foundAssert *ast.TypeAssertExpr
		ast.Inspect(expr, func(n ast.Node) bool {
			if foundCall != nil || foundAssert != nil {
				return false
			}
			if c, ok := n.(*ast.CallExpr); ok {
				foundCall = c
				return false
			}
			if ta, ok := n.(*ast.TypeAssertExpr); ok {
				foundAssert = ta
				return false
			}
			return true
		})
		return foundCall, foundAssert
	}
}

// resolveNodeContext traverses the AST at the specific position to build the InjectionPoint.
//
// ctx: The file context (pkg/file).
// pos: The target position.
// lineNum: The 1-based target line number.
// tokenFile: The token.File containing line offset tables.
//
// Returns an InjectionPoint and true if a valid call site or type assertion was found.
func resolveNodeContext(ctx fileContext, pos token.Pos, lineNum int, tokenFile *token.File) (InjectionPoint, bool) {
	path, _ := astutil.PathEnclosingInterval(ctx.file, pos, pos)

	var call *ast.CallExpr
	var typeAssert *ast.TypeAssertExpr
	var stmt ast.Stmt
	var assign *ast.AssignStmt
	var vspec *ast.ValueSpec

	// Traverse up from the leaf to find CallExpr, TypeAssertExpr, enclosing Stmt, AssignStmt, or ValueSpec.
	for _, node := range path {
		if c, ok := node.(*ast.CallExpr); ok && call == nil && typeAssert == nil {
			call = c
		}
		if ta, ok := node.(*ast.TypeAssertExpr); ok && typeAssert == nil && call == nil {
			typeAssert = ta
		}
		if s, ok := node.(ast.Stmt); ok && stmt == nil {
			stmt = s
			if a, ok := s.(*ast.AssignStmt); ok {
				assign = a
			}
		}
		if vs, ok := node.(*ast.ValueSpec); ok && vspec == nil {
			vspec = vs
		}
	}

	// Case A: If pos matched a blank identifier or variable in an AssignStmt LHS,
	// resolve the corresponding RHS expression directly.
	if assign != nil && call == nil && typeAssert == nil {
		for i, lhs := range assign.Lhs {
			if pos >= lhs.Pos() && pos <= lhs.End() {
				if len(assign.Rhs) == len(assign.Lhs) && i < len(assign.Rhs) {
					call, typeAssert = extractCallOrTypeAssert(assign.Rhs[i])
				} else if len(assign.Rhs) == 1 {
					call, typeAssert = extractCallOrTypeAssert(assign.Rhs[0])
				}
				break
			}
		}
	}

	// Case B: If pos matched a blank identifier or variable in a ValueSpec (var _ = ...),
	// resolve the corresponding ValueSpec value expression directly.
	if vspec != nil && call == nil && typeAssert == nil {
		for i, name := range vspec.Names {
			if pos >= name.Pos() && pos <= name.End() {
				if len(vspec.Values) == len(vspec.Names) && i < len(vspec.Values) {
					call, typeAssert = extractCallOrTypeAssert(vspec.Values[i])
				} else if len(vspec.Values) == 1 {
					call, typeAssert = extractCallOrTypeAssert(vspec.Values[0])
				}
				break
			}
		}
	}

	// Case C: Fallback for line-only matching: inspect AST nodes on the target line.
	if (call == nil && typeAssert == nil) || (stmt == nil && vspec == nil) {
		if tokenFile != nil && lineNum > 0 && lineNum <= tokenFile.LineCount() {
			ast.Inspect(ctx.file, func(node ast.Node) bool {
				if node == nil {
					return false
				}
				p := node.Pos()
				if p.IsValid() && tokenFile.Line(p) == lineNum {
					if c, ok := node.(*ast.CallExpr); ok && call == nil && typeAssert == nil {
						call = c
					}
					if ta, ok := node.(*ast.TypeAssertExpr); ok && typeAssert == nil && call == nil {
						typeAssert = ta
					}
					if s, ok := node.(ast.Stmt); ok {
						if _, isBlock := s.(*ast.BlockStmt); !isBlock {
							stmt = s
							if a, ok := s.(*ast.AssignStmt); ok {
								assign = a
							}
						}
					}
				}
				return true
			})
		}
	}

	if call == nil && typeAssert == nil {
		return InjectionPoint{}, false
	}

	kind := KindCall
	var ptPos token.Pos
	if call != nil {
		ptPos = call.Pos()
		if isRecover(ctx.pkg.TypesInfo, call) {
			kind = KindRecover
		}
	} else if typeAssert != nil {
		kind = KindTypeAssert
		ptPos = typeAssert.Pos()
	}

	if stmt == nil {
		stmt = findEnclosingStmt(ctx.file, ptPos)
	}

	if stmt == nil && vspec == nil {
		return InjectionPoint{}, false
	}

	return InjectionPoint{
		Pkg:        ctx.pkg,
		File:       ctx.file,
		Call:       call,
		TypeAssert: typeAssert,
		Kind:       kind,
		Stmt:       stmt,
		Assign:     assign,
		Pos:        ptPos,
	}, true
}
