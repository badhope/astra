#!/usr/bin/env python3
"""归档刷新：新模型入库后统一关闭官方自动覆盖、校正超官方价、重写描述、刷新统计。
可由 systemd timer 周期执行；只有倍率被改动时才重启 API。
"""
import json, os, re, sqlite3, subprocess, sys, time, urllib.request
sys.path.insert(0, '/opt/astra')
from build_limits import load_official, official_for

DB = '/opt/astra/one-api.db'
try:
    _port = open('/opt/astra/deploy/active_port').read().strip() or '3012'
except Exception:
    _port = '3012'
API = 'http://127.0.0.1:%s/api/pricing' % _port
FX = 7.3
OUT = '/opt/astra/static/limits-data.json'
OPS = '/opt/astra/static/ops-status.json'
FREE_PREFIX = re.compile(r'^(bailu|agnes|Sage|Atria|nvidia/|stepfun-ai/|z-ai/|poolside/|minimaxai/|sensenova)', re.I)


def get_pricing():
    with urllib.request.urlopen(API + '?t=' + str(int(time.time())), timeout=20) as r:
        d = json.loads(r.read().decode())
    return d.get('data') or [], d.get('group_ratio') or {}


def update_desc(m, r):
    vendor = m.get('icon') or 'AI'
    if r.get('free'):
        return '免费模型 · 每模型每日 200 次'
    if r.get('pc'):
        return '%s · 按次 ¥%.2f' % (vendor, r['pc'])
    if r.get('oin') or r.get('oout'):
        oi = float(r.get('oin') or 0)
        si = float(r.get('sin') or 0)
        pct = (' · 约官方 %.1f%%' % (si / oi * 100)) if oi > 0 and si >= 0 else ''
        return '%s · 官方 ¥%.2f/¥%.2f · 本站 ¥%.2f/¥%.2f%s' % (
            vendor, oi, r.get('oout', 0), si, r.get('sout', 0), pct)
    return '%s · 官方价待核对 · 本站 ¥%.2f/¥%.2f 起' % (
        vendor, r.get('sin', 0), r.get('sout', 0))


def main():
    pricing, group_ratio = get_pricing()
    official = load_official()
    c = sqlite3.connect(DB, timeout=120)
    c.execute('PRAGMA busy_timeout=120000')
    models = {r[0]: r[1] for r in c.execute(
        'select model_name, description from models where deleted_at is null')}
    rat = json.loads(c.execute("select value from options where key='ModelRatio'").fetchone()[0])
    group_upstream_models = {m for (ms,) in c.execute('select models from channels where tag=? and status=1', ('group-upstreams',)) for m in (ms or '').split(',') if m}
    mprice = json.loads(c.execute("select value from options where key='ModelPrice'").fetchone()[0] or '{}')
    tag_map = {r[0]: (r[1] or '') for r in c.execute('select model_name, tags from models where deleted_at is null')}
    # 修补导入脚本留下的 name_rule 空串，避免 Go 扫描 int 报错
    c.execute("update models set name_rule=0 where name_rule is null or trim(cast(name_rule as text))=''")
    changed = 0
    desc_changed = 0
    unknown_high = []

    # 先把新导入模型的技术性开关关掉，避免后台按官方价自动覆盖本站策略
    c.execute('update models set sync_official=0 where deleted_at is null and sync_official=1')
    for m in pricing:
        name = m.get('model_name')
        if not name:
            continue
        # group-upstreams 也必须经过超官方价上限校验，否则新导入模型会保留天价倍率
        gm = group_ratio or {}
        groups = [g for g in (m.get('enable_groups') or []) if g not in ('free', 'internal') and not str(g).startswith('universal-') and float(gm.get(g, 0) or 0) > 0]
        if not groups:
            continue
        maxg = max([float(gm.get(g)) for g in groups] or [0.132])
        comp = float(m.get('completion_ratio') or 0)
        off = official_for(name, official)
        if off:
            cur, oi, oo = off
            k = 1.0 if cur == 'CNY' else FX
            oi, oo = oi * k, oo * k
            caps = []
            if oi > 0 and maxg > 0:
                caps.append(oi / (2 * FX * maxg) * 0.80)
            if oo > 0 and comp > 0 and maxg > 0:
                caps.append(oo / (2 * FX * maxg * comp) * 0.80)
            if caps:
                cap = min(caps)
                cur_ratio = float(rat.get(name) or 0)
                if cur_ratio > cap + 0.00001:
                    rat[name] = round(cap, 6)
                    changed += 1
        else:
            cur_ratio = float(rat.get(name) or 0)
            if cur_ratio >= 10:
                # 官方价表还没有覆盖到的占位倍率，先压到可控档位，避免公开出现天价
                rat[name] = 1.0
                changed += 1
                unknown_high.append((name, cur_ratio))

    # 导入兜底：非免费模型绝不允许 0 倍率；图片按次模型给最低按次价
    zero_fixed = 0
    for m in pricing:
        name = m.get('model_name')
        if not name or '免费' in tag_map.get(name, '') or 'free' in name.lower() or FREE_PREFIX.match(name):
            continue
        if float(rat.get(name) or 0) > 0 or float(mprice.get(name) or 0) > 0:
            continue
        if '图像' in tag_map.get(name, '') or '按次' in tag_map.get(name, ''):
            mprice[name] = 0.02
        else:
            off = official_for(name, official)
            if off:
                cur, oi, oo = off
                k = 1.0 if cur == 'CNY' else FX
                rat[name] = round(oi * k / (2 * FX), 6)
            else:
                rat[name] = 0.2
        zero_fixed += 1
    changed += zero_fixed

    # 免费组只允许真 0 元模型，付费模型一律移出
    removed_free = 0
    for (name,) in c.execute("select distinct model from abilities where \"group\"='free'").fetchall():
        if float(rat.get(name) or 0) > 0 or float(mprice.get(name) or 0) > 0:
            c.execute("delete from abilities where \"group\"='free' and model=?", (name,))
            removed_free += 1

    if changed:
        c.execute("update options set value=? where key='ModelRatio'",
                  (json.dumps(rat, ensure_ascii=False, separators=(',', ':')),))
        c.execute("update options set value=? where key='ModelPrice'",
                  (json.dumps(mprice, ensure_ascii=False, separators=(',', ':')),))

    try:
        rows = {r['name']: r for r in json.load(open(OUT)).get('rows', [])}
    except Exception:
        rows = {}
    for m in pricing:
        name = m.get('model_name'); r = rows.get(name) or {}
        if str(name).startswith('gpt-6.3-astra-'):
            continue  # keep manual pricing descriptions for 6.3 promo lines
        desc = update_desc(m, r)
        if models.get(name) != desc:
            c.execute('update models set description=?, updated_time=? where model_name=? and deleted_at is null',
                      (desc, int(time.time()), name))
            desc_changed += 1
    c.commit(); c.close()

    if changed:
        # 不再重启 API：后端每 60 秒从数据库热加载 options，重启会造成周期性 502。
        pass
    # Mirror newly imported paid models into family-tier groups before rebuilding public data.
    subprocess.run(['/usr/bin/python3', '/opt/astra/sync_family_groups.py'], check=False)
    subprocess.run(['/usr/bin/python3', '/opt/astra/cache_strategy_sync.py', '--apply'], check=False)
    subprocess.run(['/usr/bin/python3', '/opt/astra/repair_margins.py', '--apply'], check=False)
    subprocess.run(['/usr/bin/python3', '/opt/astra/build_limits.py'], check=False)
    subprocess.run(["/usr/bin/python3", "/opt/astra/gen_tiers.py"], check=False)
    try:
        d = json.load(open(OUT))
        counts = d.get('counts') or {}
        ops = json.load(open(OPS))
        ops['models'] = counts.get('total'); ops['free'] = counts.get('free'); ops['paid'] = counts.get('paid')
        ops['updated'] = time.strftime('%m月%d日 %H:%M')
        for it in ops.get('items', []):
            if it.get('key') == 'limits':
                it['detail'] = 'rows=%s free=%s paid=%s official=%s updated=%s' % (
                    counts.get('total'), counts.get('free'), counts.get('paid'), len(official), d.get('updated'))
                it['last_run'] = time.strftime('%m-%d %H:%M')
        json.dump(ops, open(OPS, 'w'), ensure_ascii=False, indent=2)
    except Exception as e:
        print('ops update failed:', e)

    print('models=%d ratio_changed=%d desc_changed=%d zero_fixed=%d removed_free=%d unknown_high=%s' % (
        len(pricing), changed, desc_changed, zero_fixed, removed_free, unknown_high[:8]))
    return 0


if __name__ == '__main__':
    sys.exit(main())
