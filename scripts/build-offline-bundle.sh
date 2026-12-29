#!/usr/bin/env bash
# 构建 Astra 离线安装包：Go 二进制（内嵌前端）+ 安装脚本 + 文档 + 校验和。
# 用法：scripts/build-offline-bundle.sh [--out dist] [--goos linux] [--goarch amd64] [--skip-web-check]
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"
OUT_DIR="${OUT_DIR:-$ROOT/dist}"
GOOS_TARGET="${GOOS_TARGET:-$(go env GOOS)}"
GOARCH_TARGET="${GOARCH_TARGET:-$(go env GOARCH)}"
SKIP_WEB_CHECK=0

while [ $# -gt 0 ]; do
  case "$1" in
    --out) OUT_DIR=${2:?}; shift 2 ;;
    --goos) GOOS_TARGET=${2:?}; shift 2 ;;
    --goarch) GOARCH_TARGET=${2:?}; shift 2 ;;
    --skip-web-check) SKIP_WEB_CHECK=1; shift ;;
    *) echo "未知参数：$1" >&2; exit 2 ;;
  esac
done

if ! command -v go >/dev/null 2>&1 && [ -x /usr/local/go/bin/go ]; then
  export PATH=/usr/local/go/bin:"$PATH"
fi
VERSION="$(cat VERSION)"
COMMIT="$(git rev-parse --short HEAD 2>/dev/null || echo unknown)"
if [ "$SKIP_WEB_CHECK" != 1 ] && [ ! -f web/dist/index.html ]; then
  echo "缺少 web/dist/index.html；请先在 web 目录执行 VITE_REACT_APP_VERSION=$VERSION bun run build" >&2
  exit 1
fi

STAGE="$OUT_DIR/astra-offline-$VERSION-$GOOS_TARGET-$GOARCH_TARGET"
rm -rf "$STAGE"
mkdir -p "$STAGE/bin" "$STAGE/offline" "$STAGE/systemd" "$STAGE/docs/astra" "$STAGE/scripts"
echo "== 构建 Astra $VERSION ($GOOS_TARGET/$GOARCH_TARGET)"
LDFLAGS="-s -w -X 'github.com/badhope/astra/common.Version=$VERSION'"
CGO_ENABLED=0 GOOS="$GOOS_TARGET" GOARCH="$GOARCH_TARGET" GOFLAGS="${GOFLAGS:--mod=mod}" \
  go build -trimpath -buildvcs=false -ldflags "$LDFLAGS" -o "$STAGE/bin/astra" .
CGO_ENABLED=0 GOOS="$GOOS_TARGET" GOARCH="$GOARCH_TARGET" GOFLAGS="${GOFLAGS:--mod=mod}" \
  go build -trimpath -buildvcs=false -ldflags "-s -w" -o "$STAGE/bin/astra-agent" ./cmd/astra-agent
CGO_ENABLED=0 GOOS="$GOOS_TARGET" GOARCH="$GOARCH_TARGET" GOFLAGS="${GOFLAGS:--mod=mod}" \
  go build -trimpath -buildvcs=false -ldflags "-s -w" -o "$STAGE/bin/astra-egress-proxy" ./cmd/astra-egress-proxy

cp deploy/offline/install.sh deploy/offline/README.md "$STAGE/offline/"
cp deploy/offline/astra.service.tmpl deploy/offline/egress-proxy.service.tmpl "$STAGE/offline/"
cp deploy/offline/astra.service.tmpl deploy/offline/egress-proxy.service.tmpl "$STAGE/systemd/"
cp scripts/install-egress-proxy.sh scripts/demo.sh "$STAGE/scripts/"
cp docs/astra/CLI.md docs/astra/SANDBOX_NETWORK.md docs/astra/ENTERPRISE_SSO.md "$STAGE/docs/astra/"
for f in LICENSE LICENSE.md README.md README.zh-CN.md; do
  [ -f "$f" ] && cp "$f" "$STAGE/"
done
cp docker-compose.yml "$STAGE/docker-compose.yml"
cp deploy/demo/docker-compose.demo.yml "$STAGE/compose.demo.yml"
printf '%s\n' "$VERSION" > "$STAGE/VERSION"
cat > "$STAGE/MANIFEST.txt" <<MANIFEST
version=$VERSION
commit=$COMMIT
target=$GOOS_TARGET/$GOARCH_TARGET
built_at=$(date -u +%Y-%m-%dT%H:%M:%SZ)
go=$(go version 2>/dev/null || echo unknown)
MANIFEST
(cd "$STAGE" && sha256sum bin/astra bin/astra-agent bin/astra-egress-proxy > SHA256SUMS)
TAR="$OUT_DIR/astra-offline-$VERSION-$GOOS_TARGET-$GOARCH_TARGET.tar.gz"
tar -czf "$TAR" -C "$OUT_DIR" "$(basename "$STAGE")"
echo "离线包已生成：$TAR"
echo "SHA256：$(sha256sum "$TAR" | awk '{print $1}')"
