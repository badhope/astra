#!/usr/bin/env python3
"""Astra中转站 · 对话代理
拦截 /v1 请求并转发给 New API（127.0.0.1:3012）。
默认只记录调用元数据（用户、模型、状态、耗时、IP），不保存 prompt/回复正文；
如需排障临时开启正文记录，显式设置环境变量 ASTRA_LOG_CONTENT=1。
"""
import hashlib
import json
import os
import sys
import request_policy
import sqlite3
import threading
import urllib.request
import time
import http.client
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

UPSTREAM_HOST = "127.0.0.1"
UPSTREAM_PORT = 3000
LOG_DB = "/opt/astra/chatlogs.db"
CORE_DB = "/opt/astra/one-api.db"
LIMITS_FILE = "/opt/astra/model_limits.json"
RECORD_PATHS = {"/chat/completions", "/completions", "/responses", "/messages", "/pg/chat/completions"}
ANTHROPIC_ERROR_TYPES = {
    "authentication_error": "authentication_error",
    "permission_error": "permission_error",
    "rate_limit_error": "rate_limit_error",
    "invalid_request_error": "invalid_request_error",
    "not_found_error": "not_found_error",
    "api_error": "api_error",
    "overloaded_error": "overloaded_error",
}
ANTHROPIC_EXTRA_ERROR_TYPES = {
    "upstream_error": "api_error",
    "model_not_found": "not_found_error",
    "free_quota_exhausted": "rate_limit_error",
    "rate_limit_exceeded": "rate_limit_error",
    "guest_daily_limit": "rate_limit_error",
    "user_daily_limit": "rate_limit_error",
    "site_daily_limit": "rate_limit_error",
    "station_daily_limit": "rate_limit_error",
    "guest_model_forbidden": "permission_error",
    "insufficient_quota": "invalid_request_error",
}


def _anthropic_error_type(etype):
    if etype in ANTHROPIC_ERROR_TYPES:
        return etype
    return ANTHROPIC_EXTRA_ERROR_TYPES.get(etype, "api_error")


def _error_payload(message, etype, code=None, anthropic=False):
    err = {"message": message, "type": _anthropic_error_type(etype) if anthropic else etype}
    if code:
        err["code"] = code
    if anthropic:
        return json.dumps({"type": "error", "error": err}, ensure_ascii=False).encode("utf-8")
    return json.dumps({"error": err}, ensure_ascii=False).encode("utf-8")
SAVE_CONTENT = os.environ.get("ASTRA_LOG_CONTENT", "0") == "1"
SKIP_REQ_HEADERS = {"host", "connection", "content-length", "accept-encoding",
                    "transfer-encoding", "keep-alive", "proxy-connection"}
SKIP_RESP_HEADERS = {"connection", "transfer-encoding", "content-length",
                     "content-encoding", "keep-alive"}

_write_lock = threading.Lock()


def init_db():
    c = sqlite3.connect(LOG_DB)
    c.execute("""CREATE TABLE IF NOT EXISTS chat_logs (
        id INTEGER PRIMARY KEY AUTOINCREMENT,
        created_at INTEGER NOT NULL,
        user_id INTEGER,
        username TEXT,
        token_name TEXT,
        model TEXT,
        path TEXT,
        ip TEXT,
        request TEXT,
        response TEXT,
        reasoning TEXT,
        status INTEGER,
        duration REAL
    )""")
    c.execute("CREATE INDEX IF NOT EXISTS idx_chatlogs_time ON chat_logs(created_at)")
    c.execute("CREATE INDEX IF NOT EXISTS idx_chatlogs_user ON chat_logs(username)")
    c.commit()
    c.close()



_ADMIN_CACHE = {}


def _token_hash(key):
    return hashlib.sha256(key.encode("utf-8")).hexdigest()


def _token_row(conn, key, columns, enabled_only=False):
    """按明文哈希查 tokens；兼容尚未迁移的明文旧行。"""
    suffix = " AND status = 1" if enabled_only else ""
    sql = "SELECT %s FROM tokens WHERE key_hash = ?%s" % (columns, suffix)
    row = conn.execute(sql, (_token_hash(key),)).fetchone()
    if row:
        return row
    return conn.execute("SELECT %s FROM tokens WHERE key = ?%s" % (columns, suffix), (key,)).fetchone()


def _is_admin(auth):
    """管理员（role>=10）不受站点日限额约束。"""
    try:
        if not auth:
            return False
        key = auth.strip()
        if key.lower().startswith("bearer "):
            key = key[7:].strip()
        if key.startswith("sk-"):
            key = key[3:]
        now = time.time()
        hit = _ADMIN_CACHE.get(key)
        if hit and now - hit[0] < 60:
            return hit[1]
        conn = sqlite3.connect("file:%s?mode=ro" % CORE_DB, uri=True, timeout=3)
        trow = _token_row(conn, key, "user_id", enabled_only=True)
        row = None
        if trow:
            row = conn.execute("SELECT role FROM users WHERE id = ?", (trow[0],)).fetchone()
        conn.close()
        ok = bool(row and int(row[0]) >= 10)
        _ADMIN_CACHE[key] = (now, ok)
        return ok
    except Exception:
        return False


def _paid_gate(auth, model):
    """未充值用户（可用余额<=1）只能调 ratio=0 的免费模型。
    返回 None 放行，否则返回拒绝原因。"""
    try:
        if not auth or not model:
            return None
        key = auth.strip()
        if key.lower().startswith("bearer "):
            key = key[7:].strip()
        if key.startswith("sk-"):
            key = key[3:]
        if model in _free_models():
            return None
        conn = sqlite3.connect("file:%s?mode=ro" % CORE_DB, uri=True, timeout=3)
        trow = _token_row(conn, key, "user_id", enabled_only=True)
        row = None
        if trow:
            row = conn.execute(
                "SELECT role, quota, \"group\" FROM users WHERE id = ?",
                (trow[0],)).fetchone()
        conn.close()
        if not row:
            return None
        role, quota, grp = int(row[0] or 0), int(row[1] or 0), (row[2] or "")
        if role >= 10 or grp == "internal":
            return None
        if quota <= 1:
            return "no_balance"
        return None
    except Exception:
        return None

def _limits():
    try:
        with open(LIMITS_FILE, "r") as f:
            data = json.load(f)
        return data if isinstance(data, dict) else {}
    except Exception:
        return {}


def _daily_count(model):
    try:
        import datetime
        start = int(datetime.datetime.now().replace(hour=0, minute=0, second=0, microsecond=0).timestamp())
        conn = sqlite3.connect("file:%s?mode=ro" % LOG_DB, uri=True, timeout=5)
        n = conn.execute("SELECT COUNT(*) FROM chat_logs WHERE model=? AND created_at>=? AND status=200", (model, start)).fetchone()[0]
        conn.close()
        return int(n)
    except Exception:
        return 0



USER_LIMITS_FILE = "/opt/astra/user_limits.json"
_FREE_CACHE = [0, set()]

def _user_cap():
    """每用户每免费模型每日上限，默认200，可用 user_limits.json 覆盖"""
    try:
        with open(USER_LIMITS_FILE) as f:
            return int(json.load(f).get("free_model_daily_per_user", 200))
    except Exception:
        return 200

def _site_cap():
    """每免费模型全站每日上限，默认 2000，可用 user_limits.json 覆盖"""
    try:
        with open(USER_LIMITS_FILE) as f:
            return int(json.load(f).get("free_model_daily_site", 2000))
    except Exception:
        return 2000


def _site_daily_count(model):
    try:
        import datetime
        start = int(datetime.datetime.now().replace(hour=0, minute=0, second=0, microsecond=0).timestamp())
        conn = sqlite3.connect("file:%s?mode=ro" % LOG_DB, uri=True, timeout=5)
        n = conn.execute("SELECT COUNT(*) FROM chat_logs WHERE model=? AND created_at>=? AND status=200", (model, start)).fetchone()[0]
        conn.close()
        return int(n)
    except Exception:
        return 0


def _free_models():
    """ratio=0 的在售模型视为免费模型，5分钟缓存"""
    now = time.time()
    if now - _FREE_CACHE[0] < 300 and _FREE_CACHE[1]:
        return _FREE_CACHE[1]
    try:
        conn = sqlite3.connect("file:%s?mode=ro" % CORE_DB, uri=True, timeout=3)
        row = conn.execute("SELECT value FROM options WHERE key='ModelRatio'").fetchone()
        ratios = json.loads(row[0]) if row else {}
        free = set(r[0] for r in conn.execute("SELECT DISTINCT model FROM abilities WHERE enabled=1")
                   if float(ratios.get(r[0], -1)) == 0)
        conn.close()
        if free:
            _FREE_CACHE[0] = now
            _FREE_CACHE[1] = free
        return free
    except Exception:
        return _FREE_CACHE[1]

def _user_daily_count(uid, model):
    try:
        import datetime
        start = int(datetime.datetime.now().replace(hour=0, minute=0, second=0, microsecond=0).timestamp())
        conn = sqlite3.connect("file:%s?mode=ro" % LOG_DB, uri=True, timeout=5)
        n = conn.execute("SELECT COUNT(*) FROM chat_logs WHERE user_id=? AND model=? AND created_at>=? AND status=200", (uid, model, start)).fetchone()[0]
        conn.close()
        return int(n)
    except Exception:
        return 0

def lookup_user(auth):
    """用 sk- 密钥反查 New API 用户。"""
    try:
        if not auth:
            return None, None, None
        key = auth.strip()
        if key.lower().startswith("bearer "):
            key = key[7:].strip()
        if key.startswith("sk-"):
            key = key[3:]
        conn = sqlite3.connect("file:%s?mode=ro" % CORE_DB, uri=True, timeout=5)
        row = _token_row(conn, key, "user_id, name")
        if not row:
            conn.close()
            return None, None, None
        uid, tname = row
        urow = conn.execute("SELECT username FROM users WHERE id = ?", (uid,)).fetchone()
        conn.close()
        return uid, (urow[0] if urow else None), tname
    except Exception:
        return None, None, None


def lookup_session(headers):
    """用站点会话（access_token / Cookie）反查用户，供游乐场 /pg 记录归属。"""
    try:
        req = urllib.request.Request("http://127.0.0.1:3000/api/user/self")
        auth = headers.get("Authorization")
        if auth:
            req.add_header("Authorization", auth)
        ck = headers.get("Cookie")
        if ck:
            req.add_header("Cookie", ck)
        nau = headers.get("New-Api-User")
        if nau:
            req.add_header("New-Api-User", nau)
        with urllib.request.urlopen(req, timeout=4) as r:
            d = json.loads(r.read().decode("utf-8", "ignore"))
        if d.get("success") and isinstance(d.get("data"), dict):
            u = d["data"]
            return u.get("id"), (u.get("username") or u.get("display_name")), int(u.get("role") or 0)
    except Exception:
        pass
    # 兜底：前端每个请求都会带 New-Api-User（用户 id），用于记录归属；
    # 仅在有鉴权材料时生效，避免匿名请求伪造归属
    if not (headers.get("Authorization") or headers.get("Cookie")):
        return None, None, 0
    try:
        nau = (headers.get("New-Api-User") or "").strip()
        if nau.isdigit():
            conn = sqlite3.connect("file:%s?mode=ro" % CORE_DB, uri=True, timeout=4)
            row = conn.execute("SELECT id, username, role FROM users WHERE id = ?", (int(nau),)).fetchone()
            conn.close()
            if row:
                return row[0], row[1], int(row[2] or 0)
    except Exception:
        pass
    return None, None, 0


def _as_text(v):
    if v is None:
        return ""
    if isinstance(v, str):
        return v
    try:
        return json.dumps(v, ensure_ascii=False)
    except Exception:
        return str(v)


def extract_pair(raw, stream):
    """从响应体中提取回答文本、思考过程与工具调用。"""
    content, reasoning = [], []
    tool_map = {}

    def _collect_tool_calls(src):
        for pos, tc in enumerate(src.get("tool_calls") or []):
            idx = tc.get("index", pos)
            fn = tc.get("function") or {}
            name = fn.get("name") or tc.get("name") or ""
            args = _as_text(fn.get("arguments") or tc.get("arguments") or "")
            ent = tool_map.setdefault(idx, {"name": "", "args": ""})
            if name and name != ent["name"]:
                ent["name"] = name
            if args:
                # 流式参数是增量拼接；偶发整段重发时用更长的整段覆盖
                if args.startswith(ent["args"]):
                    ent["args"] = args
                else:
                    ent["args"] += args


    if stream:
        for line in raw.splitlines():
            line = line.strip()
            if not line.startswith("data:"):
                continue
            data = line[5:].strip()
            if not data or data == "[DONE]":
                continue
            try:
                j = json.loads(data)
            except Exception:
                continue
            for ch in (j.get("choices") or []):
                for src in (ch.get("delta"), ch.get("message")):
                    if not src:
                        continue
                    if src.get("content"):
                        content.append(_as_text(src["content"]))
                    if src.get("reasoning_content"):
                        reasoning.append(_as_text(src["reasoning_content"]))
                    _collect_tool_calls(src)
    else:
        try:
            j = json.loads(raw)
            for ch in (j.get("choices") or []):
                msg = ch.get("message") or {}
                if msg.get("content"):
                    content.append(_as_text(msg["content"]))
                if msg.get("reasoning_content"):
                    reasoning.append(_as_text(msg["reasoning_content"]))
                _collect_tool_calls(msg)
            if not content and j.get("output_text"):
                content.append(_as_text(j["output_text"]))
        except Exception:
            if raw:
                content.append(raw[:3000])
    text = "".join(content)
    calls = []
    for idx in sorted(tool_map):
        ent = tool_map[idx]
        if ent["name"]:
            calls.append("%s(%s)" % (ent["name"], ent["args"][:800]))
    if calls:
        text += ("\n" if text else "") + "[tool_calls] " + " | ".join(calls)
    return text, "".join(reasoning)


def save_record(rec):
    try:
        with _write_lock:
            c = sqlite3.connect(LOG_DB, timeout=5)
            c.execute(
                "INSERT INTO chat_logs(created_at,user_id,username,token_name,model,path,ip,"
                "request,response,reasoning,status,duration) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)",
                (rec["created_at"], rec["user_id"], rec["username"], rec["token_name"],
                 rec["model"], rec["path"], rec["ip"], rec["request"], rec["response"],
                 rec["reasoning"], rec["status"], rec["duration"]))
            c.commit()
            c.close()
    except Exception:
        pass


class Handler(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.0"

    def log_message(self, *args):
        pass

    def _relay(self, method):
        parsed_path = self.path.split("?")[0]
        length = int(self.headers.get("Content-Length") or 0)
        body = self.rfile.read(length) if length else b""
        _norm = parsed_path[3:] if parsed_path.startswith("/v1/") else parsed_path
        record = _norm in RECORD_PATHS
        # Claude Code calls count_tokens before sending; it is local tokenization,
        # not a model call, so it must bypass daily free caps / paid-balance gates.
        _is_count_tokens = _norm == "/messages/count_tokens"
        _is_anthropic = parsed_path.startswith("/v1/messages") or parsed_path.startswith("/messages")
        _auth = self.headers.get("Authorization")
        _uid, _uname, _tname = lookup_user(_auth)
        _role = 0
        if _uid is None and parsed_path.startswith("/pg/"):
            _uid, _uname, _role = lookup_session(self.headers)
            if _uid and not _tname:
                _tname = "playground"

        if body and not _is_count_tokens:
            try:
                _req = json.loads(body.decode("utf-8", "ignore"))
            except Exception:
                _req = {}
            if not isinstance(_req, dict):
                _req = {}
            _model = _req.get("model") or ""
            # 每用户免费模型日限额（管理员豁免）
            if _model and _model in _free_models() and not (_is_admin(_auth) or _role >= 10):
                if _uid:
                    _cap = _user_cap()
                    _un = _user_daily_count(_uid, _model)
                    if _un >= _cap:
                        _out = _error_payload(
                            "免费模型 %s 今日个人额度已用完（%d 次/天/模型）。可换用其他免费模型、明天再试，或充值使用付费模型。" % (_model, _cap),
                            "rate_limit_exceeded", "user_daily_limit", _is_anthropic)
                        self.send_response(429)
                        self.send_header("Content-Type", "application/json; charset=utf-8")
                        self.send_header("Content-Length", str(len(_out)))
                        self.end_headers()
                        self.wfile.write(_out)
                        return
                    _site = _site_daily_count(_model)
                    _site_limit = _site_cap()
                    if _site >= _site_limit:
                        _out = _error_payload(
                            "免费模型 %s 今日全站额度已用完（%d 次/天/模型）。换一个免费模型，或明天再来。" % (_model, _site_limit),
                            "rate_limit_exceeded", "site_daily_limit", _is_anthropic)
                        self.send_response(429)
                        self.send_header("Content-Type", "application/json; charset=utf-8")
                        self.send_header("Content-Length", str(len(_out)))
                        self.end_headers()
                        self.wfile.write(_out)
                        return
            _gate = _paid_gate(_auth, _model)
            if _gate == "no_balance":
                _out = _error_payload(
                    "该模型是付费模型，你的账户还没有余额。请先在 https://astra.badhope.top/wallet 充值，或改用免费模型（登录用户每天免费合计 100 条，清单见模型广场免费标签）。",
                    "insufficient_quota", "no_balance", _is_anthropic)
                self.send_response(402)
                self.send_header("Content-Type", "application/json; charset=utf-8")
                self.send_header("Content-Length", str(len(_out)))
                self.end_headers()
                self.wfile.write(_out)
                return
            _lim = _limits().get(_model)
            if _lim and not (_is_admin(_auth) or _role >= 10):
                _n = _daily_count(_model)
                if _n >= _lim:
                    _out = _error_payload(
                        "该模型今日调用已达站点上限（%d 次/天，当前 %d 次）。为避免耗尽平台免费额度，请换用其他模型或明天再试。" % (_lim, _n),
                        "rate_limit_exceeded", "station_daily_limit", _is_anthropic)
                    self.send_response(429)
                    self.send_header("Content-Type", "application/json; charset=utf-8")
                    self.send_header("Content-Length", str(len(_out)))
                    self.end_headers()
                    self.wfile.write(_out)
                    return

        headers = {}
        for k, v in self.headers.items():
            if k.lower() in SKIP_REQ_HEADERS:
                continue
            headers[k] = v

        # Astra forced cache adjustment: deterministic normalization + fixed cache anchor
        adjusted_body = body
        adjust_info = None
        if body and not _is_count_tokens:
            try:
                _adj_req = json.loads(body.decode("utf-8", "ignore"))
            except Exception:
                _adj_req = None
            if isinstance(_adj_req, dict):
                _amodel = str(_adj_req.get("model") or "")
                try:
                    _adj, adjust_info = request_policy.adjust_gateway_request(
                        _adj_req, parsed_path, allow_anchor=True)
                    if adjust_info.get("changed"):
                        adjusted_body = json.dumps(_adj, ensure_ascii=False).encode("utf-8")
                    if adjust_info.get("anchor_added") or adjust_info.get("normalized_fields"):
                        sys.stderr.write(
                            "[request-adjust] path=%s model=%s family=%s source=%s anchor=%s normalized=%s\n" % (
                                parsed_path, _amodel, adjust_info.get("family"),
                                adjust_info.get("source"), adjust_info.get("anchor_added"),
                                ",".join(adjust_info.get("normalized_fields") or []) or "-"))
                except Exception as _ae:
                    sys.stderr.write("[request-adjust] skip: %s\n" % _ae)

        # 裸路径（/chat/completions 等）转发给 New API 时补 /v1 前缀
        if parsed_path.startswith("/pg/"):
            fwd_path = self.path
        else:
            fwd_path = self.path if parsed_path.startswith("/v1") else "/v1" + self.path

        t0 = time.time()
        try:
            conn = http.client.HTTPConnection(UPSTREAM_HOST, UPSTREAM_PORT, timeout=300)
            conn.request(method, fwd_path, body=adjusted_body if adjusted_body else None, headers=headers)
            resp = conn.getresponse()
        except Exception:
            _out = _error_payload("模型暂时不可用，请稍后重试或换用同档位其他模型。", "upstream_error", anthropic=_is_anthropic)
            self.send_response(502)
            self.send_header("Content-Type", "application/json; charset=utf-8")
            self.send_header("Content-Length", str(len(_out)))
            self.end_headers()
            self.wfile.write(_out)
            return

        status = resp.status
        # 上游拒绝被调整后的请求体时退回原始请求一次，避免破坏兼容性
        if status == 400 and adjusted_body is not body:
            try:
                try:
                    resp.read()
                except Exception:
                    pass
                try:
                    conn.close()
                except Exception:
                    pass
                sys.stderr.write("[request-adjust] 400 on adjusted path=%s, retry raw\n" % parsed_path)
                conn = http.client.HTTPConnection(UPSTREAM_HOST, UPSTREAM_PORT, timeout=300)
                conn.request(method, fwd_path, body=body if body else None, headers=headers)
                resp = conn.getresponse()
                status = resp.status
            except Exception as _re:
                sys.stderr.write("[request-adjust] retry raw failed: %s\n" % _re)
        ctype = resp.getheader("Content-Type") or ""

        if status >= 400:
            raw_err = b""
            try:
                raw_err = resp.read()
            except Exception:
                raw_err = b""
            # 只有上游故障才统一话术；鉴权/额度/参数类错误必须给用户准确原因，
            # 否则用户没带密钥也会看到「模型不可用」，误以为模型挂了。
            msg = "模型暂时不可用，请稍后重试或换用同档位其他模型。"
            etype = "upstream_error"
            try:
                ej = json.loads(raw_err.decode("utf-8", "ignore"))
                e = ej.get("error") if isinstance(ej, dict) else None
                if isinstance(e, dict):
                    om = str(e.get("message") or "")
                    ot = str(e.get("type") or "")
                elif isinstance(e, str):
                    om, ot = e, ""
                else:
                    om, ot = str(ej.get("message") or ""), str(ej.get("type") or "")
                low = (om + " " + ot).lower()
                if ("免费请求额度" in om) or ("免费额度" in om) or ("free requests" in low) or ("free quota" in low):
                    msg = "该免费线路今日额度已用完（免费线路每日 0 点重置），可换用其他免费模型，或稍后再试。"
                    etype = "free_quota_exhausted"
                elif ("pre-consume" in low) or ("not enough quota" in low and "remaining" in low):
                    msg = "上游线路临时不可用（渠道额度不足），请换用同档位其他模型，或稍后再试。"
                    etype = "upstream_error"
                elif ("额度" in om) or ("quota" in low) or ("insufficient" in low):
                    msg = "账户余额或可用额度不足，请充值后重试（免费模型不扣余额，可在 /points 查看）。"
                    etype = "insufficient_quota"
                elif "guest_model_forbidden" in low:
                    msg = om
                    etype = "guest_model_forbidden"
                elif "guest_daily_limit" in low:
                    msg = om
                    etype = "guest_daily_limit"
                elif status in (401, 403) or any(k in low for k in (
                        "令牌", "密钥", "token", "unauthorized", "invalid api key", "无权限", "permission")):
                    msg = "密钥无效或无权访问该模型：请检查 API Key 是否正确、是否已过期或被禁用。"
                    etype = "authentication_error"
                elif status == 429 or "限流" in om or "rate limit" in low or "频繁" in om:
                    msg = om if len(om) < 200 else "请求过于频繁或已达当日上限，请稍后再试。"
                    etype = "rate_limit_error"
                elif status == 404 and ("模型" in om or "model" in low):
                    msg = "该模型不存在或已下架，请在模型广场 /pricing 查看当前在售模型。"
                    etype = "model_not_found"
                elif status == 400:
                    msg = om if 0 < len(om) < 200 else "请求参数有误，请检查 model 名称与 messages 格式。"
                    etype = "invalid_request_error"
            except Exception:
                pass
            out = _error_payload(msg, etype, anthropic=_is_anthropic)
            self.send_response(status)
            self.send_header("Content-Type", "application/json; charset=utf-8")
            self.send_header("Content-Length", str(len(out)))
            self.send_header("Connection", "close")
            self.end_headers()
            self.wfile.write(out)
            try:
                conn.close()
            except Exception:
                pass
            if record:
                model = ""
                try:
                    model = (json.loads(body.decode("utf-8", "ignore")) or {}).get("model") or ""
                except Exception:
                    pass
                save_record({
                    "created_at": int(t0),
                    "user_id": _uid,
                    "username": _uname,
                    "token_name": _tname,
                    "model": model,
                    "path": self.path,
                    "ip": self.headers.get("X-Real-IP") or self.client_address[0],
                    "request": body.decode("utf-8", "ignore")[:30000] if SAVE_CONTENT else "",
                    "response": raw_err.decode("utf-8", "ignore")[:30000] if SAVE_CONTENT else "",
                    "reasoning": "",
                    "status": status,
                    "duration": round(time.time() - t0, 3),
                })
            return

        self.send_response(status)
        for k, v in resp.getheaders():
            if k.lower() in SKIP_RESP_HEADERS:
                continue
            self.send_header(k, v)
        self.send_header("Connection", "close")
        self.end_headers()

        chunks = [] if SAVE_CONTENT else None
        try:
            while True:
                data = resp.read(4096)
                if not data:
                    break
                if chunks is not None:
                    chunks.append(data)
                self.wfile.write(data)
                self.wfile.flush()
        except Exception:
            pass
        finally:
            conn.close()

        if record:
            content, reasoning = "", ""
            if SAVE_CONTENT and chunks is not None:
                raw = b"".join(chunks).decode("utf-8", "ignore")
                stream = "text/event-stream" in ctype
                content, reasoning = extract_pair(raw, stream)
            model = ""
            try:
                req_j = json.loads(body.decode("utf-8", "ignore"))
                model = req_j.get("model") or ""
            except Exception:
                pass
            save_record({
                "created_at": int(t0),
                "user_id": _uid,
                "username": _uname,
                "token_name": _tname,
                "model": model,
                "path": self.path,
                "ip": self.headers.get("X-Real-IP") or self.client_address[0],
                "request": body.decode("utf-8", "ignore")[:30000] if SAVE_CONTENT else "",
                "response": content[:30000],
                "reasoning": reasoning[:10000],
                "status": status,
                "duration": round(time.time() - t0, 3),
            })

    def do_GET(self):
        self._relay("GET")

    def do_POST(self):
        self._relay("POST")

    def do_PUT(self):
        self._relay("PUT")

    def do_DELETE(self):
        self._relay("DELETE")


def main():
    init_db()
    ThreadingHTTPServer.request_queue_size = 128
    ThreadingHTTPServer.daemon_threads = True
    server = ThreadingHTTPServer(("127.0.0.1", 3001), Handler)
    server.daemon_threads = True
    server.serve_forever()


if __name__ == "__main__":
    main()
