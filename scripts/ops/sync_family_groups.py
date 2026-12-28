#!/usr/bin/env python3
"""Keep every paid model represented in its family group.

New models are imported through channel groups, which may be universal groups
after the family migration. This script takes any paid ability in a source tier
(old tier, universal tier, or family tier) and mirrors it into:
  - the model family's tier group
  - the universal tier group (for old keys / compatibility)

It never publishes a free or zero-priced model into a paid group.
Runs idempotently; safe to call from refresh_catalog.py every 5 minutes.
"""
import json
import sqlite3
import sys
import time
from collections import Counter

DB = "/opt/astra/one-api.db"
OLD_TIERS = ["ultra", "saving", "economy", "standard", "default", "express"]
TIERS = set(OLD_TIERS)
TIER_RATIO = {
    "ultra": 0.035,
    "saving": 0.045,
    "economy": 0.08,
    "standard": 0.11,
    "default": 0.145,
    "express": 0.48,
}
FAMILY_KEYS = {"gpt", "claude", "gemini", "grok", "deepseek", "qwen", "glm", "kimi", "other", "image"}


def family_of(name):
    x = (name or "").lower()
    if "image" in x or "nano-banana" in x or "banana" in x:
        return "image"
    if x.startswith("gpt-"):
        return "gpt"
    if x.startswith("claude-"):
        return "claude"
    if x.startswith("gemini-"):
        return "gemini"
    if x.startswith("grok-"):
        return "grok"
    if x.startswith("deepseek-"):
        return "deepseek"
    if x.startswith("qwen") or x.startswith("qwq"):
        return "qwen"
    if x.startswith("glm-"):
        return "glm"
    if x.startswith("kimi-"):
        return "kimi"
    return "other"


def load_json(con, key, default):
    row = con.execute("select value from options where key=?", (key,)).fetchone()
    if not row or not row[0]:
        return default
    try:
        return json.loads(row[0])
    except Exception:
        return default


def is_paid(name, ratio, price, tags):
    if "免费" in (tags.get(name) or ""):
        return False
    return float(ratio.get(name) or 0) > 0 or float(price.get(name) or 0) > 0


def tier_of(group):
    if group in OLD_TIERS:
        return group
    if group.startswith("universal-") and group.split("-", 1)[1] in TIERS:
        return group.split("-", 1)[1]
    if "-" in group:
        fam, tier = group.split("-", 1)
        if fam in FAMILY_KEYS and tier in TIERS:
            return tier
    return None


def main():
    con = sqlite3.connect(DB, timeout=120)
    con.row_factory = sqlite3.Row
    con.execute("PRAGMA busy_timeout=120000")
    ratio = load_json(con, "ModelRatio", {})
    price = load_json(con, "ModelPrice", {})
    usable = load_json(con, "UserUsableGroups", {})
    allowed = set(usable.keys()) | {"internal"}
    tags = {r["model_name"]: (r["tags"] or "") for r in con.execute("select model_name, tags from models where deleted_at is null")}
    rows = list(con.execute(
        'select rowid as rid, "group" as grp, model, channel_id, enabled, priority, weight, tag '
        'from abilities where enabled=1'
    ))

    # target -> (model, channel) -> strongest source row
    desired = {}
    for r in rows:
        grp = r["grp"]
        if grp in ("free", "internal"):
            continue
        if grp not in allowed:
            continue
        tier = tier_of(grp)
        if not tier:
            continue
        name = r["model"]
        if not is_paid(name, ratio, price, tags):
            continue
        fam = family_of(name)
        for target in (f"{fam}-{tier}", f"universal-{tier}"):
            if target not in allowed:
                continue
            key = (target, name, int(r["channel_id"]))
            cand = (int(r["priority"] or 0), int(r["weight"] or 0), int(r["rid"]), r["tag"])
            if key not in desired or cand[:2] > desired[key][:2]:
                desired[key] = cand

    existing = set()
    for r in rows:
        existing.add((r["grp"], r["model"], int(r["channel_id"])))

    new_groups = Counter()
    inserted = 0
    removed_hidden = 0
    con.execute("begin")
    try:
        # Remove legacy/hidden tier rows that are not exposed in UserUsableGroups.
        for r in list(con.execute('select rowid as rid, "group" as grp from abilities')):
            if r["grp"] not in allowed:
                con.execute("delete from abilities where rowid=?", (r["rid"],))
                removed_hidden += 1
        # Make sure every target has a positive group ratio.
        group_ratio = load_json(con, "GroupRatio", {})
        changed_ratio = False
        for (target, _name, _channel) in desired:
            tier = tier_of(target)
            if tier and float(group_ratio.get(target) or 0) <= 0:
                group_ratio[target] = TIER_RATIO[tier]
                changed_ratio = True
        if changed_ratio:
            con.execute('update options set value=? where key=?', (
                json.dumps(group_ratio, ensure_ascii=False, separators=(",", ":")), "GroupRatio"))

        for (target, name, channel), cand in desired.items():
            if (target, name, channel) in existing:
                continue
            priority, weight, _rid, tag = cand
            con.execute(
                'insert into abilities ("group", model, channel_id, enabled, priority, weight, tag) '
                'values (?,?,?,?,?,?,?)',
                (target, name, channel, 1, priority, weight, tag),
            )
            inserted += 1
            new_groups[target] += 1
        con.commit()
    except Exception:
        con.rollback()
        raise

    print("family_sync inserted=%d removed_hidden=%d groups=%s" % (inserted, removed_hidden, dict(sorted(new_groups.items()))))
    return 0


if __name__ == "__main__":
    sys.exit(main())