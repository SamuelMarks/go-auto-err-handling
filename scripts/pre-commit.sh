#!/usr/bin/env bash
set -euo pipefail

root_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$root_dir"

printf "==> 1. Checking code formatting (auto-format fix & recheck)...
"
"${root_dir}/scripts/check-format.sh"

printf "==> 2. Building packages...
"
go build ./...

printf "==> 3. Linting...
"
go vet ./...
go run ./cmd/doccov -dir . -min 100 >/dev/null

printf "==> 4. Running tests and updating coverage shields...
"
"${root_dir}/scripts/update-coverage.sh"

if git rev-parse --is-inside-work-tree >/dev/null 2>&1; then
  git add "${root_dir}/README.md"
fi

printf "==> All pre-commit checks passed successfully!
"
