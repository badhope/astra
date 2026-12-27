#!/usr/bin/env python3
"""2026-12-27 CaMeL measured-margin cleanup.

CaMeL (channel 211, "公益高缓存池") /api/log/self shows the account is billed
at group_ratio 1 with model_ratio == the upstream full price:

  gpt-6.3-astra  ratio 4   -> 4.0 quota/token (official $8/M)
  gpt-6.2-sol    ratio 1   -> 1.0 quota/token (official $2/M)
  gpt-6.1-sol    ratio 1
  gpt-6-sol      ratio 1
  qwen3.8-flash  ratio 0.4
  deepseek-v4.1-flash ratio 0.5

Our public prices for these -CM aliases were ~2-3% of official (based on the
earlier assumption that CaMeL公益 credits are almost free), i.e. real cost is
9x-71x the revenue. Re-pricing at cost+20% would mean selling above official
list price, so these aliases are delisted and the channel is paused (key and
remaining balance kept).

Dry-run by default; pass --apply to write. Always backs up the DB first.
"""
import json
import os
import sqlite3
import sys
import time
import urllib.request

DB = "/opt/astra/one-api.db"
BACKUP_DIR = "/opt/astra/backups"
PORT = open("/opt/astra/deploy/active_port").read().strip() or "3012"
BASE = "http://127.0.0.1:%s" % PORT

CHANNEL = 211
DELIST = ["deepseek-v4.1-flash-CM", "gpt-6-sol-CM", "gpt-6.1-sol-CM",
          "gpt-6.2-sol-CM", "gpt-6.3-astra-CM", "qwen3.8-flash-CM"]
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
    ch = dict(con.execute("select * from channels where id=?", (CHANNEL,)).fetchone())
    models = [x for x in (ch["models"] or "").split(",") if x]
    missing = [a for a in DELIST if a not in models]
    if missing:
        # gpt-6.3-astra-CM was attached through abilities only (not in the
        # channel models list); still remove abilities/options/models rows.
        print("note: not in channel.models, will still purge abilities:", missing)

    print("PLAN delist %d CaMeL aliases, pause channel %d" % (len(DELIST), CHANNEL))
    for a in DELIST:
        print("  DELIST", a)
    if not apply:
        print("DRY RUN; pass --apply to write")
        return 0

    os.makedirs(BACKUP_DIR, exist_ok=True)
    bak = os.path.join(BACKUP_DIR, "one-api.db.bak-camel-%s" % time.strftime("%Y%m%d-%H%M%S"))
    dst = sqlite3.connect(bak)
    con.backup(dst)
    dst.close()
    print("BACKUP", bak)

    for a in DELIST:
        con.execute("delete from abilities where model=?", (a,))
        con.execute("delete from models where model_name=?", (a,))
        for k in OPTION_KEYS:
            optd[k].pop(a, None)
    mapping = json.loads(ch["model_mapping"] or "{}")
    for a in DELIST:
        mapping.pop(a, None)
    con.execute("update channels set models=?, model_mapping=?, status=2 where id=?",
                (",".join(x for x in models if x not in DELIST),
                 json.dumps(mapping, ensure_ascii=False, separators=(",", ":")), CHANNEL))
    con.commit()

    tok = con.execute("select access_token from users where id=1").fetchone()[0]
    con.close()
    for k in OPTION_KEYS:
        if k in ("billing_setting.billing_expr", "billing_setting.billing_mode"):
            # The option API rejects an empty billing expression object; write
            # directly (server hot-reloads options from DB every 60s).
            c2 = sqlite3.connect(DB)
            c2.execute("update options set value=? where key=?",
                       (json.dumps(optd[k], ensure_ascii=False, separators=(",", ":")), k))
            c2.commit()
            c2.close()
            print("OPTION", k, "-> db-direct")
            continue
        body = {"key": k, "value": json.dumps(optd[k], ensure_ascii=False, separators=(",", ":"))}
        res = api(tok, "PUT", "/api/option/", body)
        print("OPTION", k, "->", res.get("success"), str(res.get("message") or "")[:80])
    print("APPLIED channel %d paused; aliases removed: %d" % (CHANNEL, len(DELIST)))
    return 0


if __name__ == "__main__":
    sys.exit(main())