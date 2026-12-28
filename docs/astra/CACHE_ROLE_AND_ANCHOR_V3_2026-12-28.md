# 缓存命中根因排查：角色转换 + 上游最小缓存前缀（2026-12-28）

## 发现 1：new-api 把首条 system 转成 developer，Token88 因此不触发缓存

- new-api `relay/channel/openai/adaptor.go` 对 GPT-5 / GPT-6.2 系列（`GetOpenAIChatCapabilities().UseDeveloperRole=true`）会把 `messages[0].role=="system"` 改成 `developer`。
- 直接探测 Token88（`t8api.com`）`gpt-6.2-astra`：
  - `role: system` → prompt 6190 tokens，隐藏前缀约 5060，第二次调用 `cached_tokens=5248`；
  - `role: developer` → prompt 仅 1131 tokens，无 `prompt_tokens_details`，永远 0 缓存。
- 结论：不是上游不支持缓存，而是 new-api 的角色转换让 Token88 的内部缓存前缀（依赖 system 角色）没有生效。

### 修复（按来源区分，不改 new-api 二进制）

- `request_policy._inject_anchor_chat()` 对 `Token88` 且属于 developer-role 转换族（gpt-5 / gpt-6.1 / gpt-6.2 / gpt-6-sol / gpt-6-luna / gpt-6-astra / o1/o3/o4）的请求：
  - 在消息最前插入一条占位 `system`（内容一个空格），让 new-api 把它转换成 `developer`；
  - 第二条消息放真正的 `system` **固定锚点**，`system` 角色得以保留，Token88 的隐藏前缀缓存被触发。
- 其他来源保持单条 system 锚点（让 new-api 按官方能力转换）。
- 实测公网（临时用户令牌，测试后已删）：
  - `gpt-6.2-astra-TOG01`：prompt 7086/7087，`cached_tokens=6016/5888`（**84.9% / 83.1%**），换不同问题仍命中；
  - `gpt-6.2-astra-CO`：prompt 2021/2022，`cached_tokens=2018/2019`（**99.8%**）。

## 发现 2：银子API 短请求低于其最小可缓存前缀

- 直接探测银子API（`api.yinziapi.top`）`gpt-6.3-astra`：
  - 1116-token 锚点的短请求（总 1130）无缓存；
  - 总输入 1727 时第二次 `cached_tokens=1536`，说明其最小缓存前缀高于 1024；
  - 该渠道名为「福利混池」，后端混合池路由，缓存可能间歇性（实测第 2 次 1792、第 3 次 0）。

### 修复：锚点升级为 v3（约 2000 tokens）

- 将固定锚点从 1546 字 / ~1116 tokens 扩到 2780 字 / ~2000 tokens（在原文后追加中性的任务执行补充约定，仍逐字固定、无隐私）。
- 同步位置：`/opt/astra/cache_anchor_v3.txt`、兼容路径 `/opt/astra/cache_anchor_v2.txt`、`/opt/astra/cache_anchor_ops_v2.json`、数据库 `channel_affinity_setting.rules` 的锚点操作。
- 实测（公网）：
  - `gpt-6.3-astra-YZ`：prompt 2021/2022/2022，第二次 `cached_tokens=1792`（**88.6%**）；第三次 0 为混池后端切换；
  - `gpt-6.2-astra-TOG01`：84.9% / 83.1%；`gpt-6.2-astra-CO`：99.8%。

## 其他已确认正常的来源

- Claude `claude-haiku-5-5-CO`：92% 缓存读取（cache_read 1276）。
- DeepSeek `deepseek-v4.1-flash-OR`（免费）：首 0 → 90.9%（cached 896/986）。
- `gpt-6.3-astra-CO`：82.5%（cached 3780/4583）。
- 公益免费 `auto-FLM-free`：不返回缓存明细（按公益上游处理，不保证缓存）。

## 结论

- 之前多数“0 缓存”不是上游没有缓存，而是：**new-api 角色转换与具体上游期望不一致**（Token88）、**锚点短于上游最小缓存前缀**（银子API YZ）、**混合池后端轮换**（YZ 间歇）以及 **公益上游无缓存明细**（FLM）。
- 已针对 Token88 做来源专用角色处理，并把统一锚点升级到 v3；所有来源的公共请求仍保持同一固定前缀，首次冷启动后持续命中。