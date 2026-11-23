#!/bin/zsh
set -eu
source "$(dirname "$0")/env.sh"

# Run every suite even when an earlier one fails, so one red Go package (for
# example the media tests on a host without qualified FFmpeg) cannot hide the
# script and frontend results. Any failure still fails the whole run.
failed=()
run_suite() {
  local name="$1"
  shift
  print -- "==> $name"
  "$@" || failed+=("$name")
}
frontend_tests() { (cd frontend && npm test) }
frontend_build() { (cd frontend && npm run build) }

run_suite 'Go race tests' go test -race ./internal/...
run_suite 'script tests' python3 -m unittest discover -s scripts -p 'test_*.py'
run_suite 'harness script tests' python3 -m unittest discover -s scripts/harness -p 'test_*.py'
run_suite 'frontend tests' frontend_tests
run_suite 'frontend build' frontend_build

if (( ${#failed} )); then
  print -u2 -- "FAILED: ${(j:, :)failed}"
  exit 1
fi
print -- 'All suites passed.'
