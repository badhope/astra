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