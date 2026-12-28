#!/usr/bin/env python3
"""Recompute paid token prices from verified upstream cost.

Rules:
- Verified upstream group ratio per channel is in KNOWN.
- Upstream cost base ratio = official_base_ratio (price CNY/M / 14.6) * channel group ratio.
- Target 20% margin at the lowest kept group; only keep groups where the
  default-group price stays <= 40% of official price.
- For tiered_expr models, rescale the expression's outer multiplier and update
  ModelRatio so pricing API display matches actual billing.
Dry-run by default; pass --apply to write.
"""
import sqlite3, json, re, sys
from collections import defaultdict, Counter
sys.path.insert(0, "/opt/astra")
from build_limits import load_official, official_for, FX

DB = "/opt/astra/one-api.db"
TARGET = 0.20
MAX_DISCOUNT = 0.40
GUARD_PATH = "/opt/astra/state/pricing_manual_guard.json"
KNOWN = {
    # 1:1 CNY-credit upstreams (paid in CNY, credit shown as USD): true cost
    # is official USD price * group ratio, i.e. cost ratio must be divided by FX.
    32: 0.25, 33: 0.20,
    44: 0.08, 45: 0.06, 46: 0.10, 47: 0.13, 113: 0.13,
    77: 0.25,  # hubcodex Claude only; 79/80/81 HUB GPT is priced separately
    89: 0.05, 90: 0.08, 91: 0.25, 93: 0.14, 95: 0.055,
    97: 0.15, 101: 0.07, 112: 0.07,
    139: 0.065, 140: 0.15, 141: 0.25, 142: 0.065, 143: 0.15, 144: 0.25,
    148: 0.23, 149: 0.28, 150: 0.10, 154: 0.20, 155: 0.15,
    156: 0.08, 157: 0.15, 159: 0.20, 161: 0.35, 162: 0.10,
    166: 0.03677, 167: 0.07353, 235: 0.05883, 169: 0.44, 170: 0.17647,
    177: 0.30, 178: 0.50, 181: 0.60, 185: 0.60, 186: 0.50,
    239: 0.05, 240: 0.039, 243: 0.06, 244: 0.05, 245: 0.06, 246: 0.10, 247: 0.15,
}
# OpenLux is the only active upstream whose balance is real USD (status
# usd_exchange_rate=6.69152). Its cost in CNY is official CNY * ratio.
USD_PRICED_CHANNELS = {166, 167, 169, 170, 177, 178, 185, 186, 235}


def strip_outer_parens(s):
    s = (s or "").strip()
    while s.startswith("(") and s.endswith(")"):
        depth = 0
        closes_at_end = False
        for i, ch in enumerate(s):
            if ch == "(":
                depth += 1
            elif ch == ")":
                depth -= 1
                if depth == 0:
                    closes_at_end = (i == len(s) - 1)
                    break
        if depth != 0 or not closes_at_end:
            break
        s = s[1:-1].strip()
    return s


def tier_parts(expr):
    expr = (expr or "").strip()
    m = re.search(r'p\s*\*\s*([0-9.]+)', expr)
    if not m:
        return None
    A = float(m.group(1))
    mo = re.search(r'\*\s*([0-9]{1,6}(?:\.[0-9]+)?)\s*$', expr)
    if mo:
        base = expr[:mo.start()].strip()
        while base.startswith("(") and base.endswith(")"):
            nxt = strip_outer_parens(base)
            if nxt == base:
                break
            base = nxt
        return A, float(mo.group(1)), base
    return A, 1.0, strip_outer_parens(expr)

def main():
    apply = "--apply" in sys.argv
    c = sqlite3.connect(DB, timeout=120)
    c.row_factory = sqlite3.Row
    c.execute("PRAGMA busy_timeout=120000")
    o = {r["key"]: r["value"] for r in c.execute("select key,value from options")}
    mr = json.loads(o.get("ModelRatio") or "{}")
    mp = json.loads(o.get("ModelPrice") or "{}")
    gr = json.loads(o.get("GroupRatio") or "{}")
    bm = json.loads(o.get("billing_setting.billing_mode") or "{}")
    be = json.loads(o.get("billing_setting.billing_expr") or "{}")
    official = load_official()
    try:
        _g = json.load(open(GUARD_PATH))
        guard = set(_g if isinstance(_g, list) else _g.get("models") or [])
    except Exception:
        guard = set()

    rows = list(c.execute(
        "select rowid as rid, channel_id, model, \"group\" as g from abilities "
        "where enabled=1 and \"group\" not in ('free','internal')"
    ))
    by_model = defaultdict(list)
    for r in rows:
        m = r["model"]
        if (float(mr.get(m) or 0) > 0) or (float(mp.get(m) or 0) > 0):
            by_model[m].append(r)

    plan = []
    drops = []
    errors = []
    removed_rids = []
    for m, ars in sorted(by_model.items()):
        if m in guard:
            # Manually audited against real upstream pricing/expr; see pricing_manual_guard.json.
            continue
        if float(mp.get(m) or 0) > 0:
            continue
        chs = {a["channel_id"] for a in ars}
        if any(ch not in KNOWN for ch in chs):
            # Unverified upstream cost lines are kept listed with their existing
            # price; only verified-cost channels are audited/re-priced here.
            continue
        off = official_for(m, official)
        if not off or not (off[1] or 0):
            continue
        cur, oi, oo = off
        oin = float(oi) * (1.0 if cur == "CNY" else FX)
        official_base = oin / 14.6
        # Upstream cost ratio basis:
        # - CNY official price (same currency on CNY-credit upstream): ratio
        # - USD official price on CNY-credit upstream (1 CNY = 1 USD unit): ratio / FX
        # - real USD-priced upstream (OpenLux): ratio
        ccost = max(
            KNOWN[ch] * (1.0 if (ch in USD_PRICED_CHANNELS or cur == "CNY") else 1.0 / FX)
            for ch in chs
        )
        min_disc = ccost / (1 - TARGET)
        avail = defaultdict(set)
        for a in ars:
            gv = round(float(gr.get(a["g"]) or 0), 6)
            if gv > 0:
                avail[gv].add(a["g"])
        if not avail:
            drops.append((m, "no_groups"))
            removed_rids += [a["rid"] for a in ars]
            continue
        if min_disc > MAX_DISCOUNT + 1e-9:
            drops.append((m, "min_price_discount>40%", round(min_disc * 100, 1), ccost))
            removed_rids += [a["rid"] for a in ars]
            continue
        # Price the default group (0.145x) at the 20% margin floor and drop
        # cheaper groups that would sell below cost. This keeps default prices
        # genuinely cheap while every retained group stays >=20% gross margin.
        above_default = [g for g in sorted(avail) if g >= 0.145 - 1e-9]
        g_min = min(above_default) if above_default else min(avail)
        target_base = official_base * ccost / (g_min * (1 - TARGET))
        new_expr = None
        if bm.get(m) == "tiered_expr":
            tp = tier_parts(be.get(m, ""))
            if not tp:
                errors.append((m, "expr_parse_fail"))
                continue
            A, M, base_expr = tp
            newM = 2 * target_base / A
            new_expr = "(" + base_expr + ") * " + ("%.6f" % newM).rstrip("0").rstrip(".")
            if be.get(m) == new_expr:
                new_expr = None
        keep_names = {name for gv, names in avail.items() if gv >= g_min - 1e-9 for name in names}
        drop_rids = [a["rid"] for a in ars if a["g"] not in keep_names]
        removed_rids += drop_rids
        plan.append({
            "model": m, "new_base": round(target_base, 6), "expr_new": new_expr,
            "g_min": g_min, "kept": sorted(keep_names), "drop_rids": drop_rids,
        })

    changes = [p for p in plan if abs(float(mr.get(p["model"]) or 0) - p["new_base"]) > 1e-7 or p["drop_rids"] or p["expr_new"]]
    print("models_audited", len(by_model))
    print("models_planned", len(plan), "changes", len(changes), "drops", len(drops), "errors", errors, "drop_rows", len(removed_rids))
    for p in changes[:25]:
        print("  %-28s -> %.6f g_min=%.3f keep=%d drop=%d" % (p["model"], p["new_base"], p["g_min"], len(p["kept"]), len(p["drop_rids"])))
    for d in drops[:30]:
        print("  DROP", d)
    if not apply:
        print("DRY_RUN: no changes. Re-run with --apply")
        return 0
    if errors:
        print("ABORT due to errors")
        return 1
    try:
        for p in plan:
            mr[p["model"]] = p["new_base"]
            if p["expr_new"]:
                be[p["model"]] = p["expr_new"]
        if removed_rids:
            c.executemany("delete from abilities where rowid=?", [(rid,) for rid in removed_rids])
        c.execute("update options set value=? where key='ModelRatio'",
                  (json.dumps(mr, ensure_ascii=False, separators=(",", ":")),))
        c.execute("update options set value=? where key='billing_setting.billing_expr'",
                  (json.dumps(be, ensure_ascii=False, separators=(",", ":")),))
        c.commit()
    except Exception:
        c.rollback()
        raise
    print("APPLIED at", int(__import__("time").time()), "changes", len(changes))
    return 0

if __name__ == "__main__":
    sys.exit(main())
