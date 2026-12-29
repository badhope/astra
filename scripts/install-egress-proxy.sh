#!/bin/bash
# 安装 Astra Agent 沙箱出站白名单代理（systemd 服务）。
set -euo pipefail
if [ "$(id -u)" != "0" ]; then
  echo "请使用 root 运行：sudo $0" >&2
  exit 1
fi
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"
PATH="/usr/local/go/bin:$PATH"
BIN_DIR="${ASTRA_EGRESS_BIN_DIR:-/opt/astra/bin}"
UNIT=/etc/systemd/system/astra-egress-proxy.service
mkdir -p build "$BIN_DIR"
go build -trimpath -ldflags "-s -w" -o build/astra-egress-proxy ./cmd/astra-egress-proxy
install -o root -g root -m 0755 build/astra-egress-proxy "$BIN_DIR/astra-egress-proxy"
id -u astraegress >/dev/null 2>&1 || useradd --system --no-create-home --shell /usr/sbin/nologin astraegress
SECRET_FILE="${ASTRA_EGRESS_SECRET_FILE:-/etc/astra-egress-secret}"
if [ ! -s "$SECRET_FILE" ]; then
  umask 077
  od -An -tx1 -N32 /dev/urandom | tr -d ' \n' > "$SECRET_FILE"
  chown root:astraegress "$SECRET_FILE"
  chmod 0440 "$SECRET_FILE"
fi
cat > "$UNIT" <<UNIT_EOF
[Unit]
Description=Astra Agent Egress Proxy
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=astraegress
Group=astraegress
ExecStart=$BIN_DIR/astra-egress-proxy
Environment=ASTRA_EGRESS_LISTEN=127.0.0.99:3128
Environment=ASTRA_EGRESS_TOKEN_SECRET_FILE=$SECRET_FILE
Restart=always
RestartSec=2
NoNewPrivileges=yes
ProtectSystem=strict
ProtectHome=yes
PrivateTmp=yes
ProtectKernelTunables=yes
ProtectKernelModules=yes
ProtectControlGroups=yes
RestrictAddressFamilies=AF_INET AF_INET6
CapabilityBoundingSet=
MemoryMax=256M
TasksMax=256

[Install]
WantedBy=multi-user.target
UNIT_EOF
systemctl daemon-reload
systemctl enable --now astra-egress-proxy
sleep 1
systemctl --no-pager --full status astra-egress-proxy | head -12 || true
curl --noproxy '*' -fsS http://127.0.0.99:3128/__health
echo
echo "Astra egress proxy install done. Sandbox tasks can now reach allowlisted public domains only."
