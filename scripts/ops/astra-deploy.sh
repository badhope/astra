#!/bin/bash
# 蓝绿部署 v2：修掉「假部署」
#  1) 起 IDLE 前彻底清空该端口（systemctl stop + 按端口找 pid kill + 确认端口释放）
#  2) 除 /api/status 外，再校验前端资源 hash 与刚构建产物一致，两者都过才切流量
#  3) 切换后旧实例等连接排空再停；有残留连接就留作 backup
# 用法：astra-deploy.sh /opt/na-build/new-api-astraNN
set -uo pipefail

BASE=/opt/astra
DEPLOY=$BASE/deploy
NEW=${1:-}
[ -n "$NEW" ] && [ -x "$NEW" ] || { echo "用法: $0 /opt/na-build/new-api-astraNN"; exit 1; }

ACTIVE=$(cat "$DEPLOY/active_port" 2>/dev/null || echo 3011)
IDLE=$([ "$ACTIVE" = "3011" ] && echo 3012 || echo 3011)
echo "== 当前 primary=$ACTIVE，目标 $IDLE"

port_pid() { ss -lntp 2>/dev/null | grep ":$1 " | grep -oE 'pid=[0-9]+' | head -1 | cut -d= -f2; }

# ---- 1. 清空 IDLE 端口 ----
systemctl stop "astra-api@$IDLE" 2>/dev/null || true
for i in $(seq 1 10); do
  p=$(port_pid "$IDLE")
  [ -z "$p" ] && break
  echo "== $IDLE 仍被 pid=$p 占用，清理"
  kill -9 "$p" 2>/dev/null || true
  sleep 0.5
done
if [ -n "$(port_pid "$IDLE")" ]; then
  echo "!! $IDLE 端口无法释放，中止，线上仍是 $ACTIVE"
  exit 1
fi
echo "== $IDLE 端口已空闲"

# ---- 2. 装新二进制 ----
cp -f "$BASE/new-api" "$BASE/backups/new-api.bak.$(date +%Y%m%d-%H%M%S)" 2>/dev/null || true
ls -1t "$BASE/backups"/new-api.bak.* 2>/dev/null | tail -n +3 | xargs -r rm -f
install -m755 "$NEW" "$BASE/new-api"
systemctl start "astra-api@$IDLE"

code=000
for _ in $(seq 1 40); do
  code=$(curl -s -o /dev/null -w '%{http_code}' -m 2 "http://127.0.0.1:$IDLE/api/status" 2>/dev/null || true)
  [ "$code" = "200" ] && break
  sleep 0.5
done
if [ "$code" != "200" ]; then
  echo "!! 新实例 $IDLE 未就绪（code=$code），中止，线上仍是 $ACTIVE"
  journalctl -u "astra-api@$IDLE" -n 20 --no-pager 2>/dev/null
  systemctl stop "astra-api@$IDLE" 2>/dev/null || true
  exit 1
fi

# ---- 3. 校验前端 hash ----
got=$(curl -s -m 5 "http://127.0.0.1:$IDLE/" | grep -oE "index\.[a-f0-9]+\.js" | head -1)
want=""
for h in "$BASE/../na-build/web/dist/index.html" /opt/na-build/web/dist/index.html; do
  [ -f "$h" ] && want=$(grep -oE "index\.[a-f0-9]+\.js" "$h" | head -1) && break
done
echo "== 前端资源 新实例=$got  构建产物=$want"
if [ -n "$want" ] && [ "$got" != "$want" ]; then
  echo "!! 前端 hash 不一致，说明新实例没加载到新前端，中止，线上仍是 $ACTIVE"
  systemctl stop "astra-api@$IDLE" 2>/dev/null || true
  exit 1
fi

# ---- 3.5 同步构建前端到 nginx 静态根（扁平布局，保留品牌/运行数据）----
DIST=/opt/na-build/web/dist
if [ -f "$DIST/index.html" ]; then
  for d in js css font image svg icons; do
    if [ -d "$DIST/static/$d" ]; then
      rm -rf "$BASE/static/$d" && cp -a "$DIST/static/$d" "$BASE/static/$d"
    elif [ -d "$DIST/$d" ]; then
      rm -rf "$BASE/static/$d" && cp -a "$DIST/$d" "$BASE/static/$d"
    fi
  done
  for f in index.html favicon.ico logo.png manifest.webmanifest robots.txt llms.txt pay-apple.png pay-card.png pay-google.png sw.js waffo-logo-dark.svg waffo-logo-light.svg; do
    [ -f "$DIST/$f" ] && cp -f "$DIST/$f" "$BASE/static/$f"
  done
  public_got=$(curl -sk -m 5 --resolve astra.badhope.top:443:127.0.0.1 https://astra.badhope.top/ | grep -oE "index\.[a-f0-9]+\.js" | head -1)
  echo "== nginx 前端资源=$public_got  构建产物=$want"
  if [ -n "$want" ] && [ "$public_got" != "$want" ]; then
    echo "!! nginx 静态前端未刷新，中止，线上仍是 $ACTIVE"
    systemctl stop "astra-api@$IDLE" 2>/dev/null || true
    exit 1
  fi
fi

# ---- 4. 切流量 ----
python3 "$DEPLOY/gen_stream_conf.py" "$IDLE" "$ACTIVE"
nginx -t -q && nginx -s reload
echo "$IDLE" > "$DEPLOY/active_port"
ver=$(curl -s -m 5 "http://127.0.0.1:$IDLE/api/status" | python3 -c 'import sys,json; d=json.load(sys.stdin); print((d.get("data") or {}).get("version") or "")' 2>/dev/null || true)
if [ -n "$ver" ]; then
  printf '%s
' "$ver" > "$BASE/VERSION"
  echo "== VERSION=$ver"
fi
echo "== nginx 已把 $IDLE 设为主路，$ACTIVE 降为 backup"

# ---- 5. 排空旧实例 ----
quiet=0
for i in $(seq 1 240); do
  n=$(ss -tn 2>/dev/null | grep -c "127.0.0.1:$ACTIVE" || true)
  if [ "$n" -eq 0 ]; then
    quiet=$((quiet + 1))
    [ "$quiet" -ge 4 ] && break
  else
    quiet=0
  fi
  sleep 0.5
done
if [ "$(ss -tn 2>/dev/null | grep -c "127.0.0.1:$ACTIVE" || true)" -eq 0 ]; then
  systemctl stop "astra-api@$ACTIVE" 2>/dev/null || true
  echo "== 旧实例 $ACTIVE 已停，切换完成"
else
  echo "== 旧实例 $ACTIVE 仍有连接，保留为 backup"
fi
curl -s -m 5 "http://127.0.0.1:3000/api/status" | head -c 100; echo
