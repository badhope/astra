#!/usr/bin/env python3
"""Astra 转发/接口性能基准脚本。

模式：
- metadata（默认）：测 /api/status、/api/pricing 等 GET 接口，无需密钥。
- chat：POST /v1/chat/completions，测端到端 p50/p95、SSE 首字延迟、错误数，可选 --pid 记录服务端 RSS 增量。
- compare：同一请求分别经 Astra 与直连上游（--direct-url）发送，输出两侧 p50/p95/首字延迟对比。

用法示例：
  python3 scripts/ops/relay_benchmark.py --count 8
  python3 scripts/ops/relay_benchmark.py --mode chat --url https://astra.badhope.top/v1/chat/completions \
      --api-key sk-xxx --model gpt-4o-mini --count 5 --stream
  python3 scripts/ops/relay_benchmark.py --mode compare --url https://astra.badhope.top/v1/chat/completions \
      --direct-url https://upstream.example/v1/chat/completions --api-key sk-xxx --direct-api-key sk-yyy --model gpt-4o-mini
"""
import argparse
import json
import os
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


def summarize(samples, first_token, errors, extra=None):
    out = {
        "count": len(samples),
        "errors": errors,
        "avg_ms": round(statistics.mean(samples), 2) if samples else None,
        "p50_ms": round(pct(samples, 50), 2) if samples else None,
        "p95_ms": round(pct(samples, 95), 2) if samples else None,
        "min_ms": round(min(samples), 2) if samples else None,
        "max_ms": round(max(samples), 2) if samples else None,
        "first_token_p50_ms": round(pct(first_token, 50), 2) if first_token else None,
        "first_token_p95_ms": round(pct(first_token, 95), 2) if first_token else None,
    }
    if extra:
        out.update(extra)
    return out


def rss_kb(pid):
    if not pid:
        return None
    try:
        with open(f"/proc/{pid}/status", "r", encoding="utf-8") as f:
            for line in f:
                if line.startswith("VmRSS:"):
                    return int(line.split()[1])
    except OSError:
        return None
    return None


def bench(url, headers, count, timeout, payload=None, stream=False):
    samples, first_token, errors = [], [], 0
    data = None
    method = "GET"
    hdrs = dict(headers)
    if payload is not None:
        data = json.dumps(payload).encode("utf-8")
        method = "POST"
        hdrs["Content-Type"] = "application/json"
    for _ in range(count):
        req = urllib.request.Request(url, data=data, headers=hdrs, method=method)
        start = time.perf_counter()
        first_at, saw_data = None, False
        try:
            with urllib.request.urlopen(req, timeout=timeout) as resp:
                if resp.status >= 400:
                    errors += 1
                if stream and (resp.headers.get("Content-Type", "").startswith("text/event-stream")):
                    while True:
                        line = resp.readline()
                        if not line:
                            break
                        if first_at is None and line.startswith(b"data:") and b"[DONE]" not in line:
                            first_at = (time.perf_counter() - start) * 1000.0
                        if not line.strip():
                            continue
                else:
                    body = resp.read()
                    if body:
                        saw_data = True
        except Exception:
            errors += 1
        total = (time.perf_counter() - start) * 1000.0
        samples.append(total)
        if first_at is not None:
            first_token.append(first_at)
        elif saw_data:
            first_token.append(total)
    return summarize(samples, first_token, errors, {"url": url, "stream": stream})


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--mode", choices=["metadata", "chat", "compare"], default="metadata")
    ap.add_argument("--base", default="https://astra.badhope.top")
    ap.add_argument("--url", action="append", default=[])
    ap.add_argument("--direct-url", default="")
    ap.add_argument("--direct-api-key", default="")
    ap.add_argument("--api-key", default="")
    ap.add_argument("--model", default="gpt-4o-mini")
    ap.add_argument("--prompt", default="用一句话说明什么是提示缓存。")
    ap.add_argument("--max-tokens", type=int, default=32)
    ap.add_argument("--stream", action="store_true")
    ap.add_argument("--count", type=int, default=10)
    ap.add_argument("--timeout", type=float, default=30)
    ap.add_argument("--header", action="append", default=[], help="key:value")
    ap.add_argument("--pid", type=int, default=0, help="服务端 PID，记录运行期间 RSS 变化")
    args = ap.parse_args()
    headers = {"User-Agent": "Astra-Benchmark/2.0"}
    for item in args.header:
        if ":" in item:
            k, v = item.split(":", 1)
            headers[k.strip()] = v.strip()
    if args.api_key:
        headers["Authorization"] = "Bearer " + args.api_key

    if args.mode == "metadata":
        urls = args.url or [args.base.rstrip("/") + "/api/status", args.base.rstrip("/") + "/api/pricing"]
        rss_before = rss_kb(args.pid)
        results = [bench(u, headers, args.count, args.timeout) for u in urls]
        rss_after = rss_kb(args.pid)
        out = {"generated_at": time.strftime("%FT%T%z"), "mode": "metadata", "results": results}
        if rss_before is not None:
            out["rss_before_kb"], out["rss_after_kb"] = rss_before, rss_after
            out["rss_delta_kb"] = rss_after - rss_before
        print(json.dumps(out, ensure_ascii=False, indent=2))
        return

    payload = {
        "model": args.model,
        "messages": [{"role": "user", "content": args.prompt}],
        "max_tokens": args.max_tokens,
        "stream": bool(args.stream),
    }
    astra_url = (args.url or [args.base.rstrip("/") + "/v1/chat/completions"])[0]
    rss_before = rss_kb(args.pid)
    astra_result = bench(astra_url, headers, args.count, args.timeout, payload, args.stream)
    rss_after = rss_kb(args.pid)
    out = {"generated_at": time.strftime("%FT%T%z"), "mode": args.mode, "results": [astra_result]}
    if rss_before is not None:
        out["rss_before_kb"], out["rss_after_kb"] = rss_before, rss_after
        out["rss_delta_kb"] = rss_after - rss_before
    if args.mode == "compare":
        if not args.direct_url:
            out["error"] = "--mode compare 需要 --direct-url"
        else:
            direct_headers = {"User-Agent": "Astra-Benchmark/2.0", "Content-Type": "application/json"}
            if args.direct_api_key or args.api_key:
                direct_headers["Authorization"] = "Bearer " + (args.direct_api_key or args.api_key)
            direct_result = bench(args.direct_url, direct_headers, args.count, args.timeout, payload, args.stream)
            direct_result["side"] = "direct"
            astra_result["side"] = "astra"
            out["results"] = [astra_result, direct_result]
            if astra_result.get("p50_ms") and direct_result.get("p50_ms"):
                out["overhead_p50_ms"] = round(astra_result["p50_ms"] - direct_result["p50_ms"], 2)
            if astra_result.get("p95_ms") and direct_result.get("p95_ms"):
                out["overhead_p95_ms"] = round(astra_result["p95_ms"] - direct_result["p95_ms"], 2)
    print(json.dumps(out, ensure_ascii=False, indent=2))


if __name__ == "__main__":
    main()
