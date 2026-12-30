#!/usr/bin/env python3
"""周期性刷新 models.dev 目录快照并同步到 one-api.db。

数据源为 https://models.dev/api.json（按 canonical_model_id 归并各 provider 条目）；
api.json 不含 cache_min_tokens，刷新时与已有快照合并保留旧的 caching / cache_min 信息。
失败不覆盖旧快照；更新成功后默认调用 sync_model_meta.py 写入元数据列。
"""
import argparse
import collections
import json
import os
import re
import subprocess
import sys
import tempfile
import time
import urllib.request

MODALITY_ORDER = ["text", "image", "audio", "video", "file"]


def norm(s):
    s = (s or "").lower().replace("_", "-").replace(".", "-").replace(" ", "-")
    return re.sub(r"-+", "-", s).strip("-")


def norm_modalities(values):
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
        elif v in ("application/pdf", "pdf"):
            out.add("file")
        elif v in MODALITY_ORDER:
            out.add(v)
    return [m for m in MODALITY_ORDER if m in out]


def load_old_snapshot(path):
    try:
        old = json.load(open(path, encoding="utf-8"))
    except Exception:
        return {}
    # 按归一化 key 建索引，兼容 models.dev 大小写/点号差异
    normalized = {}
    for key, rec in old.items():
        if not isinstance(rec, dict):
            continue
        lab, _, stem = key.partition("/")
        normalized[norm(lab + "/" + stem)] = rec
    return normalized


def build_snapshot(api, old):
    groups = collections.defaultdict(list)
    for provider in (api or {}).values():
        if not isinstance(provider, dict):
            continue
        for mid, model in (provider.get("models") or {}).items():
            if not isinstance(model, dict):
                continue
            canonical = model.get("canonical_model_id") or mid
            groups[canonical].append((mid, model))

    result = {}
    for canonical, entries in groups.items():
        lab, _, stem = canonical.partition("/")
        key = "%s/%s" % (lab.lower(), norm(stem)) if lab else norm(stem)
        names = collections.Counter()
        releases = collections.Counter()
        knowledges = collections.Counter()
        model_types = collections.Counter()
        open_weights = collections.Counter()
        limit_pairs = collections.Counter()
        modality_pairs = collections.Counter()
        caps = set()
        for mid, model in entries:
            names[model.get("name") or mid.split("/")[-1]] += 1
            if model.get("release_date"):
                releases[str(model["release_date"])] += 1
            if model.get("knowledge"):
                knowledges[str(model["knowledge"])] += 1
            if model.get("type"):
                model_types[str(model["type"])] += 1
            if model.get("open_weights") is not None:
                open_weights[bool(model.get("open_weights"))] += 1
            limit = model.get("limit") or {}
            lim_ctx, lim_out = int(limit.get("context") or 0), int(limit.get("output") or 0)
            if lim_ctx > 0:
                limit_pairs[(lim_ctx, lim_out)] += 1
            modalities = model.get("modalities") or {}
            modality_pairs[(tuple(norm_modalities(modalities.get("input"))), tuple(norm_modalities(modalities.get("output"))))] += 1
            if model.get("tool_call"):
                caps.add("tools")
            if model.get("reasoning"):
                caps.add("reasoning")
            if model.get("structured_output"):
                caps.add("structured_output")
            cost = model.get("cost") or {}
            if isinstance(cost, dict) and cost.get("cache_read"):
                caps.add("caching")
            model_type = model.get("type") or "chat"
            if model_type == "embedding":
                caps.add("embeddings")
        old_rec = old.get(norm(canonical)) or {}
        for cap in old_rec.get("caps") or []:
            # api.json 不提供 cache/explicit 细节，保留旧快照确认过的 caching
            if cap == "caching":
                caps.add(cap)
        if limit_pairs:
            (ctx, out), _ = limit_pairs.most_common(1)[0]
        else:
            ctx, out = 0, 0
        if modality_pairs:
            (in_tuple, out_tuple), _ = modality_pairs.most_common(1)[0]
        else:
            in_tuple, out_tuple = (), ()
        in_list = [m for m in MODALITY_ORDER if m in in_tuple]
        out_list = [m for m in MODALITY_ORDER if m in out_tuple]
        if "image" in in_list and (model_types.most_common(1)[0][0] if model_types else "chat") == "chat":
            caps.add("vision")
        rec = {"name": names.most_common(1)[0][0] if names else stem}
        mtype = model_types.most_common(1)[0][0] if model_types else "chat"
        if mtype != "chat":
            rec["type"] = mtype
        if ctx:
            rec["ctx"] = ctx
        if out:
            rec["out"] = out
        if knowledges:
            rec["knowledge"] = knowledges.most_common(1)[0][0]
        if releases:
            rec["release"] = releases.most_common(1)[0][0]
        if in_list:
            rec["in"] = in_list
        if out_list:
            rec["outmod"] = out_list
        if caps:
            rec["caps"] = [c for c in ("tools", "reasoning", "structured_output", "caching", "vision", "embeddings") if c in caps]
        if open_weights:
            rec["open"] = open_weights.most_common(1)[0][0]
        if old_rec.get("cache_min"):
            rec["cache_min"] = int(old_rec["cache_min"])
        result[key] = rec
    return result


def fetch_json(url, timeout=60):
    req = urllib.request.Request(url, headers={"User-Agent": "Astra-ModelsDev-Refresh/1.0"})
    with urllib.request.urlopen(req, timeout=timeout) as resp:
        return json.loads(resp.read().decode("utf-8"))


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--url", default="https://models.dev/api.json")
    ap.add_argument("--input", default="", help="本地 api.json 文件（调试用，优先于 --url）")
    ap.add_argument("--out", default=os.environ.get("ASTRA_MODELSDEV_META", "/opt/astra/modelsdev_metadata.json"))
    ap.add_argument("--sync-script", default=os.path.join(os.path.dirname(os.path.abspath(__file__)), "sync_model_meta.py"))
    ap.add_argument("--log-file", default="/opt/astra/modelsdev_refresh.log")
    ap.add_argument("--no-sync", action="store_true")
    ap.add_argument("--quiet", action="store_true")
    args = ap.parse_args()

    old = load_old_snapshot(args.out)
    try:
        if args.input:
            api = json.load(open(args.input, encoding="utf-8"))
        else:
            api = fetch_json(args.url)
        snapshot = build_snapshot(api, old)
        if len(snapshot) < 100:
            raise RuntimeError("模型数异常偏少：%d" % len(snapshot))
        added = len(set(snapshot) - set(old))
        removed = len(set(old) - set(snapshot))
        changed = sum(1 for k in set(snapshot) & set(old) if snapshot[k] != old[k])
        tmp_fd, tmp_path = tempfile.mkstemp(prefix="modelsdev-", suffix=".json", dir=os.path.dirname(args.out) or ".")
        with os.fdopen(tmp_fd, "w", encoding="utf-8") as fh:
            json.dump(snapshot, fh, ensure_ascii=False, separators=(",", ":"))
        os.replace(tmp_path, args.out)
        line = "%s refreshed models=%d bytes=%d added=%d removed=%d changed=%d" % (
            time.strftime("%FT%T%z"), len(snapshot), os.path.getsize(args.out), added, removed, changed)
        if not args.quiet:
            print(line)
        if args.log_file:
            try:
                with open(args.log_file, "a", encoding="utf-8") as fh:
                    fh.write(line + "\n")
            except OSError:
                pass
    except Exception as exc:
        # 拉取失败回退本地已有快照：不覆盖文件，仍尝试按旧快照同步
        msg = "refresh models.dev failed, keep local snapshot: %s" % exc
        print(msg, file=sys.stderr)
        if args.log_file:
            try:
                with open(args.log_file, "a", encoding="utf-8") as fh:
                    fh.write("%s %s\n" % (time.strftime("%FT%T%z"), msg))
            except OSError:
                pass
        if not os.path.exists(args.out):
            return 1

    if not args.no_sync and os.path.exists(args.sync_script):
        cmd = [sys.executable, args.sync_script]
        if args.quiet:
            cmd.append("--quiet")
        result = subprocess.run(cmd)
        if result.returncode != 0:
            print("sync_model_meta failed rc=%d" % result.returncode, file=sys.stderr)
            return result.returncode
    return 0


if __name__ == "__main__":
    sys.exit(main())
