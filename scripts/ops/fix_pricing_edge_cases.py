#!/usr/bin/env python3
"""Fix pricing edge cases discovered by upstream pricing audit.

Cases:
- Channel 155 loss aliases re-priced from actual upstream ratios.
- OpenLux OLG01/OLG02 expressions: include cache creation + 12h cache;
  fix gpt-5.6-sol-OLG01 short margin to 20%.
- Normal-mode models whose upstream expr has long-context tiers: convert to
  scaled tiered_expr and include upstream cache/write terms.
- Normal-mode models with missing cache read/write ratios: raise fields to
  upstream worst-case ratios across all branches.
- Missing upstream API hosts (CodeKey/RelayCore/hubcodex): conservative
  CreateCacheRatio floors.

Dry-run by default. --apply writes DB and guard file.
"""
import copy, json, os, re, sqlite3, subprocess, sys, time, urllib.request
from collections import defaultdict

DB = "/opt/astra/one-api.db"
BACKUP_DIR = "/opt/astra/backups"
GUARD_PATH = "/opt/astra/state/pricing_manual_guard.json"
FX = 7.3

TIER_CONVERT = [
    "grok-4.7-build-fast-DRG07",
    "grok-4.6-DRG07",
    "gpt-5.6-sol-YZG01",
    "gpt-6.3-astra-LGD",
    "gpt-6-astra-YZ",
    "gpt-6.2-astra-YZ",
    "gpt-6.2-sol-YZ",
    "gpt-6.1-sol-YZ",
    "gpt-5.6-terra-YZ",
    "gpt-6.3-astra-TOG01",
    "gpt-6.3-astra-TOG02",
]
REGEN_EXPR_MODELS = ["gpt-6.1-sol-XDG01", "gpt-6.2-astra-XDG01", "gpt-6.3-astra-XDG01"]

CH_RATIO = {
    32: 0.25, 33: 0.20,
    44: 0.08, 45: 0.06, 46: 0.10, 47: 0.13, 113: 0.13,
    77: 0.25, 79: 0.40, 80: 0.80, 81: 0.80,
    89: 0.05, 90: 0.08, 91: 0.25, 93: 0.14, 95: 0.055,
    97: 0.1513, 101: 0.07, 112: 0.07,
    139: 0.065, 140: 0.15, 141: 0.25, 142: 0.065, 143: 0.15, 144: 0.25,
    148: 0.23, 149: 0.28, 150: 0.10, 154: 0.20, 155: 0.15,
    156: 0.08, 157: 0.15, 159: 0.20, 161: 0.35, 162: 0.10,
    166: 0.03677, 167: 0.07353, 169: 0.44, 170: 0.17647,
    177: 0.30, 178: 0.50, 181: 0.60, 185: 0.60, 186: 0.50,
    235: 0.05883, 239: 0.05, 240: 0.039,
}
USD_CH = {166, 167, 169, 170, 177, 178, 185, 186, 235}
CO_KEY_CH = {44, 45, 46, 47, 113}
RELAY_CH = {32, 33, 89, 90, 91, 93, 95, 97, 101, 112}
HUB_CH = {77, 79, 80, 81}


def host_of(base):
    b = (base or "").rstrip("/")
    for suf in ("/v1/chat/completions", "/v1", "/api/paas/v4/chat/completions"):
        if b.endswith(suf):
            b = b[:-len(suf)]
    return b


def fetch_pricing(host):
    try:
        req = urllib.request.Request(host + "/api/pricing", headers={"User-Agent": "Mozilla/5.0"})
        with urllib.request.urlopen(req, timeout=12) as r:
            raw = r.read().decode("utf-8", "replace")
        if raw.lstrip().startswith("{"):
            data = json.loads(raw).get("data") or []
            return {x.get("model_name"): x for x in data if isinstance(x, dict) and x.get("model_name")}
    except Exception:
        return None
    return None


VAR_RE = re.compile(r"(?<![A-Za-z0-9_])(cr|cc1h|cc12h|cc|ai|p|c)\s*\*\s*([0-9]*\.?[0-9]+(?:[eE][-+]?[0-9]+)?)")
SCALE_RE = re.compile(r"(?<![A-Za-z0-9_])(cr|cc1h|cc12h|cc|ai|p|c)(\s*\*\s*)([0-9]*\.?[0-9]+(?:[eE][-+]?[0-9]+)?)")


def fmt(x):
    s = ("%.10f" % float(x)).rstrip("0").rstrip(".")
    return s or "0"


def tier_bodies(s):
    out = []
    i = 0
    while True:
        j = s.find("tier(", i)
        if j < 0:
            break
        k = j + 5
        depth = 1
        quote = None
        comma = None
        while k < len(s) and depth > 0:
            ch = s[k]
            if quote:
                if ch == quote and s[k - 1] != "\\":
                    quote = None
            else:
                if ch in "'\"":
                    quote = ch
                elif ch == "(":
                    depth += 1
                elif ch == ")":
                    depth -= 1
                    if depth == 0:
                        break
                elif ch == "," and depth == 1 and comma is None:
                    comma = k
            k += 1
        if comma is not None and k > comma:
            out.append(s[comma + 1:k].strip())
        i = k + 1
    return out or [s]


def parse_branches(expr):
    out = []
    for body in tier_bodies(expr or ""):
        d = {}
        for k, v in VAR_RE.findall(body):
            d[k] = max(d.get(k, 0.0), float(v))
        out.append(d)
    return out


def outer_multiplier(expr):
    m = re.search(r"\)\s*\*\s*([0-9]*\.?[0-9]+)\s*$", expr or "")
    return float(m.group(1)) if m else 1.0


def strip_outer(expr):
    m = re.search(r"\)\s*\*\s*[0-9]*\.?[0-9]+\s*$", expr or "")
    if m and "tier(" in expr:
        return expr[:m.start()] + ")" + expr[m.end():]
    return expr


def scale_expr(expr, factor):
    return SCALE_RE.sub(lambda m: m.group(1) + m.group(2) + fmt(float(m.group(3)) * factor), expr)


def max_branch_values(branches):
    out = defaultdict(float)
    for b in branches:
        for k in ("p", "c", "cr", "cc", "cc1h", "cc12h"):
            out[k] = max(out[k], float(b.get(k) or 0))
    return out


def branch_ratios(branches):
    max_cr = max_cc = 0.0
    for b in branches:
        p = float(b.get("p") or 0)
        if p <= 0:
            continue
        max_cr = max(max_cr, float(b.get("cr") or 0) / p)
        max_cc = max(max_cc, max(float(b.get("cc") or 0), float(b.get("cc1h") or 0), float(b.get("cc12h") or 0)) / p)
    return max_cr, max_cc


def upstream_branches(item, ch_mult):
    """Return scaled-to-CNY cost branches for one channel."""
    if item.get("billing_expr"):
        raw = parse_branches(item["billing_expr"])
    else:
        p0 = float(item.get("model_ratio") or 0) * 2.0
        cr = float(item.get("completion_ratio") or 0)
        cache_r = float(item.get("cache_ratio") or 0) * p0
        create_r = max(float(item.get("cache_creation_ratio") or item.get("create_cache_ratio") or 0),
                       float(item.get("cache_creation_12h_ratio") or 0)) * p0
        raw = [{"p": p0, "c": p0 * cr, "cr": cache_r, "cc": create_r}]
    out = []
    for b in raw:
        p = float(b.get("p") or 0)
        if p <= 0:
            continue
        out.append({k: float(b.get(k) or 0) * ch_mult for k in ("p", "c", "cr", "cc", "cc1h", "cc12h")})
    return out, raw


def load_guard():
    try:
        d = json.load(open(GUARD_PATH))
        return set(d if isinstance(d, list) else d.get("models") or [])
    except Exception:
        return set()


def main():
    apply = "--apply" in sys.argv
    con = sqlite3.connect(DB, timeout=120)
    con.row_factory = sqlite3.Row
    con.execute("PRAGMA busy_timeout=120000")
    opts = {r["key"]: r["value"] for r in con.execute("select key,value from options")}
    keys = ["ModelRatio", "CompletionRatio", "CacheRatio", "CreateCacheRatio",
            "billing_setting.billing_expr", "billing_setting.billing_mode"]
    opt = {k: json.loads(opts.get(k) or "{}") for k in keys}
    gr = json.loads(opts.get("GroupRatio") or "{}")
    mp = json.loads(opts.get("ModelPrice") or "{}")
    channels = {r["id"]: dict(r) for r in con.execute("select * from channels where status=1")}
    # model -> enabled public groups and channels
    abil = defaultdict(lambda: {"groups": set(), "chs": set()})
    for r in con.execute('select model, channel_id, "group" as g from abilities where enabled=1'):
        if r["g"] in ("free", "internal"):
            continue
        if r["channel_id"] not in channels:
            continue
        abil[r["model"]]["groups"].add(r["g"])
        abil[r["model"]]["chs"].add(r["channel_id"])
    # channel model mappings
    mapping = {}
    for cid, ch in channels.items():
        try:
            mapping[cid] = json.loads(ch.get("model_mapping") or "{}")
        except Exception:
            mapping[cid] = {}
    pricing_cache = {}
    def pricing_for(cid):
        h = host_of(channels[cid]["base_url"])
        if h not in pricing_cache:
            pricing_cache[h] = fetch_pricing(h)
        return pricing_cache[h]

    guard = load_guard()
    changes = []   # dict(model, ...)
    errors = []

    def gmin_for(m):
        gs = [float(gr.get(g) or 0) for g in abil[m]["groups"] if float(gr.get(g) or 0) > 0]
        return min(gs) if gs else 0.145

    def channel_cost_mult(cid):
        return CH_RATIO[cid] * (FX if cid in USD_CH else 1.0)

    # A. Tier convert normal models
    for m in TIER_CONVERT:
        if m not in abil:
            errors.append((m, "not active"))
            continue
        chs = sorted(abil[m]["chs"])
        # all are 1:1 channels
        chs = [c for c in chs if c in CH_RATIO]
        if not chs:
            errors.append((m, "no ratio"))
            continue
        worst_cid = max(chs, key=lambda c: CH_RATIO[c])
        up = pricing_for(worst_cid)
        item = (up or {}).get(mapping[worst_cid].get(m, m))
        if not item or not item.get("billing_expr"):
            errors.append((m, "no upstream expr"))
            continue
        g = gmin_for(m)
        S = CH_RATIO[worst_cid] / (0.8 * FX * g)
        expr = scale_expr(item["billing_expr"], S)
        raw_b = parse_branches(expr)
        if not raw_b or not raw_b[0].get("p"):
            errors.append((m, "parse fail"))
            continue
        p_eff = raw_b[0]["p"]
        new_mr = p_eff / 2.0
        new_cr = (raw_b[0].get("c") or 0) / p_eff if p_eff else 0
        max_cr, max_cc = branch_ratios(raw_b)
        changes.append({
            "model": m, "kind": "tier_convert",
            "billing_setting.billing_mode": "tiered_expr",
            "billing_setting.billing_expr": expr,
            "ModelRatio": round(new_mr, 9),
            "CompletionRatio": round(new_cr, 8),
            "CacheRatio": round(max_cr or float(opt["CacheRatio"].get(m) or 0.1), 8),
            "CreateCacheRatio": round(max_cc or float(opt["CreateCacheRatio"].get(m) or 1.0), 8),
            "detail": f"p_eff={p_eff:.6f} g={g:.3f} ch={worst_cid}",
        })

    # B. OpenLux OLG01/OLG02 tiered expressions: add cc/cc12h, fix short margin
    olg_models = set()
    for m, info in abil.items():
        if info["chs"] <= {166, 167, 235} and opt["billing_setting.billing_mode"].get(m) == "tiered_expr" and opt["billing_setting.billing_expr"].get(m):
            olg_models.add(m)
    for m in sorted(olg_models):
        chs = sorted(abil[m]["chs"])
        cid = chs[0]
        up = pricing_for(cid) or {}
        item = up.get(mapping[cid].get(m, m))
        if not item:
            errors.append((m, "OL item missing"))
            continue
        expr = opt["billing_setting.billing_expr"][m]
        outer = outer_multiplier(expr)
        raw = parse_branches(expr)
        if not raw or len(raw) < 2:
            errors.append((m, "OL expr parse fail"))
            continue
        short = raw[0]
        longb = raw[1]
        unit_price = float(item.get("unit_price") or float(item.get("model_ratio") or 0) * 2.0)
        cost_in_cny = unit_price * CH_RATIO[cid] * FX
        g = gmin_for(m)
        cur_sell_cny = short["p"] * outer * FX * g
        if cur_sell_cny <= 0:
            errors.append((m, "OL zero sell"))
            continue
        scale = (cost_in_cny / 0.8) / cur_sell_cny
        # keep near-1 scales stable; still rebuild expression with cc terms
        p1 = short["p"] * scale
        c1 = short["c"] * scale
        cr1 = short["cr"] * scale
        p2 = longb["p"] * scale
        c2 = longb["c"] * scale
        cr2 = longb["cr"] * scale
        cc_ratio = float(item.get("cache_creation_ratio") or 0)
        cc12_ratio = float(item.get("cache_creation_12h_ratio") or 0)
        def branch_expr(name, p, c, cr):
            terms = [f"p * {fmt(p)}", f"c * {fmt(c)}", f"cr * {fmt(cr)}"]
            if cc_ratio > 0:
                terms.append(f"cc * {fmt(p * cc_ratio)}")
            if cc12_ratio > 0:
                terms.append(f"cc12h * {fmt(p * cc12_ratio)}")
            return f"tier(\"{name}\", " + " + ".join(terms) + ")"
        new_expr = "(len <= 272000 ? " + branch_expr("short", p1, c1, cr1) + " : " + branch_expr("long", p2, c2, cr2) + f") * {fmt(outer)}"
        new_mr = p1 * outer / 2.0
        cr = float(item.get("completion_ratio") or opt["CompletionRatio"].get(m) or 5)
        cache_r = float(item.get("cache_ratio") or opt["CacheRatio"].get(m) or 0.1)
        changes.append({
            "model": m, "kind": "openlux_expr_fix",
            "billing_setting.billing_mode": "tiered_expr",
            "billing_setting.billing_expr": new_expr,
            "ModelRatio": round(new_mr, 9),
            "CompletionRatio": round(cr, 8),
            "CacheRatio": round(cache_r, 8),
            "CreateCacheRatio": round(max(cc_ratio, cc12_ratio, 1.0), 8),
            "detail": f"scale={scale:.6f} cc={cc_ratio} cc12h={cc12_ratio}",
        })

    planned_models = {c["model"] for c in changes}

    # B2. OpenLux normal-mode models: generate scaled expr with cache write + long tier
    for m, info in sorted(abil.items()):
        if m in planned_models:
            continue
        if not (info["chs"] <= {166, 167, 235}):
            continue
        if opt["billing_setting.billing_mode"].get(m) == "tiered_expr" and opt["billing_setting.billing_expr"].get(m):
            continue
        cid = sorted(info["chs"])[0]
        up = pricing_for(cid) or {}
        item = up.get(mapping[cid].get(m, m))
        if not item:
            errors.append((m, "OL normal item missing"))
            continue
        g = gmin_for(m)
        unit_price = float(item.get("unit_price") or float(item.get("model_ratio") or 0) * 2.0)
        ch_ratio = CH_RATIO[cid]
        p_eff = unit_price * ch_ratio / (0.8 * g)
        comp = float(item.get("completion_ratio") or 5)
        cache_r = float(item.get("cache_ratio") or 0.1)
        cc_r = float(item.get("cache_creation_ratio") or 0)
        cc12_r = float(item.get("cache_creation_12h_ratio") or 0)
        steps = item.get("step_ratios") or []
        def br(name, p, c, cr):
            terms = [f"p * {fmt(p)}", f"c * {fmt(c)}", f"cr * {fmt(cr)}"]
            if cc_r > 0:
                terms.append(f"cc * {fmt(p * cc_r)}")
            if cc12_r > 0:
                terms.append(f"cc12h * {fmt(p * cc12_r)}")
            return f"tier(\"{name}\", " + " + ".join(terms) + ")"
        short = br("short", p_eff, p_eff * comp, p_eff * cache_r)
        if len(steps) >= 2:
            multi = steps[1]
            thr = steps[0].get("step_size") or 272000
            step_p = float(multi.get("prompt_step_ratio") or 2.0)
            step_c = float(multi.get("completion_step_ratio") or 1.5)
            step_cr = float(multi.get("cache_step_ratio") or 2.0)
            longb = br("long", p_eff * step_p, p_eff * comp * step_c, p_eff * cache_r * step_cr)
            expr = f"(len <= {int(thr)} ? " + short + " : " + longb + ")"
        else:
            expr = short
        changes.append({
            "model": m, "kind": "openlux_normal_to_expr",
            "billing_setting.billing_mode": "tiered_expr",
            "billing_setting.billing_expr": expr,
            "ModelRatio": round(p_eff / 2.0, 9),
            "CompletionRatio": round(comp, 8),
            "CacheRatio": round(cache_r, 8),
            "CreateCacheRatio": round(max(cc_r, cc12_r, 1.0), 8),
            "detail": f"p_eff={p_eff:.6f} g={g:.3f} ch={cid}",
        })

    # C. Normal-mode low margin models
    normal_low = [
        "MiniMax-M3-DRG08", "kimi-k3.1-pro-DRG08",
    ]
    for m in normal_low:
        if m not in abil:
            errors.append((m, "missing active"))
            continue
        chs = [c for c in sorted(abil[m]["chs"]) if c in CH_RATIO]
        if not chs:
            errors.append((m, "no ratio normal_low"))
            continue
        worst_cid = max(chs, key=lambda c: channel_cost_mult(c))
        up = pricing_for(worst_cid) or {}
        item = up.get(mapping[worst_cid].get(m, m))
        if not item:
            errors.append((m, "up missing normal_low"))
            continue
        g = gmin_for(m)
        mult = channel_cost_mult(worst_cid)
        if item.get("billing_expr"):
            br = parse_branches(item["billing_expr"])
            p0 = max(float(b.get("p") or 0) for b in br)
            c0 = max(float(b.get("c") or 0) for b in br)
            p0_cost = p0 * mult
            c0_cost = c0 * mult
            cr_ratio = max((float(b.get("cr") or 0) / max(float(b.get("p") or 1), 1e-9)) for b in br)
            cc_ratio = max(max(float(b.get("cc") or 0), float(b.get("cc1h") or 0), float(b.get("cc12h") or 0)) / max(float(b.get("p") or 1), 1e-9) for b in br)
        else:
            p0 = float(item.get("model_ratio") or 0) * 2.0
            crr = float(item.get("completion_ratio") or 0)
            p0_cost = p0 * mult
            c0_cost = p0 * crr * mult
            cr_ratio = float(item.get("cache_ratio") or 0)
            cc_ratio = max(float(item.get("cache_creation_ratio") or item.get("create_cache_ratio") or 0),
                           float(item.get("cache_creation_12h_ratio") or 0))
        if p0_cost <= 0:
            errors.append((m, "zero cost normal_low"))
            continue
        target_in = p0_cost / 0.8
        target_out = c0_cost / 0.8
        new_mr = target_in / (14.6 * g)
        new_cr = target_out / target_in if target_in else float(opt["CompletionRatio"].get(m) or 1)
        changes.append({
            "model": m, "kind": "normal_low_margin",
            "ModelRatio": round(new_mr, 9),
            "CompletionRatio": round(new_cr, 8),
            "CacheRatio": round(max(cr_ratio, float(opt["CacheRatio"].get(m) or 0)), 8),
            "CreateCacheRatio": round(max(cc_ratio, float(opt["CreateCacheRatio"].get(m) or 1.0)), 8),
            "detail": f"cost_in={p0_cost:.4f} target={target_in:.4f} g={g:.3f} ch={worst_cid}",
        })

    # D. Regenerate tiered expr from upstream (xdcn gpt lines missing cc12h)
    for m in REGEN_EXPR_MODELS:
        if m not in abil:
            errors.append((m, "regen missing"))
            continue
        chs = [c for c in sorted(abil[m]["chs"]) if c in CH_RATIO]
        if not chs:
            errors.append((m, "regen no ratio"))
            continue
        worst_cid = max(chs, key=lambda c: channel_cost_mult(c))
        up = pricing_for(worst_cid) or {}
        item = up.get(mapping[worst_cid].get(m, m))
        if not item or not item.get("billing_expr"):
            errors.append((m, "regen no up expr"))
            continue
        g = gmin_for(m)
        S = CH_RATIO[worst_cid] / (0.8 * FX * g)
        expr = scale_expr(item["billing_expr"], S)
        br = parse_branches(expr)
        p_eff = br[0]["p"]
        max_cr, max_cc = branch_ratios(br)
        changes.append({
            "model": m, "kind": "expr_regenerate",
            "billing_setting.billing_mode": "tiered_expr",
            "billing_setting.billing_expr": expr,
            "ModelRatio": round(p_eff / 2.0, 9),
            "CompletionRatio": round((br[0].get("c") or 0) / p_eff, 8) if p_eff else None,
            "CacheRatio": round(max_cr, 8),
            "CreateCacheRatio": round(max_cc, 8),
            "detail": f"p_eff={p_eff:.6f} ch={worst_cid}",
        })

    # E. Generic normal-mode cache ratio / cache creation fixes from public upstream data
    planned_models = {c["model"] for c in changes}
    for m, info in sorted(abil.items()):
        if m in planned_models:
            continue
        if opt["billing_setting.billing_mode"].get(m) == "tiered_expr" and opt["billing_setting.billing_expr"].get(m):
            continue
        chs = [c for c in sorted(info["chs"]) if c in CH_RATIO]
        if not chs:
            continue
        worst_cr = 0.0
        worst_cc = 0.0
        ok = False
        for cid in chs:
            up = pricing_for(cid)
            if not up:
                continue
            it = up.get(mapping[cid].get(m, m))
            if not it:
                continue
            br, _ = upstream_branches(it, channel_cost_mult(cid))
            if not br:
                continue
            rr, rc = branch_ratios(br)
            worst_cr = max(worst_cr, rr)
            worst_cc = max(worst_cc, rc)
            ok = True
        if not ok:
            continue
        cur_cr = float(opt["CacheRatio"].get(m) or 0.1)
        cur_cc = float(opt["CreateCacheRatio"].get(m) or 1.0)
        new_vals = {}
        if worst_cr > cur_cr + 1e-4:
            new_vals["CacheRatio"] = round(worst_cr, 8)
        if worst_cc > cur_cc + 1e-4:
            new_vals["CreateCacheRatio"] = round(worst_cc, 8)
        if new_vals:
            item_ch = {
                "model": m, "kind": "cache_fields_fix",
                **new_vals,
                "detail": f"up_cr={worst_cr:.4f} up_cc={worst_cc:.4f}",
            }
            changes.append(item_ch)

    # E2. Missing-API hosts: conservative cache creation floors
    missing_host_floor_models = []
    for m, info in sorted(abil.items()):
        if opt["billing_setting.billing_mode"].get(m) == "tiered_expr" and opt["billing_setting.billing_expr"].get(m):
            continue
        chs = set(info["chs"])
        if not chs:
            continue
        if chs <= (CO_KEY_CH | RELAY_CH | HUB_CH) and float(mp.get(m) or 0) <= 0:
            # skip models already covered above
            if any(c["model"] == m for c in changes):
                continue
            cur_cc = float(opt["CreateCacheRatio"].get(m) or 1.0)
            target = 2.0 if m.lower().startswith("claude-") else 1.25
            if cur_cc < target - 1e-6:
                changes.append({
                    "model": m, "kind": "missing_host_cache_floor",
                    "CreateCacheRatio": target,
                    "detail": f"conservative floor {target}",
                })

    # Print plan
    print("PLANNED CHANGES", len(changes))
    for ch in changes:
        nice = {k: v for k, v in ch.items() if k not in ("billing_setting.billing_expr",)}
        if "billing_setting.billing_expr" in ch:
            nice["expr_preview"] = ch["billing_setting.billing_expr"][:160]
        print(" ", json.dumps(nice, ensure_ascii=False))
    if errors:
        print("ERRORS", errors)
    if not apply:
        print("DRY_RUN: no changes")
        return 0
    if errors:
        print("ABORT due to errors")
        return 1

    os.makedirs(BACKUP_DIR, exist_ok=True)
    bak = os.path.join(BACKUP_DIR, "one-api.db.bak-edge-pricing-%s" % time.strftime("%Y%m%d-%H%M%S"))
    dst = sqlite3.connect(bak)
    con.backup(dst)
    dst.close()
    print("BACKUP", bak)

    # Apply
    for ch in changes:
        m = ch["model"]
        for k in ("ModelRatio", "CompletionRatio", "CacheRatio", "CreateCacheRatio",
                  "billing_setting.billing_expr", "billing_setting.billing_mode"):
            if k in ch and ch[k] is not None:
                opt[k][m] = ch[k]
        if ch["kind"] in ("tier_convert", "openlux_expr_fix", "openlux_normal_to_expr", "normal_low_margin", "expr_regenerate"):
            guard.add(m)
    for k in keys:
        con.execute("update options set value=? where key=?",
                    (json.dumps(opt[k], ensure_ascii=False, separators=(",", ":")), k))
    con.commit()
    con.close()
    os.makedirs(os.path.dirname(GUARD_PATH), exist_ok=True)
    tmp = GUARD_PATH + ".tmp"
    with open(tmp, "w") as f:
        json.dump({"updated": int(time.time()), "models": sorted(guard)}, f, ensure_ascii=False, indent=1)
    os.replace(tmp, GUARD_PATH)
    print("APPLIED changes=%d guard=%d -> %s" % (len(changes), len(guard), GUARD_PATH))
    return 0


if __name__ == "__main__":
    sys.exit(main())