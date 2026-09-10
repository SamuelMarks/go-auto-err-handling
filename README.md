go-auto-err-handling
====================

[![License: Apache-2.0](https://img.shields.io/badge/license-Apache%202.0-blue)](https://opensource.org/license/apache-2-0)
[![go test](https://github.com/SamuelMarks/go-auto-err-handling/actions/workflows/ci.yml/badge.svg)](https://github.com/SamuelMarks/go-auto-err-handling/actions/workflows/ci.yml)
[![Test Coverage](https://img.shields.io/badge/test%20coverage-100.0%25-brightgreen)](https://github.com/SamuelMarks/go-auto-err-handling/actions/workflows/ci.yml)
[![Doc Coverage](https://img.shields.io/badge/doc%20coverage-100.0%25-brightgreen)](https://github.com/SamuelMarks/go-auto-err-handling/actions/workflows/ci.yml)

**go-auto-err-handling** is an advanced static analysis and refactoring tool designed to eliminate technical debt
associated with unhandled errors in Go.

It offers **100% feature parity with [`kisielk/errcheck`](https://github.com/kisielk/errcheck)** for error and type assertion
detection, while going a major step further: **automatically injecting idiomatic error handling**. It intelligently
refactors function signatures, propagates errors up the call stack, safely transforms unchecked type assertions into comma-ok
guards, handles deferred errors via [`errors.Join`](https://pkg.go.dev/errors#Join) (Go 1.20+), and strictly adheres to
your project's coding standards through customizable templates.

## 🎯 `kisielk/errcheck` Feature Parity & Superpowers

`go-auto-err-handling` fully matches and enhances the detection and configuration capabilities of `kisielk/errcheck`:

* **Complete Type System Support (`types.Implements`)**: Detects errors returned as concrete types (structs, pointer receivers), custom interfaces embedding `error`, and standard `error` interfaces.
* **Tuple Error Scanning**: Detects unhandled errors at any position in multi-value return signatures (e.g. `(error, int)` or `(string, error, bool)`).
* **Built-in `recover()`**: Detects unchecked calls to `recover()` in statements, defers, goroutines, and blank assignments.
* **Type Assertion Checking (`--asserts`)**: Identifies unchecked type assertions (`s := i.(T)`, `i.(T)`) and discarded assertion booleans (`s, _ := i.(T)`), while ignoring safe type switches (`switch s := i.(type)`).
* **Configurable Blank Identifier Checks (`--blank`)**: Supports ignoring or enforcing handling of blank assignments (`_ = f()`, `s, _ := i.(T)`).
* **Embedded Interface Method Resolution**: Resolves methods defined in embedded interfaces (e.g. `sha256.New().Write()` matching `(hash.Hash).Write`).
* **Receiver-Qualified Exclusions**: Understands pointer and value receiver syntax: `(*bytes.Buffer).Write`, `(hash.Hash).Write`.
* **Argument-Aware Exclusions**: Discerns write destinations for `fmt.Fprintf` (excludes `os.Stderr`, `*bytes.Buffer`, and `*strings.Builder`, while catching writes to files or network sockets).
* **Exclusion Files (`--exclude`, `--excludeonly`)**: Loads newline-delimited exclusion signature lists with comment support.
* **Build & Loader Control**: Native support for `--tags` (build tags), `--mod` (module download mode), `--ignoretests`, and `--ignoregenerated`.
* **Standard `go/analysis` Analyzer**: Exports `analysis.Analyzer` (`pkg/analysis.Analyzer`) for seamless integration into `golangci-lint` or `multichecker`.
* **Automated Remediation**: Auto-fixes detected errors, converts type assertions to `if s, ok := i.(T); !ok { ... }`, wraps `recover()`, and rewrites signatures.

## 🏗 Architecture

The tool is built upon `golang.org/x/tools/go/packages` and operates in a stabilizing loop. It modifies the AST (
Abstract Syntax Tree), type-checks iteratively to ensure safety, and formats the output. FYI: Comments are preserved.

```mermaid
%%{init: {'theme': 'base', 'themeVariables': { 'fontFamily': 'Google Sans Normal', 'primaryColor': '#4285f4', 'primaryTextColor': '#ffffff', 'primaryBorderColor': '#20344b', 'lineColor': '#20344b', 'secondaryColor': '#f9ab00', 'tertiaryColor': '#ffffff'}}}%%
graph TD
%% Define Classes based on Design Codes
%% Yellow boxes use Navy Blue text for contrast
    classDef blueBox fill:#4285f4,stroke:#20344b,stroke-width:0px,color:#ffffff,font-family:'Google Sans Medium',rx:5,ry:5;
    classDef greenBox fill:#34a853,stroke:#20344b,stroke-width:0px,color:#ffffff,font-family:'Google Sans Medium',rx:5,ry:5;
    classDef yellowBox fill:#f9ab00,stroke:#20344b,stroke-width:0px,color:#20344b,font-family:'Google Sans Medium',rx:5,ry:5;
    classDef redBox fill:#ea4335,stroke:#20344b,stroke-width:0px,color:#ffffff,font-family:'Google Sans Medium',rx:5,ry:5;
    classDef navyBox fill:#20344b,stroke:#57caff,stroke-width:0px,color:#ffffff,font-family:'Google Sans Medium',rx:5,ry:5;
    classDef whiteBox fill:#ffffff,stroke:#20344b,stroke-width:2px,color:#20344b,font-family:'Roboto Mono Normal',stroke-dasharray: 5 5,rx:0,ry:0;

%% Nodes
    Start([Start Run]):::navyBox

    subgraph Analysis ["1. Analysis"]
        direction TB
        Load["Load Packages"]:::yellowBox
        Detect["Detect Unhandled"]:::yellowBox
    end

    Decide{{"Check Failure Type"}}:::whiteBox

    subgraph Modifications ["2. Refactoring"]
        direction TB
        Sig["1. Change Signature<br/>(Add Return error)"]:::redBox
        Prop["2. Propagate Callers<br/>(Update Call Sites)"]:::redBox

        Inject["3. Inject Handling<br/>(if err != nil)"]:::blueBox
        Defer["4. Rewrite Defers<br/>(errors.Join)"]:::blueBox
    end

    Format["Format & Save"]:::greenBox
    Stable{{"Is Stable?"}}:::whiteBox
    End([Done]):::navyBox

%% Edges
    Start --> Load
    Load --> Detect
    Detect --> Decide

%% Logic Flow
    Decide -- "Void Function" --> Sig
    Sig --> Prop
    Prop --> Inject

    Decide -- "Existing Error" --> Inject
    Decide -- "Defer Stmt" --> Defer

%% Convergence
    Inject --> Format
    Defer --> Format

    Format --> Stable
    Stable -- "Changes Made" --> Load
    Stable -- "No Changes" --> End
```

## 🚀 Key Features

* **Recursive Refactoring**: Runs up to 5 passes to ensure that signature changes (adding `error` return types)
  propagate correctly to all callers and entry points.
* **Smart Zero-Values**: Uses `pkg/astgen` to calculate valid zero-values (e.g., `return 0, "", nil, err`) for return
  statements based on `go/types` information.
* **Panic Conversion**: Can automatically rewrite explicit `panic(err)` calls into `return fmt.Errorf(...)` (via
  `--panic-to-return`).
* **Defer Safety**: Rewrites simple `defer f()` calls that return errors into closures using `errors.Join` to ensure
  deferred errors are captured.
* **Filter & Compliance**:
    * Excludes specific files (`*_test.go`, generated files) or symbols (`fmt.Println`) via globs.
    * Checks for interface compliance to ensure refactoring doesn't break interface implementation contracts.
* **Entry Point Safety**: Automatically detects `main()` and `init()` and injects terminal handling (Log/Fatal/Exit)
  instead of changing signatures.

## 📦 Installation

**Prerequisites**: Go 1.22 or higher.

> **Note**: While upstream PR [#86](https://github.com/dave/dst/pull/86) on `dave/dst` is pending, this module uses a `replace` directive in `go.mod` to target the fork containing the required fixes. Because the Go toolchain disallows `go install <pkg>@version` on modules declaring `replace` directives, install from a local clone where `replace` directives are respected:

```bash
git clone https://github.com/SamuelMarks/go-auto-err-handling.git
cd go-auto-err-handling
go install ./cmd/go-auto-err-handling
```

This installs the canonical `go-auto-err-handling` binary directly into your `$GOBIN` (or `$GOPATH/bin`). Alternatively, running `go install .` from the repository root also installs `go-auto-err-handling`.

Once [dave/dst#86](https://github.com/dave/dst/pull/86) is merged upstream and the `replace` directive is removed, direct installation via `go install github.com/SamuelMarks/go-auto-err-handling/cmd/go-auto-err-handling@latest` will be supported.

## 🛠 Usage

The tool operates with diff-like logic. By default, it runs in **Dry Run** mode to show you what will change.

### Refactoring Strategies (Levels)

1. **Level 0: Local Pre-existing Errors** (`--local-preexisting-err`)
    * Fixes ignored errors in functions that *already* return an `error`.
    * *Effect*: Injects `if err := call(); err != nil { return ..., err }`.

2. **Level 1: Local Non-existing Errors** (`--local-nonexisting-err`)
    * Targets functions that do *not* currently return an error.
    * *Effect*: Changes signature (`func Foo()` -> `func Foo() error`), updates all returns, and propagates the
      signature change to all callers recursively.

3. **Level 2: Third Party Errors** (`--third-party-err`)
    * Treats ignored calls to external libraries (like `os.WriteFile`) as critical, forcing the enclosing function to
      handle or return the error.

### Common Commands

**Preview changes (Dry Run):**

```bash
go-auto-err-handling --local-nonexisting-err --dry-run ./...
```

**Apply changes recursively with custom template:**

```bash
go-auto-err-handling \
  --local-nonexisting-err \
  --error-template '{return-zero}, fmt.Errorf("failed in {func_name}: %w", err)' \
  ./pkg/...
```

**Verify codebase in CI (Exit 1 if errors found):**

```bash
go-auto-err-handling --check ./...
```

## ⚙️ Configuration

Options can be controlled via CLI flags.

| Flag                      | Description                                                              | Default              |
|:--------------------------|:-------------------------------------------------------------------------|:---------------------|
| `--dry-run`               | Print diffs to stdout; do not modify files.                              | `false`              |
| `--check` / `--verify`    | CI mode. Implies dry-run. Exits with 1 if issues found.                  | `false`              |
| `--blank`                 | If true, check for errors assigned to blank identifier (`_`).            | `false`              |
| `--asserts`               | If true, check for ignored type assertion results.                       | `false`              |
| `--exclude-glob`          | Glob patterns for files to exclude (e.g., `*_test.go`).                  | `[]`                 |
| `--exclude-symbol-glob`   | Symbols to ignore (e.g., `fmt.Println`, `bytes.Buffer.Write`).           | `[]`                 |
| `--exclude`               | Path to file containing list of symbol signatures to exclude.            | `""`                 |
| `--excludeonly`           | Use only excludes from `--exclude` file, disabling default excludes.     | `false`              |
| `--tags`                  | Comma- or space-separated list of build tags to include.                 | `""`                 |
| `--mod`                   | Module download mode (`readonly` or `vendor`).                           | `""`                 |
| `--ignoretests`           | If true, checking of `_test.go` files is disabled.                       | `false`              |
| `--ignoregenerated`       | If true, checking of files with generated code headers is disabled.      | `false`              |
| `--abspath`               | Print absolute paths to files in diagnostic reports.                     | `false`              |
| `--verbose`               | Produce verbose diagnostic output including selector names.              | `false`              |
| `--ignore`                | Legacy comma-separated `pkg:regex` pairs to ignore.                      | `""`                 |
| `--ignorepkg`             | Legacy comma-separated list of package paths to ignore entirely.          | `""`                 |
| `--main-handler`          | Strategy for `main/init`: `log-fatal`, `os-exit`, `panic`.               | `log-fatal`          |
| `--non-error-fallback`    | Fallback strategy when functions don't return error: `log`, `panic`, etc. | `log`                |
| `--error-template`        | Template for returns. Variables: `{return-zero}`, `{func_name}`, `err`.  | `{return-zero}, err` |
| `--default-exclusions`    | Use standard exclusion list (fmt, log, etc.). Disable with `--no-default-exclusions`. | `true` |

### Default Exclusions

Matching `errcheck`, the following standard library signatures are excluded by default to avoid noisy reports on non-failing calls:

* **bytes**: `(*bytes.Buffer).Write`, `WriteByte`, `WriteRune`, `WriteString`
* **crypto/rand**: `crypto/rand.Read`
* **fmt**: `fmt.Print`, `fmt.Printf`, `fmt.Println`
* **fmt (argument-aware)**: `fmt.Fprint(os.Stderr)`, `fmt.Fprintf(os.Stderr)`, `fmt.Fprintln(os.Stderr)`, as well as writes to `*bytes.Buffer` and `*strings.Builder` (writes to other streams like files or network connections are flagged)
* **io**: `(*io.PipeReader).CloseWithError`, `(*io.PipeWriter).CloseWithError`
* **math/rand**: `math/rand.Read`, `(*math/rand.Rand).Read`
* **strings**: `(*strings.Builder).Write`, `WriteByte`, `WriteRune`, `WriteString`
* **hash**: `(hash.Hash).Write`, `(*crypto/sha3.SHA3).Write`, `(*crypto/sha3.SHAKE).Read/Write`, `(*hash/maphash.Hash).Write*`

## 🏗 Project Structure

* `pkg/analysis`: AST detection logic, `InjectionPoint` identification, and `analysis.Analyzer` export.
* `pkg/astgen`: Generation of AST nodes for zero values (`0, "", nil`).
* `pkg/filter`: Glob matching, embedded interface resolution, argument checking, and exclude file parser.
* `pkg/loader`: Wrapper around `golang.org/x/tools/go/packages` supporting build tags, module modes, and test toggling.
* `pkg/refactor`: Type-aware refactoring (signature changes, caller propagation).
* `pkg/report`: JSON reporting and `errcheck`-compatible diagnostic formatting.
* `pkg/rewrite`: AST/DST rewriting logic (injecting `if` blocks, rewriting `defer`/`go`, and converting type assertions/panics).
* `pkg/runner`: Main execution loop, stabilization, and formatting.

## 📄 License

Licensed under the [Apache 2.0 License](LICENSE-APACHE).
