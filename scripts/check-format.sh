#!/usr/bin/env bash
set -euo pipefail

root_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$root_dir"

# Run auto-code-format fix first (like cargo fmt in Rust)
if [[ $# -gt 0 ]]; then
  gofmt -w "$@"
  unformatted="$(gofmt -l "$@")"
else
  gofmt -w .
  unformatted="$(gofmt -l .)"
fi

# Recheck code formatting
if [[ -n "$unformatted" ]]; then
  printf "Code formatting check failed. The following files are not formatted properly:
%s
" "$unformatted" >&2
  exit 1
fi

printf "Code formatting check passed.
"
