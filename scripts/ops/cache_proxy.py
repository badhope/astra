#!/usr/bin/env python3
"""Claude 缓存注入代理。

网关把 Claude 渠道的 base_url 指到 http://127.0.0.1:3022/p/<上游域名>/v1/chat/completions，
本服务把请求里的稳定前缀块打上 cache_control，再原样转发到上游，响应（含 SSE）逐字节回传。

规则：
- 只处理模型名含 claude 的请求，其它模型直通。
- 断点优先级：system 消息 → 最后一条之前的全部历史（打在最后一条历史消息上）。
- 最多打 2 个断点（Claude 上限 4，留余量）。
- 文本估算 < 1024 token 的请求不打点，避免写缓存 1.25 倍亏损。
"""
import hashlib, json, sys, time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from urllib.parse import urlsplit
import requests
import request_policy

UPSTREAM_TIMEOUT = (20, 600)
EST_CHARS_PER_TOKEN = 3.2
# 只有实测“写入后能读到”的上游才注入；其余注入只会白付 1.25 倍写入费
INJECT_HOSTS = {"api.openlux.ai", "hubcodex.fun", "cca.maya.today", "woofapi.com", "newapi.dragon3api.com", "yunzhouapi.com", "api.codekey.ai", "tk.8t.chat"}
_RESP_CACHE = {}
_RESP_TTL = 120
try:
    _cfg = json.load(open("/opt/astra/state/response_cache.json"))
    _RESP_TTL = int(_cfg.get("ttl", 120)) if _cfg.get("enabled") else 0
except Exception:
    _RESP_TTL = 0
_SEEN = {}
_SEEN_TTL = 900


def prefix_seen(body):
    """同一前缀第二次出现才返回 True，避免一次性长文白付 1.25 倍写入费。"""
    msgs = body.get("messages") or []
    sys_txt = body.get("system")
    if isinstance(sys_txt, list):
        sys_txt = "".join(b.get("text", "") for b in sys_txt if isinstance(b, dict))
    head = str(sys_txt or "")[:2000]
    first_user = ""
    for m in msgs:
        if m.get("role") == "user":
            c = m.get("content")
            if isinstance(c, str):
                first_user = c
            elif isinstance(c, list):
                first_user = "".join(b.get("text", "") for b in c if isinstance(b, dict))
            break
    key = hashlib.sha1((head + "||" + first_user[:2000]).encode("utf-8", "ignore")).hexdigest()
    now = time.time()
    for k, ts in list(_SEEN.items()):
        if now - ts > _SEEN_TTL:
            _SEEN.pop(k, None)
    n = _SEEN.get(key, 0)
    _SEEN[key] = now
    return n >= 1


def est_tokens(text):
    """CJK-aware token estimate: Chinese anchor 1546 chars is ~1116 tokens."""
    if not text:
        return 0
    cjk = 0
    for ch in text:
        o = ord(ch)
        if (0x4E00 <= o <= 0x9FFF) or (0x3000 <= o <= 0x303F) or (0xFF00 <= o <= 0xFFEF):
            cjk += 1
    other = len(text) - cjk
    return int(cjk * 0.78 + other / 4.0)


def as_blocks(content):
    if isinstance(content, list):
        return content
    if isinstance(content, str):
        return [{"type": "text", "text": content}]
    return None


def with_cache(block, ttl="ephemeral"):
    b = dict(block)
    b["cache_control"] = {"type": ttl}
    return b


def inject(body):
    """返回 (新 body, 是否注入, 估算前缀 token)。"""
    msgs = body.get("messages")
    if not isinstance(msgs, list) or not msgs:
        return body, False, 0

    # Anthropic 原生格式：system 在顶层
    top_sys = body.get("system")
    if top_sys is not None and body.get("model") and "claude" in str(body.get("model")).lower():
        blocks = as_blocks(top_sys)
        if blocks:
            tok = sum(est_tokens(b.get("text", "")) for b in blocks if isinstance(b, dict))
            if tok >= 1024 and not blocks[-1].get("cache_control"):
                blocks = list(blocks)
                blocks[-1] = with_cache(blocks[-1])
                body = dict(body)
                body["system"] = blocks
                return body, True, tok

    # 1) system 消息：最稳定的前缀
    marks = 0
    prefix_tokens = 0
    sys_idx = [i for i, m in enumerate(msgs) if m.get("role") in ("system", "developer")]
    if sys_idx:
        i = sys_idx[0]
        blocks = as_blocks(msgs[i].get("content"))
        if blocks:
            prefix_tokens += sum(est_tokens(b.get("text", "")) for b in blocks if isinstance(b, dict))
            blocks = list(blocks)
            if not blocks[-1].get("cache_control"):
                blocks[-1] = with_cache(blocks[-1])
            msgs[i] = dict(msgs[i], content=blocks)
            marks += 1

    # 2) 历史对话：打在最后一条历史消息上（最后一条 user 通常是本次问题，不打）
    tail_user = None
    for j in range(len(msgs) - 1, -1, -1):
        if msgs[j].get("role") == "user":
            tail_user = j
            break
    hist_end = (tail_user - 1) if tail_user is not None else (len(msgs) - 1)
    if hist_end >= 0 and marks < 2:
        # 找 hist_end 往前最近的可打点消息
        for j in range(hist_end, -1, -1):
            if msgs[j].get("role") in ("system", "developer"):
                continue
            blocks = as_blocks(msgs[j].get("content"))
            if not blocks:
                continue
            prefix_tokens += sum(est_tokens(b.get("text", "")) for b in blocks if isinstance(b, dict))
            blocks = list(blocks)
            if not blocks[-1].get("cache_control"):
                blocks[-1] = with_cache(blocks[-1])
            msgs[j] = dict(msgs[j], content=blocks)
            marks += 1
            break

    # 3) 单轮超长输入：把尾部问题切出去，只缓存前面稳定的大段正文
    if marks == 0 and tail_user is not None:
        blocks = as_blocks(msgs[tail_user].get("content"))
        if blocks and blocks[-1].get("type") == "text":
            text = blocks[-1].get("text", "")
            if est_tokens(text) >= 2048:
                cut = text.rfind("\n", int(len(text) * 0.7), int(len(text) * 0.92))
                if cut <= 0:
                    cut = int(len(text) * 0.8)
                head, tail = text[:cut], text[cut:]
                blocks = list(blocks[:-1]) + [
                    {"type": "text", "text": head, "cache_control": {"type": "ephemeral"}},
                    {"type": "text", "text": tail},
                ]
                prefix_tokens += est_tokens(head)
                msgs[tail_user] = dict(msgs[tail_user], content=blocks)
                marks += 1

    # 3) tools 定义是稳定前缀：给最后一个工具打 cache_control（Claude 最多 4 断点）
    tools = body.get("tools")
    if isinstance(tools, list) and tools and marks < 3 and isinstance(tools[-1], dict):
        last_tool = dict(tools[-1])
        if not last_tool.get("cache_control"):
            last_tool["cache_control"] = {"type": "ephemeral"}
            tools = list(tools)
            tools[-1] = last_tool
            body = dict(body)
            body["tools"] = tools
            marks += 1

    est = prefix_tokens if marks else 0
    if marks and est < 1024:
        return body, False, est

    body = dict(body)
    body["messages"] = msgs
    return body, marks > 0, est


class Handler(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def log_message(self, fmt, *a):
        sys.stderr.write("[cache-proxy] " + (fmt % a) + "\n")

    def _target(self):
        # /p/<host>/v1/chat/completions
        parts = urlsplit(self.path)
        p = parts.path
        if not p.startswith("/p/"):
            return None, None
        rest = p[3:]
        host, _, tail = rest.partition("/")
        return host, "/" + tail + (("?" + parts.query) if parts.query else "")

    def _proxy(self, method):
        host, path = self._target()
        if not host:
            self.send_error(404, "bad path")
            return
        length = int(self.headers.get("Content-Length") or 0)
        raw = self.rfile.read(length) if length else b""

        headers = {k: v for k, v in self.headers.items()
                   if k.lower() in ("authorization", "content-type", "anthropic-version",
                                    "anthropic-beta", "x-api-key", "accept", "user-agent", "http-referer", "x-title", "prompt_cache_key")}
        headers["Accept-Encoding"] = "identity"
        data = raw
        injected = False
        changed_body = False
        if method == "POST" and raw:
            try:
                body = json.loads(raw.decode("utf-8"))
                model = str(body.get("model") or "").lower()
                if "claude" in model and host in INJECT_HOSTS:
                    try:
                        norm_body, nrep = request_policy.normalize_request(body, model, set_cache_key=False)
                        if nrep.get("changed"):
                            body = norm_body
                            changed_body = True
                    except Exception as ne:
                        sys.stderr.write("[cache-proxy] normalize skip: %s\n" % ne)
                    new_body, injected, est = inject(body)
                    if injected:
                        body = new_body
                        changed_body = True
                    if changed_body:
                        data = json.dumps(body, ensure_ascii=False).encode("utf-8")
                    if injected:
                        sys.stderr.write("[cache-proxy] inject model=%s est_prefix=%d\n" % (model, est))
            except Exception as e:
                sys.stderr.write("[cache-proxy] inject skip: %s\n" % e)

        rc_key = None
        if _RESP_TTL > 0 and method == "POST" and raw:
            try:
                b = json.loads(raw.decode("utf-8"))
                if (b.get("temperature") == 0 and not b.get("stream")
                        and "tools" not in b and "functions" not in b
                        and host in INJECT_HOSTS
                        and "claude" in str(b.get("model", "")).lower()):
                    rc_key = hashlib.sha1(raw).hexdigest()
                    ent = _RESP_CACHE.get(rc_key)
                    if ent and time.time() - ent[0] < _RESP_TTL:
                        self.send_response(ent[1])
                        self.send_header("Content-Type", ent[2])
                        self.send_header("X-Astra-Response-Cache", "HIT")
                        self.send_header("Content-Length", str(len(ent[3])))
                        self.end_headers()
                        self.wfile.write(ent[3])
                        return
            except Exception:
                rc_key = None

        url = "https://%s%s" % (host, path)
        try:
            up = requests.request(method, url, headers=headers, data=data,
                                  stream=rc_key is None, timeout=UPSTREAM_TIMEOUT)
        except Exception as e:
            self.send_response(502)
            self.send_header("Content-Type", "application/json")
            body = json.dumps({"error": {"message": "cache-proxy upstream error: %s" % e}}).encode()
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)
            return

        if changed_body and up.status_code == 400:
            # 上游不吃 cache_control：退回原始请求重试一次
            txt = b""
            try:
                txt = up.content[:400]
            except Exception:
                pass
            up.close()
            sys.stderr.write("[cache-proxy] 400 on injected, retry raw: %s\n" % txt[:200])
            try:
                up = requests.request(method, url, headers=headers, data=raw,
                                      stream=True, timeout=UPSTREAM_TIMEOUT)
            except Exception as e:
                self.send_error(502, "retry failed: %s" % e)
                return

        if rc_key and up.status_code == 200:
            payload = up.content
            if len(_RESP_CACHE) > 500:
                _RESP_CACHE.clear()
            _RESP_CACHE[rc_key] = (time.time(), up.status_code,
                                   up.headers.get("Content-Type", "application/json"), payload)
            sys.stderr.write("[cache-proxy] resp-cache MISS store %d bytes\n" % len(payload))
            self.send_response(200)
            self.send_header("Content-Type", up.headers.get("Content-Type", "application/json"))
            self.send_header("X-Astra-Response-Cache", "MISS")
            self.send_header("Content-Length", str(len(payload)))
            self.end_headers()
            self.wfile.write(payload)
            return

        self.send_response(up.status_code)
        for k, v in up.headers.items():
            if k.lower() in ("content-type", "content-length", "cache-control",
                             "transfer-encoding", "connection", "content-encoding"):
                continue
            self.send_header(k, v)
        ctype = up.headers.get("Content-Type", "application/json")
        self.send_header("Content-Type", ctype)
        self.send_header("Transfer-Encoding", "chunked")
        self.end_headers()
        try:
            for chunk in up.iter_content(chunk_size=4096):
                if not chunk:
                    continue
                self.wfile.write(b"%x\r\n%s\r\n" % (len(chunk), chunk))
                self.wfile.flush()
        except Exception as e:
            sys.stderr.write("[cache-proxy] stream abort: %s\n" % e)
        try:
            self.wfile.write(b"0\r\n\r\n")
            self.wfile.flush()
        except Exception:
            pass

    def do_POST(self):
        self._proxy("POST")

    def do_GET(self):
        self._proxy("GET")


if __name__ == "__main__":
    port = int(sys.argv[1]) if len(sys.argv) > 1 else 3022
    srv = ThreadingHTTPServer(("127.0.0.1", port), Handler)
    sys.stderr.write("[cache-proxy] listening on 127.0.0.1:%d\n" % port)
    srv.serve_forever()