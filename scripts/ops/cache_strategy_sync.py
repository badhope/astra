#!/usr/bin/env python3
"""Enforce cache strategy without hiding low-cache lines.

Policy (2026-12-28):
- Low-cache paid token lines stay callable in their normal public groups and are
  shown with an explicit warning in the product UI. Never delete their public
  abilities here.
- `cache-first` is a high-hit pool: remove low-cache models from `cache-first`
  only, and mirror verified >=85% high-hit paid token models into it.
- Free / per-call models are untouched (token caching N/A).
"""
import json
import os
import sqlite3
import sys
import time

DB = "/opt/astra/one-api.db"
WARN = "/opt/astra/state/cache_low_warnings.json"
STATS = "/opt/astra/static/cache-stats.json"
PROBE = "/opt/astra/static/cache-probe.json"
AUDIT = "/opt/astra/static/cache-policy-audit.json"
THRESHOLD = 0.85


def load(path, default):
    try:
        return json.load(open(path, encoding="utf-8"))
    except Exception:
        return default


def main():
    apply = "--apply" in sys.argv
    con = sqlite3.connect(DB, timeout=120)
    con.row_factory = sqlite3.Row
    con.execute("PRAGMA busy_timeout=120000")
    opts = {r["key"]: r["value"] for r in con.execute("select key,value from options")}
    mr = json.loads(opts.get("ModelRatio") or "{}")
    mp = json.loads(opts.get("ModelPrice") or "{}")
    channels = {r["id"]: dict(r) for r in con.execute("select id,status from channels")}
    warn_doc = load(WARN, {}) or {}
    warn = {w.get("model") for w in warn_doc.get("warnings", []) if isinstance(w, dict) and w.get("model")}
    stats = (load(STATS, {}) or {}).get("models") or {}
    probe = (load(PROBE, {}) or {}).get("models") or {}

    # Combine collected warnings with explicit probe low flags so a stale state
    # file cannot accidentally lose a low-cache warning.
    low = set(warn)
    for name, p in probe.items():
        if not isinstance(p, dict):
            continue
        if p.get("low") is True:
            low.add(name)
        elif p.get("hit") is not None and float(p["hit"]) < THRESHOLD:
            low.add(name)
    for name, rec in stats.items():
        if not isinstance(rec, dict) or not rec.get("steady_sample_ok"):
            continue
        hit = rec.get("steady_cache_hit_rate")
        if hit is not None and float(hit) < THRESHOLD:
            low.add(name)

    rows = list(con.execute(
        'select rowid as rid, model, channel_id, "group" as g, enabled, priority, weight, tag '
        'from abilities where enabled=1'
    ))
    by = {}
    for r in rows:
        if r["g"] in ("free", "internal") or r["channel_id"] not in channels or channels[r["channel_id"]]["status"] != 1:
            continue
        if float(mr.get(r["model"]) or 0) <= 0 or float(mp.get(r["model"]) or 0) > 0:
            continue
        by.setdefault(r["model"], []).append(r)

    # Low-cache models remain public; only their cache-first mirror is removed.
    low_cf_rows = [r for r in rows if r["model"] in low and r["g"] == "cache-first"]
    low_public_kept = sorted(m for m in low if m in by)
    low_without_public = sorted(m for m in low if m not in by and float(mr.get(m) or 0) > 0 and float(mp.get(m) or 0) <= 0)

    add_cf = []
    for m, rs in sorted(by.items()):
        if m in low:
            continue
        if any(r["g"] == "cache-first" for r in rs):
            continue
        rec = stats.get(m) or {}
        pr = probe.get(m) or {}
        hit = None
        if rec.get("steady_sample_ok") and rec.get("steady_cache_hit_rate") is not None:
            hit = float(rec["steady_cache_hit_rate"])
        elif pr.get("hit") is not None:
            hit = float(pr["hit"])
        elif rec.get("cache_hit_rate") is not None and rec.get("requests", 0) >= 3:
            hit = float(rec["cache_hit_rate"])
        if hit is not None and hit >= THRESHOLD:
            best = {}
            for r in rs:
                cid = r["channel_id"]
                key = (int(r["priority"] or 0), int(r["weight"] or 0))
                if cid not in best or key > best[cid]:
                    best[cid] = key
            for cid in sorted(best):
                add_cf.append((m, cid, int(rs[0]["priority"] or 0)))

    print("low_cache_public_kept", len(low_public_kept), low_public_kept)
    print("low_cache_without_public", len(low_without_public), low_without_public)
    print("low_cache_first_to_remove", len(low_cf_rows))
    print("high_cache_missing_cache_first", len(add_cf), add_cf)
    if not apply:
        print("DRY_RUN")
        return 0

    changed = 0
    removed_cf = 0
    for r in low_cf_rows:
        con.execute("delete from abilities where rowid=?", (r["rid"],))
        removed_cf += 1
        changed += 1
    for m, cid, prio in add_cf:
        exists = con.execute(
            'select 1 from abilities where "group"=? and model=? and channel_id=? and enabled=1 limit 1',
            ("cache-first", m, cid)).fetchone()
        if not exists:
            con.execute(
                'insert into abilities ("group", model, channel_id, enabled, priority, weight, tag) values (?,?,?,1,?,1,?)',
                ("cache-first", m, cid, max(500, prio), ""))
            changed += 1
    if changed:
        con.commit()
    con.close()
    audit = {
        "updated": int(time.time()),
        "policy": "warn_not_hide",
        "threshold": THRESHOLD,
        "low_public_kept": low_public_kept,
        "low_without_public": low_without_public,
        "low_cache_first_removed": removed_cf,
        "cache_first_added": len(add_cf),
        "changes": changed,
    }
    tmp = AUDIT + ".tmp"
    with open(tmp, "w", encoding="utf-8") as f:
        json.dump(audit, f, ensure_ascii=False, indent=1)
    os.replace(tmp, AUDIT)
    print("APPLIED changes=%d low_cf_removed=%d cache_first_added=%d" % (changed, removed_cf, len(add_cf)))
    return 0


if __name__ == "__main__":
    sys.exit(main())
