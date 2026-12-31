#!/usr/bin/env python3
"""Sync vendor-verified model lifecycle fields from a LiteLLM model_prices_and_context_window.json snapshot.

只采纳带可核验 `deprecation_source`（http/https）且 `deprecation_date` 为 YYYY-MM-DD 的记录，
避免把转售线路的猜测日期写入目录。字段：deprecation_date / deprecation_source / successor_model。

用法：
  python3 sync_model_lifecycle.py --source /path/to/model_prices_and_context_window.json [--db ...] [--dry-run]
"""
import argparse
import json
import os
import re
import sqlite3
import sys

DEFAULT_DB = os.environ.get("ASTRA_DB", os.path.join(os.environ.get("ASTRA_BASE", "/opt/astra"), "one-api.db"))
DATE_RE = re.compile(r"^\d{4}-\d{2}-\d{2}$")
REQUIRED = ("deprecation_date", "deprecation_source", "successor_model")


def clean_record(name, rec):
    if not isinstance(rec, dict) or name == "sample_spec":
        return None
    date = str(rec.get("deprecation_date") or "").strip()
    source = str(rec.get("deprecation_source") or "").strip()
    if not DATE_RE.match(date) or not source.startswith(("http://", "https://")):
        return None
    successor = str(rec.get("successor_model") or "").strip() or None
    return {"deprecation_date": date, "deprecation_source": source, "successor_model": successor}


def build_index(data):
    index = {}
    for name, rec in data.items():
        cleaned = clean_record(name, rec)
        if cleaned:
            key = name.lower()
            index[key] = cleaned
            if "/" in key:
                index.setdefault(key.split("/", 1)[1], cleaned)
    return index


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--source", required=True)
    ap.add_argument("--db", default=DEFAULT_DB)
    ap.add_argument("--dry-run", action="store_true")
    args = ap.parse_args()
    if not os.path.exists(args.source):
        print("source file missing: %s" % args.source, file=sys.stderr)
        return 2
    data = json.load(open(args.source, encoding="utf-8"))
    index = build_index(data)
    db = sqlite3.connect(args.db, timeout=30)
    db.row_factory = sqlite3.Row
    cols = {r[1] for r in db.execute("PRAGMA table_info(models)")}
    missing = [c for c in REQUIRED if c not in cols]
    if missing:
        print("models table is missing columns: %s (start the new server version first)" % ",".join(missing), file=sys.stderr)
        return 2
    rows = db.execute("SELECT id, model_name, deprecation_date, deprecation_source, successor_model FROM models").fetchall()
    matched = 0
    for row in rows:
        rec = index.get(row["model_name"].lower())
        if not rec:
            continue
        matched += 1
        changed = any((row[k] or "") != (rec[k] or "") for k in REQUIRED)
        if args.dry_run:
            print("%s -> %s" % (row["model_name"], rec))
            continue
        if changed:
            db.execute(
                "UPDATE models SET deprecation_date=?, deprecation_source=?, successor_model=?, updated_time=? WHERE id=?",
                (rec["deprecation_date"], rec["deprecation_source"], rec["successor_model"], int(__import__("time").time()), row["id"]),
            )
    if not args.dry_run:
        db.commit()
    print("lifecycle: source=%d matched=%d total=%d%s" % (len(index), matched, len(rows), " (dry-run)" if args.dry_run else ""))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
