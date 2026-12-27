#!/usr/bin/env python3
"""2026-12-28 per-call chat aliases: 1:1 unit reprice + drop absurdly overpriced pools.

- 玖观 #220 upstream model names carry [次][X] = real per-call cost in 刀 (1 刀 = 1 元).
  Earlier pricing used X * 7.3 * 1.5 (treated 刀 as USD), so ¥0.27-0.88/次 = 4-14x official.
  Reprice kept ones to cost * 1.5 (元): gemini-4-neon ¥0.12, grok-4.5 ¥0.04, qwen3.8-flash ¥0.08.
- Drop per-call chat aliases that are >5x the cheap token lines we already sell (or still absurd):
  ch220: claude-opus-5-JG, claude-sonnet-5-JG, kimi-k3-JG, glm-5.3-JG, grok-4.7-JG, gemini-3.8-flash-JG (dup of LM)
  ch231: deepseek-v4.1-flash-DC, gpt-6-sol-DC, gpt-6-astra-DC   -> pause channel
  ch232: deepseek-v4-flash-LM (token deepseek-v4-flash-RN is 48x cheaper)
  ch234: gpt-6-luna-G202 (13x official), claude-5-6-sonnet-G202  -> pause channel
  orphan options: claude-opus-4.6-thinking-FK, deepseek-v3.2-pro-FK
- Keep ch232 gemini-3.8-flash-LM (¥0.05/次, ~1.8x official) and all per-image prices.
"""
import json, os, sqlite3, sys, time, urllib.request

DB="/opt/astra/one-api.db"; BD="/opt/astra/backups"
PORT=open("/opt/astra/deploy/active_port").read().strip() or "3012"
BASE="http://127.0.0.1:%s"%PORT
OPT=["ModelPrice","ModelRatio","CompletionRatio","CacheRatio","CreateCacheRatio","billing_setting.billing_expr","billing_setting.billing_mode"]

DELIST={220:["claude-opus-5-JG","claude-sonnet-5-JG","kimi-k3-JG","glm-5.3-JG","grok-4.7-JG","gemini-3.8-flash-JG"],
        231:["deepseek-v4.1-flash-DC","gpt-6-sol-DC","gpt-6-astra-DC"],
        232:["deepseek-v4-flash-LM"],
        234:["gpt-6-luna-G202","claude-5-6-sonnet-G202"]}
ORPHAN=["claude-opus-4.6-thinking-FK","deepseek-v3.2-pro-FK"]
# kept repriced: alias -> new ModelPrice (元/call ÷ 0.145 ÷ 7.3, i.e. 1.5× cost)
REPRICE={"gemini-4-neon-JG":0.111951,"grok-4.5-JG":0.035427,"qwen3.8-flash-JG":0.070855}
DESC={"gemini-4-neon-JG":"AI · 按次 ¥0.12","grok-4.5-JG":"xAI · 按次 ¥0.04","qwen3.8-flash-JG":"阿里云 · 按次 ¥0.08"}
ALL=[a for v in DELIST.values() for a in v]+ORPHAN

def api(tok,method,path,body):
    data=json.dumps(body,ensure_ascii=False).encode()
    req=urllib.request.Request(BASE+path,data=data,method=method,headers={"Authorization":"Bearer "+tok,"New-Api-User":"1","Content-Type":"application/json","User-Agent":"Mozilla/5.0"})
    try:
        with urllib.request.urlopen(req,timeout=60) as r: return json.loads(r.read().decode())
    except Exception as e: return {"success":False,"message":str(e)[:200]}

def main():
    apply="--apply" in sys.argv
    con=sqlite3.connect(DB,timeout=120); con.row_factory=sqlite3.Row; con.execute("PRAGMA busy_timeout=120000")
    o={r["key"]:json.loads(r["value"] or "{}") for r in con.execute("select key,value from options where key in (%s)"%",".join("?"*len(OPT)),OPT)}
    for a in REPRICE:
        if a not in o["ModelPrice"]: raise SystemExit("missing ModelPrice "+a)
    for cid,als in DELIST.items():
        cm=[x for x in (con.execute("select models from channels where id=?",(cid,)).fetchone()[0] or "").split(",") if x]
        for a in als:
            if a not in cm: print("WARN not in channel",cid,a)
    print("PLAN: delist %d aliases, reprice %d, orphan options %d"%(sum(len(v) for v in DELIST.values()),len(REPRICE),len(ORPHAN)))
    for cid,als in DELIST.items():
        topo=[a for a in als if a in o["ModelPrice"]]
        print("  ch%-4d %s (in ModelPrice: %d)"%(cid,", ".join(als),len(topo)))
    if not apply:
        print("DRY RUN; pass --apply"); return
    bak=os.path.join(BD,"one-api.db.bak-percall-%s"%time.strftime("%Y%m%d-%H%M%S"))
    dst=sqlite3.connect(bak); con.backup(dst); dst.close(); print("BACKUP",bak)

    for k in OPT:
        for a in ALL: o[k].pop(a,None)
    for a,v in REPRICE.items(): o["ModelPrice"][a]=v

    paused=[]; now=int(time.time())
    for cid,als in DELIST.items():
        for a in als:
            con.execute("delete from abilities where model=?",(a,))
            con.execute("delete from models where model_name=?",(a,))
        row=con.execute("select models,model_mapping,status from channels where id=?",(cid,)).fetchone()
        cm=[x for x in (row["models"] or "").split(",") if x and x not in als]
        mp=json.loads(row["model_mapping"] or "{}")
        for a in als: mp.pop(a,None)
        st=row["status"]
        if not cm: st=2; paused.append(cid)
        con.execute("update channels set models=?, model_mapping=?, status=? where id=?",(",".join(cm),json.dumps(mp,ensure_ascii=False,separators=(",",":")),st,cid))
    for a,d in DESC.items():
        con.execute("update models set description=?, updated_time=? where model_name=?",(d,now,a))
    con.commit()
    tok=con.execute("select access_token from users where id=1").fetchone()[0]
    con.close()
    for k in OPT:
        res=api(tok,"PUT","/api/option/",{"key":k,"value":json.dumps(o[k],ensure_ascii=False,separators=(",",":"))})
        print("OPTION",k,res.get("success"),str(res.get("message") or "")[:80])
        if not res.get("success"): raise SystemExit("option update failed "+k)
    print("APPLIED paused:",paused)
main()
