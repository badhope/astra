#!/bin/bash
# Build Astra from source: web console (if missing) + Go backend into ./build/.
set -euo pipefail
cd "$(dirname "$0")"
if ! command -v go >/dev/null 2>&1 && [ -x /usr/local/go/bin/go ]; then
  export PATH=/usr/local/go/bin:"$PATH"
fi
export GOFLAGS="${GOFLAGS:--mod=mod}"
V="$(cat VERSION)"

if [ ! -f web/dist/index.html ]; then
  if ! command -v bun >/dev/null 2>&1 && [ -x /root/.bun/bin/bun ]; then
    export PATH=/root/.bun/bin:"$PATH"
  fi
  if ! command -v bun >/dev/null 2>&1; then
    echo 'bun is required to build web/dist first (https://bun.sh)' >&2
    exit 1
  fi
  (cd web && bun install --frozen-lockfile && DISABLE_ESLINT_PLUGIN=true VITE_REACT_APP_VERSION="$V" bun run build)
fi

mkdir -p build
go build -buildvcs=false -ldflags "-s -w -X 'github.com/QuantumNous/new-api/common.Version=$V'" -o build/new-api .
ls -lh build/new-api
