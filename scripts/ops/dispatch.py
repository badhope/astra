#!/usr/bin/env python3
"""Astra网关 · 统一运维调度器（astra-ops）

一个入口，按时间表调度全部周期性检测，统一状态与告警节流。
统一承接渠道巡检、上游余额、价格变动、省钱账本与模型广场数据刷新；
模型可用性探测统一由 astra-modeltest.timer（detect_models.py）负责。

用法：
  python3 dispatch.py            # 按当前分钟判断该跑什么
  python3 dispatch.py --force=key # 强制跑某一项
  python3 dispatch.py --status    # 只看状态
"""
import json, os, subprocess, sys, time, datetime

BASE = "/opt/astra"
STATE = f"{BASE}/ops/state.json"
STATUS = f"{BASE}/static/ops-status.json"
LOG = f"{BASE}/alerts/ops.log"
os.makedirs(f"{BASE}/ops", exist_ok=True)
os.makedirs(f"{BASE}/alerts", exist_ok=True)

ENV = dict(os.environ)
ENV["ASTRA_API"] = "http://127.0.0.1:3000/api/pricing"
try:
    import sqlite3
    _c = sqlite3.connect("/opt/astra/one-api.db")
    ENV["K"] = _c.execute("select key from tokens where id=136").fetchone()[0]
except Exception:
    pass

# key: (脚本, 参数, 间隔分钟, 超时秒, 中文名)
TASKS = {
    "limits":   (f"{BASE}/build_limits.py", [], 30, 180, "模型广场数据"),
    "savings":  (f"{BASE}/savings_stats.py", [], 60, 180, "省钱账本"),
    "channel":  (f"{BASE}/channel_watch.py", ["--hours", "6"], 360, 240, "渠道落点巡检"),
    "guard":    (f"{BASE}/upstream_guard.py", [], 120, 240, "上游余额哨兵"),
    "cost":     (f"{BASE}/cost_watch.py", [], 360, 240, "上游价格变动"),
    "order":    (f"{BASE}/order_cleanup.py", [], 30, 60, "超时订单关闭"),
    "catalog":  (f"{BASE}/refresh_catalog.py", [], 60, 300, "模型目录刷新"),
    "free":     (f"{BASE}/probe_free.py", [], 360, 600, "免费模型探测"),
    "logs":     (f"{BASE}/logs_cleanup.py", [], 1440, 300, "日志保留清理"),
    "discover": (f"{BASE}/scripts/ops/upstream_discovery.py", ["--workers", "8"], 720, 900, "上游发现"),
    "gongyi":   (f"{BASE}/gongyi_accounts_sync.py", ["--refresh"], 720, 600, "公益账号同步"),
    "meta":     (f"{BASE}/sync_model_meta.py", ["--quiet"], 720, 120, "模型元数据同步"),
    "modelsdev": (f"{BASE}/refresh_modelsdev.py", ["--quiet", "--sync-script", f"{BASE}/sync_model_meta.py", "--log-file", "/opt/astra/modelsdev_refresh.log"], 10080, 360, "models.dev 目录刷新"),
}
ORDER = ["limits", "savings", "channel", "guard", "cost", "order", "catalog", "free", "logs", "discover", "gongyi", "modelsdev", "meta"]


def load_state():
    try:
        return json.load(open(STATE))
    except Exception:
        return {"last": {}, "last_status": {}, "alerts": []}


def save_state(st):
    st["alerts"] = st.get("alerts", [])[-200:]
    json.dump(st, open(STATE, "w"), ensure_ascii=False, indent=1)


def log(msg):
    with open(LOG, "a") as f:
        f.write("%s %s\n" % (datetime.datetime.now().strftime("%m-%d %H:%M:%S"), msg))


def run_one(key, st):
    script, args, every, timeout, label = TASKS[key]
    if not os.path.exists(script):
        return "missing", 0, "脚本不存在"
    t0 = time.time()
    try:
        p = subprocess.run([sys.executable, script] + args, capture_output=True, text=True,
                           timeout=timeout, env=ENV, cwd=BASE)
        out = (p.stdout or "").strip().splitlines()
        tail = out[-1][:200] if out else ""
        code = p.returncode
        if code != 0:
            err = (p.stderr or "").strip().splitlines()
            tail = (err[-1] if err else tail)[:200]
        status = "ok" if code == 0 else "fail"
    except subprocess.TimeoutExpired:
        status, code, tail = "timeout", -1, "超时 %ds" % timeout
    except Exception as e:
        status, code, tail = "error", -2, str(e)[:200]
    dur = round(time.time() - t0, 1)
    st["last"][key] = int(time.time())
    st["last_status"][key] = {"status": status, "code": code, "tail": tail, "dur": dur,
                              "label": label, "at": datetime.datetime.now().strftime("%m-%d %H:%M")}
    if status != "ok":
        st["alerts"].append({"key": key, "at": int(time.time()), "tail": tail})
        log("%-10s %s %s (%.1fs) %s" % (key, status, code, dur, tail))
    else:
        log("%-10s ok %.1fs %s" % (key, dur, tail))
    return status, code, tail


def due(key, st, now):
    if key not in st["last"]:
        return True
    return now - st["last"][key] >= TASKS[key][2] * 60


def write_status(st):
    now = int(time.time())
    items = []
    for k in ORDER:
        script, args, every, timeout, label = TASKS[k]
        s = st["last_status"].get(k) or {}
        nxt = st["last"].get(k, 0) + every * 60
        items.append({
            "key": k, "label": label,
            "status": s.get("status", "never"),
            "detail": (
                ("上游余额已验证，正常" if s.get("status") == "ok" else "上游余额异常，已告警") if k == "guard" else
                ("上游价格监控正常" if s.get("status") == "ok" else "上游价格监控异常") if k == "cost" else
                ("渠道落点巡检正常" if s.get("status") == "ok" else "渠道落点巡检异常") if k == "channel" else
                s.get("tail", "")
            ),
            "last_run": s.get("at", "—"),
            "next_in": max(0, int(nxt - now)) // 60,
            "every": every,
        })
    bad = [i for i in items if i["status"] not in ("ok", "never")]
    counts = None
    limits_updated = ""
    try:
        d = json.load(open("/opt/astra/static/limits-data.json"))
        counts = d.get("counts") or {}
        limits_updated = d.get("updated") or ""
        for item in items:
            if item.get("key") == "limits" and counts:
                item["detail"] = "rows=%s free=%s paid=%s updated=%s" % (
                    counts.get("total"), counts.get("free"), counts.get("paid"), limits_updated)
    except Exception:
        pass
    payload = {
        "updated": datetime.datetime.now().strftime("%m月%d日 %H:%M"),
        "healthy": len(bad) == 0,
        "failing": len(bad),
        "items": items,
        "alerts_24h": len([a for a in st.get("alerts", []) if now - a["at"] < 86400]),
    }
    if counts:
        payload["models"] = counts.get("total")
        payload["free"] = counts.get("free")
        payload["paid"] = counts.get("paid")
    json.dump(payload, open(STATUS, "w"), ensure_ascii=False, indent=1)
    return payload


def main():
    st = load_state()
    if "--status" in sys.argv:
        print(json.dumps(write_status(st), ensure_ascii=False, indent=1))
        return
    forced = [a.split("=", 1)[1] for a in sys.argv if a.startswith("--force=")]
    now = int(time.time())
    ran = []
    for k in forced or ORDER:
        if k not in TASKS:
            continue
        if forced or due(k, st, now):
            run_one(k, st)
            save_state(st)
            ran.append(k)
    payload = write_status(st)
    print("跑完 %s；健康=%s 失败=%d" % (",".join(ran) or "无", payload["healthy"], payload["failing"]))


if __name__ == "__main__":
    main()
