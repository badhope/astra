#!/usr/bin/env python3
"""Delist dead public lines (2026-12-28 13:45):
- ChatAnywhere (16/217): 403 "7天免费点数不足" since 23:23 D27; 217 is paid line -> hide gpt-6.3-astra-CH / gpt-6.2-sol-CH / deepseek-v4.1-flash-CH.
- LGD (237/238, added 02:31): CN-Cheap 503 no channel for deepseek-v4-flash/mimo-v2.6-flash;
  CN-lite 403 用户额度不足 (-0.022272) for kimi-k2.7-code; hide 3 aliases.
Channels paused (status=2), keys kept.
"""
import json, os, sqlite3, sys, time, urllib.request
DB="/opt/astra/one-api.db"; BD="/opt/astra/backups"
PORT=open("/opt/astra/deploy/active_port").read().strip() or "3012"; BASE="http://127.0.0.1:%s"%PORT
DEL={16:["deepseek-v4.1-flash-CH"],217:["gpt-6.3-astra-CH","gpt-6.2-sol-CH"],
     237:["deepseek-v4-flash-LGD","mimo-v2.6-flash-LGD"],238:["kimi-k2.7-code-LGD"]}
OPT=["ModelRatio","CompletionRatio","ModelPrice","CacheRatio","CreateCacheRatio","billing_setting.billing_expr","billing_setting.billing_mode"]
ALL=[a for v in DEL.values() for a in v]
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
    for cid,als in DEL.items():
        cm=[x for x in (con.execute("select models from channels where id=?",(cid,)).fetchone()[0] or "").split(",") if x]
        for a in als:
            if a not in cm: print("WARN not on channel",cid,a)
    print("PLAN delist", sum(len(v) for v in DEL.values()), "aliases from channels", list(DEL))
    if not apply: print("DRY RUN"); return
    bak=os.path.join(BD,"one-api.db.bak-deadlines-%s"%time.strftime("%Y%m%d-%H%M%S"))
    dst=sqlite3.connect(bak); con.backup(dst); dst.close(); print("BACKUP",bak)
    for k in OPT:
        for a in ALL: o[k].pop(a,None)
    paused=[]
    for cid,als in DEL.items():
        for a in als:
            con.execute("delete from abilities where model=?",(a,))
            con.execute("delete from models where model_name=?",(a,))
        row=con.execute("select models,model_mapping,status from channels where id=?",(cid,)).fetchone()
        cm=[x for x in (row["models"] or "").split(",") if x and x not in als]
        mp=json.loads(row["model_mapping"] or "{}")
        for a in als: mp.pop(a,None)
        con.execute("update channels set models=?, model_mapping=?, status=2 where id=?",(",".join(cm),json.dumps(mp,ensure_ascii=False,separators=(",",":")),cid))
        paused.append(cid)
    con.commit()
    tok=con.execute("select access_token from users where id=1").fetchone()[0]; con.close()
    for k in OPT:
        res=api(tok,"PUT","/api/option/",{"key":k,"value":json.dumps(o[k],ensure_ascii=False,separators=(",",":"))})
        print("OPTION",k,res.get("success"),str(res.get("message") or "")[:60])
        if not res.get("success"): raise SystemExit("option update failed "+k)
    print("APPLIED paused:",paused)
main()
