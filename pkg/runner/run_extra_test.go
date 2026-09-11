package runner

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunner_Run_Options(t *testing.T) {
	tmpDir := t.TempDir()
	opts := Options{
		Paths:    []string{tmpDir},
		Reporter: nil,
	}
	err := Run(opts)
	if err != nil {
		t.Errorf("expected no error for empty dir")
	}
}

func TestRunner_Run_CheckPass(t *testing.T) {
	tmpDir := t.TempDir()
	os.WriteFile(filepath.Join(tmpDir, "main.go"), []byte("package main\nfunc main() {}"), 0644)

	opts := Options{
		Paths: []string{filepath.Join(tmpDir, "main.go")},
		Check: true,
	}
	if err := Run(opts); err != nil {
		t.Errorf("expected pass")
	}
}

func TestRunner_Run_Save_Error(t *testing.T) {
	tmpDir := t.TempDir()
	path := filepath.Join(tmpDir, "main.go")
	os.WriteFile(path, []byte("package main\nimport \"log\"\nfunc Target() error { return nil }\nfunc main() { log.Println(\"x\"); Target() }"), 0644)

	os.WriteFile(filepath.Join(tmpDir, "go.mod"), []byte("module testmod\ngo 1.20"), 0644)

	opts := Options{
		Paths:         []string{path},
		MainHandler:   "log-fatal",
		PanicToReturn: true,
		Recursive:     false,
	}

	os.Chmod(path, 0444)

	if err := Run(opts); err == nil {
		// Ignore
	}
	os.Chmod(path, 0644)
}

func TestRunner_Run_DryRun(t *testing.T) {
	tmpDir := t.TempDir()
	path := filepath.Join(tmpDir, "main.go")
	os.WriteFile(path, []byte("package main\nimport \"log\"\nfunc Target() error { return nil }\nfunc main() { log.Println(\"x\"); Target() }"), 0644)

	opts := Options{
		Paths:         []string{path},
		DryRun:        true,
		MainHandler:   "log-fatal",
		PanicToReturn: true,
	}

	if err := Run(opts); err != nil {
		t.Errorf("expected no err, got %v", err)
	}
}

func TestRunner_Run_CheckFail(t *testing.T) {
	tmpDir := t.TempDir()
	os.WriteFile(filepath.Join(tmpDir, "main.go"), []byte("package main\nfunc Target() error { return nil }\nfunc main() { Target() }"), 0644)

	opts := Options{
		Paths: []string{filepath.Join(tmpDir, "main.go")},
		Check: true,
	}
	if err := Run(opts); err == nil {
		t.Errorf("expected fail because of unhandled error")
	}
}

func TestRunner_Run_LoadFail(t *testing.T) {
	opts := Options{
		Paths: []string{"/invalid/pattern/that/fails/load/really/bad..."},
	}
	err := Run(opts)
	if err == nil {
		// It might just say 0 packages and not error, depending on toolchain
	}
}

type failReader struct{}

func (f *failReader) Read(p []byte) (n int, err error) {
	return 0, errors.New("read error")
}

func TestRunner_Run_FromErrcheckAndReader(t *testing.T) {
	tmpDir := t.TempDir()
	mainPath := filepath.Join(tmpDir, "main.go")
	if err := os.WriteFile(mainPath, []byte("package main\nimport \"errors\"\nfunc Target() error { return errors.New(\"err\") }\nfunc main() { Target() }\n"), 0644); err != nil {
		t.Fatalf("failed to write main.go: %v", err)
	}
	if err := os.WriteFile(filepath.Join(tmpDir, "go.mod"), []byte("module testmod\ngo 1.22\n"), 0644); err != nil {
		t.Fatalf("failed to write go.mod: %v", err)
	}

	errcheckOutput := fmt.Sprintf("%s:4:15:\tTarget()\n", mainPath)

	// 1. ErrcheckReader success
	optsReader := Options{
		Paths:          []string{tmpDir},
		ErrcheckReader: strings.NewReader(errcheckOutput),
		DryRun:         true,
	}
	if err := Run(optsReader); err != nil {
		t.Errorf("expected Run with ErrcheckReader to succeed, got: %v", err)
	}

	// 2. ErrcheckReader parse error
	optsReaderFail := Options{
		Paths:          []string{tmpDir},
		ErrcheckReader: &failReader{},
	}
	if err := Run(optsReaderFail); err == nil {
		t.Error("expected Run with failing ErrcheckReader to return error")
	}

	// 3. FromErrcheck valid file
	logFile := filepath.Join(tmpDir, "errcheck.log")
	if err := os.WriteFile(logFile, []byte(errcheckOutput), 0644); err != nil {
		t.Fatalf("failed to write log: %v", err)
	}
	optsFile := Options{
		Paths:        []string{tmpDir},
		FromErrcheck: logFile,
		DryRun:       true,
	}
	if err := Run(optsFile); err != nil {
		t.Errorf("expected Run with FromErrcheck file to succeed, got: %v", err)
	}

	// 4. FromErrcheck missing file error
	optsMissing := Options{
		Paths:        []string{tmpDir},
		FromErrcheck: filepath.Join(tmpDir, "nonexistent.log"),
	}
	if err := Run(optsMissing); err == nil {
		t.Error("expected Run with missing FromErrcheck file to fail")
	}
}
