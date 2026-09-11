package runner

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
