#!/usr/bin/env python3
"""Astra upstream discovery and top-up watch.

Read-only by default. For every enabled channel it:
1. fetches /v1/models, /api/pricing and /api/user/self when supported;
2. compares upstream model IDs with the channel's configured models/mappings;
3. estimates recent quota burn and runway from Astra logs;
4. merges the private gongyi account audit and legacy balance ledger;
5. writes a JSON snapshot and Markdown report for manual review.

It never adds channels, changes prices, or recharges accounts. Use --probe-new
for a tiny text-model smoke test of newly discovered IDs.
"""

from __future__ import annotations

import argparse
import concurrent.futures as cf
import json
import os
import re
import sqlite3
import time
import urllib.error
import urllib.request
from datetime import datetime
from pathlib import Path
from urllib.parse import urlparse

DB = "/opt/astra/one-api.db"
STATE_DIR = Path("/opt/astra/state/upstream_discovery")
REPORT_DIR = Path("/opt/astra/reports")
GONGYI_VIEW = Path("/opt/astra/state/gongyi_accounts_view.json")
BALANCE_LEDGER = Path("/opt/astra/state/upstream_balances.json")
SECRETS_DIR = Path("/opt/astra/secrets")
QUOTA_PER_USD = 500_000
FX_USD_CNY = 7.3
UA = "Astra-Upstream-Discovery/1.0"
TEXT_HINT = re.compile(r"(chat|completion|gpt|claude|gemini|deepseek|kimi|qwen|glm|grok|mini|sonnet|opus|flash|pro|lite|auto|reason|embedding)", re.I)
MEDIA_HINT = re.compile(r"(image|video|tts|speech|audio|whisper|flux|sdxl|nano-banana|agnes-image|agnes-video)", re.I)

# New API system access tokens are separate from OpenAI-style sk keys. The files
# contain only the token/uid, never printed or committed.
SYSTEM_TOKEN_FILES = {
    "t8api.com": ("token88.token", "token88.uid"),
    "newapi.dragon3api.com": ("dragon3.token", "dragon3.uid"),
    "api.openlux.ai": ("openlux.token", "openlux.uid"),
    "xdcn.top": ("xdcn.token", "xdcn.uid"),
    "yunzhouapi.com": ("yunzhou.token", "yunzhou.uid"),
    "woofapi.com": ("woof.token", "woof.uid"),
    "api.leostudio.cc": ("leostudio.token", "leostudio.uid"),
    "jiuguan.cloud": ("jiuguan.token", "jiuguan.uid"),
    "api.qs.al": ("vectorgate.token", "vectorgate.uid"),
}
CNY_HOSTS = {"yunzhouapi.com", "cli.999554.xyz", "api.fuka.win", "cca.maya.today"}


def now_ts() -> int:
    return int(time.time())


def read_secret(name: str | None) -> str:
    if not name:
        return ""
    p = SECRETS_DIR / name
    try:
        return p.read_text(encoding="utf-8").strip()
    except Exception:
        return ""


def http_json(url: str, key: str | None = None, uid: str | None = None, timeout: int = 25):
    headers = {"User-Agent": UA, "Accept": "application/json"}
    if key:
        headers["Authorization"] = "Bearer " + key.strip()
    if uid:
        headers["New-Api-User"] = str(uid)
    req = urllib.request.Request(url, headers=headers)
    try:
        with urllib.request.urlopen(req, timeout=timeout) as resp:
            raw = resp.read()
        return json.loads(raw.decode("utf-8", "replace")), None, resp.status
    except urllib.error.HTTPError as e:
        body = e.read().decode("utf-8", "replace")[:500]
        try:
            data = json.loads(body)
            msg = (data.get("error") or {}).get("message") or data.get("message") or body
        except Exception:
            msg = body
        return None, f"HTTP {e.code}: {msg[:240]}", e.code
    except Exception as e:
        return None, f"{type(e).__name__}: {str(e)[:240]}", None


def root_and_paths(base: str):
    b = (base or "").strip().rstrip("/")
    if not b.startswith(("http://", "https://")):
        return None, [], [], []
    for suffix in ("/chat/completions", "/completions", "/images/generations", "/responses",
                   "/embeddings", "/audio/speech", "/audio/transcriptions"):
        if b.endswith(suffix):
            b = b[: -len(suffix)]
            break
    parsed = urlparse(b)
    domain = f"{parsed.scheme}://{parsed.netloc}"
    path = parsed.path or "/"
    if "/v1" in path:
        prefix = path.split("/v1")[0].rstrip("/")
        api_root = domain + prefix
        version_root = api_root + "/v1"
    elif "/v4" in path:
        prefix = path.split("/v4")[0].rstrip("/")
        api_root = domain + prefix
        version_root = api_root + "/v4"
    else:
        api_root = b
        version_root = b
    model_paths = [version_root + "/models"]
    if not version_root.endswith(("/v1", "/v4")):
        model_paths.append(api_root + "/v1/models")
    pricing_paths = [api_root + "/api/pricing", domain + "/api/pricing"]
    self_paths = [api_root + "/api/user/self", domain + "/api/user/self"]
    # De-duplicate while preserving order.
    def uniq(xs):
        return list(dict.fromkeys(xs))
    return version_root, uniq(model_paths), uniq(pricing_paths), uniq(self_paths), api_root


def first_json(urls, key=None, uid=None):
    last = None
    for url in urls:
        data, err, code = http_json(url, key, uid)
        if data is not None:
            return data, None, url
        last = err
    return None, last, urls[0] if urls else None


def parse_balance(data: dict | None, channel_balance, updated: int, host: str, source: str):
    if not isinstance(data, dict):
        return None
    d = data.get("data") if isinstance(data.get("data"), dict) else data
    out = {"source": source, "raw": {}}
    for k in ("quota", "used_quota", "balance", "credit", "credits", "money", "remaining", "balance_micro_usd"):
        if k in d and d[k] is not None:
            out["raw"][k] = d[k]
    currency = "CNY" if host in CNY_HOSTS else "USD"
    if "balance_micro_usd" in d and isinstance(d["balance_micro_usd"], (int, float)):
        out["usd"] = float(d["balance_micro_usd"]) / 1_000_000
        out["currency"] = "USD"
    elif "quota" in d and isinstance(d["quota"], (int, float)):
        out["usd"] = float(d["quota"]) / QUOTA_PER_USD
        out["currency"] = "USD"
    elif "balance" in d and isinstance(d["balance"], (int, float)):
        out["cny"] = float(d["balance"]) if currency == "CNY" else None
        out["usd"] = float(d["balance"]) / FX_USD_CNY if currency == "CNY" else float(d["balance"])
        out["currency"] = currency
    elif "credit" in d and isinstance(d["credit"], (int, float)):
        out["usd"] = float(d["credit"])
        out["currency"] = "USD?"
    if channel_balance is not None:
        out["channel_balance"] = float(channel_balance)
        out["channel_balance_updated"] = updated
    return out


def model_ids(payload) -> list[str]:
    if not isinstance(payload, dict):
        return []
    data = payload.get("data")
    if not isinstance(data, list):
        return []
    ids = []
    for item in data:
        if isinstance(item, dict):
            mid = item.get("id") or item.get("model") or item.get("name")
            if mid:
                ids.append(str(mid))
    return sorted(set(ids))


def pricing_map(payload) -> dict[str, dict]:
    if not isinstance(payload, dict):
        return {}
    data = payload.get("data")
    if not isinstance(data, list):
        return {}
    out = {}
    for m in data:
        if not isinstance(m, dict):
            continue
        name = m.get("model_name") or m.get("id")
        if not name:
            continue
        out[str(name)] = {
            "model_ratio": m.get("model_ratio"),
            "completion_ratio": m.get("completion_ratio"),
            "model_price": m.get("model_price"),
            "quota_type": m.get("quota_type"),
            "enable_groups": m.get("enable_groups"),
            "tags": m.get("tags"),
        }
    return out


def probe_one(root: str, key: str, model: str, timeout: int = 20) -> dict:
    body = json.dumps({
        "model": model,
        "messages": [{"role": "user", "content": "只回复 OK"}],
        "max_tokens": 8,
        "stream": False,
    }).encode()
    base = root.rstrip("/")
    endpoint = base + ("/chat/completions" if base.endswith(("/v1", "/v4")) else "/v1/chat/completions")
    req = urllib.request.Request(
        endpoint,
        data=body,
        headers={
            "Content-Type": "application/json",
            "Authorization": "Bearer " + (key or "").strip(),
            "User-Agent": UA,
        },
        method="POST",
    )
    try:
        with urllib.request.urlopen(req, timeout=timeout) as r:
            r.read(200)
        return {"model": model, "ok": True}
    except urllib.error.HTTPError as e:
        msg = e.read().decode("utf-8", "replace")[:180]
        return {"model": model, "ok": False, "http": e.code, "error": msg}
    except Exception as e:
        return {"model": model, "ok": False, "error": f"{type(e).__name__}: {e}"}


def burn_map(con: sqlite3.Connection, days: int) -> dict[int, dict]:
    cut = now_ts() - days * 86400
    rows = con.execute(
        """
        select channel_id,
               count(*) as requests,
               sum(quota) as quota,
               sum(case when "group" not like 'internal%' and token_name not like '%probe%'
                        and token_name not like '%ops%' and token_name not like '%harbor%'
                        and token_name not like '%studyflow%' and token_name not like '%bigrobot%'
                   then quota else 0 end) as external_quota,
               sum(case when "group" not like 'internal%' then 1 else 0 end) as external_requests
        from logs
        where created_at > ? and type = 2 and channel_id is not null
        group by channel_id
        """,
        (cut,),
    ).fetchall()
    out = {}
    for r in rows:
        cid = r["channel_id"]
        quota = float(r["quota"] or 0)
        ext = float(r["external_quota"] or 0)
        out[cid] = {
            "requests": r["requests"],
            "quota": quota,
            "usd": quota / QUOTA_PER_USD,
            "daily_usd": quota / QUOTA_PER_USD / days,
            "external_requests": r["external_requests"],
            "external_usd": ext / QUOTA_PER_USD,
            "external_daily_usd": ext / QUOTA_PER_USD / days,
        }
    return out


def load_vault_tokens() -> dict[str, dict]:
    p = SECRETS_DIR / "gongyi_accounts.json"
    out = {}
    if not p.exists():
        return out
    try:
        d = json.loads(p.read_text(encoding="utf-8"))
        for url, entry in d.items():
            if not isinstance(entry, dict):
                continue
            host = (entry.get("host") or urlparse(url).netloc or "").lower()
            token = entry.get("access_token") or entry.get("auth_token") or ""
            uid = str(entry.get("user_id") or "")
            if host and token:
                out[host] = {"token": token, "uid": uid}
    except Exception:
        pass
    return out


def load_external_balances() -> tuple[dict[str, dict], dict[str, dict]]:
    gongyi = {}
    if GONGYI_VIEW.exists():
        try:
            d = json.loads(GONGYI_VIEW.read_text(encoding="utf-8"))
            for a in d.get("accounts", []):
                host = (a.get("host") or "").lower()
                if host:
                    gongyi[host] = {
                        "source": "gongyi_accounts_sync",
                        "usd": a.get("balance_usd"),
                        "cny": a.get("balance_cny"),
                        "points": a.get("points"),
                        "live_ok": a.get("live_ok"),
                        "live_error": a.get("live_error"),
                        "bucket": a.get("bucket"),
                        "as_of": d.get("generated_at"),
                    }
        except Exception:
            pass
    ledger = {}
    if BALANCE_LEDGER.exists():
        try:
            d = json.loads(BALANCE_LEDGER.read_text(encoding="utf-8"))
            for name, v in d.items():
                if not isinstance(v, dict):
                    continue
                host = (v.get("host") or "").lower()
                if host:
                    ledger[host] = {
                        "source": "upstream_balances.json",
                        "usd": v.get("balance") if v.get("currency") == "USD" else None,
                        "cny": v.get("balance") if v.get("currency") == "CNY" else None,
                        "currency": v.get("currency"),
                        "as_of": v.get("as_of"),
                        "note": v.get("source"),
                    }
        except Exception:
            pass
    return gongyi, ledger


def classify_new(mid: str) -> str:
    if MEDIA_HINT.search(mid):
        return "media"
    if TEXT_HINT.search(mid):
        return "text"
    return "unknown"


def discover_channel(ch: sqlite3.Row, burn: dict, probe_new: bool, external: tuple[dict, dict]) -> dict:
    cid = ch["id"]
    root, model_paths, pricing_paths, self_paths, api_root = root_and_paths(ch["base_url"] or "")
    host = urlparse(ch["base_url"] or "").netloc.lower()
    gongyi, ledger = external
    vault_tokens = load_vault_tokens()
    result = {
        "id": cid,
        "name": ch["name"],
        "status": ch["status"],
        "base_url": ch["base_url"],
        "root": root,
        "host": host,
        "configured_models": [x.strip() for x in (ch["models"] or "").split(",") if x.strip()],
        "model_mapping": {},
        "upstream_models": [],
        "new_models": [],
        "pricing": {},
        "balance": None,
        "external_balance": gongyi.get(host) or ledger.get(host),
        "errors": [],
        "burn_7d": burn.get(cid),
    }
    try:
        result["model_mapping"] = json.loads(ch["model_mapping"] or "{}")
    except Exception:
        result["errors"].append("invalid model_mapping")

    if not root:
        result["errors"].append("no_http_base_url")
        return result

    token_file, uid_file = SYSTEM_TOKEN_FILES.get(host, ("", ""))
    sys_token = read_secret(token_file)
    uid = read_secret(uid_file)
    vault = vault_tokens.get(host) or {}
    auth_candidates = []
    if sys_token:
        auth_candidates.append((sys_token, uid, "system_token"))
    if vault.get("token"):
        auth_candidates.append((vault["token"], vault.get("uid") or uid, "vault_token"))
    auth_candidates.append((ch["key"], None, "api_key"))

    def first_auth(paths):
        last_err = None
        for token, auth_uid, source in auth_candidates:
            payload, err, used = first_json(paths, token, auth_uid)
            if payload is not None:
                return payload, None, source, used
            last_err = err
        return None, last_err, "", None

    models_payload, err, _, _ = first_auth(model_paths)
    if err:
        result["errors"].append(f"models: {err}")
    else:
        result["upstream_models"] = model_ids(models_payload)

    pricing_payload, perr, pricing_source, _ = first_auth(pricing_paths)
    if perr:
        result["errors"].append(f"pricing: {perr}")
    else:
        result["pricing"] = pricing_map(pricing_payload)
        result["pricing_source"] = pricing_source

    balance_paths = list(self_paths)
    if host == "api.qs.al":
        balance_paths = [api_root + "/api/user/balance"] + self_paths
    self_payload, serr, balance_source, _ = first_auth(balance_paths)
    if serr:
        result["errors"].append(f"balance: {serr}")
    else:
        result["balance"] = parse_balance(self_payload, ch["balance"], ch["balance_updated_time"], host, balance_source or "live_api")

    configured = set(result["configured_models"])
    mapped_upstream = {str(v) for v in result["model_mapping"].values() if v}
    for mid in result["upstream_models"]:
        if mid in configured or mid in mapped_upstream:
            continue
        item = {
            "model": mid,
            "kind": classify_new(mid),
            "pricing": result["pricing"].get(mid),
        }
        if probe_new and item["kind"] == "text":
            item["probe"] = probe_one(root, ch["key"], mid)
        result["new_models"].append(item)

    bal = result["balance"] or {}
    ext = result["external_balance"] or {}
    usd = bal.get("usd")
    if usd is None and ext.get("usd") is not None:
        usd = float(ext["usd"])
        bal = {"usd": usd, "currency": "USD", "source": ext.get("source"), "as_of": ext.get("as_of")}
    elif usd is None and ext.get("cny") is not None:
        usd = float(ext["cny"]) / FX_USD_CNY
        bal = {"cny": ext["cny"], "usd": usd, "currency": "CNY", "source": ext.get("source"), "as_of": ext.get("as_of")}
    result["balance"] = bal or None

    daily = (result["burn_7d"] or {}).get("daily_usd")
    ext_daily = (result["burn_7d"] or {}).get("external_daily_usd")
    runway = None
    if usd is not None and daily and daily > 0:
        runway = usd / daily
    elif usd is not None and ext_daily and ext_daily > 0:
        runway = usd / ext_daily
    result["runway_days"] = round(runway, 1) if runway is not None else None

    flags = []
    if usd is not None:
        if usd < 1 or (runway is not None and runway < 3):
            flags.append("critical")
        elif usd < 3 or (runway is not None and runway < 14):
            flags.append("warning")
    daily_burn = (result["burn_7d"] or {}).get("daily_usd") or 0
    if daily_burn > 0.05 and any(("insufficient" in e.lower() or "余额" in e or "quota" in e.lower() or "402" in e) for e in result["errors"]):
        flags.append("balance_error")
    if not bal and result["burn_7d"] and result["burn_7d"].get("daily_usd", 0) > 0.2:
        flags.append("balance_unknown_paid_traffic")
    result["topup_flags"] = flags
    return result


def markdown_report(data: dict) -> str:
    lines = [
        f"# Astra 上游发现与充值巡检 {data['generated_at']}",
        "",
        f"- 启用渠道：{data['active_channels']}；成功拉取模型：{data['channels_with_models']}；新模型候选：{data['new_model_count']}",
        f"- 需关注：{len(data['topup'])}；紧急：{sum(1 for x in data['topup'] if 'critical' in x['topup_flags'])}；待确认余额：{sum(1 for x in data['topup'] if 'balance_unknown_paid_traffic' in x['topup_flags'])}",
        "",
        "## 充值/补货清单",
        "",
        "| 渠道 | 余额 | 近7天消耗 | 估算可用 | 标记 | 说明 |",
        "|---|---:|---:|---:|---|---|",
    ]
    for x in data["topup"]:
        bal = x.get("balance") or {}
        usd = bal.get("usd")
        bal_s = f"${usd:.2f}" if usd is not None else "未知"
        if bal.get("cny") is not None:
            bal_s += f" / ¥{bal['cny']:.2f}"
        burn = x.get("burn_7d") or {}
        burn_s = f"${burn.get('usd', 0):.2f}" if burn else "-"
        runway = f"{x.get('runway_days')}d" if x.get("runway_days") is not None else "-"
        note = "; ".join(x.get("errors", [])[:2]) or (bal.get("source") or "余额可读")
        lines.append(f"| {x['id']} {x['name']} | {bal_s} | {burn_s} | {runway} | {','.join(x['topup_flags'])} | {note[:140]} |")

    lines += ["", "## 新增模型候选（按渠道汇总，完整 JSON 见快照）", "", "| 渠道 | 新增数 | 文本 | 媒体 | 有价目 | 优先评估 |", "|---|---:|---:|---:|---:|---|"]
    for x in sorted(data["channels"], key=lambda y: -len(y.get("new_models", []))):
        ms = x.get("new_models", [])
        if not ms:
            continue
        text = sum(1 for m in ms if m["kind"] == "text")
        media = sum(1 for m in ms if m["kind"] == "media")
        priced = sum(1 for m in ms if m.get("pricing") and (m["pricing"].get("model_ratio") or m["pricing"].get("model_price")))
        priority = [m["model"] for m in ms if m["kind"] == "text" and m.get("pricing")][:5]
        lines.append(f"| {x['id']} {x['name']} | {len(ms)} | {text} | {media} | {priced} | {', '.join('`'+m+'`' for m in priority) or '无公开价目'} |")

    lines += ["", "## 拉取失败/需登录或换令牌", ""]
    for x in data["channels"]:
        if x.get("errors"):
            lines.append(f"- **{x['id']} {x['name']}**：{'; '.join(x['errors'][:3])}")
    return "\n".join(lines) + "\n"


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--probe-new", action="store_true")
    ap.add_argument("--workers", type=int, default=6)
    args = ap.parse_args()

    STATE_DIR.mkdir(parents=True, exist_ok=True)
    REPORT_DIR.mkdir(parents=True, exist_ok=True)
    con = sqlite3.connect(DB, timeout=120)
    con.row_factory = sqlite3.Row
    con.execute("PRAGMA busy_timeout=120000")
    channels = [dict(r) for r in con.execute("select * from channels where status=1 order by id")]
    burn = burn_map(con, 7)
    global_models = {r[0] for r in con.execute("select model_name from models where deleted_at is null")}
    global_abilities = {r[0] for r in con.execute("select distinct model from abilities where enabled=1")}
    con.close()
    external = load_external_balances()

    with cf.ThreadPoolExecutor(max_workers=args.workers) as ex:
        results = list(ex.map(lambda ch: discover_channel(ch, burn, args.probe_new, external), channels))

    for x in results:
        kept = []
        for m in x.get("new_models", []):
            if m["model"] in global_models or m["model"] in global_abilities:
                m["already_in_astra"] = True
            else:
                kept.append(m)
        x["new_models"] = kept

    topup = [x for x in results if x.get("topup_flags")]
    generated = datetime.now().strftime("%Y-%m-%d %H:%M:%S")
    data = {
        "generated_at": generated,
        "active_channels": len(channels),
        "channels_with_models": sum(1 for x in results if x.get("upstream_models")),
        "new_model_count": sum(len(x.get("new_models", [])) for x in results),
        "topup": topup,
        "channels": results,
    }
    stamp = datetime.now().strftime("%Y%m%d-%H%M%S")
    json_path = STATE_DIR / f"discovery-{stamp}.json"
    latest_path = STATE_DIR / "latest.json"
    report_path = REPORT_DIR / f"upstream-discovery-{stamp}.md"
    json_path.write_text(json.dumps(data, ensure_ascii=False, indent=2), encoding="utf-8")
    latest_path.write_text(json.dumps(data, ensure_ascii=False, indent=2), encoding="utf-8")
    report_path.write_text(markdown_report(data), encoding="utf-8")
    print(json.dumps({
        "active_channels": data["active_channels"],
        "channels_with_models": data["channels_with_models"],
        "new_models": data["new_model_count"],
        "topup": len(topup),
        "critical": sum(1 for x in topup if "critical" in x["topup_flags"]),
        "report": str(report_path),
        "snapshot": str(json_path),
    }, ensure_ascii=False))


if __name__ == "__main__":
    main()
