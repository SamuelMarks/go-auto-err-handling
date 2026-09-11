// Package filter applies file and symbol filters to skip noisy error sites.
package filter

import (
	"fmt"
	"regexp"
	"strings"
)

// ParseIgnorePackages parses legacy -ignore (pkg:regex,...) and -ignorepkg (pkg1,pkg2,...) strings
// into a map of package path to compiled regular expressions.
// If a package is listed in ignorePkg or ignore with empty regex, the map entry holds nil (ignoring the whole package).
//
// ignore: Comma-separated list of pkg:regex pairs.
// ignorePkg: Comma-separated list of package paths to ignore entirely.
//
// Returns a map of package paths to regexes or an error if regex compilation fails.
func ParseIgnorePackages(ignore, ignorePkg string) (map[string]*regexp.Regexp, error) {
	result := make(map[string]*regexp.Regexp)

	if ignorePkg != "" {
		for _, pkg := range strings.Split(ignorePkg, ",") {
			pkg = strings.TrimSpace(pkg)
			if pkg != "" {
				result[pkg] = nil
			}
		}
	}

	if ignore != "" {
		for _, pair := range strings.Split(ignore, ",") {
			pair = strings.TrimSpace(pair)
			if pair == "" {
				continue
			}
			colonIndex := strings.Index(pair, ":")
			var pkg, re string
			if colonIndex == -1 {
				pkg = ""
				re = pair
			} else {
				pkg = strings.TrimSpace(pair[:colonIndex])
				re = strings.TrimSpace(pair[colonIndex+1:])
			}
			regex, err := regexp.Compile(re)
			if err != nil {
				return nil, fmt.Errorf("invalid ignore pattern for package %q (%s): %w", pkg, re, err)
			}
			result[pkg] = regex
		}
	}

	return result, nil
}
