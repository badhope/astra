#!/usr/bin/env bash
# Astra Litestream 恢复演练脚本。
# 把最新快照 + WAL 恢复到临时目录，执行 PRAGMA integrity_check 与关键表行数比对，
# 输出 JSON 报告；绝不覆盖线上数据库。
set -euo pipefail

CONFIG="${ASTRA_LITESTREAM_CONFIG:-/etc/astra-litestream.yml}"
DB_PATH="${ASTRA_LITESTREAM_DB_PATH:-/opt/astra/one-api.db}"
REPLICA_PATH="${ASTRA_LITESTREAM_REPLICA_PATH:-/opt/astra/litestream-replica}"
LITESTREAM_BIN="${LITESTREAM_BIN:-/usr/local/bin/litestream}"
REPORT_PATH="${ASTRA_LITESTREAM_DRILL_REPORT:-/opt/astra/litestream-drill.json}"
TABLES="${ASTRA_LITESTREAM_DRILL_TABLES:-users channels tokens options}"

usage() {
  cat <<'USAGE'
用法: astra-litestream-restore.sh [--config PATH] [--db PATH] [--replica PATH] [--report PATH] [--tables "t1 t2"]
环境变量与参数等价；LITESTREAM_BIN 可指定 litestream 可执行文件。
脚本永远恢复到临时目录，不写线上数据库。
USAGE
}
while [ $# -gt 0 ]; do
  case "$1" in
    --config) CONFIG="$2"; shift 2;;
    --db) DB_PATH="$2"; shift 2;;
    --replica) REPLICA_PATH="$2"; shift 2;;
    --report) REPORT_PATH="$2"; shift 2;;
    --tables) TABLES="$2"; shift 2;;
    -h|--help) usage; exit 0;;
    *) echo "未知参数: $1" >&2; usage >&2; exit 2;;
  esac
done

if [ ! -x "$LITESTREAM_BIN" ] && ! command -v "$LITESTREAM_BIN" >/dev/null 2>&1; then
  echo "litestream 可执行文件不存在: $LITESTREAM_BIN" >&2
  exit 1
fi
if ! command -v sqlite3 >/dev/null 2>&1; then
  echo "sqlite3 不可用" >&2
  exit 1
fi
if [ ! -f "$DB_PATH" ]; then
  echo "线上数据库不存在: $DB_PATH" >&2
  exit 1
fi
if [ ! -d "$REPLICA_PATH" ]; then
  echo "replica 目录不存在: $REPLICA_PATH" >&2
  exit 1
fi

tmpdir="$(mktemp -d /tmp/astra-litestream-drill.XXXXXX)"
cleanup() { rm -rf "$tmpdir"; }
trap cleanup EXIT
restored="$tmpdir/restored.db"

if [ -f "$CONFIG" ]; then
  "$LITESTREAM_BIN" restore -config "$CONFIG" -o "$restored" "$DB_PATH"
else
  "$LITESTREAM_BIN" restore -o "$restored" "file://$REPLICA_PATH"
fi
if [ ! -f "$restored" ]; then
  echo "恢复后数据库文件缺失" >&2
  exit 1
fi
case "$(realpath "$restored")" in
  "$(realpath "$DB_PATH")") echo "拒绝覆盖线上数据库" >&2; exit 1;;
esac

integrity="$(sqlite3 -readonly "$restored" "PRAGMA integrity_check;" 2>&1 || true)"
if [ "$integrity" != "ok" ]; then
  echo "恢复库 integrity_check 失败: $integrity" >&2
  exit 1
fi

counts_tsv="$tmpdir/counts.tsv"
: > "$counts_tsv"
all_match="true"
for table in $TABLES; do
  if ! [[ "$table" =~ ^[A-Za-z_][A-Za-z0-9_]*$ ]]; then
    echo "非法表名: $table" >&2
    exit 2
  fi
  live_exists="$(sqlite3 -readonly "$DB_PATH" "SELECT count(*) FROM sqlite_master WHERE type='table' AND name='$table';" 2>/dev/null || echo 0)"
  restored_exists="$(sqlite3 -readonly "$restored" "SELECT count(*) FROM sqlite_master WHERE type='table' AND name='$table';" 2>/dev/null || echo 0)"
  if [ "$live_exists" != "1" ] || [ "$restored_exists" != "1" ]; then
    match="false"; all_match="false"
    live_count="-1"; restored_count="-1"
  else
    live_count="$(sqlite3 -readonly "$DB_PATH" "SELECT COUNT(*) FROM \"$table\";" 2>/dev/null || echo -1)"
    restored_count="$(sqlite3 -readonly "$restored" "SELECT COUNT(*) FROM \"$table\";" 2>/dev/null || echo -1)"
    if [ "$live_count" = "$restored_count" ] && [ "$live_count" != "-1" ]; then match="true"; else match="false"; all_match="false"; fi
  fi
  printf '%s\t%s\t%s\t%s\n' "$table" "$live_count" "$restored_count" "$match" >> "$counts_tsv"
done

status="ok"
if [ "$all_match" != "true" ]; then status="count_mismatch"; fi
now="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
mkdir -p "$(dirname "$REPORT_PATH")"
python3 - "$REPORT_PATH" "$now" "$status" "$DB_PATH" "$REPLICA_PATH" "$integrity" "$counts_tsv" <<'PY'
import json, sys
report_path, now, status, db_path, replica_path, integrity, counts_path = sys.argv[1:8]
tables = {}
for line in open(counts_path, encoding="utf-8"):
    line = line.rstrip("\n")
    if not line:
        continue
    table, live, restored, match = line.split("\t")
    tables[table] = {
        "live_count": int(live) if live.lstrip("-").isdigit() else None,
        "restored_count": int(restored) if restored.lstrip("-").isdigit() else None,
        "matched": match == "true",
    }
report = {
    "checked_at": now,
    "status": status,
    "integrity_check": integrity,
    "live_db": db_path,
    "replica_path": replica_path,
    "tables": tables,
    "restored_to_temporary_dir": True,
}
tmp = report_path + ".tmp"
with open(tmp, "w", encoding="utf-8") as f:
    json.dump(report, f, ensure_ascii=False, indent=2)
    f.write("\n")
import os
os.replace(tmp, report_path)
PY
echo "restore drill status=$status report=$REPORT_PATH"
[ "$status" = "ok" ]
