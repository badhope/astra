#!/usr/bin/env python3
"""Normalize vendor/icon/tags/description for the restored low-cache lines."""
import json
import sqlite3

DB = "/opt/astra/one-api.db"
LIMITS = "/opt/astra/static/limits-data.json"
TARGETS = {
    "claude-opus-5-5-TOG04": ("Anthropic", "Anthropic", "Claude,文本"),
    "claude-sonnet-5-5-TOG04": ("Anthropic", "Anthropic", "Claude,文本"),
    "codex-auto-review-TOG03": ("OpenAI", "OpenAI", "GPT,文本,Codex"),
    "gpt-5.6-sol-TOG01": ("OpenAI", "OpenAI", "GPT,文本"),
    "gpt-6.2-astra-TOG01": ("OpenAI", "OpenAI", "GPT,文本"),
    "gpt-6.2-astra-TOG03": ("OpenAI", "OpenAI", "GPT,文本"),
    "gpt-6.3-astra-CG2": ("OpenAI", "OpenAI", "GPT,文本"),
    "gpt-6.3-astra-OLG02": ("OpenAI", "OpenAI", "GPT,文本"),
    "gpt-6.3-astra-TOG01": ("OpenAI", "OpenAI", "GPT,文本"),
    "gpt-6.3-astra-TOG02": ("OpenAI", "OpenAI", "GPT,文本"),
    "gpt-6.3-astra-XDG01": ("OpenAI", "OpenAI", "GPT,文本"),
}

rows = {r["name"]: r for r in json.load(open(LIMITS, encoding="utf-8")).get("rows", [])}
con = sqlite3.connect(DB, timeout=30)
con.execute("PRAGMA busy_timeout=30000")
vmap = {name: vid for vid, name in con.execute("select id, name from vendors")}
changed = 0
for model, (vendor, icon, tags) in TARGETS.items():
    r = rows.get(model) or {}
    if r.get("free"):
        desc = "免费模型 · 每模型每日 200 次"
    elif r.get("pc"):
        desc = "%s · 按次 ¥%.2f" % (vendor, r["pc"])
    else:
        oi = float(r.get("oin") or 0)
        oo = float(r.get("oout") or 0)
        si = float(r.get("sin") or 0)
        so = float(r.get("sout") or 0)
        pct = (" · 约官方 %.1f%%" % (si / oi * 100)) if oi > 0 and si >= 0 else ""
        desc = "%s · 官方 ¥%.2f/¥%.2f · 本站 ¥%.2f/¥%.2f%s" % (vendor, oi, oo, si, so, pct)
    con.execute(
        "update models set icon=?, vendor_id=?, tags=?, description=?, sync_official=0, updated_time=strftime('%s','now') "
        "where model_name=? and deleted_at is null",
        (icon, vmap.get(vendor, 0), tags, desc, model),
    )
    changed += con.total_changes
con.commit()
con.close()
print("updated", len(TARGETS), "targets")
