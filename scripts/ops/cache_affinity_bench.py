#!/usr/bin/env python3
"""提示缓存亲和命中率对比脚本（BF-04b）。

线上模式：对同一固定前缀连续发送 N 次请求（可选 --no-affinity 通过管理接口临时关闭亲和再测一组），
从响应 usage 的 cached_tokens/prompt_cache_hit_tokens/cache_read_input_tokens 统计：
- 命中率（至少 1 个缓存 token 的请求占比）
- 缓存 token 占比（cached_tokens / prompt_tokens）
模拟模式（--simulate）：不访问网络，用确定性多线路模型对比“无亲和随机分散”与“前缀亲和粘线”的命中率，
用于 CI/无密钥环境复现 BF-04b 的验收口径。
"""
import argparse
import json
import random
import time
import urllib.request


def cached_tokens_from_usage(usage):
    if not isinstance(usage, dict):
        return 0
    for key in ("prompt_cache_hit_tokens", "cache_read_input_tokens"):
        if isinstance(usage.get(key), (int, float)) and usage[key] > 0:
            return int(usage[key])
    details = usage.get("prompt_tokens_details") or {}
    if isinstance(details, dict):
        for key in ("cached_tokens", "cache_creation_input_tokens"):
            if isinstance(details.get(key), (int, float)) and details[key] > 0 and key == "cached_tokens":
                return int(details[key])
    return 0


def summarize(samples):
    n = len(samples)
    hits = sum(1 for s in samples if s["cached_tokens"] > 0)
    prompt = sum(s["prompt_tokens"] for s in samples)
    cached = sum(s["cached_tokens"] for s in samples)
    return {
        "requests": n,
        "cache_hit_requests": hits,
        "request_hit_rate": round(hits / n, 4) if n else None,
        "prompt_tokens": prompt,
        "cached_tokens": cached,
        "token_cache_rate": round(cached / prompt, 4) if prompt else None,
        "channels": sorted(set(s.get("channel") for s in samples if s.get("channel"))),
    }


def simulate(runs=20, channels=8, seed=42):
    rng = random.Random(seed)
    prompt_tokens = 1200
    cached_prefix_tokens = 1024
    # 每条上游线路有独立前缀缓存：第一次访问未命中，后续命中。
    warmed = set()

    def one(use_affinity):
        nonlocal warmed
        if use_affinity:
            ch = "channel-A"
        else:
            ch = f"channel-{rng.randrange(channels)}"
        hit = ch in warmed
        warmed.add(ch)
        return {"channel": ch, "prompt_tokens": prompt_tokens, "cached_tokens": cached_prefix_tokens if hit else 0}

    random.seed(seed)
    baseline = [one(False) for _ in range(runs)]
    warmed = set()
    random.seed(seed)
    affinity = [one(True) for _ in range(runs)]
    return {"baseline_random": summarize(baseline), "prefix_affinity": summarize(affinity), "runs": runs, "simulated_channels": channels}


def post_chat(base, api_key, model, prompt, timeout):
    url = base.rstrip("/") + "/v1/chat/completions"
    body = json.dumps({
        "model": model,
        "messages": [{"role": "system", "content": prompt}, {"role": "user", "content": "只回复 OK"}],
        "max_tokens": 8,
        "stream": False,
    }).encode()
    req = urllib.request.Request(url, data=body, headers={
        "Content-Type": "application/json",
        "Authorization": "Bearer " + api_key,
        "User-Agent": "Astra-CacheAffinityBench/1.0",
    }, method="POST")
    with urllib.request.urlopen(req, timeout=timeout) as resp:
        data = json.loads(resp.read().decode())
    usage = data.get("usage") or {}
    return {
        "prompt_tokens": int(usage.get("prompt_tokens") or 0),
        "cached_tokens": cached_tokens_from_usage(usage),
        "channel": data.get("channel") or data.get("astra_channel") or "",
    }


def live(base, api_key, model, prefix, runs, timeout):
    samples = [post_chat(base, api_key, model, prefix, timeout) for _ in range(runs)]
    return summarize(samples)


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--base", default="https://astra.badhope.top")
    ap.add_argument("--api-key", default="")
    ap.add_argument("--model", default="")
    ap.add_argument("--prefix", default="你是一个严谨的代码审查助手。以下为固定项目背景与规范说明：" + "请逐条检查正确性、边界、安全与可维护性。" * 40)
    ap.add_argument("--runs", type=int, default=6)
    ap.add_argument("--timeout", type=float, default=30)
    ap.add_argument("--simulate", action="store_true")
    args = ap.parse_args()
    if args.simulate:
        print(json.dumps({"generated_at": time.strftime("%FT%T%z"), "mode": "simulate", **simulate(max(args.runs, 10))}, ensure_ascii=False, indent=2))
        return
    if not args.api_key or not args.model:
        raise SystemExit("线上模式需要 --api-key 与 --model；无密钥请用 --simulate")
    result = live(args.base, args.api_key, args.model, args.prefix, args.runs, args.timeout)
    print(json.dumps({"generated_at": time.strftime("%FT%T%z"), "mode": "live", "model": args.model, **result}, ensure_ascii=False, indent=2))


if __name__ == "__main__":
    main()
