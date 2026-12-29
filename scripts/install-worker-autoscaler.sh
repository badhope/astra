#!/bin/bash
# 安装 Astra Agent 本地 Worker 自动扩缩容：从现有 astra-agent-worker.service 继承环境，
# 生成 astra-agent-worker@.service（额外 Worker 模板）、autoscaler systemd 服务与 drop-in。
# 需要 root；默认构建目录为仓库根目录，部署目录 /opt/astra，可通过环境变量覆盖。
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
BASE="${ASTRA_BASE:-/opt/astra}"
UNIT_DIR="${SYSTEMD_UNIT_DIR:-/etc/systemd/system}"
BASE_UNIT="$UNIT_DIR/astra-agent-worker.service"
BIN="${ASTRA_AUTOSCALER_BIN:-$BASE/astra-agent-autoscaler}"
export PATH="/usr/local/go/bin:$PATH"

if [ ! -f "$BASE_UNIT" ]; then
  echo "未找到 $BASE_UNIT，请先部署 Astra Agent Worker" >&2
  exit 1
fi
if [ ! -x "$BIN" ]; then
  (cd "$ROOT" && go build -buildvcs=false -ldflags "-s -w" -o "$BIN" ./cmd/astra-agent-autoscaler)
  chmod 755 "$BIN"
fi

python3 - "$BASE_UNIT" "$UNIT_DIR" "$BASE" <<'PY'
import sys, re
from pathlib import Path
base_unit, unit_dir, base = map(Path, sys.argv[1:4])
raw = base_unit.read_text()
env_lines = []
for line in raw.splitlines():
    line = line.strip()
    if line.startswith('Environment='):
        if line.startswith('Environment=VERSION=') or line.startswith('Environment=ASTRA_AGENT_WORKER_NAME=') or line.startswith('Environment=ASTRA_AGENT_WORKER_MAX_TASKS='):
            continue
        env_lines.append(line)
# 保留 base 的通用 systemd 设置（NoNewPrivileges/PrivateTmp/Protect*/ReadWritePaths 等），但替换 Description/ExecStart/Environment 收口。
extra = f'''[Unit]
Description=Astra Agent Worker Extra %i
After=network.target

[Service]
Type=simple
WorkingDirectory={base}
ExecStart={base}/new-api agent-worker
Restart=always
RestartSec=3
''' + "\n".join(env_lines) + '''
Environment=ASTRA_AGENT_WORKER_NAME=worker-extra-%i
Environment=ASTRA_AGENT_WORKER_MAX_TASKS=1
LimitNOFILE=65535
NoNewPrivileges=true
PrivateTmp=true
ProtectSystem=full
ProtectHome=true
ReadWritePaths=/opt/astra /var/lib/astra-agent-runs /var/lib/astra-agent-cache
RestrictSUIDSGID=true

[Install]
WantedBy=multi-user.target
'''
(unit_dir / 'astra-agent-worker@.service').write_text(extra)

autoscaler = '''[Unit]
Description=Astra Agent Worker Autoscaler
After=network.target astra-agent-worker.service

[Service]
Type=simple
WorkingDirectory=/opt/astra
ExecStart={base}/astra-agent-autoscaler --interval 2s
Restart=always
RestartSec=3
Environment=ASTRA_AGENT_AUTOSCALER_DB={db}
Environment=ASTRA_AGENT_WORKER_MAX_TASKS=1
Environment=ASTRA_AGENT_AUTOSCALE_MAX_EXTRA=2
Environment=ASTRA_AGENT_AUTOSCALE_IDLE_SECONDS=120
Environment=ASTRA_AGENT_TOTAL_CONCURRENCY=2

[Install]
WantedBy=multi-user.target
'''.format(base=base, db=str(base / 'one-api.db'))
(unit_dir / 'astra-agent-worker-autoscaler.service').write_text(autoscaler)

dropin_dir = unit_dir / 'astra-agent-worker.service.d'
dropin_dir.mkdir(parents=True, exist_ok=True)
(dropin_dir / 'autoscale.conf').write_text('[Service]\nEnvironment=ASTRA_AGENT_WORKER_MAX_TASKS=1\n')
if (unit_dir / 'astra-api@.service').exists() or (unit_dir / 'astra-api@.service.d').exists():
    api_dropin = unit_dir / 'astra-api@.service.d'
    api_dropin.mkdir(parents=True, exist_ok=True)
    (api_dropin / 'autoscale.conf').write_text('[Service]\nEnvironment=ASTRA_AGENT_WORKER_MAX_TASKS=1\n')
PY

systemctl daemon-reload
systemctl enable astra-agent-worker-autoscaler.service >/dev/null
echo "已生成 astra-agent-worker@.service / astra-agent-worker-autoscaler.service / drop-in，并已 daemon-reload。"
echo "下一步：systemctl restart astra-agent-worker && systemctl restart astra-agent-worker-autoscaler"
