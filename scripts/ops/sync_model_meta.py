#!/usr/bin/env python3
"""Sync model catalogue metadata from the bundled models.dev snapshot into Astra's models table.

只补元数据字段（上下文长度、最大输出、知识截止、发布日期、模态、能力），不改价格、描述与标签。
匹配方式：按规范化后的模型名逐级去掉转售线路后缀（-TOG03 / -OLG12 / -AG …）后与 models.dev 目录比对。

用法：
  python3 sync_model_meta.py            # 写入
  python3 sync_model_meta.py --dry-run  # 只打印匹配结果
"""
import argparse
import json
import os
import re
import sqlite3
import sys
import time

BASE = os.environ.get("ASTRA_BASE", "/opt/astra")
DEFAULT_DB = os.environ.get("ASTRA_DB", os.path.join(BASE, "one-api.db"))
DEFAULT_META = os.environ.get("ASTRA_MODELSDEV_META", os.path.join(BASE, "modelsdev_metadata.json"))

REQUIRED_COLUMNS = (
    "context_length",
    "max_output_tokens",
    "knowledge_cutoff",
    "release_date",
    "parameter_count",
    "input_modalities",
    "output_modalities",
    "capabilities",
    "cache_min_tokens",
)


def norm(s):
    s = (s or "").lower().replace("_", "-").replace(".", "-").replace(" ", "-")
    return re.sub(r"-+", "-", s).strip("-")


def build_index(meta):
    index = {}
    for mid, rec in meta.items():
        lab, _, stem = mid.partition("/")
        for k in (norm(stem), norm(mid), norm(rec.get("name", ""))):
            if k:
                index.setdefault(k, mid)
    return index


def candidates(name):
    n = norm(name)
    yield n
    if "/" in n:
        yield n.split("/", 1)[1]
    parts = n.split("-")
    # 逐级剥离转售线路后缀，最多剥 4 段，且保留至少 2 段，避免过短误匹配
    for cut in range(1, min(5, len(parts) - 1)):
        yield "-".join(parts[:-cut])


def match(name, index):
    for cand in candidates(name):
        if cand in index:
            return index[cand]
    return None


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--db", default=DEFAULT_DB)
    ap.add_argument("--meta", default=DEFAULT_META)
    ap.add_argument("--dry-run", action="store_true")
    ap.add_argument("--quiet", action="store_true")
    args = ap.parse_args()

    if not os.path.exists(args.meta):
        print("metadata file missing: %s" % args.meta, file=sys.stderr)
        return 2
    meta = json.load(open(args.meta, encoding="utf-8"))
    index = build_index(meta)

    db = sqlite3.connect(args.db, timeout=30)
    db.row_factory = sqlite3.Row
    cols = {r[1] for r in db.execute("PRAGMA table_info(models)")}
    missing = [c for c in REQUIRED_COLUMNS if c not in cols]
    if missing:
        print("models table is missing columns: %s (start the new server version first)" % ",".join(missing), file=sys.stderr)
        return 2

    rows = db.execute("SELECT id, model_name FROM models").fetchall()
    matched, unmatched = [], []
    for r in rows:
        mid = match(r["model_name"], index)
        if mid:
            matched.append((r["id"], r["model_name"], mid))
        else:
            unmatched.append(r["model_name"])

    if not args.quiet or args.dry_run:
        print("models=%d matched=%d unmatched=%d" % (len(rows), len(matched), len(unmatched)))
    if args.dry_run:
        for _id, name, mid in matched:
            print("  %-40s -> %s" % (name, mid))
        print("unmatched: %s" % ", ".join(unmatched))
        return 0

    now = int(time.time())
    updated = 0
    for _id, name, mid in matched:
        rec = meta[mid]
        sets, vals = [], []
        def put(col, val, json_list=False):
            nonlocal sets, vals
            if json_list:
                if not val:
                    return
                sets.append("%s=?" % col)
                vals.append(json.dumps(val, ensure_ascii=False, separators=(",", ":")))
            elif val:
                sets.append("%s=?" % col)
                vals.append(val)
        put("context_length", int(rec.get("ctx") or 0))
        put("max_output_tokens", int(rec.get("out") or 0))
        put("knowledge_cutoff", rec.get("knowledge") or "")
        put("release_date", rec.get("release") or "")
        put("input_modalities", rec.get("in"), json_list=True)
        put("output_modalities", rec.get("outmod"), json_list=True)
        put("capabilities", rec.get("caps"), json_list=True)
        put("cache_min_tokens", int(rec.get("cache_min") or 0))
        if not sets:
            continue
        sets.append("updated_time=?")
        vals.append(now)
        vals.append(_id)
        db.execute("UPDATE models SET %s WHERE id=?" % ",".join(sets), vals)
        updated += 1
    db.commit()
    db.close()
    if not args.quiet:
        print("updated=%d" % updated)
    return 0


if __name__ == "__main__":
    sys.exit(main())