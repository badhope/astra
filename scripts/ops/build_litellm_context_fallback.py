#!/usr/bin/env python3
"""从 LiteLLM 的 model_prices_and_context_window.json 生成上下文/输出上限兜底表。

只取 max_input_tokens / max_output_tokens（不取美元价格，避免与本站 CNY 口径混用）。
同一模型名在不同 provider 下数值可能不同：按叶子模型名聚合并取出现次数最多的 (ctx, out) 组合。
"""
import argparse
import collections
import json
import os
import re


def norm(name):
    name = (name or "").lower().replace("_", "-").replace(".", "-").replace(" ", "-")
    return re.sub(r"-+", "-", name).strip("-")


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--input", required=True)
    ap.add_argument("--out", required=True)
    args = ap.parse_args()
    data = json.load(open(args.input, encoding="utf-8"))
    groups = collections.defaultdict(collections.Counter)
    for key, rec in data.items():
        if not isinstance(rec, dict):
            continue
        ctx = rec.get("max_input_tokens")
        out = rec.get("max_output_tokens")
        if not isinstance(ctx, (int, float)) or ctx <= 0:
            continue
        leaf = key.split("/")[-1]
        # 去掉 Azure/Bedrock 变体后缀（日期/版本/region 前缀由匹配端处理）
        leaf_norm = norm(leaf)
        if not leaf_norm:
            continue
        out_val = int(out) if isinstance(out, (int, float)) and out > 0 else 0
        groups[leaf_norm][(int(ctx), out_val)] += 1
    result = {}
    for leaf, counter in groups.items():
        (ctx, out), _ = counter.most_common(1)[0]
        item = {"ctx": ctx}
        if out:
            item["out"] = out
        result[leaf] = item
    with open(args.out, "w", encoding="utf-8") as fh:
        json.dump(result, fh, ensure_ascii=False, separators=(",", ":"))
    print("models=%d bytes=%d" % (len(result), os.path.getsize(args.out)))


if __name__ == "__main__":
    main()
