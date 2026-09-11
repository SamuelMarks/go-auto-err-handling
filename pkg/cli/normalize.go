// Package cli provides the go-auto-err-handling CLI configuration and execution engine.
package cli

import "strings"

// NormalizeArgs pre-processes command line arguments to support standard Go flag syntax
// (single-dash flags like -blank, -asserts, -assert, -exclude) alongside Kong double-dash syntax.
//
// It converts single-dash flags into double-dash equivalents, maps the '-assert' alias
// to '--asserts', and preserves positional arguments and arguments after '--'.
//
// args: Raw command-line arguments (typically os.Args[1:]).
//
// Returns a slice of normalized arguments suitable for Kong parsing.
func NormalizeArgs(args []string) []string {
	normalized := make([]string, 0, len(args))
	afterDoubleDash := false

	for _, arg := range args {
		if afterDoubleDash {
			normalized = append(normalized, arg)
			continue
		}

		if arg == "--" {
			afterDoubleDash = true
			normalized = append(normalized, arg)
			continue
		}

		// Double dash arguments or single hyphen stdin are passed through.
		if strings.HasPrefix(arg, "--") || arg == "-" || !strings.HasPrefix(arg, "-") {
			normalized = append(normalized, arg)
			continue
		}

		// Single-dash flag (e.g., -blank, -assert, -exclude=file.txt)
		flagBody := arg[1:]
		if equalsIdx := strings.Index(flagBody, "="); equalsIdx != -1 {
			flagName := flagBody[:equalsIdx]
			flagVal := flagBody[equalsIdx+1:]
			if flagName == "assert" {
				flagName = "asserts"
			}
			normalized = append(normalized, "--"+flagName+"="+flagVal)
		} else {
			flagName := flagBody
			if flagName == "assert" {
				flagName = "asserts"
			}
			normalized = append(normalized, "--"+flagName)
		}
	}

	return normalized
}
