#!/usr/bin/env python3
"""Per-model / per-source request canonicalization and prompt structuring for Astra.

Safe deterministic rules only:
- Never rewrite user/assistant/tool message content or tool call payloads.
- Only clean system/developer text and tool description text (outside code fences).
- Sort tool definitions by name so clients with unstable ordering share the same prefix.
- Structure messy prompt text into model-family-specific templates (opt-in helper only).
"""
from __future__ import annotations
import copy
import json
import os
import re
from typing import Any, Dict, List, Tuple

BOM = "\ufeff"
ZERO_WIDTH = "\u200b\u200c\u200d\u2060"
FENCE_RE = re.compile(r"```[\s\S]*?```", re.M)
MULTI_NL_RE = re.compile(r"\n{3,}")

FAMILY_RULES = {
    "claude": {
        "label": "Claude", "style": "xml-tags",
        "template": ("<task>\n{body}\n</task>\n<constraints>\n"
                     "- 保持原始意图，不遗漏关键信息\n- 输出清晰、可直接使用\n</constraints>\n"
                     "<output_format>\n按任务要求输出\n</output_format>"),
        "tip": "Claude 适合 XML 标签分段；system/tools 保持稳定，cache_control 由代理注入。",
    },
    "gpt": {
        "label": "GPT / Codex", "style": "markdown-sections",
        "template": "## 目标\n{body}\n\n## 约束\n- 保持原始意图\n- 不编造未提供的信息\n\n## 输出格式\n按要求直接输出",
        "tip": "GPT/Codex 适合 Markdown 分段；固定 system/tools，动态信息放最后。",
    },
    "gemini": {
        "label": "Gemini", "style": "markdown-sections",
        "template": "## 任务\n{body}\n\n## 约束\n- 保持原意\n- 结果明确可执行\n\n## 输出格式\n按要求输出",
        "tip": "Gemini 保持固定前缀和明确输出格式即可。",
    },
    "deepseek": {
        "label": "DeepSeek", "style": "compact-sections",
        "template": "目标：{body}\n\n约束：保持原意，不遗漏关键条件。\n\n输出格式：按要求输出。",
        "tip": "DeepSeek 自动前缀缓存；把不变规则放前面，问题变化放最后。",
    },
    "kimi": {
        "label": "Kimi", "style": "compact-sections",
        "template": "目标：{body}\n\n约束：保持原意，不遗漏关键条件。\n\n输出格式：按要求输出。",
        "tip": "Kimi 自动前缀缓存；避免每轮改写 system/历史。",
    },
    "qwen": {
        "label": "Qwen", "style": "compact-sections",
        "template": "目标：{body}\n\n约束：保持原意，不遗漏关键条件。\n\n输出格式：按要求输出。",
        "tip": "Qwen 线路优先命中高缓存通道；固定前缀、变化放尾部。",
    },
    "glm": {
        "label": "GLM", "style": "compact-sections",
        "template": "目标：{body}\n\n约束：保持原意，不遗漏关键条件。\n\n输出格式：按要求输出。",
        "tip": "GLM 自动前缀缓存；避免把时间戳放在开头。",
    },
    "minimax": {
        "label": "MiniMax", "style": "compact-sections",
        "template": "目标：{body}\n\n约束：保持原意，不遗漏关键条件。\n\n输出格式：按要求输出。",
        "tip": "MiniMax 自动前缀缓存；固定 system 可提升命中率。",
    },
    "grok": {
        "label": "Grok", "style": "markdown-sections",
        "template": "## 目标\n{body}\n\n## 约束\n- 保持原意\n- 直接给出可用结果\n\n## 输出格式\n按要求输出",
        "tip": "Grok 自动前缀缓存；长上下文会分档计费。",
    },
    "hunyuan": {
        "label": "混元", "style": "compact-sections",
        "template": "目标：{body}\n\n约束：保持原意，不遗漏关键条件。\n\n输出格式：按要求输出。",
        "tip": "固定前缀、稳定工具顺序可提升命中。",
    },
    "image": {
        "label": "图像 / 按次", "style": "image-prompt",
        "template": "主体：{body}\n画面：清晰、完整、构图明确\n风格与质量：按需求输出",
        "tip": "按次模型不计 token 缓存，重点写清主体、构图和风格。",
    },
    "other": {
        "label": "通用模型", "style": "compact-sections",
        "template": "目标：{body}\n\n约束：保持原意，不遗漏关键条件。\n\n输出格式：按要求输出。",
        "tip": "固定前缀、把变化放尾部。",
    },
}

SOURCE_RULES = [
    (re.compile(r"^TOG\d*$"), "Token88", "prompt_cache_key", True),
    (re.compile(r"^DRG\d*$"), "Dragon3", "prompt_cache_key+proxy_claude", True),
    (re.compile(r"^OLG\d*$|^CG\d*$"), "OpenLux", "prompt_cache_key+proxy_claude", True),
    (re.compile(r"^YZG\d*$"), "云舟API", "prompt_cache_key", True),
    (re.compile(r"^XDG\d*$"), "xdcn", "prompt_cache_key", True),
    (re.compile(r"^YZ$"), "银子API", "prompt_cache_key", True),
    (re.compile(r"^CO$"), "CodeKey", "prompt_cache_key+proxy_claude", True),
    (re.compile(r"^(RC|RP|RR|RK|RN)$"), "RelayCore", "prompt_cache_key", True),
    (re.compile(r"^HUB$"), "HubCodex", "prompt_cache_key+proxy_claude", True),
    (re.compile(r"^LGD$"), "LGD", "prompt_cache_key", True),
    (re.compile(r"^LS$"), "Leo Studio", "shared_prefix", False),
    (re.compile(r"^JG$"), "玖观（按次）", "per_request", False),
    (re.compile(r"^(BI|LM|RI)$"), "按次图像池", "per_request", False),
]

VOLATILE_PATTERNS = [
    (re.compile(r"\b20\d{2}[-/]\d{1,2}[-/]\d{1,2}[ T]\d{1,2}:\d{2}(?::\d{2})?\b"), "开头包含具体日期时间"),
    (re.compile(r"\b[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}\b"), "开头包含 UUID"),
    (re.compile(r"(?:当前时间|current time|timestamp|request[_-]?id|trace[_-]?id|请求ID|请求编号)", re.I), "system 里出现易变的时间/请求 ID"),
    (re.compile(r"\b(?:1[6-9]\d{11}|1[6-9]\d{8})\b"), "开头包含时间戳/长数字"),
]


def _clean_plain(text: str) -> str:
    if not text:
        return text
    text = text.replace("\r\n", "\n").replace("\r", "\n")
    text = text.replace(BOM, "")
    for ch in ZERO_WIDTH:
        text = text.replace(ch, "")
    return text


def clean_stable_text(text: str) -> str:
    """Clean only prose outside fenced code blocks."""
    if not isinstance(text, str) or not text:
        return text
    text = _clean_plain(text)
    parts = []
    pos = 0
    for m in FENCE_RE.finditer(text):
        parts.append(_clean_segment(text[pos:m.start()]))
        parts.append(m.group(0))
        pos = m.end()
    parts.append(_clean_segment(text[pos:]))
    out = "".join(parts).strip()
    return out


def _clean_segment(seg: str) -> str:
    if not seg:
        return seg
    lines = [ln.rstrip() for ln in seg.split("\n")]
    seg = "\n".join(lines)
    seg = MULTI_NL_RE.sub("\n\n", seg)
    return seg


def detect_family(model: str) -> str:
    m = (model or "").lower()
    if "image" in m or "banana" in m or "video" in m:
        return "image"
    if m.startswith("claude") or "claude" in m:
        return "claude"
    if m.startswith("gpt") or m.startswith("codex") or m.startswith("o1") or m.startswith("o3"):
        return "gpt"
    if m.startswith("gemini"):
        return "gemini"
    if m.startswith("grok"):
        return "grok"
    if m.startswith("deepseek"):
        return "deepseek"
    if m.startswith("kimi"):
        return "kimi"
    if m.startswith("qwen") or m.startswith("qwq"):
        return "qwen"
    if m.startswith("glm"):
        return "glm"
    if m.startswith("minimax"):
        return "minimax"
    if m.startswith("hy") or "hunyuan" in m:
        return "hunyuan"
    return "other"


def detect_source(model: str) -> Tuple[str, str, bool]:
    suffix = (model or "").rsplit("-", 1)[-1] if "-" in (model or "") else ""
    for rx, name, strategy, paid_token in SOURCE_RULES:
        if rx.match(suffix):
            return name, strategy, paid_token
    if "免费" in (model or "") or "-free" in (model or "").lower():
        return "免费池", "free", False
    return "通用上游", "prompt_cache_key", True


def profile_for(model: str) -> Dict[str, Any]:
    fam = detect_family(model)
    src, strategy, paid_token = detect_source(model)
    fr = FAMILY_RULES.get(fam, FAMILY_RULES["other"])
    tip = fr["tip"]
    if fam == "claude" and "proxy_claude" not in strategy:
        tip = "Claude 上游自带前缀缓存（该来源不走代理注入）；system/tools 保持稳定、变化放尾部即可。"
    return {
        "model": model,
        "family": fam,
        "family_label": fr["label"],
        "style": fr["style"],
        "source": src,
        "strategy": strategy,
        "paid_token": paid_token,
        "tip": tip,
        "cache_key": "shared" if paid_token else None,
    }


def _clean_content(content: Any) -> Any:
    if isinstance(content, str):
        return clean_stable_text(content)
    if isinstance(content, list):
        out = []
        for block in content:
            if isinstance(block, dict) and block.get("type") == "text" and isinstance(block.get("text"), str):
                nb = dict(block)
                nb["text"] = clean_stable_text(block["text"])
                out.append(nb)
            else:
                out.append(copy.deepcopy(block))
        return out
    return content


def _clean_tools(tools: Any) -> Tuple[Any, bool]:
    if not isinstance(tools, list) or not tools:
        return tools, False
    changed = False
    new_tools = []
    for t in tools:
        if not isinstance(t, dict):
            new_tools.append(t)
            continue
        nt = copy.deepcopy(t)
        for key in ("description", "name"):
            if isinstance(nt.get(key), str) and key == "description":
                v = clean_stable_text(nt[key])
                if v != nt[key]: nt[key] = v; changed = True
        fn = nt.get("function")
        if isinstance(fn, dict) and isinstance(fn.get("description"), str):
            v = clean_stable_text(fn["description"])
            if v != fn["description"]: fn["description"] = v; changed = True
        # Anthropic tool shape: input_schema descriptions can be left untouched.
        new_tools.append(nt)
    def key_of(t):
        if not isinstance(t, dict): return ("~", "")
        fn = t.get("function") if isinstance(t.get("function"), dict) else {}
        name = fn.get("name") or t.get("name") or t.get("type") or ""
        return (str(name), json.dumps(t, ensure_ascii=False, sort_keys=True))
    try:
        sorted_tools = sorted(new_tools, key=key_of)
        if sorted_tools != new_tools:
            changed = True
        return sorted_tools, changed
    except Exception:
        return new_tools, changed


def normalize_request(body: Dict[str, Any], model: str = "", set_cache_key: bool = True) -> Tuple[Dict[str, Any], Dict[str, Any]]:
    """Return (normalized_body, report). User/assistant content is untouched."""
    if not isinstance(body, dict):
        return body, {"changed": False, "reason": "not_object"}
    model = model or str(body.get("model") or "")
    out = copy.deepcopy(body)
    changed_fields: List[str] = []
    # system top-level (Anthropic / responses style)
    if "system" in out and out["system"] is not None:
        old = out["system"]
        new = _clean_content(old)
        if new != old:
            out["system"] = new
            changed_fields.append("system")
    msgs = out.get("messages")
    if isinstance(msgs, list):
        for i, msg in enumerate(msgs):
            if not isinstance(msg, dict):
                continue
            if msg.get("role") in ("system", "developer"):
                old_c = msg.get("content")
                new_c = _clean_content(old_c)
                if new_c != old_c:
                    msg["content"] = new_c
                    changed_fields.append(f"messages[{i}].system")
            # Deliberately leave user/assistant/tool content untouched.
    tools = out.get("tools")
    if "tools" in out and tools is not None:
        nt, tc = _clean_tools(tools)
        if tc:
            out["tools"] = nt
            changed_fields.append("tools")
    prof = profile_for(model)
    if set_cache_key and prof["paid_token"] and prof.get("cache_key") and "prompt_cache_key" not in out:
        out["prompt_cache_key"] = prof["cache_key"]
        changed_fields.append("prompt_cache_key")
    return out, {"changed": bool(changed_fields), "changed_fields": changed_fields, "profile": prof}


def format_prompt(text: str, model: str = "") -> Dict[str, Any]:
    fam = detect_family(model)
    fr = FAMILY_RULES.get(fam, FAMILY_RULES["other"])
    raw = _clean_plain(str(text or "")).strip()
    if not raw:
        return {"text": "", "changed": False, "profile": profile_for(model)}
    # Already structured: avoid double-wrapping.
    structured = bool(re.search(r"(^|\n)\s*(#{1,3}\s*)?(目标|任务|背景|约束|输出格式|Task|Goal|Context|Constraints|Output format)\s*[:：]?", raw, re.I)) and len(raw) >= 80
    if structured:
        formatted = raw
    else:
        formatted = fr["template"].format(body=raw)
    prof = profile_for(model)
    return {
        "text": formatted,
        "changed": formatted != str(text or ""),
        "profile": prof,
        "style": fr["style"],
        "tip": prof["tip"],
    }


def audit_request(body: Dict[str, Any], model: str = "") -> Dict[str, Any]:
    model = model or str(body.get("model") or "")
    prof = profile_for(model)
    issues = []
    sys_text = ""
    if isinstance(body.get("system"), str):
        sys_text = body["system"]
    elif isinstance(body.get("system"), list):
        sys_text = "".join(b.get("text", "") for b in body["system"] if isinstance(b, dict))
    msgs = body.get("messages") or []
    if isinstance(msgs, list):
        sys_msgs = [m for m in msgs if isinstance(m, dict) and m.get("role") in ("system", "developer")]
        if sys_msgs:
            c = sys_msgs[0].get("content")
            if isinstance(c, str): sys_text += "\n" + c
            elif isinstance(c, list): sys_text += "\n" + "".join(b.get("text", "") for b in c if isinstance(b, dict))
    head = sys_text[:2000]
    for rx, desc in VOLATILE_PATTERNS:
        if rx.search(head):
            issues.append(desc)
    tools = body.get("tools") or []
    if isinstance(tools, list) and len(tools) > 1:
        names = []
        for t in tools:
            if isinstance(t, dict):
                names.append((t.get("function") or {}).get("name") or t.get("name") or "")
        if names != sorted(names):
            issues.append("工具定义顺序不固定，建议按 name 排序")
    # Report duplicated system messages
    sys_count = (1 if body.get("system") is not None else 0) + sum(
        1 for m in msgs if isinstance(m, dict) and m.get("role") in ("system", "developer")) if isinstance(msgs, list) else 0
    if sys_count > 1:
        issues.append("存在多个 system/developer 块，建议合并为稳定的一段")
    if not sys_text.strip():
        issues.append("缺少稳定 system 规则，可提高可缓存前缀（可选）")
    score = 100 if not issues else max(30, 100 - 15 * len(issues))
    suggestions = []
    if issues:
        suggestions.append("把日期、请求 ID、随机状态等动态信息移到本轮 user 消息末尾，不要放在 system 开头")
        suggestions.append("固定 tools 顺序，避免每轮增删或改名")
        suggestions.append("将不变规则/文档放在前面，变化的提问放在最后")
        suggestions.append("使用 /prompt-helper 的“整理结构”把本次问题规范成固定模板；不要每轮改写历史")
    return {
        "model": model, "profile": prof, "score": score,
        "issues": issues, "suggestions": suggestions,
        "cache_strategy": prof["strategy"],
        "sample_tokens_risk": "high" if any("时间" in x or "UUID" in x or "ID" in x or "时间戳" in x for x in issues) else ("medium" if issues else "low"),
    }


def all_profiles() -> Dict[str, Any]:
    return {
        "families": {k: {"label": v["label"], "style": v["style"], "tip": v["tip"]} for k, v in FAMILY_RULES.items()},
        "sources": [{"pattern": rx.pattern, "source": name, "strategy": strat, "paid_token": pt} for rx, name, strat, pt in SOURCE_RULES],
        "note": "Only deterministic normalization is applied in-path for proxied Claude traffic; other models stay transparent and can use /api/tools/prompt-optimize or /prompt-helper.",
    }

# ---------------------------------------------------------------------------
# Gateway-side forced cache anchor injection
# ---------------------------------------------------------------------------
CACHE_ANCHOR_FILE = "/opt/astra/cache_anchor_v2.txt"
ANCHOR_MARKER = "Astra 网关 · 固定前缀"
_ANCHOR_CACHE = {"mtime": 0.0, "text": ""}


def get_cache_anchor() -> str:
    """Load the shared fixed cache anchor lazily; missing file disables injection."""
    try:
        st = os.stat(CACHE_ANCHOR_FILE)
        if st.st_mtime != _ANCHOR_CACHE["mtime"] or not _ANCHOR_CACHE["text"]:
            _ANCHOR_CACHE["text"] = open(CACHE_ANCHOR_FILE, "r", encoding="utf-8").read().strip()
            _ANCHOR_CACHE["mtime"] = st.st_mtime
        return _ANCHOR_CACHE["text"]
    except Exception:
        return ""


def _content_text(content: Any) -> str:
    if isinstance(content, str):
        return content
    if isinstance(content, list):
        return "".join(str(b.get("text") or "") for b in content if isinstance(b, dict))
    if isinstance(content, dict):
        return str(content.get("text") or "")
    return ""


def _has_anchor(body: Dict[str, Any], path_kind: str) -> bool:
    if path_kind == "messages":
        return ANCHOR_MARKER in _content_text(body.get("system"))
    if path_kind == "responses":
        return ANCHOR_MARKER in _content_text(body.get("instructions"))
    msgs = body.get("messages")
    if isinstance(msgs, list):
        for m in msgs:
            if isinstance(m, dict) and m.get("role") in ("system", "developer"):
                return ANCHOR_MARKER in _content_text(m.get("content"))
    return False


def _uses_developer_role(model: str) -> bool:
    """Must match new-api's UseDeveloperRole capability families.

    new-api rewrites messages[0] role=system to developer for these models.
    Some custom upstreams (e.g. Token88 GPT-6.2) only trigger their built-in
    cached system prefix when a role=system message is present, so we keep a
    placeholder system at index 0 (converted to developer) and put the anchor
    in a second system message that survives conversion.
    """
    m = (model or "").lower()
    return m.startswith((
        "o1", "o3", "o4", "gpt-5", "gpt-6-sol", "gpt-6-luna",
        "gpt-6-astra", "gpt-6.1", "gpt-6.2",
    ))


def _inject_anchor_chat(body: Dict[str, Any], anchor: str, model: str = "", source: str = "") -> bool:
    msgs = body.get("messages")
    if not isinstance(msgs, list):
        return False
    if _uses_developer_role(model) and source == "Token88":
        placeholder = {"role": "system", "content": " "}
        first_idx = None
        for i, m in enumerate(msgs):
            if isinstance(m, dict) and m.get("role") in ("system", "developer"):
                first_idx = i
                break
        if first_idx == 0:
            orig = msgs[0]
            content = orig.get("content")
            if isinstance(content, str):
                anchor_content: Any = anchor + ("\n\n" + content if content.strip() else "")
            elif isinstance(content, list):
                anchor_content = [{"type": "text", "text": anchor}] + content
            else:
                anchor_content = anchor
            body["messages"] = [placeholder, {"role": "system", "content": anchor_content}] + msgs[1:]
            return True
        body["messages"] = [placeholder, {"role": "system", "content": anchor}] + msgs
        return True
    for m in msgs:
        if not isinstance(m, dict) or m.get("role") not in ("system", "developer"):
            continue
        content = m.get("content")
        if isinstance(content, str):
            m["content"] = (anchor + ("\n\n" + content if content.strip() else ""))
            return True
        if isinstance(content, list):
            m["content"] = [{"type": "text", "text": anchor}] + content
            return True
        if content is None:
            m["content"] = anchor
            return True
        return False
    msgs.insert(0, {"role": "system", "content": anchor})
    return True


def _inject_anchor_messages(body: Dict[str, Any], anchor: str) -> bool:
    sys_val = body.get("system")
    if isinstance(sys_val, str):
        body["system"] = anchor + ("\n\n" + sys_val if sys_val.strip() else "")
        return True
    if isinstance(sys_val, list):
        body["system"] = [{"type": "text", "text": anchor}] + sys_val
        return True
    if sys_val is None:
        body["system"] = anchor
        return True
    return False


def _inject_anchor_responses(body: Dict[str, Any], anchor: str) -> bool:
    ins = body.get("instructions")
    if ins is None:
        body["instructions"] = anchor
        return True
    if isinstance(ins, str):
        body["instructions"] = anchor + ("\n\n" + ins if ins.strip() else "")
        return True
    return False


def adjust_gateway_request(body: Dict[str, Any], path: str = "", allow_anchor: bool = True) -> Tuple[Dict[str, Any], Dict[str, Any]]:
    """Force-adjust chat/messages/responses requests at the gateway.

    - Deterministic normalization of system/tools (never rewrites user/assistant text).
    - Prepends the fixed cache anchor to EVERY chat/messages/responses model,
      including free, per-request and newly onboarded models, so even a changing
      user question still shares a >1k-token stable prefix with previous requests.
      Only non-chat modalities (image/video/embedding/rerank/audio/tts/moderation)
      and count_tokens are skipped.
    - gpt-6.3-astra chat keeps using the existing channel-affinity anchor (skip to
      avoid double injection); its /v1/responses path is handled here.
    """
    if not isinstance(body, dict) or not path:
        return body, {"changed": False, "anchor_added": False}
    p = str(path).split("?", 1)[0]
    if p.endswith("/count_tokens"):
        return body, {"changed": False, "anchor_added": False, "skip_reason": "count_tokens"}
    is_chat = p.endswith("/chat/completions")
    is_messages = p.endswith("/messages")
    is_responses = p.endswith("/responses")
    if not (is_chat or is_messages or is_responses):
        return body, {"changed": False, "anchor_added": False, "skip_reason": "path"}
    model = str(body.get("model") or "")
    out, nrep = normalize_request(body, model, set_cache_key=False)
    prof = profile_for(model)
    kind = "messages" if is_messages else ("responses" if is_responses else "chat")
    anchor_added = False
    skip_reason = ""
    anchor = get_cache_anchor()
    ml = model.lower()
    non_chat = any(k in ml for k in ("image", "video", "embedding", "rerank", "whisper", "tts", "audio", "banana", "moderation"))
    if not allow_anchor:
        skip_reason = "disabled"
    elif not anchor:
        skip_reason = "anchor_missing"
    elif prof.get("family") == "image" or non_chat:
        skip_reason = "non_chat_modality"
    elif is_chat and ml.startswith("gpt-6.3-astra"):
        skip_reason = "channel_affinity_anchor"
    elif _has_anchor(out, kind):
        skip_reason = "already_anchored"
    else:
        if kind == "chat":
            anchor_added = _inject_anchor_chat(out, anchor, model, prof.get("source", ""))
        elif kind == "messages":
            anchor_added = _inject_anchor_messages(out, anchor)
        else:
            anchor_added = _inject_anchor_responses(out, anchor)
        if not anchor_added:
            skip_reason = "unsupported_shape"
    changed = bool(nrep.get("changed") or anchor_added)
    info = {
        "changed": changed,
        "anchor_added": anchor_added,
        "skip_reason": skip_reason,
        "normalized_fields": nrep.get("changed_fields", []),
        "family": prof.get("family"),
        "source": prof.get("source"),
        "paid_token": prof.get("paid_token"),
    }
    return out, info
