#!/usr/bin/env python3
"""Astra SQLite 去重备份（restic）与恢复演练。

结构：
  1. 用 sqlite3 在线 backup API 生成一致性快照（WAL 安全，不锁写业务）；
  2. restic 把临时快照文件内容去重写入本地加密仓库 /opt/astra/backups/restic（保留 vault 每日异地上传兜底）；
  3. `--drill` 从最新快照恢复、校验 PRAGMA integrity_check 与关键表计数，写 /opt/astra/backups/restic-drill.json。

Litestream 需常驻进程和对象存储，当前以「SQLite 备份 API 快照 + restic 内容去重」实现同等的 WAL 安全增量/去重目标。
"""
import argparse
import json
import os
import shutil
import sqlite3
import subprocess
import sys
import tempfile
import time

DB = "/opt/astra/one-api.db"
REPO = "/opt/astra/backups/restic"
PASSWORD_FILE = "/etc/astra-restic.pass"
DRILL_REPORT = "/opt/astra/backups/restic-drill.json"
KEEP_FLAGS = ["--keep-daily", "7", "--keep-weekly", "4", "--prune"]


def env_with_repo():
    env = dict(os.environ)
    env["RESTIC_REPOSITORY"] = REPO
    env["RESTIC_PASSWORD_FILE"] = PASSWORD_FILE
    return env


def run(cmd, timeout=600, env=None, check=True):
    result = subprocess.run(cmd, capture_output=True, text=True, timeout=timeout, env=env)
    if check and result.returncode != 0:
        raise RuntimeError("%s failed rc=%d: %s" % (cmd[0], result.returncode, (result.stderr or result.stdout or "")[:300]))
    return result


def snapshot_db(dest):
    src = sqlite3.connect("file:%s?mode=ro" % DB, uri=True, timeout=30)
    dst = sqlite3.connect(dest)
    try:
        src.backup(dst)
        dst.execute("PRAGMA journal_mode=DELETE")
    finally:
        dst.close()
        src.close()


def ensure_repo(env):
    if not os.path.exists(PASSWORD_FILE):
        with open(PASSWORD_FILE, "w", encoding="utf-8") as fh:
            fh.write(os.urandom(32).hex())
        os.chmod(PASSWORD_FILE, 0o600)
    os.makedirs(REPO, exist_ok=True)
    if not os.path.exists(os.path.join(REPO, "config")):
        run(["restic", "init"], env=env)


def backup():
    if not os.path.exists(DB):
        raise RuntimeError("database missing: " + DB)
    env = env_with_repo()
    ensure_repo(env)
    tmpdir = tempfile.mkdtemp(prefix="astra-restic-")
    snap = os.path.join(tmpdir, "one-api.db")
    try:
        snapshot_db(snap)
        run(["restic", "backup", snap, "--tag", "astra-sqlite"], env=env)
        run(["restic", "forget"] + KEEP_FLAGS, env=env)
        print("restic backup ok bytes=%d" % os.path.getsize(snap))
    finally:
        shutil.rmtree(tmpdir, ignore_errors=True)


def drill():
    env = env_with_repo()
    ensure_repo(env)
    tmpdir = tempfile.mkdtemp(prefix="astra-restic-drill-")
    report = {"ok": False, "checked_at": int(time.time()), "error": ""}
    try:
        out = run(["restic", "snapshots", "--json"], env=env)
        snaps = json.loads(out.stdout or "[]")
        if not snaps:
            raise RuntimeError("no restic snapshots")
        latest = max(snaps, key=lambda s: s.get("time", ""))
        run(["restic", "restore", latest.get("short_id") or latest["id"], "--target", tmpdir], env=env)
        restored = os.path.join(tmpdir, "one-api.db")
        if not os.path.exists(restored):
            # restic restores by original absolute path under target
            for dp, _, fs in os.walk(tmpdir):
                if "one-api.db" in fs:
                    restored = os.path.join(dp, "one-api.db")
                    break
        conn = sqlite3.connect(restored)
        integrity = conn.execute("PRAGMA integrity_check").fetchone()[0]
        counts = {}
        for table in ("users", "channels", "tokens", "logs", "options"):
            try:
                counts[table] = conn.execute("SELECT count(*) FROM " + table).fetchone()[0]
            except sqlite3.Error:
                counts[table] = None
        conn.close()
        report.update({"ok": integrity == "ok", "integrity": integrity, "counts": counts, "snapshot": latest.get("short_id") or latest.get("id"), "restored_bytes": os.path.getsize(restored)})
        if not report["ok"]:
            report["error"] = "integrity_check failed: " + str(integrity)
    except Exception as exc:
        report["error"] = str(exc)
    finally:
        shutil.rmtree(tmpdir, ignore_errors=True)
    os.makedirs(os.path.dirname(DRILL_REPORT), exist_ok=True)
    with open(DRILL_REPORT, "w", encoding="utf-8") as fh:
        json.dump(report, fh, ensure_ascii=False)
    print(json.dumps(report, ensure_ascii=False))
    return 0 if report["ok"] else 1


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--drill", action="store_true")
    args = ap.parse_args()
    return drill() if args.drill else (backup() or 0)


if __name__ == "__main__":
    sys.exit(main())
