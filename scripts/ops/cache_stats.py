#!/usr/bin/env python3
"""Build public cache-hit statistics from billing logs + self-test probe data.

Two clearly separated series are exposed per model:
- real: external customer traffic (last 30 days, per-user first request excluded)
- probe: our own fixed-prefix / internal measurements (cache-probe.json + admin/probe logs)

No user, channel, key or revenue data is exposed; only aggregate token counts.
"""
import json
import os
import sqlite3
import time
from collections import defaultdict

DB = "/opt/astra/one-api.db"
OUT = "/opt/astra/static/cache-stats.json"
PROBE_FILES = ["/opt/astra/static/cache-probe.json", "/opt/astra/static/brand/cache-probe.json"]
WINDOW_DAYS = 30
MIN_SAMPLE_INPUT = 3_000
WARN_THRESHOLD = 0.85
INTERNAL_GROUPS = {"internal"}
NON_CHAT_KEYWORDS = ("image", "video", "embedding", "rerank", "whisper", "tts", "audio", "banana", "moderation")


def is_non_chat(model):
    m = (model or "").lower()
    return any(k in m for k in NON_CHAT_KEYWORDS)


def load_json(path, default=None):
    try:
        with open(path, encoding="utf-8") as fh:
            return json.load(fh)
    except Exception:
        return default


def bucket():
    return {
        "requests": 0,
        "cache_requests": 0,
        "input_tokens": 0,
        "cache_tokens": 0,
        "cache_write_tokens": 0,
        "output_tokens": 0,
        "steady_requests": 0,
        "steady_input_tokens": 0,
        "steady_cache_tokens": 0,
    }


def finalize(rec):
    input_tokens = rec["input_tokens"]
    if input_tokens <= 0:
        return None
    hit = min(rec["cache_tokens"], input_tokens) / input_tokens
    enough = input_tokens >= MIN_SAMPLE_INPUT
    steady_input = rec["steady_input_tokens"]
    steady_enough = steady_input >= MIN_SAMPLE_INPUT
    steady_hit = min(rec["steady_cache_tokens"], steady_input) / steady_input if steady_enough else None
    public_hit = steady_hit if steady_hit is not None else (hit if enough else None)
    return {
        **rec,
        "cache_hit_rate": round(public_hit, 4) if public_hit is not None else None,
        "sample_ok": steady_enough if steady_hit is not None else enough,
        "raw_cache_hit_rate": round(hit, 4) if enough else None,
        "raw_sample_ok": enough,
        "steady_cache_hit_rate": round(steady_hit, 4) if steady_hit is not None else None,
        "steady_sample_ok": steady_enough,
    }


def main():
    now = int(time.time())
    cutoff = now - WINDOW_DAYS * 86400
    con = sqlite3.connect(DB, timeout=20)
    con.row_factory = sqlite3.Row
    active_models = {
        r[0]
        for r in con.execute(
            'SELECT DISTINCT model FROM abilities WHERE enabled = 1 AND "group" != \'internal\''
        ).fetchall()
    }
    rows = con.execute(
        """
        SELECT model_name, "group", prompt_tokens, completion_tokens, other,
               user_id, username, token_name
        FROM logs
        WHERE created_at > ? AND type = 2
        ORDER BY id ASC
        """,
        (cutoff,),
    ).fetchall()
    con.close()

    per_model = defaultdict(bucket)
    per_probe = defaultdict(bucket)
    real_seen_cold = set()
    probe_seen_cold = set()
    overall = bucket()

    for row in rows:
        model_name = row["model_name"] or ""
        if model_name not in active_models or is_non_chat(model_name):
            continue
        group = row["group"] or ""
        uid = int(row["user_id"] or 0)
        uname = (row["username"] or "").lower()
        tname = (row["token_name"] or "").lower()
        probe_like = (
            group in INTERNAL_GROUPS
            or uid == 1
            or any(
                x in tname
                for x in (
                    "probe", "ops-", "selftest", "model test", "detect-bot", "e2e",
                    "harbor", "astra-agent", "studyflow", "bigrobot", "napcat", "playground",
                    "anchor", "cache", "bench",
                )
            )
            or any(
                x in uname
                for x in ("qa_agent_ui", "astra_guest", "napcat-webui", "benchadmin", "zz_audit_")
            )
            or uname.startswith(("ops_sb_", "harbor-pub", "e2e"))
        )
        try:
            other = json.loads(row["other"] or "{}")
        except Exception:
            other = {}
        input_tokens = int(other.get("input_tokens_total") or row["prompt_tokens"] or 0)
        cache_tokens = int(other.get("cache_tokens") or 0)
        cache_write = int(
            other.get("cache_write_tokens") or other.get("cache_creation_tokens") or 0
        )
        output_tokens = int(row["completion_tokens"] or 0)
        if input_tokens < 0 or cache_tokens < 0:
            continue
        target = per_probe[model_name] if probe_like else per_model[model_name]
        for b in (target, overall if not probe_like else None):
            if b is None:
                continue
            b["requests"] += 1
            b["cache_requests"] += 1 if cache_tokens > 0 else 0
            b["input_tokens"] += input_tokens
            b["cache_tokens"] += min(cache_tokens, input_tokens)
            b["cache_write_tokens"] += cache_write
            b["output_tokens"] += output_tokens
        # First request per user/model is a cold-start write; probe traffic separates by token name.
        if probe_like:
            cold_key = (model_name, tname or str(uid))
            if cold_key in probe_seen_cold:
                target["steady_requests"] += 1
                target["steady_input_tokens"] += input_tokens
                target["steady_cache_tokens"] += min(cache_tokens, input_tokens)
            else:
                probe_seen_cold.add(cold_key)
        else:
            cold_key = (model_name, uid)
            if cold_key in real_seen_cold:
                target["steady_requests"] += 1
                target["steady_input_tokens"] += input_tokens
                target["steady_cache_tokens"] += min(cache_tokens, input_tokens)
            else:
                real_seen_cold.add(cold_key)

    probe_payload = load_json(PROBE_FILES[0], {}) or {}
    probe_models = {k: v for k, v in (probe_payload.get("models") or {}).items() if not is_non_chat(k)}
    # Keep the pricing proxy copy in sync with any merged self-test entries.
    brand_payload = load_json(PROBE_FILES[1], {}) or {}
    if brand_payload.get("models"):
        for k, v in (brand_payload.get("models") or {}).items():
            if not is_non_chat(k):
                probe_models.setdefault(k, v)

    merged_probe = {}
    models = {}
    for name in sorted(set(probe_models) | set(per_probe) | set(per_model)):
        src_entry = probe_models.get(name)
        entry = dict(src_entry) if isinstance(src_entry, dict) else {}
        rec = finalize(per_probe.get(name) or bucket())
        real = finalize(per_model.get(name) or bucket())
        log_hit = None
        if rec and rec.get("input_tokens", 0) > 0:
            # Prefer steady hit when available, otherwise raw measured hit (even at low sample size).
            log_hit = rec.get("steady_cache_hit_rate")
            if log_hit is None:
                log_hit = (min(rec["cache_tokens"], rec["input_tokens"]) / rec["input_tokens"])
        file_hit = None
        if isinstance(src_entry, dict) and src_entry.get("hit") is not None:
            try:
                file_hit = float(src_entry["hit"])
            except Exception:
                file_hit = None
        combined_probe = file_hit if file_hit is not None else log_hit
        if file_hit is None and log_hit is not None:
            # Our self-tested internal logs fill probe entries that had no manual probe value.
            entry.update({
                "hit": round(float(log_hit), 4),
                "pct": round(float(log_hit) * 100),
                "low": float(log_hit) < WARN_THRESHOLD,
                "note": entry.get("note") or "来自网关自测日志（内部/管理员探针）",
                "source": "internal_logs",
            })
        elif log_hit is not None:
            entry["internal_hit"] = round(float(log_hit), 4)
        if entry:
            merged_probe[name] = entry

        if not (real or rec or isinstance(src_entry, dict)):
            continue
        out = {}
        if real:
            out.update(real)
        else:
            out.update({
                "requests": 0, "cache_requests": 0, "input_tokens": 0, "cache_tokens": 0,
                "cache_write_tokens": 0, "output_tokens": 0, "steady_requests": 0,
                "steady_input_tokens": 0, "steady_cache_tokens": 0,
                "cache_hit_rate": None, "sample_ok": False, "raw_cache_hit_rate": None,
                "raw_sample_ok": False, "steady_cache_hit_rate": None, "steady_sample_ok": False,
            })
        if rec:
            out.update({
                "probe_log_requests": rec["requests"],
                "probe_log_cache_requests": rec["cache_requests"],
                "probe_log_input_tokens": rec["input_tokens"],
                "probe_log_cache_tokens": rec["cache_tokens"],
                "probe_log_cache_write_tokens": rec["cache_write_tokens"],
                "probe_log_output_tokens": rec["output_tokens"],
                "probe_log_steady_requests": rec["steady_requests"],
                "probe_log_steady_input_tokens": rec["steady_input_tokens"],
                "probe_log_steady_cache_tokens": rec["steady_cache_tokens"],
                "probe_log_cache_hit_rate": rec.get("cache_hit_rate"),
                "probe_log_raw_cache_hit_rate": round(log_hit, 4) if log_hit is not None else None,
                "probe_log_steady_cache_hit_rate": rec.get("steady_cache_hit_rate"),
                "probe_log_sample_ok": rec.get("sample_ok", False),
            })
        out["probe_file_hit"] = round(file_hit, 4) if file_hit is not None else None
        out["probe_cache_hit_rate"] = round(float(combined_probe), 4) if combined_probe is not None else None
        out["probe_sample_input"] = rec["input_tokens"] if rec else None
        out["probe_sample_requests"] = rec["requests"] if rec else None
        out["probe_source"] = (
            "probe_file+internal_logs" if (file_hit is not None and log_hit is not None)
            else "probe_file" if file_hit is not None
            else "internal_logs" if log_hit is not None
            else "none"
        )
        out["probe_note"] = entry.get("note") if entry else ""
        out["probe_low"] = bool(
            (combined_probe is not None and float(combined_probe) < WARN_THRESHOLD)
            or entry.get("low") is True
        )
        models[name] = out

    # Write merged probe file (keep manual fields/notes, add internal-log measurements for missing ones).
    if merged_probe:
        merged_doc = dict(probe_payload)
        merged_doc["models"] = merged_probe
        merged_doc.setdefault("low_warning_threshold", WARN_THRESHOLD)
        merged_doc["updated_by"] = "cache_stats.py"
        for path in PROBE_FILES:
            try:
                os.makedirs(os.path.dirname(path), exist_ok=True)
                tmp = path + ".tmp"
                with open(tmp, "w", encoding="utf-8") as fh:
                    json.dump(merged_doc, fh, ensure_ascii=False, separators=(",", ":"))
                os.chmod(tmp, 0o644)
                os.replace(tmp, path)
            except Exception:
                pass

    payload = {
        "success": True,
        "updated_at": now,
        "window_days": WINDOW_DAYS,
        "min_sample_input": MIN_SAMPLE_INPUT,
        "source": "billing_logs_external_customers + internal_self_tests + cache-probe.json",
        "listing_policy": "all_models_listed_warn_only",
        "warn_threshold": WARN_THRESHOLD,
        "overall": {
            **overall,
            "cache_hit_rate": round(overall["cache_tokens"] / overall["input_tokens"], 4)
            if overall["input_tokens"] >= MIN_SAMPLE_INPUT else None,
        },
        "models": models,
    }

    os.makedirs(os.path.dirname(OUT), exist_ok=True)
    tmp = OUT + ".tmp"
    with open(tmp, "w", encoding="utf-8") as fh:
        json.dump(payload, fh, ensure_ascii=False, separators=(",", ":"))
    os.chmod(tmp, 0o644)
    os.replace(tmp, OUT)
    print(
        "cache stats:",
        len(models),
        "models,",
        "real_models=", len(per_model),
        "probe_models=", len(per_probe),
        "overall_requests=", overall["requests"],
    )


if __name__ == "__main__":
    main()
    try:
        import subprocess, sys
        subprocess.run([sys.executable, "/opt/astra/cache_prune.py"], timeout=20, check=False)
        subprocess.run([sys.executable, "/opt/astra/cache_strategy_sync.py", "--apply"], timeout=25, check=False)
    except Exception:
        pass