#!/usr/bin/env python3
"""Cache policy: list every model/line; never hide based on cache hit.

2026-12-28 user policy:
- The old "cache hit below 85% => don't list" threshold is abolished.
- Every configured public/free/cache-first line stays listed and callable.
- Low cache is only a visible warning; both real cache and probe cache are labeled.
- This script no longer deletes or adds abilities; it only writes an audit snapshot.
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
WARN_THRESHOLD = 0.85


def load(path, default):
    try:
        return json.load(open(path, encoding="utf-8"))
    except Exception:
        return default


def main():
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

    low = set(warn)
    for name, p in probe.items():
        if not isinstance(p, dict):
            continue
        if p.get("low") is True:
            low.add(name)
        elif p.get("hit") is not None and float(p["hit"]) < WARN_THRESHOLD:
            low.add(name)
    for name, rec in stats.items():
        if not isinstance(rec, dict):
            continue
        real = rec.get("steady_cache_hit_rate") if rec.get("steady_sample_ok") else rec.get("cache_hit_rate")
        probe_rate = rec.get("probe_cache_hit_rate")
        if rec.get("steady_sample_ok") and real is not None and float(real) < WARN_THRESHOLD:
            low.add(name)
        if probe_rate is not None and float(probe_rate) < WARN_THRESHOLD:
            low.add(name)

    rows = list(con.execute(
        'select model, channel_id, "group" as g, enabled from abilities where enabled=1'
    ))
    public = set()
    cf = set()
    for r in rows:
        if r["g"] in ("free", "internal"):
            continue
        if r["channel_id"] not in channels or channels[r["channel_id"]]["status"] != 1:
            continue
        public.add(r["model"])
        if r["g"] == "cache-first":
            cf.add(r["model"])
    low_public_kept = sorted(m for m in low if m in public)
    low_without_public = sorted(
        m for m in low
        if m not in public and float(mr.get(m) or 0) > 0 and float(mp.get(m) or 0) <= 0
    )
    paid = {m for m in public if float(mr.get(m) or 0) > 0 or float(mp.get(m) or 0) > 0}
    audit = {
        "updated": int(time.time()),
        "policy": "all_public_listed_warn_only",
        "warn_threshold": WARN_THRESHOLD,
        "listing_policy": "all models and lines remain listed; cache hit never gates listing",
        "public_paid_models": len(paid),
        "cache_first_models": len(cf & paid),
        "low_public_kept": low_public_kept,
        "low_public_kept_count": len(low_public_kept),
        "low_without_public": low_without_public,
        "cache_first_removed": 0,
        "cache_first_added": 0,
        "changes": 0,
    }
    if "--apply" in sys.argv:
        tmp = AUDIT + ".tmp"
        with open(tmp, "w", encoding="utf-8") as f:
            json.dump(audit, f, ensure_ascii=False, indent=1)
        os.replace(tmp, AUDIT)
    print(
        "policy=%s public_paid=%d cache_first=%d low_public_kept=%d low_without_public=%d changes=0"
        % (audit["policy"], len(paid), len(cf & paid), len(low_public_kept), len(low_without_public))
    )
    print("DRY_RUN" if "--apply" not in sys.argv else "AUDIT_WRITTEN (no ability changes)")
    con.close()
    return 0


if __name__ == "__main__":
    sys.exit(main())