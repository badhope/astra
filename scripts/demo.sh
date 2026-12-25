#!/usr/bin/env bash
# Astra 本地演示环境管理脚本（不依赖 Docker，使用已构建的二进制 + SQLite）。
# 用法：scripts/demo.sh start|stop|status|logs|reset
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
STATE_DIR="${ASTRA_DEMO_STATE_DIR:-$ROOT/.astra-demo}"
DATA_DIR="$STATE_DIR/data"
LOG_DIR="$STATE_DIR/logs"
PID_FILE="$STATE_DIR/astra.pid"
ENV_FILE="$STATE_DIR/astra.env"
PORT="${ASTRA_DEMO_PORT:-3000}"

find_bin() {
  for p in "${ASTRA_BIN:-}" "$ROOT/build/astra" "$ROOT/bin/astra"; do
    [ -n "$p" ] && [ -x "$p" ] && { printf '%s\n' "$p"; return 0; }
  done
  return 1
}

is_running() {
  [ -f "$PID_FILE" ] || return 1
  local pid
  pid=$(cat "$PID_FILE" 2>/dev/null || true)
  [ -n "$pid" ] && kill -0 "$pid" 2>/dev/null
}

cmd_start() {
  local bin
  if ! bin=$(find_bin); then
    echo "未找到 Astra 二进制。请先运行 ./build.sh，或设置 ASTRA_BIN=/path/to/astra" >&2
    exit 1
  fi
  if is_running; then
    echo "Astra 演示环境已在运行（PID $(cat "$PID_FILE")，http://127.0.0.1:$PORT）"
    return 0
  fi
  mkdir -p "$DATA_DIR" "$LOG_DIR"
  if [ ! -f "$ENV_FILE" ]; then
    umask 077
    cat > "$ENV_FILE" <<ENV
TZ=Asia/Shanghai
GIN_MODE=release
SESSION_SECRET=$(od -An -tx1 -N32 /dev/urandom | tr -d ' \n')
ENV
  fi
  (
    cd "$DATA_DIR"
    set -a
    . "$ENV_FILE"
    set +a
    nohup "$bin" --port "$PORT" --log-dir "$LOG_DIR" >"$STATE_DIR/astra.out" 2>&1 &
    echo $! > "$PID_FILE"
  )
  for _ in $(seq 1 40); do
    if curl -fsS "http://127.0.0.1:$PORT/api/status" 2>/dev/null | grep -q '"success":true'; then
      echo "Astra 演示环境已启动：http://127.0.0.1:$PORT"
      echo "数据目录：$DATA_DIR（SQLite）；初始管理员：root / 123456，请登录后立即修改密码"
      return 0
    fi
    sleep 0.5
  done
  echo "启动超时，请查看日志：$LOG_DIR 与 $STATE_DIR/astra.out" >&2
  exit 1
}

cmd_stop() {
  if ! is_running; then
    rm -f "$PID_FILE"
    echo "Astra 演示环境未运行"
    return 0
  fi
  local pid
  pid=$(cat "$PID_FILE")
  kill "$pid" 2>/dev/null || true
  for _ in $(seq 1 30); do
    kill -0 "$pid" 2>/dev/null || break
    sleep 0.2
  done
  rm -f "$PID_FILE"
  echo "Astra 演示环境已停止"
}

cmd_status() {
  if is_running; then
    echo "运行中（PID $(cat "$PID_FILE")）  http://127.0.0.1:$PORT"
    curl -fsS "http://127.0.0.1:$PORT/api/status" | head -c 300; echo
  else
    echo "未运行"
    return 1
  fi
}

case "${1:-}" in
  start) cmd_start ;;
  stop) cmd_stop ;;
  status) cmd_status ;;
  logs) tail -n 80 "$LOG_DIR"/*.log 2>/dev/null || tail -n 80 "$STATE_DIR/astra.out" ;;
  reset)
    cmd_stop
    rm -rf "$STATE_DIR"
    echo "演示数据已清空：$STATE_DIR"
    ;;
  *) echo "用法：$0 start|stop|status|logs|reset" >&2; exit 2 ;;
esac
