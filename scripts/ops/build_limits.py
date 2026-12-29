#!/usr/bin/env python3
"""生成 /limits 价格对比页数据：/api/pricing + 官方价表 + 巡检状态 → static/limits-data.json

用法：python3 build_limits.py           # 写入 /opt/astra/static/limits-data.json
"""
import json
import os
import re
import sys
import time
import urllib.request

def _active_port():
    try:
        return open("/opt/astra/deploy/active_port").read().strip() or "3012"
    except Exception:
        return "3012"

API = os.environ.get("ASTRA_API", "http://127.0.0.1:%s/api/pricing" % _active_port())
SITEMAP = "/opt/astra/static/sitemap.xml"
STATUS = "/opt/astra/static/model_status.json"
OUT = os.environ.get("ASTRA_OUT", "/opt/astra/static/limits-data.json")
OFFICIAL_TS = os.environ.get(
    "ASTRA_OFFICIAL_TS", "/opt/na-build/web/src/features/pricing/lib/official-price.ts"
)
FX = 7.3                      # 站内美元汇率
GROUP_RATIO = 0.132
CNY_PER_RATIO = 2 * FX * GROUP_RATIO        # new-api: ratio 1 = $2 / 1M tokens

VENDOR_RULES = [
    ("claude", "Claude"), ("gpt-", "GPT"), ("gpt-image", "GPT"), ("codex", "GPT"),
    ("deepseek", "DeepSeek"), ("grok", "Grok"), ("glm", "GLM"), ("kimi", "Kimi"),
    ("qwen", "Qwen"), ("cf-", "Qwen"), ("llama", "其他"), ("intern", "其他"),
    ("spark", "其他"), ("agnes", "其他"), ("sage", "其他"), ("atria", "其他"),
    ("u2-", "其他"), ("bailu", "其他"), ("gpt-oss", "其他"),
]


def load_pricing():
    with urllib.request.urlopen(API + ("&" if "?" in API else "?") + "t=" + str(int(time.time())), timeout=20) as r:
        d = json.loads(r.read().decode())
        return d["data"], d.get("group_ratio") or {}


def _age_cn(sec):
    sec = max(0, int(sec))
    if sec < 3600:
        return "%d分钟" % max(1, sec // 60)
    if sec < 86400:
        return "%d小时" % (sec // 3600)
    return "%d天" % (sec // 86400)


def load_status():
    try:
        with open(STATUS) as f:
            return json.load(f).get("models", {})
    except Exception:
        return {}


def load_official():
    """从 fork 源码里的 OFFICIAL_PRICE_TABLE 抠出官方价（每 1M tokens）。"""
    table = {}
    if not os.path.exists(OFFICIAL_TS):
        return table
    txt = open(OFFICIAL_TS, encoding="utf-8").read()
    block = txt.split("OFFICIAL_PRICE_TABLE", 1)[-1]
    pat = re.compile(
        r"'([A-Za-z0-9._\-]+)'\s*:\s*\{\s*currency:\s*'(USD|CNY)'\s*,\s*input:\s*([0-9.]+)\s*,\s*output:\s*([0-9.]+)"
    )
    for name, cur, i, o in pat.findall(block):
        table[name] = (cur, float(i), float(o))
    return table


IMG_CALL_USD = {"gpt-image-2.5": 0.04, "gpt-image-2.6": 0.04, "grok-imagine-image-2.0": 0.04}


SRC_SUFFIXES = ("-TO", "-DR", "-WO", "-CO", "-RE", "-CH", "-XD", "-XJ", "-OL", "-BM", "-HC", "-HP", "-HQ", "-PA", "-PB", "-RC", "-RP", "-RR", "-GH", "-RG", "-RN", "-RM", "-RI", "-IN", "-AG", "-BA", "-BI", "-CL", "-SP", "-UN", "-QS", "-CK", "-HUB", "-WG", "-OM")


def _norm_key(n):
    return n.lower().replace(".", "-")


def official_for(name, official):
    """匹配官方价：原名 -> 剥来源后缀 -> 点横线归一 -> 旧档位后缀 -> 最长前缀。"""
    if name in official:
        return official[name]
    nk = _norm_key(name)
    for k, v in official.items():
        if _norm_key(k) == nk:
            return v
    base = name
    m2 = re.match(r"^(.*)-[A-Z]{2,4}G\d{2}$", name)
    if m2:
        base = m2.group(1)
    else:
        for suf in SRC_SUFFIXES:
            if base.upper().endswith(suf) and len(base) > len(suf):
                base = base[: -len(suf)]
                break
    for suf in []:
        if base.upper().endswith(suf) and len(base) > len(suf):
            base = base[: -len(suf)]
            break
    if base in official:
        return official[base]
    nb = _norm_key(base)
    for k, v in official.items():
        if _norm_key(k) == nb:
            return v
    for suf in ("-fast", "-eco", "-pro", "-max", "-1", "-2"):
        if base.endswith(suf):
            cand = base[: -len(suf)]
            if cand in official:
                return official[cand]
            for k, v in official.items():
                if _norm_key(k) == _norm_key(cand):
                    return v
    best = ""
    for k in official:
        kk = _norm_key(k)
        if (nb == kk or nb.startswith(kk + "-")) and len(kk) > len(best):
            best = kk
    if best:
        for k, v in official.items():
            if _norm_key(k) == best:
                return v
    return None


def vendor_of(name, owner, known):
    if name in known:
        return known[name]
    if owner:
        return owner
    low = name.lower()
    for prefix, v in VENDOR_RULES:
        if low.startswith(prefix):
            return v
    return "其他"


STATIC_PAGES = [
    ("/", "1.0", "daily"), ("/models", "0.9", "daily"), ("/apps", "0.8", "weekly"),
    ("/guide", "0.8", "weekly"), ("/docs", "0.8", "weekly"), ("/help", "0.7", "weekly"),
    ("/about", "0.6", "monthly"), ("/terms", "0.4", "monthly"),
    ("/privacy", "0.4", "monthly"), ("/aup", "0.4", "monthly"),
]


def write_sitemap(rows):
    """静态页 + 每个在售模型的详情页，静态清单不手改，随 pricing 自动更新。"""
    from urllib.parse import quote
    day = time.strftime("%Y-%m-%d")
    parts = ['<?xml version="1.0" encoding="UTF-8"?>',
             '<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">']
    for path, pri, freq in STATIC_PAGES:
        parts.append("  <url><loc>https://astra.badhope.top%s</loc><lastmod>%s</lastmod>"
                     "<changefreq>%s</changefreq><priority>%s</priority></url>" % (path, day, freq, pri))
    for r in rows:
        loc = "https://astra.badhope.top/models/" + quote(r["name"], safe="")
        parts.append("  <url><loc>%s</loc><lastmod>%s</lastmod><changefreq>weekly</changefreq>"
                     "<priority>0.6</priority></url>" % (loc, day))
    parts.append("</urlset>")
    tmp = SITEMAP + ".tmp"
    with open(tmp, "w", encoding="utf-8") as f:
        f.write("\n".join(parts) + "\n")
    os.replace(tmp, SITEMAP)


def main():
    pricing, group_ratio = load_pricing()
    status = load_status()
    official = load_official()

    # 复用上一份 JSON 里的厂商中文名，保持页面口径稳定
    known_vendor = {}
    try:
        old = json.load(open(OUT))
        known_vendor = {r["name"]: r["v"] for r in old.get("rows", [])}
    except Exception:
        pass

    rows = []
    for m in sorted(pricing, key=lambda x: x["model_name"].lower()):
        name = m["model_name"]
        ratio = float(m.get("model_ratio") or 0)
        comp = float(m.get("completion_ratio") or 0)
        mprice = float(m.get("model_price") or 0)
        is_free = ('free' in (m.get('enable_groups') or [])) or (ratio == 0 and mprice == 0)
        per_call = mprice > 0
        paid = [g for g in (m.get("enable_groups") or []) if g not in ("free", "internal") and not str(g).startswith("universal-") and float(group_ratio.get(g, 0) or 0) > 0]
        gm = min([float(group_ratio.get(g)) for g in paid], default=GROUP_RATIO)
        sin = round(ratio * 2 * FX * gm, 2) if ratio else 0.0
        sout = round(sin * comp, 2) if sin and comp else 0.0
        oin = oout = 0.0
        disc = None
        off = official_for(name, official)
        if off and sin > 0:
            cur, oi, oo = off
            k = 1.0 if cur == "CNY" else FX
            oin, oout = round(oi * k, 2), round(oo * k, 2)
            if oin > 0:
                disc = round(sin / oin * 100, 1)
                if disc > 150:
                    # 站内价高于官方 1.5 倍（进货成本本身高于官方价）：
                    # 仍展示官方价供对照，但不写百分比，避免出现 361% 这种数字
                    disc = None
        st = "—"
        s = status.get(name)
        if isinstance(s, dict) and isinstance(s.get("ts"), (int, float)) and s.get("ts") > 0:
            age = max(0, int(time.time() - float(s["ts"])))
            if age > 6 * 3600:
                # 巡检超过 6 小时没覆盖到：只说明“上次结果”，不再冒充当前在线
                st = "待复测（%s前）" % _age_cn(age)
            elif s.get("ok"):
                if s.get("ttft"):
                    st = "首字 %.1fs · %d 字/秒" % (s["ttft"] / 1000.0, int(s.get("tps") or 0))
                elif s.get("ms") is not None:
                    st = "在线 %.1fs" % (float(s["ms"]) / 1000.0)
                else:
                    st = "在线"
                if age >= 900:
                    st += " · %s前" % _age_cn(age)
            else:
                st = "离线"
                if s.get("ms") is not None:
                    st += " %.1fs" % (float(s["ms"]) / 1000.0)
                st += " · %s前" % _age_cn(age)
        oc = IMG_CALL_USD.get(name) if per_call else None
        if per_call:
            charge_usd = mprice * gm
            if oc:
                st = "按次 ¥%.2f（官方 ¥%.2f，%d%%） | %s" % (charge_usd * FX, oc * FX, round(charge_usd / oc * 100), st)
            else:
                st = "按次 ¥%.2f | %s" % (charge_usd * FX, st)
        rows.append({
            "name": name, "v": vendor_of(name, m.get("owner_by"), known_vendor),
            "free": is_free, "sin": sin, "sout": sout, "oin": oin, "oout": oout,
            "disc": disc, "st": st, "pc": round(mprice * FX * gm, 2) if per_call else 0,
            "craw": None, "crww": None, "ql": "", "oc": oc, 
        })

    paid = [r for r in rows if not r["free"]]
    payload = {
        "updated": time.strftime("%m月%d日 %H:%M"),
        "rows": rows,
        "paid": paid,
        "counts": {"total": len(rows), "free": len(rows) - len(paid), "paid": len(paid)},
    }
    tmp = OUT + ".tmp"
    with open(tmp, "w", encoding="utf-8") as f:
        json.dump(payload, f, ensure_ascii=False, indent=1)
    os.replace(tmp, OUT)
    write_sitemap(rows)
    print("rows=%d free=%d paid=%d official=%d updated=%s"
          % (len(rows), len(rows) - len(paid), len(paid), len(official), payload["updated"]))


if __name__ == "__main__":
    sys.exit(main())
