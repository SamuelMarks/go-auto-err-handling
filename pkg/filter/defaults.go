// Package filter applies file and symbol filters to skip noisy error sites.
package filter

// DefaultSymbolGlobs defines a list of function signatures that are commonly ignored
// in Go programs and thus excluded by default to reduce noise.
//
// This list includes printing functions and memory buffer writes which, while returning
// errors, are rarely handled in application logic unless strict reliability determines 100% check coverage.
var DefaultSymbolGlobs = []string{
	// fmt package: Printing usually goes to stdout/stderr; failures are often ignored.
	"fmt.Print*",
	"fmt.Fprint*",
	"fmt.Sprint*",
	"fmt.Scan*",

	// log package: Similar to fmt.
	"log.Print*",
	"log.Output",

	// strings and bytes buffers: Writes to memory buffers (that don't do I/O) rarely fail (only OOM/panic).
	"strings.Builder.Write*",
	"bytes.Buffer.Write*",
	"bytes.Buffer.Read*",

	// io utilities: WriteString is often used for simple outputs.
	"io.WriteString",
}

// DefaultExcludedSymbols lists symbols excluded from checking by default, matching errcheck.
var DefaultExcludedSymbols = []string{
	// bytes
	"(*bytes.Buffer).Write",
	"(*bytes.Buffer).WriteByte",
	"(*bytes.Buffer).WriteRune",
	"(*bytes.Buffer).WriteString",

	// crypto
	"crypto/rand.Read",

	// fmt
	"fmt.Print",
	"fmt.Printf",
	"fmt.Println",
	"fmt.Fprint(*bytes.Buffer)",
	"fmt.Fprintf(*bytes.Buffer)",
	"fmt.Fprintln(*bytes.Buffer)",
	"fmt.Fprint(*strings.Builder)",
	"fmt.Fprintf(*strings.Builder)",
	"fmt.Fprintln(*strings.Builder)",
	"fmt.Fprint(os.Stderr)",
	"fmt.Fprintf(os.Stderr)",
	"fmt.Fprintln(os.Stderr)",

	// io
	"(*io.PipeReader).CloseWithError",
	"(*io.PipeWriter).CloseWithError",

	// math/rand
	"math/rand.Read",
	"(*math/rand.Rand).Read",

	// strings
	"(*strings.Builder).Write",
	"(*strings.Builder).WriteByte",
	"(*strings.Builder).WriteRune",
	"(*strings.Builder).WriteString",

	// hash
	"(hash.Hash).Write",
	"(*crypto/sha3.SHA3).Write",
	"(*crypto/sha3.SHAKE).Read",
	"(*crypto/sha3.SHAKE).Write",

	// hash/maphash
	"(*hash/maphash.Hash).Write",
	"(*hash/maphash.Hash).WriteByte",
	"(*hash/maphash.Hash).WriteString",
}

// GetDefaultExcludedSymbols returns a copy of the default excluded symbols.
func GetDefaultExcludedSymbols() []string {
	dst := make([]string, len(DefaultExcludedSymbols))
	copy(dst, DefaultExcludedSymbols)
	return dst
}

// GetDefaults returns the default symbol globs.
func GetDefaults() []string {
	// Return a copy to prevent mutation of the global slice
	dst := make([]string, len(DefaultSymbolGlobs))
	copy(dst, DefaultSymbolGlobs)
	return dst
}
