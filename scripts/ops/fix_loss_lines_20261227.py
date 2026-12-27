#!/usr/bin/env python3
"""2026-12-27 measured-margin cleanup.

Upstream /api/log/self (quota charged per request) shows these public aliases
sell below cost because the upstream billing mode is tiered_expr / CNY-scale
model_ratio (2x or 7.3x the official-base assumption used when repricing):

  ch148 gpt-6-luna-DRG01                cost/rev ~7.1x
  ch149 codex-auto-review-DRG02          cost/rev ~1.6x
  ch155 glm-5.2-DRG08                    cost/rev ~5.8x
  ch155 kimi-k3.1-pro-DRG08              cost/rev ~5.8x
  ch155 deepseek-v4.1-flash-DRG08        cost/rev ~2.5x
  ch155 MiniMax-M3-DRG08                 cost/rev ~2.5x
  ch161 kimi-k3.1-pro-YZG06              cost/rev ~3.2x
  ch161 minimax-m4-YZG06                 cost/rev ~4.4x
  ch161 deepseek-v4-flash-YZG06          cost/rev ~4.5x
  ch161 deepseek-v4.1-flash-YZG06        cost/rev ~2.8x
  ch181 MiniMax-M4-XDG07                 cost/rev ~4.9x
  ch181 deepseek-v4.1-flash-XDG07        cost/rev ~6.3x

They are delisted (abilities/models/options/channel model lists). Channels that
become empty are set status=2 (kept with key + balance for later review).

Two new aliases with *measured* positive margin are added:
  ch154 grok-4.6-DRG07        (upstream grok-4.6, measured cost/rev 0.69)
  ch177 deepseek-v4-pro-OLG12 (upstream deepseek-v4-pro, measured 158 quota
                               for 733/22 tokens -> cost ratio 0.66*0.30)

Dry-run by default; pass --apply to write. Always backs up the DB first.
"""
import json
import os
import sqlite3
import subprocess
import sys
import time
import urllib.request

DB = "/opt/astra/one-api.db"
BACKUP_DIR = "/opt/astra/backups"
PORT = open("/opt/astra/deploy/active_port").read().strip() or "3012"
BASE = "http://127.0.0.1:%s" % PORT

DELIST = {
    148: ["gpt-6-luna-DRG01"],
    149: ["codex-auto-review-DRG02"],
    155: ["MiniMax-M3-DRG08", "deepseek-v4.1-flash-DRG08", "glm-5.2-DRG08", "kimi-k3.1-pro-DRG08"],
    161: ["deepseek-v4-flash-YZG06", "minimax-m4-YZG06", "kimi-k3.1-pro-YZG06", "deepseek-v4.1-flash-YZG06"],
    181: ["MiniMax-M4-XDG07", "deepseek-v4.1-flash-XDG07"],
}
ADD = [
    dict(channel=154, alias="grok-4.6-DRG07", upstream="grok-4.6",
         mr=1.724138, cr=3, cache=0.25, create_cache=1.0),
    dict(channel=177, alias="deepseek-v4-pro-OLG12", upstream="deepseek-v4-pro",
         mr=1.594237, cr=3, cache=0.033333),
]
OPTION_KEYS = ["ModelRatio", "CompletionRatio", "ModelPrice", "CacheRatio", "CreateCacheRatio",
               "billing_setting.billing_expr", "billing_setting.billing_mode"]


def api(tok, method, path, body):
    data = json.dumps(body, ensure_ascii=False).encode()
    req = urllib.request.Request(BASE + path, data=data, method=method, headers={
        "Authorization": "Bearer " + tok, "New-Api-User": "1",
        "Content-Type": "application/json", "User-Agent": "Mozilla/5.0"})
    try:
        with urllib.request.urlopen(req, timeout=60) as r:
            return json.loads(r.read().decode())
    except Exception as e:
        return {"success": False, "message": str(e)[:200]}


def main():
    apply = "--apply" in sys.argv
    con = sqlite3.connect(DB, timeout=120)
    con.row_factory = sqlite3.Row
    con.execute("PRAGMA busy_timeout=120000")
    opts = {r["key"]: r["value"] for r in con.execute("select key,value from options")}
    optd = {k: json.loads(opts.get(k) or "{}") for k in OPTION_KEYS}

    chans = {r["id"]: dict(r) for r in con.execute("select * from channels where id in (%s)" % ",".join(
        map(str, sorted(set(list(DELIST) + [a["channel"] for a in ADD])))))}

    # Sanity: every delist alias must exist on that channel / in model table.
    for cid, aliases in DELIST.items():
        models = [x for x in (chans[cid]["models"] or "").split(",") if x]
        for a in aliases:
            if a not in models:
                raise SystemExit("delist alias not on channel %d: %s" % (cid, a))
    for a in ADD:
        if a["alias"] in (chans[a["channel"]]["models"] or ""):
            raise SystemExit("add alias already on channel: " + a["alias"])
        if con.execute("select 1 from models where model_name=? and deleted_at is null", (a["alias"],)).fetchone():
            raise SystemExit("add alias already in models: " + a["alias"])

    print("PLAN delist %d aliases, add %d aliases" % (sum(len(v) for v in DELIST.values()), len(ADD)))
    for cid, aliases in DELIST.items():
        print("  DELIST ch%-4d %s" % (cid, ", ".join(aliases)))
    for a in ADD:
        print("  ADD    ch%-4d %-26s -> %-18s MR=%s CR=%s cache=%s" % (
            a["channel"], a["alias"], a["upstream"], a["mr"], a["cr"], a["cache"]))
    if not apply:
        print("DRY RUN; pass --apply to write")
        return 0

    os.makedirs(BACKUP_DIR, exist_ok=True)
    bak = os.path.join(BACKUP_DIR, "one-api.db.bak-lossfix-%s" % time.strftime("%Y%m%d-%H%M%S"))
    dst = sqlite3.connect(bak)
    con.backup(dst)
    dst.close()
    print("BACKUP", bak)

    now = int(time.time())
    paused = []
    removed_opts = 0
    for cid, aliases in DELIST.items():
        for a in aliases:
            con.execute("delete from abilities where model=? and channel_id=?", (a, cid))
            con.execute("delete from abilities where model=?", (a,))
            con.execute("delete from models where model_name=?", (a,))
            for k in OPTION_KEYS:
                if a in optd[k]:
                    optd[k].pop(a, None)
                    removed_opts += 1
        ch = chans[cid]
        models = [x for x in (ch["models"] or "").split(",") if x and x not in aliases]
        mapping = json.loads(ch["model_mapping"] or "{}")
        for a in aliases:
            mapping.pop(a, None)
        status = ch["status"]
        if not models:
            status = 2
            paused.append(cid)
        con.execute("update channels set models=?, model_mapping=?, status=? where id=?",
                    (",".join(models), json.dumps(mapping, ensure_ascii=False, separators=(",", ":")), status, cid))

    for a in ADD:
        cid = a["channel"]
        ch = chans[cid]
        models = [x for x in (ch["models"] or "").split(",") if x] + [a["alias"]]
        mapping = json.loads(ch["model_mapping"] or "{}")
        mapping[a["alias"]] = a["upstream"]
        con.execute("update channels set models=?, model_mapping=? where id=?",
                    (",".join(models), json.dumps(mapping, ensure_ascii=False, separators=(",", ":")), cid))
        con.execute(
            "insert into models (model_name,description,icon,tags,vendor_id,endpoints,status,sync_official,created_time,updated_time,name_rule) "
            "values (?,?,?,?,?,?,1,0,?,?,0)",
            (a["alias"], "AI · 实测毛利定价", "", "", 0, '["openai","anthropic"]', now, now))
        for g in ["universal-default", "internal"]:
            con.execute("insert or replace into abilities (\"group\",model,channel_id,enabled,priority,weight,tag) values (?,?,?,1,0,1,?)",
                        (g, a["alias"], cid, "group-upstreams"))
        optd["ModelRatio"][a["alias"]] = a["mr"]
        optd["CompletionRatio"][a["alias"]] = a["cr"]
        optd["CacheRatio"][a["alias"]] = a["cache"]
        if a.get("create_cache") is not None:
            optd["CreateCacheRatio"][a["alias"]] = a["create_cache"]
        for k in ("ModelPrice", "billing_setting.billing_expr", "billing_setting.billing_mode"):
            optd[k].pop(a["alias"], None)
    con.commit()

    tok = con.execute("select access_token from users where id=1").fetchone()[0]
    con.close()
    for k in OPTION_KEYS:
        body = {"key": k, "value": json.dumps(optd[k], ensure_ascii=False, separators=(",", ":"))}
        res = api(tok, "PUT", "/api/option/", body)
        print("OPTION", k, "->", res.get("success"), str(res.get("message") or "")[:80])
        if not res.get("success"):
            raise SystemExit("option update failed " + k)
    print("APPLIED now=%d paused_channels=%s removed_option_entries=%d" % (now, paused, removed_opts))
    return 0


if __name__ == "__main__":
    sys.exit(main())