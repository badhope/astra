#!/usr/bin/env python3
"""Restore low-cache lines that were previously delisted and mark them as warnings.

Run with --apply to write changes. A consistent SQLite backup is created first.
Low-cache lines are restored to normal public groups (not cache-first), and the
public probe file gets explicit low=true notes so the UI shows an exclamation warning.
"""
import argparse
import json
import os
import sqlite3
import time

DB = "/opt/astra/one-api.db"
BACKUP_SRC = "/opt/astra/backups/one-api.db.bak-lowwarn-20261228-152156"
OPTION_KEYS = ("ModelRatio", "ModelPrice", "CompletionRatio", "CacheRatio", "CreateCacheRatio", "billing_setting.billing_expr", "billing_setting.billing_mode")
PROBE_PATHS = [
    "/opt/astra/static/cache-probe.json",
    "/opt/astra/static/brand/cache-probe.json",
]
STATE = "/opt/astra/state/cache_low_dropped.json"
BACKUP_DIR = "/opt/astra/backups"
THRESHOLD = 0.85

# model, channel, group set, warning note
TARGETS = [
    ("claude-opus-5-5-TOG04", 142, ["claude-default", "universal-default", "internal"], "历史真实缓存 0%，低于 85% 阈值"),
    ("claude-sonnet-5-5-TOG04", 142, ["claude-default", "universal-default", "internal"], "历史真实缓存 0%，低于 85% 阈值"),
    ("codex-auto-review-TOG03", 141, ["other-default", "universal-default", "internal"], "历史实测缓存约 73.6%，低于 85% 阈值"),
    ("gpt-5.6-sol-TOG01", 139, ["gpt-default", "universal-default", "internal"], "历史实测缓存偏低（低于 85% 阈值）"),
    ("gpt-6.2-astra-TOG01", 139, ["gpt-default", "universal-default", "internal"], "历史实测缓存处于 85% 边界，曾按低缓存下架"),
    ("gpt-6.2-astra-TOG03", 141, ["gpt-default", "universal-default", "internal"], "历史实测缓存约 82.1%，低于 85% 阈值"),
    ("gpt-6.3-astra-CG2", 235, ["gpt-default", "universal-default", "internal"], "历史真实缓存 0%，低于 85% 阈值"),
    ("gpt-6.3-astra-OLG02", 167, ["gpt-default", "universal-default", "internal"], "历史真实缓存 0%，低于 85% 阈值"),
    ("gpt-6.3-astra-TOG01", 139, ["gpt-default", "universal-default", "internal"], "历史真实流量缓存约 36.5%–37.3%，低于 85% 阈值"),
    ("gpt-6.3-astra-TOG02", 140, ["gpt-default", "universal-default", "internal"], "历史探针缓存约 79.8%，低于 85% 阈值"),
    ("gpt-6.3-astra-XDG01", 162, ["gpt-default", "universal-default", "internal"], "历史实测缓存 0%，低于 85% 阈值"),
]

# Explicit historical probe values that are safe to show as probe (not real logs).
PROBE_LOW = {
    "codex-auto-review-TOG03": (0.736, 73.6, "历史探针缓存约 73.6%，低于 85% 阈值"),
    "gpt-6.2-astra-TOG03": (0.821, 82.1, "历史探针缓存约 82.1%，低于 85% 阈值"),
    "gpt-6.3-astra-TOG02": (0.798, 79.8, "历史探针缓存约 79.8%，低于 85% 阈值"),
}


def load_json(path, default):
    try:
        with open(path, encoding="utf-8") as fh:
            return json.load(fh)
    except Exception:
        return default


def write_json_atomic(path, obj):
    os.makedirs(os.path.dirname(path), exist_ok=True)
    tmp = path + ".tmp"
    with open(tmp, "w", encoding="utf-8") as fh:
        json.dump(obj, fh, ensure_ascii=False, indent=1)
    os.chmod(tmp, 0o644)
    os.replace(tmp, path)


def backup_db(stamp):
    path = os.path.join(BACKUP_DIR, "one-api.db.bak-lowwarn-" + stamp)
    src = sqlite3.connect("file:" + DB + "?mode=ro", uri=True, timeout=20)
    dst = sqlite3.connect(path)
    src.backup(dst)
    dst.close()
    src.close()
    return path


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--apply", action="store_true")
    args = ap.parse_args()
    stamp = time.strftime("%Y%m%d-%H%M%S")
    con = sqlite3.connect(DB, timeout=30)
    con.row_factory = sqlite3.Row
    con.execute("PRAGMA busy_timeout=30000")

    options = {r["key"]: r["value"] for r in con.execute("SELECT key, value FROM options")}
    mr = json.loads(options.get("ModelRatio") or "{}")
    mp = json.loads(options.get("ModelPrice") or "{}")
    model_rows = {r["model_name"] for r in con.execute("SELECT model_name FROM models WHERE deleted_at IS NULL")}
    channels = {r["id"]: dict(r) for r in con.execute("SELECT id, name, status, priority, models, model_mapping FROM channels")}
    existing_abilities = {
        (r["group"], r["model"], r["channel_id"])
        for r in con.execute('SELECT "group", model, channel_id FROM abilities WHERE enabled=1')
    }
    backup_con = sqlite3.connect("file:" + BACKUP_SRC + "?mode=ro", uri=True, timeout=20)
    backup_con.row_factory = sqlite3.Row
    backup_models = {r["model_name"]: dict(r) for r in backup_con.execute("SELECT * FROM models")}
    backup_opts = {}
    for r in backup_con.execute("SELECT key, value FROM options"):
        if r["key"] in OPTION_KEYS:
            backup_opts[r["key"]] = json.loads(r["value"] or "{}")
    backup_channels = {r["id"]: dict(r) for r in backup_con.execute("SELECT id, model_mapping FROM channels")}

    plan = []
    for model, channel_id, groups, note in TARGETS:
        ch = channels.get(channel_id)
        if not ch:
            raise SystemExit("missing channel %s for %s" % (channel_id, model))
        if ch["status"] != 1:
            raise SystemExit("channel %s is not active for %s" % (channel_id, model))
        if model not in model_rows and model not in backup_models:
            raise SystemExit("missing models row and no backup for %s" % model)
        if float((mr.get(model) or backup_opts.get("ModelRatio", {}).get(model)) or 0) <= 0 or float((mp.get(model) or backup_opts.get("ModelPrice", {}).get(model)) or 0) > 0:
            raise SystemExit("missing token pricing for %s" % model)
        mapping = {}
        try:
            mapping = json.loads(ch["model_mapping"] or "{}")
        except Exception:
            pass
        b_mapping = {}
        try:
            b_mapping = json.loads((backup_channels.get(channel_id) or {}).get("model_mapping") or "{}")
        except Exception:
            pass
        base = mapping.get(model) or b_mapping.get(model) or "gpt-6.3-astra"
        model_tokens = [x.strip() for x in (ch["models"] or "").split(",") if x.strip()]
        missing_groups = [g for g in groups if (g, model, channel_id) not in existing_abilities]
        plan.append({
            "model": model,
            "channel": channel_id,
            "groups": groups,
            "missing_groups": missing_groups,
            "add_to_channel_models": model not in model_tokens,
            "fix_mapping": model not in mapping,
            "mapping_base": base,
            "missing_model_row": model not in model_rows,
            "missing_options": [k for k in ("ModelRatio", "CompletionRatio", "CacheRatio", "CreateCacheRatio", "billing_setting.billing_expr", "billing_setting.billing_mode") if model in backup_opts.get(k, {}) and model not in json.loads(options.get(k) or "{}")],
            "note": note,
            "price_model_ratio": float((mr.get(model) or backup_opts.get("ModelRatio", {}).get(model)) or 0),
        })

    if not args.apply:
        print(json.dumps({"mode": "dry_run", "targets": plan}, ensure_ascii=False, indent=1))
        return 0

    backup = backup_db(stamp)
    print("backup:", backup)

    con.execute("BEGIN IMMEDIATE")
    restored_rows = 0
    channel_updates = 0
    metadata_rows = 0
    option_restores = 0
    # Restore missing model metadata from our pre-deletion backup first.
    for item in plan:
        model = item["model"]
        if not item["missing_model_row"]:
            continue
        row = backup_models[model]
        keys = [k for k in row.keys() if k != "id"]
        con.execute(
            "INSERT INTO models (%s) VALUES (%s)" % (
                ",".join('"%s"' % k for k in keys),
                ",".join("?" for _ in keys),
            ),
            [row[k] for k in keys],
        )
        metadata_rows += 1
    # Restore missing per-model options from backup without touching other models.
    for key in ("ModelRatio", "ModelPrice", "CompletionRatio", "CacheRatio", "CreateCacheRatio", "billing_setting.billing_expr", "billing_setting.billing_mode"):
        cur = json.loads(options.get(key) or "{}")
        src = backup_opts.get(key) or {}
        changed = False
        for item in plan:
            model = item["model"]
            if model in src and model not in cur:
                cur[model] = src[model]
                changed = True
                option_restores += 1
        if changed:
            con.execute("UPDATE options SET value=? WHERE key=?", (json.dumps(cur, ensure_ascii=False, separators=(",", ":")), key))
            options[key] = json.dumps(cur, ensure_ascii=False, separators=(",", ":"))
    for item in plan:
        model = item["model"]
        channel_id = item["channel"]
        ch = con.execute("SELECT models, model_mapping FROM channels WHERE id=?", (channel_id,)).fetchone()
        tokens = [x.strip() for x in (ch["models"] or "").split(",") if x.strip()]
        mapping = {}
        try:
            mapping = json.loads(ch["model_mapping"] or "{}")
        except Exception:
            pass
        changed_channel = False
        if model not in tokens:
            tokens.append(model)
            changed_channel = True
        if model not in mapping:
            mapping[model] = item["mapping_base"]
            changed_channel = True
        if changed_channel:
            con.execute("UPDATE channels SET models=?, model_mapping=? WHERE id=?", (",".join(tokens), json.dumps(mapping, ensure_ascii=False, separators=(",", ":")), channel_id))
            channel_updates += 1
        for group in item["groups"]:
            con.execute(
                'INSERT OR REPLACE INTO abilities ("group", model, channel_id, enabled, priority, weight, tag) '
                "VALUES (?, ?, ?, 1, 0, 0, '')",
                (group, model, channel_id),
            )
            restored_rows += 1
    con.commit()
    con.close()
    print("restored_abilities:", restored_rows, "channel_updates:", channel_updates, "metadata_rows:", metadata_rows, "option_restores:", option_restores)

    # Probe files: merge explicit low-cache entries without touching unrelated live entries.
    for path in PROBE_PATHS:
        doc = load_json(path, None)
        if doc is None:
            continue
        models = doc.get("models")
        if not isinstance(models, dict):
            models = {}
        for model, channel_id, groups, note in TARGETS:
            if model in PROBE_LOW:
                hit, pct, low_note = PROBE_LOW[model]
                models[model] = {"hit": hit, "pct": pct, "low": True, "note": low_note}
            else:
                models[model] = {"low": True, "note": note}
        doc["models"] = models
        doc["low_warning_threshold"] = THRESHOLD
        doc["updated"] = time.strftime("%Y-%m-%d %H:%M", time.localtime())
        write_json_atomic(path, doc)
        print("probe updated:", path)

    # Replace the auto-delist state with warn-only state; keep old file as an audit copy.
    if os.path.exists(STATE):
        old = load_json(STATE, None)
        if isinstance(old, dict):
            write_json_atomic(os.path.join("/opt/astra/state", "cache_low_dropped.history-" + stamp + ".json"), old)
    state = {
        "threshold": THRESHOLD,
        "mode": "warn_only",
        "updated_at": int(time.time()),
        "dropped": [],
        "restored": [{"model": m, "channel": c, "groups": g, "note": n} for m, c, g, n in TARGETS],
    }
    write_json_atomic(STATE, state)
    print("state updated:", STATE)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
