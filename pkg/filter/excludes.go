// Package filter applies file and symbol filters to skip noisy error sites.
package filter

import (
	"bufio"
	"bytes"
	"os"
	"strings"
)

// ReadExcludes reads an exclude file, a newline-delimited file containing symbol patterns
// for which unchecked errors are permitted.
// Lines beginning with '//' or '#' as well as blank lines are ignored.
//
// path: File path to the exclusion file.
//
// Returns a slice of exclusion symbol strings or an error if reading fails.
func ReadExcludes(path string) ([]string, error) {
	buf, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	var excludes []string
	scanner := bufio.NewScanner(bytes.NewReader(buf))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "//") || strings.HasPrefix(line, "#") {
			continue
		}
		excludes = append(excludes, line)
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return excludes, nil
}
