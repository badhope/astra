#!/usr/bin/env python3
"""Astra 转发/接口性能基准脚本。

默认测公开元数据接口（无需密钥），可用 --url 重复指定待测地址（例如带 Authorization 的
内部 /v1/chat/completions 基准由运维另行设置 --header）。输出 p50/p95/平均值/错误数 JSON。
"""
import argparse
import json
import statistics
import time
import urllib.error
import urllib.request


def pct(values, p):
    if not values:
        return None
    values = sorted(values)
    idx = min(len(values) - 1, int(round((p / 100.0) * (len(values) - 1))))
    return values[idx]


def bench(url, headers, count, timeout):
    samples, errors = [], 0
    for _ in range(count):
        req = urllib.request.Request(url, headers=headers)
        start = time.perf_counter()
        try:
            with urllib.request.urlopen(req, timeout=timeout) as resp:
                resp.read()
                if resp.status >= 400:
                    errors += 1
        except Exception:
            errors += 1
        samples.append((time.perf_counter() - start) * 1000.0)
    return {
        "url": url,
        "count": count,
        "errors": errors,
        "avg_ms": round(statistics.mean(samples), 2) if samples else None,
        "p50_ms": round(pct(samples, 50), 2) if samples else None,
        "p95_ms": round(pct(samples, 95), 2) if samples else None,
        "min_ms": round(min(samples), 2) if samples else None,
        "max_ms": round(max(samples), 2) if samples else None,
    }


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--base", default="https://astra.badhope.top")
    ap.add_argument("--url", action="append", default=[])
    ap.add_argument("--count", type=int, default=10)
    ap.add_argument("--timeout", type=float, default=20)
    ap.add_argument("--header", action="append", default=[], help="key:value")
    args = ap.parse_args()
    urls = args.url or [args.base.rstrip("/") + "/api/status", args.base.rstrip("/") + "/api/pricing"]
    headers = {"User-Agent": "Astra-Benchmark/1.0"}
    for item in args.header:
        if ":" in item:
            k, v = item.split(":", 1)
            headers[k.strip()] = v.strip()
    results = [bench(u, headers, args.count, args.timeout) for u in urls]
    print(json.dumps({"generated_at": time.strftime("%FT%T%z"), "results": results}, ensure_ascii=False, indent=2))


if __name__ == "__main__":
    main()
