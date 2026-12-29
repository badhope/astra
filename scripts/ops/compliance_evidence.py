#!/usr/bin/env python3
"""采集 Astra 合规审计用的只读、脱敏证据（仓库/CI/公开健康端点）。

不读取环境变量中的密钥，不调用需要登录的接口，也不输出服务器路径或凭据。
示例:
  python3 scripts/ops/compliance_evidence.py --output ./compliance-evidence.md
  python3 scripts/ops/compliance_evidence.py --base-url https://astra.badhope.top --output ./health-evidence.md
"""

from __future__ import annotations

import argparse
import hashlib
import json
import re
import subprocess
import sys
import urllib.request
from datetime import datetime, timezone
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]

CONTROL_FILES = [
    "VERSION",
    "AGENTS.md",
    "docs/astra/compliance/README.md",
    "docs/astra/compliance/CONTROL_MATRIX.md",
    "docs/astra/compliance/POLICIES.md",
    "docs/astra/compliance/EVIDENCE_COLLECTION.md",
    "controller/astra_saml.go",
    "controller/twofa.go",
    "controller/passkey.go",
    "middleware/audit.go",
    "middleware/auth.go",
    "middleware/access_token_routes.go",
    "middleware/rate-limit.go",
    "model/token_key_cipher.go",
    "model/user_access_token.go",
    "cmd/astra-egress-proxy",
    "controller/astra_health_controller.go",
    ".github/workflows/ci.yml",
    ".github/workflows/electron-build.yml",
    ".github/workflows/vscode-extension.yml",
]

LOCK_FILES = [
    "go.sum",
    "web/bun.lock",
    "electron/package-lock.json",
    "vscode-extension/package-lock.json",
]


def run(cmd: list[str]) -> str:
    try:
        return subprocess.run(
            cmd, cwd=ROOT, check=False, text=True, capture_output=True, timeout=20
        ).stdout.strip()
    except Exception as exc:  # pragma: no cover - 仅命令不可用时
        return f"unavailable: {exc}"


def sha256(path: Path) -> str:
    if not path.is_file():
        return "missing"
    h = hashlib.sha256()
    with path.open("rb") as f:
        for chunk in iter(lambda: f.read(65536), b""):
            h.update(chunk)
    return h.hexdigest()


def workflow_actions() -> list[tuple[str, int, list[str]]]:
    out: list[tuple[str, int, list[str]]] = []
    workflows = ROOT / ".github" / "workflows"
    if not workflows.is_dir():
        return out
    pinned = re.compile(r"@[0-9a-f]{40}$")
    for path in sorted(workflows.glob("*.y*ml")):
        unpinned: list[str] = []
        count = 0
        for line in path.read_text(encoding="utf-8", errors="replace").splitlines():
            m = re.search(r"uses:\s*([^\s#]+)", line)
            if not m:
                continue
            ref = m.group(1)
            if ref.startswith("./") or ref.startswith("docker://"):
                continue
            count += 1
            if not pinned.search(ref):
                unpinned.append(ref)
        out.append((str(path.relative_to(ROOT)), count, unpinned))
    return out


def sanitize_health(data: dict) -> dict:
    """只保留对审计有用的状态字段，避免输出用户/路径/服务器敏感信息。"""

    def pick(obj: object, keys: set[str]) -> object:
        if isinstance(obj, dict):
            return {k: v for k, v in obj.items() if k in keys and not isinstance(v, (dict, list))}
        return obj

    result: dict[str, object] = {
        "status": data.get("status"),
        "version": data.get("version"),
        "uptime_hours": data.get("uptime_hours"),
        "time": data.get("time"),
    }
    for section in ("database", "backup", "restore_drill", "disk", "memory"):
        val = data.get(section)
        if isinstance(val, dict):
            result[section] = pick(
                val,
                {
                    "status",
                    "ok",
                    "success",
                    "verified",
                    "last_ok",
                    "age_hours",
                    "size_mb",
                    "used_percent",
                    "available_percent",
                },
            )
    return result


def fetch_public(base_url: str) -> list[tuple[str, str]]:
    base = base_url.rstrip("/")
    rows: list[tuple[str, str]] = []
    for endpoint in ("/api/status", "/api/astra/health"):
        url = f"{base}{endpoint}"
        try:
            req = urllib.request.Request(url, headers={"User-Agent": "astra-compliance-evidence/1.0"})
            with urllib.request.urlopen(req, timeout=15) as resp:
                raw = resp.read(2 * 1024 * 1024)
                payload = json.loads(raw.decode("utf-8", errors="replace"))
                data = payload.get("data") if isinstance(payload, dict) else None
                if endpoint == "/api/status" and isinstance(data, dict):
                    summary = {
                        "success": payload.get("success"),
                        "version": data.get("version"),
                        "system_name": data.get("system_name"),
                    }
                elif isinstance(data, dict):
                    summary = sanitize_health(data)
                else:
                    summary = {"success": payload.get("success") if isinstance(payload, dict) else None}
                rows.append((endpoint, json.dumps(summary, ensure_ascii=False)))
        except Exception as exc:
            rows.append((endpoint, f"unavailable: {exc.__class__.__name__}"))
    return rows


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--output", default="compliance-evidence.md")
    parser.add_argument("--base-url", default="", help="可选：采集公开 /api/status 与 /api/astra/health")
    args = parser.parse_args()

    now = datetime.now(timezone.utc).strftime("%Y-%m-%d %H:%M:%S UTC")
    lines: list[str] = [
        "# Astra 合规证据采集（自动生成，脱敏）",
        "",
        f"- 采集时间：{now}",
        f"- 仓库版本：{run(['git', 'rev-parse', '--short', 'HEAD']) or 'unknown'}",
        f"- 分支：{run(['git', 'rev-parse', '--abbrev-ref', 'HEAD']) or 'unknown'}",
        f"- 工作区状态：{run(['git', 'status', '--porcelain']) or 'clean'}",
        f"- VERSION：{(ROOT / 'VERSION').read_text(encoding='utf-8').strip() if (ROOT / 'VERSION').exists() else 'missing'}",
        "",
        "> 本文件仅含仓库级与公开健康状态事实；生产内部证据请另存受控加密目录，勿提交到公开仓库。",
        "",
        "## 1. 控制相关文件清单（存在性与哈希）",
        "",
        "| 文件 | 状态 | SHA-256 |",
        "| --- | --- | --- |",
    ]
    for rel in CONTROL_FILES:
        path = ROOT / rel
        exists = "存在" if path.exists() else "缺失"
        digest = sha256(path) if path.is_file() else "-"
        lines.append(f"| `{rel}` | {exists} | `{digest[:16] if digest != '-' else '-'}` |")

    lines += ["", "## 2. 依赖锁与供应链哈希", "", "| 文件 | SHA-256 |", "| --- | --- |"]
    for rel in LOCK_FILES:
        path = ROOT / rel
        lines.append(f"| `{rel}` | `{sha256(path)}` |")

    lines += ["", "## 3. GitHub Actions 固定版本检查", "", "| 工作流 | 外部 action 数 | 未固定 40 位 SHA |", "| --- | --- | --- |"]
    for wf, count, unpinned in workflow_actions():
        detail = "无" if not unpinned else ", ".join(f"`{u}`" for u in unpinned)
        lines.append(f"| `{wf}` | {count} | {detail} |")

    lines += [
        "",
        "## 4. 最近提交（抽样）",
        "",
        "```text",
        run(["git", "log", "-10", "--date=short", "--pretty=format:%h %ad %s"]) or "unavailable",
        "```",
    ]

    if args.base_url:
        lines += [
            "",
            "## 5. 公开健康状态（脱敏摘要）",
            "",
            "| 端点 | 摘要 |",
            "| --- | --- |",
        ]
        for endpoint, summary in fetch_public(args.base_url):
            lines.append(f"| `{endpoint}` | `{summary}` |")

    out_path = Path(args.output)
    out_path.parent.mkdir(parents=True, exist_ok=True)
    out_path.write_text("\n".join(lines) + "\n", encoding="utf-8")
    print(f"wrote {out_path}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
