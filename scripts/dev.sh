#!/bin/zsh
set -eu
source "$(dirname "$0")/env.sh"
(cd frontend && npm run build)
# Same tag as build.sh: the untagged Wails dev logger needs a module that is
# not in go.sum, so a plain `go run .` fails on a clean module cache.
go run -tags production . --serve 127.0.0.1:8787 --data-dir "$GEMMA_ROOT/.runtime/dev"
