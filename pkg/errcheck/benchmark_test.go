package errcheck

import (
	"testing"
)

// BenchmarkChecker_CheckPaths benchmarks concurrent loading and checking of packages.
func BenchmarkChecker_CheckPaths(b *testing.B) {
	var c Checker
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, err := c.CheckPaths(".")
		if err != nil {
			b.Fatalf("CheckPaths failed: %v", err)
		}
	}
}

// BenchmarkSink stores results to avoid compiler optimizations during benchmarks.
var BenchmarkSink Result

// BenchmarkChecker_CheckPackage benchmarks checking a single loaded package.
func BenchmarkChecker_CheckPackage(b *testing.B) {
	var c Checker
	pkgs, err := c.LoadPackages(".")
	if err != nil {
		b.Fatalf("LoadPackages failed: %v", err)
	}
	if len(pkgs) == 0 {
		b.Fatal("no packages loaded")
	}
	pkg := pkgs[0]

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		BenchmarkSink = c.CheckPackage(pkg)
	}
}

// BenchmarkReadSourceLineWithCache benchmarks repeated line retrieval with and without line caching.
func BenchmarkReadSourceLineWithCache(b *testing.B) {
	cache := make(map[string][]string)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = readSourceLineWithCache(cache, "benchmark_test.go", 10)
	}
}
