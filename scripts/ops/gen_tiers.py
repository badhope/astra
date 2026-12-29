#!/usr/bin/env python3
"""生成模型档位表 /opt/astra/static/tiers.json

把一个模型的全部线路（真名 + 代号）聚成一个商品，线路按售价从低到高排成档位。
档位名固定档序：经济 → 标准 → 高速 → 极速 → 旗舰
"""
import sqlite3, json, urllib.request, collections, time, re, os

DB   = "/opt/astra/one-api.db"
OUT  = "/opt/astra/static/tiers.json"
CODES = "/opt/astra/model_codes.json"
API  = "http://127.0.0.1:" + open("/opt/astra/deploy/active_port").read().strip() + "/api/pricing"

ANCHORS = ["经济", "标准", "优选", "尊享", "旗舰"]

def tier_names(n):
    if n <= 0: return []
    if n <= len(ANCHORS):
        # 取锚点的对称子集：1→标准，2→经济/标准，3→经济/标准/极速 …
        presets = {
            1: ["标准"],
            2: ["经济", "标准"],
            3: ["经济", "标准", "优选"],
            4: ["经济", "标准", "优选", "尊享"],
            5: ["经济", "标准", "优选", "尊享", "旗舰"],
        }
        return presets[n]
    # 超过 5 条线路：前 5 条沿用固定锚点，其余按序号命名
    names = list(ANCHORS)
    for i in range(5, n):
        names.append(f"线路{i + 1}")
    return names

VENDOR_PREFIXES = [
    ("claude", "Anthropic"), ("gemini", "Google"), ("gemma", "Google"),
    ("gpt", "OpenAI"), ("codex", "OpenAI"), ("o1", "OpenAI"), ("o3", "OpenAI"), ("o4", "OpenAI"),
    ("grok", "xAI"), ("glm", "智谱AI"), ("qwen", "阿里云"), ("deepseek", "DeepSeek"),
    ("kimi", "月之暗面"), ("minimax", "MiniMax"), ("hunyuan", "腾讯混元"), ("hy4", "腾讯混元"),
    ("step", "阶跃星辰"), ("spark", "讯飞星火"), ("agnes", "Agnes"),
    ("nemotron", "NVIDIA"), ("nvidia", "NVIDIA"), ("u2-", "U2"), ("kilo", "Kilo AI"),
]


def infer_vendor(base):
    l = (base or "").lower()
    for prefix, vendor in VENDOR_PREFIXES:
        if l.startswith(prefix):
            return vendor
    return ""


def main():
    mj = json.load(open(CODES))
    base2name = {v: k for k, v in mj["model"].items()}
    seq = mj.get("seq", {})

    with urllib.request.urlopen(API, timeout=30) as r:
        data = json.loads(r.read().decode())["data"]

    rows = {}
    for m in data:
        name = m.get("model_name")
        if not name: continue
        rows[name] = m

    # vendor 名
    db = sqlite3.connect(DB)
    vmap = dict(db.execute("select id, name from vendors"))
    mmap = {}
    for mn, vid in db.execute("select model_name, vendor_id from models"):
        mmap[mn] = vmap.get(vid)

    def normalize_base(name):
        x = re.sub(r"-A6$", "", name.strip())
        x = re.sub(r"-(?:[A-Z]{2,4}\d{0,2})(?:G\d{2})?$", "", x)
        return x.lower()

    raw_base = {}
    for name in rows:
        if name.startswith("astra-"):
            b = name.rsplit("-c", 1)[0]
            base = base2name.get(b, name)
        else:
            base = normalize_base(name)
        raw_base[name] = base
    # 厂商前缀别名（如 stepfun-ai/step-5-preview、minimaxai/minimax-m3.1-flash）并入同名模型组
    raw_values = set(raw_base.values())
    for name, base in list(raw_base.items()):
        if "/" in base:
            tail = base.split("/", 1)[1]
            if tail in raw_values:
                raw_base[name] = tail

    groups = {}
    model_to_base = {}
    for name, m in rows.items():
        base = raw_base[name]
        model_to_base[name] = base
        groups.setdefault(base, []).append({
            "model": name,
            "ratio": float(m.get("model_ratio") or 0),
            "price": float(m.get("model_price") or 0),
            "quota_type": m.get("quota_type", 0),
            "completion_ratio": m.get("completion_ratio", 1),
        })

    out_groups = {}
    for base, items in groups.items():
        def price_key(it):
            return round(it["ratio"] if it["quota_type"] == 0 else it["price"], 4)
        items.sort(key=lambda x: (price_key(x), 0 if not x["model"].startswith("astra-") else 1))
        names = tier_names(len(items))
        tiers = []
        for nm, it in zip(names, items):
            # 对外只给档位名和模型名；ratio / price / completion_ratio 是上游进货参数，不能公开
            tiers.append({"tier": nm, "model": it["model"], "quota_type": it.get("quota_type", 0)})
        vendor = mmap.get(base, "") or next((mmap.get(it["model"]) for it in items if mmap.get(it["model"])), "") or infer_vendor(base)
        out_groups[base] = {
            "title": base,
            "vendor": vendor,
            "count": len(tiers),
            "tiers": tiers,
        }

    free_names = [n for n, it in rows.items() if "free" in (it.get("enable_groups") or [])]
    free_lines = len(free_names)
    free_models = len({model_to_base.get(n, n) for n in free_names})

    result = {
        "updated": time.strftime("%Y-%m-%d %H:%M"),
        "group_count": len(out_groups),
        "stats": {
            "models": len(out_groups),
            "lines": len(rows),
            "free_models": free_models,
            "paid_models": len(out_groups) - free_models,
            "free_lines": free_lines,
            "paid_lines": len(rows) - free_lines,
        },
        "model_to_base": model_to_base,
        "groups": out_groups,
    }
    json.dump(result, open(OUT, "w"), ensure_ascii=False, indent=1)

    dist = collections.Counter(v["count"] for v in out_groups.values())
    print(f"商品数 {len(out_groups)}（免费 {free_models}），线路 {len(rows)}（免费 {free_lines}）")
    print("档位分布:", dict(sorted(dist.items())))
    top = sorted(out_groups.items(), key=lambda x: -x[1]["count"])[:5]
    for k, v in top:
        print(f"  {k}: {v['count']} 档 -> {[t['tier'] for t in v['tiers']]}")

if __name__ == "__main__":
    main()
