#!/usr/bin/env python3
"""从 models.dev 仓库快照生成 Astra 用的压缩模型目录 metadata JSON。

用法：
  python3 scripts/ops/build_modelsdev_metadata.py --modelsdev /path/to/models.dev --out scripts/ops/modelsdev_metadata.json

口径：
- canonical 模型目录 models/<lab>/<model>.toml：上下文/输出上限、知识截止、发布日期、模态、能力；
- provider 覆盖层 providers/<p>/models/<m>.toml：通过 base_model 指回 canonical 模型，
  合并 structured_output / cache / tools / reasoning 等能力（任一 provider 明确支持即认为模型能力支持）。
- 不采集价格（美元价与本站 CNY 官方价口径不同，不混用）。
"""
import argparse
import glob
import json
import os
import tomllib

MODALITY_ORDER = ["text", "image", "audio", "video", "file"]


def map_modalities(values):
    out = set()
    for v in values or []:
        v = str(v).lower()
        if v == "text":
            out.add("text")
        elif v.startswith("image/"):
            out.add("image")
        elif v.startswith("audio/"):
            out.add("audio")
        elif v.startswith("video/"):
            out.add("video")
        elif v == "application/pdf":
            out.add("file")
        elif v in MODALITY_ORDER:
            out.add(v)
    return [m for m in MODALITY_ORDER if m in out]


def cache_min_tokens(caps):
    """从 models.dev 的 cache 声明里取最小可缓存 token 数（explicit/implicit 取最小正值）。"""
    cache = caps.get("cache") if isinstance(caps, dict) else None
    if not isinstance(cache, dict):
        return 0
    mins = []
    for mode in cache.values():
        if isinstance(mode, dict):
            value = mode.get("min_tokens")
            if isinstance(value, (int, float)) and value > 0:
                mins.append(int(value))
    return min(mins) if mins else 0


def collect_caps(caps, in_mods, model_type):
    result = []
    if (caps.get("tools") or {}).get("supported"):
        result.append("tools")
    if (caps.get("reasoning") or {}).get("supported"):
        result.append("reasoning")
    if caps.get("structured_output"):
        result.append("structured_output")
    if caps.get("cache") not in (None, False):
        result.append("caching")
    if "image" in in_mods and model_type == "chat":
        result.append("vision")
    if model_type == "embedding":
        result.append("embeddings")
    return result


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--modelsdev", required=True, help="models.dev checkout path")
    ap.add_argument("--out", required=True)
    ap.add_argument("--no-provider-merge", action="store_true")
    args = ap.parse_args()

    meta = {}
    for path in sorted(glob.glob(os.path.join(args.modelsdev, "models", "*", "*.toml"))):
        parts = path.split(os.sep)
        lab, stem = parts[-2], parts[-1][:-5]
        try:
            with open(path, "rb") as fh:
                data = tomllib.load(fh)
        except Exception:
            continue
        model_type = data.get("type", "chat")
        modalities = data.get("modalities") or {}
        limit = data.get("limit") or {}
        in_mods = map_modalities(modalities.get("input"))
        out_mods = map_modalities(modalities.get("output"))
        record = {"name": data.get("name") or stem}
        if model_type != "chat":
            record["type"] = model_type
        if limit.get("context"):
            record["ctx"] = int(limit["context"])
        if limit.get("output"):
            record["out"] = int(limit["output"])
        if data.get("knowledge"):
            record["knowledge"] = str(data["knowledge"])
        if data.get("release_date"):
            record["release"] = str(data["release_date"])
        if in_mods:
            record["in"] = in_mods
        if out_mods:
            record["outmod"] = out_mods
        caps = collect_caps(data.get("capabilities") or {}, in_mods, model_type)
        if caps:
            record["caps"] = caps
        if data.get("open_weights") is not None:
            record["open"] = bool(data["open_weights"])
        cache_min = cache_min_tokens(data.get("capabilities") or {})
        if cache_min:
            record["cache_min"] = cache_min
        meta[f"{lab}/{stem}"] = record

    provider_merged = 0
    if not args.no_provider_merge:
        for path in glob.glob(os.path.join(args.modelsdev, "providers", "*", "models", "*.toml")):
            try:
                with open(path, "rb") as fh:
                    data = tomllib.load(fh)
            except Exception:
                continue
            base = data.get("base_model")
            if not base or base not in meta:
                continue
            record = meta[base]
            model_type = data.get("type", record.get("type", "chat"))
            in_mods = record.get("in") or []
            caps = data.get("capabilities") or {}
            merged = set(record.get("caps") or [])
            added = set(collect_caps(caps, in_mods, model_type)) - merged
            if added:
                merged |= added
                record["caps"] = [c for c in ("tools", "reasoning", "structured_output", "caching", "vision", "embeddings") if c in merged]
                provider_merged += 1
            provider_cache_min = cache_min_tokens(caps)
            if provider_cache_min and (not record.get("cache_min") or provider_cache_min < record["cache_min"]):
                record["cache_min"] = provider_cache_min

    with open(args.out, "w", encoding="utf-8") as fh:
        json.dump(meta, fh, ensure_ascii=False, separators=(",", ":"))
    total_caps = {}
    for rec in meta.values():
        for cap in rec.get("caps") or []:
            total_caps[cap] = total_caps.get(cap, 0) + 1
    cache_min_count = sum(1 for rec in meta.values() if rec.get("cache_min"))
    print("models=%d bytes=%d provider_merged=%d cache_min=%d caps=%s" % (len(meta), os.path.getsize(args.out), provider_merged, cache_min_count, total_caps))


if __name__ == "__main__":
    main()