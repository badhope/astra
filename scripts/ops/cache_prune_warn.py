#!/usr/bin/env python3
"""Warn-only cache monitor for Astra.

The product policy is to keep every low-cache line callable and visibly warn
customers about cache-hit rates below 85%. This script never deletes abilities,
channel model mappings or probe entries; it only records current low-cache
warnings in state/cache_low_warnings.json.
"""
import json
import os
import sqlite3
import time

DB = os.environ.get("ASTRA_DB", "/opt/astra/one-api.db")
STATS = os.environ.get("ASTRA_CACHE_STATS", "/opt/astra/static/cache-stats.json")
PROBE = os.environ.get("ASTRA_CACHE_PROBE", "/opt/astra/static/cache-probe.json")
OUT = os.environ.get("ASTRA_CACHE_WARNINGS", "/opt/astra/state/cache_low_warnings.json")
THRESHOLD = 0.85
REAL_MIN_INPUT = 30_000
STEADY_MIN_REQUESTS = 2


def load_json(path, default):
    try:
        with open(path, encoding="utf-8") as fh:
            return json.load(fh)
    except Exception:
        return default


def main():
    now = int(time.time())
    con = sqlite3.connect("file:" + DB + "?mode=ro", uri=True, timeout=20)
    con.row_factory = sqlite3.Row
    mr = json.loads(con.execute("SELECT value FROM options WHERE key='ModelRatio'").fetchone()[0] or "{}")
    mp = json.loads(con.execute("SELECT value FROM options WHERE key='ModelPrice'").fetchone()[0] or "{}")
    active = set()
    for row in con.execute(
        "SELECT DISTINCT a.model FROM abilities a JOIN channels ch ON ch.id=a.channel_id "
        "WHERE a.enabled=1 AND ch.status=1 AND a.\"group\" NOT IN ('internal','free')"
    ):
        model = row[0]
        if float(mr.get(model) or 0) > 0 and float(mp.get(model) or 0) <= 0:
            active.add(model)
    con.close()

    stats = (load_json(STATS, {}) or {}).get("models") or {}
    probe = (load_json(PROBE, {}) or {}).get("models") or {}
    warnings = []
    for model in sorted(active):
        rec = stats.get(model) or {}
        real = rec.get("steady_cache_hit_rate") if rec.get("steady_sample_ok") else None
        probe_rec = probe.get(model) if isinstance(probe.get(model), dict) else {}
        probe_hit = probe_rec.get("hit")
        real_low = (
            real is not None
            and float(real) < THRESHOLD
            and int(rec.get("steady_requests") or 0) >= STEADY_MIN_REQUESTS
            and int(rec.get("steady_input_tokens") or 0) >= REAL_MIN_INPUT
        )
        probe_low = probe_rec.get("low") is True or (
            probe_hit is not None and float(probe_hit) < THRESHOLD
        )
        if not (real_low or probe_low):
            continue
        warnings.append({
            "model": model,
            "source": "real_steady" if real_low else "probe",
            "hit": round(float(real), 4) if real_low else (round(float(probe_hit), 4) if probe_hit is not None else None),
            "steady_requests": int(rec.get("steady_requests") or 0) if real_low else None,
            "steady_input_tokens": int(rec.get("steady_input_tokens") or 0) if real_low else None,
            "note": probe_rec.get("note") or "",
        })
    payload = {
        "updated_at": now,
        "threshold": THRESHOLD,
        "mode": "warn_only",
        "count": len(warnings),
        "warnings": warnings,
    }
    os.makedirs(os.path.dirname(OUT), exist_ok=True)
    tmp = OUT + ".tmp"
    with open(tmp, "w", encoding="utf-8") as fh:
        json.dump(payload, fh, ensure_ascii=False, indent=1)
    os.replace(tmp, OUT)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
