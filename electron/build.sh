#!/bin/bash
# Build the Astra desktop app for the current OS.
# Set ELECTRON_BUILD_TARGET=win|mac|linux|current to override auto-detection.
set -euo pipefail
cd "$(dirname "$0")"
ELECTRON_DIR="$(pwd)"
ROOT_DIR="$(cd .. && pwd)"
VERSION="$(cat "$ROOT_DIR/VERSION" 2>/dev/null || git -C "$ROOT_DIR" describe --tags --always)"

echo "Building Astra Electron App ${VERSION}..."

echo "Step 1: Building frontend..."
cd "$ROOT_DIR/web"
bun install --frozen-lockfile
DISABLE_ESLINT_PLUGIN='true' VITE_REACT_APP_VERSION="$VERSION" bun run build
cd "$ELECTRON_DIR"

echo "Step 2: Building Go backend..."
cd "$ROOT_DIR"
GO_LDFLAGS="-s -w -X 'github.com/badhope/astra/common.Version=${VERSION}'"
PGO_FILE="$(go list -m -f '{{.Dir}}' github.com/MoeForge/moejs 2>/dev/null || true)"
if [ -n "$PGO_FILE" ] && [ -f "$PGO_FILE/default.pgo" ]; then
  PGO_FLAG="-pgo=$PGO_FILE/default.pgo"
else
  PGO_FLAG=""
fi
TARGET="${ELECTRON_BUILD_TARGET:-current}"
if [ "$TARGET" = "current" ]; then
  case "$OSTYPE" in
    darwin*) TARGET="mac" ;;
    linux-gnu*) TARGET="linux" ;;
    msys*|cygwin*|win32*) TARGET="win" ;;
    *) TARGET="linux" ;;
  esac
fi
BUILD_CMD=(go build -trimpath $PGO_FLAG -ldflags "$GO_LDFLAGS")
if [ "$TARGET" = "win" ]; then
  OUTPUT="astra.exe"
elif [ "$TARGET" = "mac" ]; then
  OUTPUT="astra"
else
  OUTPUT="astra"
fi
if [ "${SKIP_GO_BUILD:-0}" != "1" ]; then
  echo "Building Go binary (${TARGET}) -> ${OUTPUT} ..."
  CGO_ENABLED="${CGO_ENABLED:-1}" "${BUILD_CMD[@]}" -o "$OUTPUT" .
fi
if [ ! -f "$OUTPUT" ]; then
  echo "missing backend binary: $ROOT_DIR/$OUTPUT" >&2
  exit 1
fi

echo "Step 3: Installing Electron dependencies and packaging..."
cd "$ELECTRON_DIR"
npm ci --no-audit --no-fund
node scripts/validate-config.js
node scripts/sync-version.js "$VERSION"
case "$TARGET" in
  mac) npm run build:mac ;;
  win) npm run build:win ;;
  linux) npm run build:linux ;;
  *) echo "Unknown target: $TARGET" >&2; exit 1 ;;
esac
node scripts/checksums.js

echo "Build complete! Check electron/dist/ for output and SHA256SUMS-*.txt."
