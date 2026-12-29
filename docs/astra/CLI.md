# Astra Agent 命令行（`astra-agent`）

`cmd/astra-agent` 提供交互式终端会话、非交互 CI 执行、检查点差异导出与本地应用、shell 自动补全等能力。

## 登录

```bash
astra-agent login --base https://astra.badhope.top --username 你的用户名
```

令牌保存在 `~/.config/astra-agent/config.json`（0600）。脚本/CI 可用环境变量 `ASTRA_AGENT_BASE`、`ASTRA_AGENT_TOKEN`（旧名 `XJ_AGENT_*` 仍兼容）；`ASTRA_AGENT_TOKEN` 以 `astraci_` 开头时自动走项目级 CI 接口。

## 交互式会话：`astra-agent tui`

```bash
astra-agent tui --project 12 --mode guarded --timeout 900
```

- 直接输入任务描述：创建任务并实时显示步骤、状态与结果；遇到审批或 Agent 提问时在当前终端交互处理，结束后回到会话。
- 行编辑：`←/→` 移动光标，`↑/↓` 浏览历史（最近 200 条保存在 `~/.config/astra-agent/tui_history`），`Tab` 补全斜杠命令与模式参数。
- `Ctrl-A/E` 行首/行尾，`Ctrl-U/K` 删除光标前/后，`Ctrl-W` 删除词，`Ctrl-C` 取消当前行，`Ctrl-D` 或 `/quit` 退出。
- 会话配置只在本次进程内生效，不修改默认模型或服务端设置。

会话内命令：

| 命令 | 作用 |
| --- | --- |
| `/project [ID\|名称\|off]` | 查看或切换项目工作区 |
| `/model [名称]`、`/group [分组]` | 查看或设置模型与分组（`default` 恢复服务端默认） |
| `/mode [plan\|edit\|build\|guarded\|yolo]` | 查看或切换权限模式 |
| `/allow [域名...\|clear]` | 设置本会话任务的额外网络白名单（最多 20 个，校验规则同任务接口） |
| `/goal [目标\|验收标准\|off]` | 开启 Goal 验收闭环；目标与验收标准用 `\|` 分隔 |
| `/tasks`、`/open <ID>`、`/watch <ID>`、`/stop <ID>`、`/resume <ID>` | 查看列表、详情、实时跟踪、停止或断点续跑任务 |
| `/approve <ID> [--remember]`、`/deny <ID>`、`/answer <ID> <回答>` | 处理审批与提问 |
| `/checkpoints <ID>`、`/diff <ID> [--apply] [--dir 目录]` | 查看检查点与差异，或把改动应用到本地目录 |
| `/clear`、`/help`、`/quit` | 清屏、帮助、退出 |

`tui` 需要真实终端；脚本、CI 或管道输入请使用 `astra-agent run` / `astra-agent exec`。CI 令牌不支持交互式会话与审批（`approve` / `answer` 会被拒绝，需在网页端处理）。

## 非交互执行：`astra-agent exec`

```bash
printf '修复登录接口的空指针并运行测试' | astra-agent exec --project 12 --mode build --json
astra-agent exec --project 12 --goal "接口返回 200" --acceptance "测试通过" "修复登录接口"
```

默认输出完整 JSON，适合脚本与 CI；不进行任何交互提问。`--allow-domain` 可重复指定任务级额外出站域名。CI 令牌同样支持 `--goal` / `--acceptance`，无需填写模型与分组（由令牌配置决定）。

## 检查点、diff 与本地应用

```bash
astra-agent resume 42 --extra-steps 10
astra-agent checkpoints 42
astra-agent diff 42 --stat
astra-agent diff 42 --checkpoint 1732...-5
astra-agent diff 42 --apply --dir ~/code/my-repo
```

- `checkpoints` 列出任务的全部检查点（旧 → 新），包含步骤、动作、文件数与是否完整。
- `diff` 默认以任务开始时的 `start` 检查点为基准，比较到当前工作区；可用 `--checkpoint` 换基准、`--against <ID|current>` 改为检查点之间的比较。
- 默认输出每个文件的 unified diff；`--stat` 只输出文件统计；`--json` 输出完整结构（不能与 `--apply` 同时使用）。
- `--apply` 把差异组装为标准 git patch 并应用到 `--dir`（默认当前目录）：
  - 位于 Git 仓库时使用 `git apply --whitespace=nowarn`，原子应用；不是 Git 仓库时使用 `patch -p1 --batch --forward`，先 `--dry-run` 再正式应用。
  - 不自动 commit，应用后请检查并自行提交。
  - 二进制文件、diff 被截断/过大、空 diff、包含空白/控制字符的路径会被拒绝应用，避免产生不完整改动。
  - 本地文件与检查点基准不一致时应用会失败且不产生部分修改；此时可先用 `git status`/`git diff` 检查，或改用任务分支合并 / PR 流程。
  - 服务端 diff 以 LF 文本生成；CRLF 文件可能无法直接应用，建议使用任务分支合并。

## shell 自动补全

```bash
# bash
mkdir -p ~/.local/share/bash-completion/completions
astra-agent completion bash > ~/.local/share/bash-completion/completions/astra-agent

# zsh（确保 fpath 包含该目录）
astra-agent completion zsh > "${fpath[1]}/_astra-agent"
rm -f ~/.zcompdump; compinit

# fish
astra-agent completion fish > ~/.config/fish/completions/astra-agent.fish
```

补全覆盖全部子命令、`--mode` / `--decision` 等枚举值与常用参数；`astra-agent completion` 本身也会补全 `bash|zsh|fish`。
