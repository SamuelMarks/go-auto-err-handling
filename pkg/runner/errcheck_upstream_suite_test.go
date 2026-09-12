package runner

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SamuelMarks/go-auto-err-handling/pkg/errcheck"
)

// TestErrcheckUpstream_SuiteA runs the canonical testdata/src/a suite from kisielk/errcheck,
// verifying exact parity for single, tuple, custom, concrete, pointer, alias, struct member,
// map, goroutine, defer, and stdlib exclusions.
func TestErrcheckUpstream_SuiteA(t *testing.T) {
	tmpDir := t.TempDir()
	goMod := []byte("module example.com/suitea\n\ngo 1.22\n")
	if err := os.WriteFile(filepath.Join(tmpDir, "go.mod"), goMod, 0644); err != nil {
		t.Fatalf("failed to write go.mod: %v", err)
	}

	mainGo := []byte(`package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"math/rand"
	mrand "math/rand"
	"os"
)

func a() error {
	fmt.Println("this function returns an error")
	return nil
}

func b() (int, error) {
	fmt.Println("this function returns an int and an error")
	return 0, nil
}

func c() int {
	fmt.Println("this function returns an int")
	return 7
}

func rec() {
	defer func() {
		recover()
		_ = recover()
	}()
	defer recover()
}

type MyError string

func (e MyError) Error() string {
	return string(e)
}

func customError() error {
	return MyError("an error occurred")
}

func customConcreteError() MyError {
	return MyError("an error occurred")
}

func customConcreteErrorTuple() (int, MyError) {
	return 0, MyError("an error occurred")
}

type MyPointerError string

func (e *MyPointerError) Error() string {
	return string(*e)
}

func customPointerError() *MyPointerError {
	e := MyPointerError("an error occurred")
	return &e
}

func customPointerErrorTuple() (int, *MyPointerError) {
	e := MyPointerError("an error occurred")
	return 0, &e
}

type ErrorMakerInterface interface {
	MakeNilError() error
}
type ErrorMakerInterfaceWrapper interface {
	ErrorMakerInterface
}

func main() {
	_ = a()
	a()

	_, _ = b()
	b()

	_ = customError()
	customError()

	_ = customConcreteError()
	customConcreteError()
	_, _ = customConcreteErrorTuple()
	customConcreteErrorTuple()

	_ = customPointerError()
	customPointerError()
	_, _ = customPointerErrorTuple()
	customPointerErrorTuple()

	x := t{}
	_ = x.a()
	x.a()

	x2 := embedtalias{}
	_ = x2.a()
	x2.a()

	x3 := &embedtalias{}
	_ = x3.a()
	x3.a()

	var x4 embedtptralias
	_ = x4.a()
	x4.a()

	y := u{x}
	_ = y.t.a()
	y.t.a()

	m1 := map[string]func() error{"a": a}
	_ = m1["a"]()
	m1["a"]()

	z, _ := b()
	_, w := a(), 5

	_ = c()
	_ = z + w

	var i interface{}
	s1 := i.(string)
	s1 = i.(string)
	s2, _ := i.(string)
	s2, _ = i.(string)
	s3, ok := i.(string)
	s3, ok = i.(string)
	switch s4 := i.(type) {
	case string:
		_ = s4
	}
	_, _, _, _ = s1, s2, s3, ok

	go a()
	defer a()

	b1 := bytes.Buffer{}
	b2 := &bytes.Buffer{}
	b1.Write(nil)
	b2.Write(nil)
	rand.Read(nil)
	mrand.Read(nil)
	sha256.New().Write([]byte{})

	os.ReadFile("main.go")

	var emiw ErrorMakerInterfaceWrapper
	emiw.MakeNilError()
}
`)
	if err := os.WriteFile(filepath.Join(tmpDir, "main.go"), mainGo, 0644); err != nil {
		t.Fatalf("failed to write main.go: %v", err)
	}

	tGo := []byte(`package main

import "fmt"

type t struct{}

func (x t) a() error {
	fmt.Println("this method returns an error")
	return nil
}

type u struct {
	t t
}

type embedt struct {
	t
}

type embedtalias = embedt
type embedtptralias = *embedt
`)
	if err := os.WriteFile(filepath.Join(tmpDir, "t.go"), tGo, 0644); err != nil {
		t.Fatalf("failed to write t.go: %v", err)
	}

	origWd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if chErr := os.Chdir(origWd); chErr != nil {
			t.Errorf("failed to restore working dir: %v", chErr)
		}
	}()

	var stdout bytes.Buffer
	opts := Options{
		Paths:                []string{"."},
		Check:                true,
		StrictErrcheck:       true,
		UseDefaultExclusions: true,
		Stdout:               &stdout,
	}

	err = Run(opts)
	if err == nil {
		t.Fatal("expected failure on upstream suite a unchecked errors")
	}

	chkErr, ok := err.(*CheckError)
	if !ok {
		t.Fatalf("expected *CheckError, got: %T (%v)", err, err)
	}

	// Exact count in kisielk/errcheck testdata/src/a/main.go is 19
	if chkErr.Count != 19 {
		t.Errorf("expected exactly 19 unchecked errors matching upstream errcheck, got: %d", chkErr.Count)
	}

	out := stdout.String()
	// Excluded calls should NOT appear
	if strings.Contains(out, "bytes.Buffer") || strings.Contains(out, "mrand.Read") {
		t.Errorf("default excluded calls appeared in output:\n%s", out)
	}
}

// TestErrcheckUpstream_SuiteBlank runs the canonical testdata/src/blank suite from kisielk/errcheck.
func TestErrcheckUpstream_SuiteBlank(t *testing.T) {
	tmpDir := t.TempDir()
	goMod := []byte("module example.com/suiteblank\n\ngo 1.22\n")
	if err := os.WriteFile(filepath.Join(tmpDir, "go.mod"), goMod, 0644); err != nil {
		t.Fatalf("failed to write go.mod: %v", err)
	}

	blankSrc := []byte(`package main

import "errors"

func a() error { return errors.New("err") }
func b() (string, error) { return "", errors.New("err") }
func c() string { return "" }

func main() {
	_ = a()
	r, _ := b()
	_ = r
	_ = c()

	_, _ = b()
	var _, _ = b()

	x := func() error { return nil }
	_ = x()
}
`)
	if err := os.WriteFile(filepath.Join(tmpDir, "main.go"), blankSrc, 0644); err != nil {
		t.Fatalf("failed to write main.go: %v", err)
	}

	origWd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if chErr := os.Chdir(origWd); chErr != nil {
			t.Errorf("failed to restore working dir: %v", chErr)
		}
	}()

	// 1. When Blank: false (default), all blank assignments pass (0 errors)
	var outPass bytes.Buffer
	optsPass := Options{
		Paths:                []string{"."},
		Check:                true,
		StrictErrcheck:       true,
		Blank:                false,
		UseDefaultExclusions: true,
		Stdout:               &outPass,
	}
	if err := Run(optsPass); err != nil {
		t.Fatalf("expected Blank: false to pass on blank assignments, got: %v", err)
	}

	// 2. When Blank: true, errors assigned to blank identifiers are caught
	var outFail bytes.Buffer
	optsFail := Options{
		Paths:                []string{"."},
		Check:                true,
		StrictErrcheck:       true,
		Blank:                true,
		UseDefaultExclusions: true,
		Stdout:               &outFail,
	}
	err = Run(optsFail)
	if err == nil {
		t.Fatal("expected Blank: true to fail on blank assignments")
	}
	chkErr, ok := err.(*CheckError)
	if !ok {
		t.Fatalf("expected *CheckError, got: %T (%v)", err, err)
	}
	if chkErr.Count != 5 {
		t.Errorf("expected 5 blank identifier errors, got: %d", chkErr.Count)
	}
}

// TestErrcheckUpstream_SuiteAssert runs the canonical testdata/src/assert suite from kisielk/errcheck.
func TestErrcheckUpstream_SuiteAssert(t *testing.T) {
	tmpDir := t.TempDir()
	goMod := []byte("module example.com/suiteassert\n\ngo 1.22\n")
	if err := os.WriteFile(filepath.Join(tmpDir, "go.mod"), goMod, 0644); err != nil {
		t.Fatalf("failed to write go.mod: %v", err)
	}

	assertSrc := []byte(`package main

func handleInterface(i interface{}) string {
	return i.(string)
}

func main() {
	var i interface{} = "hello"
	_ = i.(string)

	handleInterface(i.(string))

	if i.(string) == "hello" {
	}

	switch i.(type) {
	case string:
	case int:
		_ = i.(int)
	case nil:
	}
}
`)
	if err := os.WriteFile(filepath.Join(tmpDir, "main.go"), assertSrc, 0644); err != nil {
		t.Fatalf("failed to write main.go: %v", err)
	}

	origWd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if chErr := os.Chdir(origWd); chErr != nil {
			t.Errorf("failed to restore working dir: %v", chErr)
		}
	}()

	// 1. Without Asserts: 0 errors
	var outPass bytes.Buffer
	optsPass := Options{
		Paths:          []string{"."},
		Check:          true,
		StrictErrcheck: true,
		Asserts:        false,
		Stdout:         &outPass,
	}
	if err := Run(optsPass); err != nil {
		t.Fatalf("expected Asserts: false to pass, got: %v", err)
	}

	// 2. With Asserts: exactly 5 type assertion errors flagged
	var outFail bytes.Buffer
	optsFail := Options{
		Paths:          []string{"."},
		Check:          true,
		StrictErrcheck: true,
		Asserts:        true,
		Blank:          true,
		Stdout:         &outFail,
	}
	err = Run(optsFail)
	if err == nil {
		t.Fatal("expected Asserts: true to fail on unchecked assertions")
	}
	chkErr, ok := err.(*CheckError)
	if !ok {
		t.Fatalf("expected *CheckError, got: %T (%v)", err, err)
	}
	if chkErr.Count != 5 {
		t.Errorf("expected 5 assertion errors, got: %d", chkErr.Count)
	}
}

// TestErrcheckUpstream_SuiteCustomExclude runs custom exclude tests matching upstream errcheck.
func TestErrcheckUpstream_SuiteCustomExclude(t *testing.T) {
	tmpDir := t.TempDir()
	goMod := []byte("module example.com/suitecustom\n\ngo 1.22\n")
	if err := os.WriteFile(filepath.Join(tmpDir, "go.mod"), goMod, 0644); err != nil {
		t.Fatalf("failed to write go.mod: %v", err)
	}

	src := []byte(`package main

type ErrorMakerInterface interface {
	MakeNilError() error
}
type ErrorMakerInterfaceWrapper interface {
	ErrorMakerInterface
}

func main() {
	var emiw ErrorMakerInterfaceWrapper
	emiw.MakeNilError()
}
`)
	if err := os.WriteFile(filepath.Join(tmpDir, "main.go"), src, 0644); err != nil {
		t.Fatalf("failed to write main.go: %v", err)
	}

	excludePath := filepath.Join(tmpDir, "custom.txt")
	if err := os.WriteFile(excludePath, []byte("(example.com/suitecustom.ErrorMakerInterface).MakeNilError\n"), 0644); err != nil {
		t.Fatalf("failed to write custom.txt: %v", err)
	}

	origWd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if chErr := os.Chdir(origWd); chErr != nil {
			t.Errorf("failed to restore working dir: %v", chErr)
		}
	}()

	// 1. Without exclude file: 1 error
	var outFail bytes.Buffer
	optsFail := Options{
		Paths:                []string{"."},
		Check:                true,
		StrictErrcheck:       true,
		UseDefaultExclusions: true,
		Stdout:               &outFail,
	}
	if err := Run(optsFail); err == nil {
		t.Fatal("expected failure without custom exclude")
	}

	// 2. With custom exclude file: 0 errors
	var outPass bytes.Buffer
	optsPass := Options{
		Paths:                []string{"."},
		Check:                true,
		StrictErrcheck:       true,
		UseDefaultExclusions: true,
		Exclude:              excludePath,
		Stdout:               &outPass,
	}
	if err := Run(optsPass); err != nil {
		t.Fatalf("expected success with custom exclude, got: %v", err)
	}
}

// TestErrcheckUpstream_SuiteMultiFileAndExclusions tests multi-file packages and standard library exclusions.
func TestErrcheckUpstream_SuiteMultiFileAndExclusions(t *testing.T) {
	tmpDir := t.TempDir()
	goMod := []byte("module example.com/multifile\n\ngo 1.22\n")
	if err := os.WriteFile(filepath.Join(tmpDir, "go.mod"), goMod, 0644); err != nil {
		t.Fatalf("failed to write go.mod: %v", err)
	}

	// 1. crypto_rand.go
	cryptoRandSrc := []byte(`package main
import "crypto/rand"
func ignoreRand() {
	buf := make([]byte, 16)
	rand.Read(buf) // EXCLUDED
}
`)
	if err := os.WriteFile(filepath.Join(tmpDir, "crypto_rand.go"), cryptoRandSrc, 0644); err != nil {
		t.Fatalf("failed to write crypto_rand.go: %v", err)
	}

	// 2. hash.go
	hashSrc := []byte(`package main
import (
	"crypto/sha256"
	"hash/maphash"
)
func ignoreHash() {
	sha256.New().Write([]byte{}) // EXCLUDED
	var h maphash.Hash
	h.Write(nil)      // EXCLUDED
	h.WriteByte(0)    // EXCLUDED
	h.WriteString("") // EXCLUDED
}
`)
	if err := os.WriteFile(filepath.Join(tmpDir, "hash.go"), hashSrc, 0644); err != nil {
		t.Fatalf("failed to write hash.go: %v", err)
	}

	// 3. main3.go
	main3Src := []byte(`package main
import (
	"bytes"
	"fmt"
	"os"
)
func testFprint() {
	f, _ := os.Create("/dev/null")
	var buf bytes.Buffer
	fmt.Fprintln(f, "data")         // UNCHECKED
	fmt.Fprintln(os.Stderr, "data") // EXCLUDED
	fmt.Fprintln(&buf, "data")      // EXCLUDED
}
`)
	if err := os.WriteFile(filepath.Join(tmpDir, "main3.go"), main3Src, 0644); err != nil {
		t.Fatalf("failed to write main3.go: %v", err)
	}

	// 4. main_test.go
	testSrc := []byte(`package main
import (
	"errors"
	"testing"
)
func failTest() error { return errors.New("err") }
func TestSomething(t *testing.T) {
	failTest() // UNCHECKED in tests
}
`)
	if err := os.WriteFile(filepath.Join(tmpDir, "main_test.go"), testSrc, 0644); err != nil {
		t.Fatalf("failed to write main_test.go: %v", err)
	}

	origWd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if chErr := os.Chdir(origWd); chErr != nil {
			t.Errorf("failed to restore working dir: %v", chErr)
		}
	}()

	// A. With ignoretests=true: only fmt.Fprintln(f) in main3.go is flagged (1 error)
	var outIgnoreTests bytes.Buffer
	optsIgnore := Options{
		Paths:                []string{"."},
		Check:                true,
		StrictErrcheck:       true,
		IgnoreTests:          true,
		UseDefaultExclusions: true,
		Stdout:               &outIgnoreTests,
	}
	err = Run(optsIgnore)
	if err == nil {
		t.Fatal("expected failure on main3.go unchecked error")
	}
	chkErr, ok := err.(*CheckError)
	if !ok || chkErr.Count != 1 {
		t.Errorf("expected exactly 1 error when ignoretests is true, got %v", err)
	}

	// B. With ignoretests=false: both main3.go and main_test.go are flagged (2 errors)
	var outAll bytes.Buffer
	optsAll := Options{
		Paths:                []string{"."},
		Check:                true,
		StrictErrcheck:       true,
		IgnoreTests:          false,
		UseDefaultExclusions: true,
		Stdout:               &outAll,
	}
	err = Run(optsAll)
	if err == nil {
		t.Fatal("expected failure on test and non-test errors")
	}
	chkErrAll, okAll := err.(*CheckError)
	if !okAll || chkErrAll.Count != 2 {
		t.Errorf("expected exactly 2 errors when ignoretests is false, got %v", err)
	}
}

// TestErrcheckUpstream_GenericsExclude tests excluding type-parameterized functions.
func TestErrcheckUpstream_GenericsExclude(t *testing.T) {
	tmpDir := t.TempDir()
	goMod := []byte("module example.com/generics\n\ngo 1.22\n")
	if err := os.WriteFile(filepath.Join(tmpDir, "go.mod"), goMod, 0644); err != nil {
		t.Fatalf("failed to write go.mod: %v", err)
	}

	src := []byte(`package main

func GenFn[T any](x T) error { return nil }

func main() {
	GenFn[int](42)
}
`)
	if err := os.WriteFile(filepath.Join(tmpDir, "main.go"), src, 0644); err != nil {
		t.Fatalf("failed to write main.go: %v", err)
	}

	origWd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if chErr := os.Chdir(origWd); chErr != nil {
			t.Errorf("failed to restore working dir: %v", chErr)
		}
	}()

	// 1. Without exclusion: 1 error
	var outFail bytes.Buffer
	optsFail := Options{
		Paths:                []string{"."},
		Check:                true,
		StrictErrcheck:       true,
		UseDefaultExclusions: true,
		Stdout:               &outFail,
	}
	if err := Run(optsFail); err == nil {
		t.Fatal("expected failure for unhandled generic function call")
	}

	// 2. With exclusion: 0 errors
	var outPass bytes.Buffer
	optsPass := Options{
		Paths:                []string{"."},
		Check:                true,
		StrictErrcheck:       true,
		UseDefaultExclusions: true,
		ExcludeSymbolGlob:    []string{"example.com/generics.GenFn*"},
		Stdout:               &outPass,
	}
	if err := Run(optsPass); err != nil {
		t.Fatalf("expected success with generic exclude, got: %v", err)
	}
}

// TestErrcheckUpstream_EndToEndIngestAndFixLoop verifies the complete ingest-and-fix workflow.
func TestErrcheckUpstream_EndToEndIngestAndFixLoop(t *testing.T) {
	tmpDir := t.TempDir()
	goMod := []byte("module example.com/ingestloop\n\ngo 1.22\n")
	if err := os.WriteFile(filepath.Join(tmpDir, "go.mod"), goMod, 0644); err != nil {
		t.Fatalf("failed to write go.mod: %v", err)
	}

	src := []byte(`package main

import (
	"errors"
	"fmt"
)

func task() error { return errors.New("fail") }

func run() error {
	task()
	var i interface{} = "hello"
	s := i.(string)
	_ = s
	return nil
}

func main() {
	if err := run(); err != nil {
		fmt.Println(err)
	}
}
`)
	if err := os.WriteFile(filepath.Join(tmpDir, "main.go"), src, 0644); err != nil {
		t.Fatalf("failed to write main.go: %v", err)
	}

	origWd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if chErr := os.Chdir(origWd); chErr != nil {
			t.Errorf("failed to restore working dir: %v", chErr)
		}
	}()

	// 1. Run errcheck.Checker to discover initial errors
	var c errcheck.Checker
	c.Exclusions.TypeAssertions = false
	c.Exclusions.Symbols = append(c.Exclusions.Symbols, errcheck.DefaultExcludedSymbols...)
	initialResult, err := c.CheckPaths(".")
	if err != nil {
		t.Fatalf("initial CheckPaths failed: %v", err)
	}
	if len(initialResult.UncheckedErrors) == 0 {
		t.Fatal("expected initial unchecked errors")
	}

	// 2. Format discovered errors into an errcheck log stream
	var logBuf bytes.Buffer
	for _, u := range initialResult.UncheckedErrors {
		fmt.Fprintf(&logBuf, "%s:\t%s\n", u.Pos.String(), u.Line)
	}

	// 3. Pipe errcheck log into auto-fixer via ErrcheckReader
	fixOpts := Options{
		Paths:                []string{"."},
		ErrcheckReader:       &logBuf,
		EnablePreexistingErr: true,
		Asserts:              true,
		UseDefaultExclusions: true,
	}
	if err := Run(fixOpts); err != nil {
		t.Fatalf("auto-fix run failed: %v", err)
	}

	// 4. Re-run errcheck on the remediated code
	cleanResult, err := c.CheckPaths(".")
	if err != nil {
		t.Fatalf("re-check CheckPaths failed: %v", err)
	}
	if len(cleanResult.UncheckedErrors) != 0 {
		t.Errorf("expected 0 unchecked errors after remediation, got %d: %+v", len(cleanResult.UncheckedErrors), cleanResult.UncheckedErrors)
	}

	// 5. Verify the remediated Go code builds cleanly
	cmd := exec.Command("go", "build", ".")
	cmd.Dir = tmpDir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build failed after remediation: %v\nOutput:\n%s", err, string(out))
	}
}

// TestErrcheckUpstream_EmbeddedInterfaceAndStdlibExclusions ports embedded_interface.go, crypto_rand.go, and hash.go.
func TestErrcheckUpstream_EmbeddedInterfaceAndStdlibExclusions(t *testing.T) {
	tmpDir := t.TempDir()
	goMod := []byte("module example.com/embeddedstdlib\n\ngo 1.22\n")
	if err := os.WriteFile(filepath.Join(tmpDir, "go.mod"), goMod, 0644); err != nil {
		t.Fatalf("failed to write go.mod: %v", err)
	}

	src := []byte(`package main

import (
	"crypto/rand"
	"crypto/sha256"
	"hash/maphash"
)

type T struct{}

func (t T) X() {}

type A interface {
	B
}

type B = interface {
	X()
}

func testEmbedded() {
	t := A(T{})
	t.X()
}

func ignoreRandReaderReturns() {
	buf := make([]byte, 128)
	rand.Read(buf)
}

func ignoreHashReturns() {
	sha256.New().Write([]byte{})
}

func ignoreHashMapReturns() {
	var hasher maphash.Hash
	hasher.Write(nil)
	hasher.WriteByte(0)
	hasher.WriteString("")
}

func fail() error { return nil }

func main() {
	testEmbedded()
	ignoreRandReaderReturns()
	ignoreHashReturns()
	ignoreHashMapReturns()
	fail()
}
`)
	if err := os.WriteFile(filepath.Join(tmpDir, "main.go"), src, 0644); err != nil {
		t.Fatalf("failed to write main.go: %v", err)
	}

	origWd, err := os.Getwd()
	if err != nil {
		t.Fatalf("failed to getwd: %v", err)
	}
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatalf("failed to chdir: %v", err)
	}
	defer func() {
		if chErr := os.Chdir(origWd); chErr != nil {
			t.Errorf("failed to restore working dir: %v", chErr)
		}
	}()

	c := &errcheck.Checker{
		Exclusions: errcheck.Exclusions{
			Symbols: errcheck.DefaultExcludedSymbols,
		},
	}

	res, err := c.CheckPaths(".")
	if err != nil {
		t.Fatalf("CheckPaths failed: %v", err)
	}

	// Only fail() should be reported (1 error). All stdlib and embedded interface calls should be excluded.
	if len(res.UncheckedErrors) != 1 {
		t.Fatalf("expected exactly 1 error (fail()), got %d: %+v", len(res.UncheckedErrors), res.UncheckedErrors)
	}
	if !strings.Contains(res.UncheckedErrors[0].Line, "fail()") {
		t.Errorf("expected fail() call, got %s", res.UncheckedErrors[0].Line)
	}
}

// TestErrcheckUpstream_IgnoreGenerated verifies that files containing Code Generated comments are ignored when requested.
func TestErrcheckUpstream_IgnoreGenerated(t *testing.T) {
	tmpDir := t.TempDir()
	goMod := []byte("module example.com/ignoregen\n\ngo 1.22\n")
	if err := os.WriteFile(filepath.Join(tmpDir, "go.mod"), goMod, 0644); err != nil {
		t.Fatalf("failed to write go.mod: %v", err)
	}

	genSrc := []byte(`// Code generated by test-tool DO NOT EDIT.
package main

func fail() error { return nil }

func main() {
	fail()
}
`)
	if err := os.WriteFile(filepath.Join(tmpDir, "main.go"), genSrc, 0644); err != nil {
		t.Fatalf("failed to write main.go: %v", err)
	}

	origWd, err := os.Getwd()
	if err != nil {
		t.Fatalf("failed to getwd: %v", err)
	}
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatalf("failed to chdir: %v", err)
	}
	defer func() {
		if chErr := os.Chdir(origWd); chErr != nil {
			t.Errorf("failed to restore working dir: %v", chErr)
		}
	}()

	// 1. Without GeneratedFiles exclusion: error is reported
	cWithout := &errcheck.Checker{
		Exclusions: errcheck.Exclusions{
			GeneratedFiles: false,
		},
	}
	resWithout, err := cWithout.CheckPaths(".")
	if err != nil {
		t.Fatalf("CheckPaths without exclusion failed: %v", err)
	}
	if len(resWithout.UncheckedErrors) != 1 {
		t.Errorf("expected 1 error without GeneratedFiles exclusion, got %d", len(resWithout.UncheckedErrors))
	}

	// 2. With GeneratedFiles exclusion: error is ignored
	cWith := &errcheck.Checker{
		Exclusions: errcheck.Exclusions{
			GeneratedFiles: true,
		},
	}
	resWith, err := cWith.CheckPaths(".")
	if err != nil {
		t.Fatalf("CheckPaths with exclusion failed: %v", err)
	}
	if len(resWith.UncheckedErrors) != 0 {
		t.Errorf("expected 0 errors with GeneratedFiles exclusion, got %d: %+v", len(resWith.UncheckedErrors), resWith.UncheckedErrors)
	}
}

// TestErrcheckUpstream_LineDirectiveSyntheticPosition tests parity for synthetic //line directives
// where the source file does not exist on disk, verifying the line text displays as "??".
func TestErrcheckUpstream_LineDirectiveSyntheticPosition(t *testing.T) {
	tmpDir := t.TempDir()
	goMod := []byte("module example.com/linedir\n\ngo 1.22\n")
	if err := os.WriteFile(filepath.Join(tmpDir, "go.mod"), goMod, 0644); err != nil {
		t.Fatalf("failed to write go.mod: %v", err)
	}

	src := []byte(`package main

import "errors"

func fail() error { return errors.New("fail") }

func main() {
//line myfile.txt:100
	fail()
}
`)
	if err := os.WriteFile(filepath.Join(tmpDir, "main.go"), src, 0644); err != nil {
		t.Fatalf("failed to write main.go: %v", err)
	}

	origWd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd failed: %v", err)
	}
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatalf("chdir failed: %v", err)
	}
	defer func() {
		if cErr := os.Chdir(origWd); cErr != nil {
			t.Errorf("restore wd failed: %v", cErr)
		}
	}()

	c := &errcheck.Checker{}
	res, err := c.CheckPaths(".")
	if err != nil {
		t.Fatalf("CheckPaths failed: %v", err)
	}

	if len(res.UncheckedErrors) != 1 {
		t.Fatalf("expected exactly 1 error, got %d: %+v", len(res.UncheckedErrors), res.UncheckedErrors)
	}

	uerr := res.UncheckedErrors[0]
	if !strings.HasSuffix(uerr.Pos.Filename, "myfile.txt") {
		t.Errorf("expected filename myfile.txt, got %q", uerr.Pos.Filename)
	}
	if uerr.Pos.Line != 100 {
		t.Errorf("expected line 100, got %d", uerr.Pos.Line)
	}
	if uerr.Line != "??" {
		t.Errorf("expected line content '??' for missing virtual file, got %q", uerr.Line)
	}
}

// TestErrcheckUpstream_SuiteBuildTags verifies upstream parity for build tag filtering.
//
// t: The testing context.
func TestErrcheckUpstream_SuiteBuildTags(t *testing.T) {
	tmpDir := t.TempDir()
	goMod := []byte("module example.com/buildtags\n\ngo 1.22\n")
	if err := os.WriteFile(filepath.Join(tmpDir, "go.mod"), goMod, 0644); err != nil {
		t.Fatalf("failed to write go.mod: %v", err)
	}

	docGo := []byte(`// Package custom contains code for testing build tags.
package custom
`)
	custom1Go := []byte(`//go:build custom1

package custom

import "errors"

func fail1() error { return errors.New("err1") }

func Print1() {
	fail1()
}
`)
	custom2Go := []byte(`//go:build custom2

package custom

import "errors"

func fail2() error { return errors.New("err2") }

func Print2() {
	fail2()
}
`)

	if err := os.WriteFile(filepath.Join(tmpDir, "doc.go"), docGo, 0644); err != nil {
		t.Fatalf("failed to write doc.go: %v", err)
	}
	if err := os.WriteFile(filepath.Join(tmpDir, "custom1.go"), custom1Go, 0644); err != nil {
		t.Fatalf("failed to write custom1.go: %v", err)
	}
	if err := os.WriteFile(filepath.Join(tmpDir, "custom2.go"), custom2Go, 0644); err != nil {
		t.Fatalf("failed to write custom2.go: %v", err)
	}

	origWd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd failed: %v", err)
	}
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatalf("chdir failed: %v", err)
	}
	defer func() {
		if cErr := os.Chdir(origWd); cErr != nil {
			t.Errorf("restore wd failed: %v", cErr)
		}
	}()

	cases := []struct {
		tags        []string
		expectedNum int
	}{
		{tags: nil, expectedNum: 0},
		{tags: []string{"custom1"}, expectedNum: 1},
		{tags: []string{"custom1", "custom2"}, expectedNum: 2},
	}

	for _, tc := range cases {
		c := &errcheck.Checker{
			Tags: tc.tags,
		}
		res, err := c.CheckPaths(".")
		if err != nil {
			t.Fatalf("tags %v: CheckPaths failed: %v", tc.tags, err)
		}
		if len(res.UncheckedErrors) != tc.expectedNum {
			t.Errorf("tags %v: expected %d errors, got %d (%+v)", tc.tags, tc.expectedNum, len(res.UncheckedErrors), res.UncheckedErrors)
		}
	}
}

// TestErrcheckUpstream_SuiteModVendor verifies upstream parity for module download flags (-mod).
//
// t: The testing context.
func TestErrcheckUpstream_SuiteModVendor(t *testing.T) {
	tmpDir := t.TempDir()
	goMod := []byte("module example.com/modvendor\n\ngo 1.22\n")
	if err := os.WriteFile(filepath.Join(tmpDir, "go.mod"), goMod, 0644); err != nil {
		t.Fatalf("failed to write go.mod: %v", err)
	}

	mainGo := []byte(`package main

import "errors"

func fail() error { return errors.New("err") }

func main() {
	fail()
}
`)
	if err := os.WriteFile(filepath.Join(tmpDir, "main.go"), mainGo, 0644); err != nil {
		t.Fatalf("failed to write main.go: %v", err)
	}

	origWd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd failed: %v", err)
	}
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatalf("chdir failed: %v", err)
	}
	defer func() {
		if cErr := os.Chdir(origWd); cErr != nil {
			t.Errorf("restore wd failed: %v", cErr)
		}
	}()

	c := &errcheck.Checker{
		Mod: "readonly",
	}
	res, err := c.CheckPaths(".")
	if err != nil {
		t.Fatalf("CheckPaths with mod=readonly failed: %v", err)
	}
	if len(res.UncheckedErrors) != 1 {
		t.Errorf("expected 1 error with mod=readonly, got %d", len(res.UncheckedErrors))
	}
}
