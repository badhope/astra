#!/usr/bin/env python3
"""Restore the 12 aliases delisted by fix_loss_lines_20261227.py.

Reason: that cleanup divided upstream quota by 500000 as USD, but these upstreams
bill in 1:1 e-credits (1 e-credit = 1 CNY, same as CodeKey/RelayCore). Re-measured
from /api/log/self with the 1:1 fix:
  kimi-k3.1-pro-DRG08 20.0% | glm-5.2-DRG08 20.0% | deepseek-v4.1-flash-DRG08 65.7%
  MiniMax-M3-DRG08 66.1% | gpt-6-luna-DRG01 30-36% | codex-auto-review-DRG02 78.4%
  kimi-k3.1-pro-YZG06 55.8% | minimax-m4-YZG06 40.1% | deepseek-v4-flash-YZG06 36.6%
  deepseek-v4.1-flash-YZG06 58.4% | MiniMax-M4-XDG07 33.4% | deepseek-v4.1-flash-XDG07 14.3%
All positive -> restore aliases/abilities/models/options/channel models to pre-delist state.
"""
import json, os, sqlite3, sys, time, urllib.request
DB="/opt/astra/one-api.db"; BK="/opt/astra/backups/one-api.db.bak-lossfix-20261227-231759"
BD="/opt/astra/backups"; PORT=open("/opt/astra/deploy/active_port").read().strip() or "3012"
BASE="http://127.0.0.1:%s"%PORT
ALIASES={148:["gpt-6-luna-DRG01"],149:["codex-auto-review-DRG02"],
 155:["MiniMax-M3-DRG08","deepseek-v4.1-flash-DRG08","glm-5.2-DRG08","kimi-k3.1-pro-DRG08"],
 161:["deepseek-v4-flash-YZG06","minimax-m4-YZG06","kimi-k3.1-pro-YZG06","deepseek-v4.1-flash-YZG06"],
 181:["MiniMax-M4-XDG07","deepseek-v4.1-flash-XDG07"]}
OPT=["ModelRatio","CompletionRatio","ModelPrice","CacheRatio","CreateCacheRatio","billing_setting.billing_expr","billing_setting.billing_mode"]
ALL=[a for v in ALIASES.values() for a in v]
def api(tok,method,path,body):
    data=json.dumps(body,ensure_ascii=False).encode()
    req=urllib.request.Request(BASE+path,data=data,method=method,headers={"Authorization":"Bearer "+tok,"New-Api-User":"1","Content-Type":"application/json","User-Agent":"Mozilla/5.0"})
    try:
        with urllib.request.urlopen(req,timeout=60) as r: return json.loads(r.read().decode())
    except Exception as e: return {"success":False,"message":str(e)[:200]}
def main():
    apply="--apply" in sys.argv
    cur=sqlite3.connect(DB,timeout=120); cur.row_factory=sqlite3.Row; cur.execute("PRAGMA busy_timeout=120000")
    bk=sqlite3.connect("file:%s?mode=ro"%BK,uri=True); bk.row_factory=sqlite3.Row
    # state of current
    cur_ab={(r["model"],r["channel_id"],r["group"]) for r in cur.execute("select model,channel_id,\"group\" from abilities where model in (%s)"%",".join("?"*len(ALL)),ALL)}
    bk_ab=[dict(r) for r in bk.execute("select * from abilities where model in (%s)"%",".join("?"*len(ALL)),ALL)]
    miss_ab=[r for r in bk_ab if (r["model"],r["channel_id"],r["group"]) not in cur_ab]
    cur_models={r["model_name"] for r in cur.execute("select model_name from models")}
    bk_models=[dict(r) for r in bk.execute("select * from models where model_name in (%s)"%",".join("?"*len(ALL)),ALL)]
    miss_models=[r for r in bk_models if r["model_name"] not in cur_models]
    cur_o={r["key"]:json.loads(r["value"]) for r in cur.execute("select key,value from options where key in (%s)"%",".join("?"*len(OPT)),OPT)}
    bk_o={r["key"]:json.loads(r["value"]) for r in bk.execute("select key,value from options where key in (%s)"%",".join("?"*len(OPT)),OPT)}
    opt_add={k:{a:bk_o[k][a] for a in ALL if a in bk_o[k] and a not in cur_o[k]} for k in OPT}
    ch_fix={}
    for cid in ALIASES:
        b=bk.execute("select models,model_mapping,status from channels where id=?",(cid,)).fetchone()
        c=cur.execute("select models,model_mapping,status from channels where id=?",(cid,)).fetchone()
        ch_fix[cid]=dict(bk_models=b["models"],bk_map=b["model_mapping"],bk_status=b["status"],cur_models=c["models"],cur_map=c["model_mapping"],cur_status=c["status"])
    print("missing abilities:",len(miss_ab),"missing models rows:",len(miss_models))
    for k,v in opt_add.items(): print("  opt add",k,list(v)[:12],len(v))
    for cid,f in ch_fix.items():
        print("  ch%d status %s->%s models now=%r bk=%r"%(cid,f["cur_status"],f["bk_status"],f["cur_models"][:60],f["bk_models"][:60]))
    if not apply:
        print("DRY RUN, pass --apply"); return
    bak=os.path.join(BD,"one-api.db.bak-undolossfix-%s"%time.strftime("%Y%m%d-%H%M%S"))
    dst=sqlite3.connect(bak); cur.backup(dst); dst.close(); print("BACKUP",bak)
    for r in miss_ab:
        cur.execute("insert into abilities (\"group\",model,channel_id,enabled,priority,weight,tag) values (?,?,?,?,?,?,?)",(r["group"],r["model"],r["channel_id"],r["enabled"],r["priority"],r["weight"],r["tag"]))
    for r in miss_models:
        cols=[c for c in r.keys()]
        cur.execute("insert into models (%s) values (%s)"%(",".join("\""+c+"\"" for c in cols),",".join("?"*len(cols))),[r[c] for c in cols])
    for cid,f in ch_fix.items():
        cur.execute("update channels set models=?, model_mapping=?, status=? where id=?",(f["bk_models"],f["bk_map"],1,cid))
    cur.commit(); cur.close()
    tok=sqlite3.connect(DB).execute("select access_token from users where id=1").fetchone()[0]
    for k,add in opt_add.items():
        if not add: continue
        merged=dict(cur_o[k]); merged.update(add)
        res=api(tok,"PUT","/api/option/",{"key":k,"value":json.dumps(merged,ensure_ascii=False,separators=(",",":"))})
        print("OPTION",k,res.get("success"),str(res.get("message") or "")[:80])
    print("RESTORED")
main()
