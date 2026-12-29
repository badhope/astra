# Astra 定价、缓存与上线可用性审计（2026-12-27，v1.12.2）

## 结论

- 公开模型 **97** 个：免费 **40**、付费按 token 计费 **47**、按次固定价 **10**（玖观公益池 9 + BMCCA 生图 1）。
- 付费 token 模型 **全部保留线路毛利 ≥ 20%**（按可核验的上游分组倍率 + 官方价基准逐组核算）；默认分组售价均不超过官方价 **40%**，没有 `disc > 50%` 的付费模型。
- **47 个付费 token 模型全部进入 `cache-first` 缓存优先池**，固定前缀实测缓存命中率 **88.66%–99.96%**（均值 96.7%）；`claude-sonnet-5-6` / `claude-opus-5-6` 实测二次命中 94.8% / 92.8%。
- 普通用户链路已实测：发送邮箱验证码、账号密码登录、创建密钥、零额度调用免费模型、有额度调用付费模型、零额度调用付费模型被正确拦截。
- 版本号更新为 `v1.12.2`。

## 修掉的定价逻辑错误

此前 `repair_margins.py` 把渠道名里的上游分组倍率直接当成成本倍率，忽略了「官方价基准倍率 × 上游分组倍率」以及「本站分组倍率会再次打折」，导致：

1. 部分模型在 `universal-ultra` / `saving` 等低价分组按成本卖出甚至亏损；
2. `billing_expr` 阶梯模型的 `ModelRatio` 只记录了内层系数，公开价 = 实扣价的 1/1.4～1/3.2；
3. 一些同款线路因分组不同出现 2–4 倍价差，部分默认价接近官方价。

本次修正：

- 成本统一按 `官方价基准倍率 × 渠道上游分组倍率` 计算；
- 非阶梯模型直接重算 `ModelRatio`；阶梯模型同步重写 `billing_expr` 外层倍率与 `ModelRatio`，让展示价与实扣一致；
- 按最低可用分组保 **20%** 毛利，只保留让默认分组价 ≤ 官方 40% 的分组；
- 移除 27 个无法核验成本/余额异常/缺乏缓存证据的付费渠道；清理 59 个仅剩内部能力的旧模型与 123 条旧 `models` 记录；
- 合并高价同款线路：同 base 仅保留最低价及 1.5 倍以内的线路，删除超出部分；所有价格由服务端实时重算并回读校验。

## 目录清洗

- 付费 token 模型从 83 个精简到 47 个：
  - 删除 2 个实测命中 < 0.85 的模型（`gpt-6.3-astra-TOG02` 0.798、`codex-auto-review-TOG03` 0.736）；
  - 删除 2 个更低命中别名（`gpt-6.2-astra-TOG01` 0.850、`gpt-6.2-astra-TOG03` 0.821）；
  - 删除 3 个最低价仍超官方 40% 的模型（`gpt-chat-latest-OLG04`、`kimi-k3.1-pro-OLG13`、`kimi-k3.1-pro-YZG06`）；
  - 其余为高价重复别名，保留低价线路。
- 免费池 40 个模型全部为 0 元成本，未把任何付费成本模型放入免费池；免费模型不出现在 `cache-first`，避免误路由。
- 按次固定价模型 10 个：玖观 9 个保持 ×1.42 成本定价（约 29% 毛利）；BMCCA `gpt-image-2.6-BI` 为 0.13 元/刀成本模式，约 59% 毛利。

## 缓存

- 补齐 `CacheRatio` 40 项、`CreateCacheRatio` 90 项（缺失的 Claude 按 0.1 / 1.25，其余按已配置口径补齐；不覆盖已有正数配置）。
- 重建 `cache-first` 组：47 个模型全部使用实测最佳信道，组倍率 0.145，缓存读取 0.1×；描述同步为 47 款实测高命中模型。
- 生成 `/brand/cache-probe.json` 47 条固定前缀实测命中数据；公开 `/api/pricing` 与模型卡片的缓存命中展示改走探针数据，不再把无外部日志模型显示为「无缓存样本·0%」。
- 公开缓存统计排除内部/自动化账号与低样本（<3000 input tokens）请求，避免旧内部压测与自动化把命中率拉低。

## 上游余额与补货建议（2026-12-27 实测/已核验）

| 上游 / 活跃渠道 | 余额 | 状态与建议 |
|---|---:|---|
| OpenLux（#166/#170/#177） | $46.28 | 充足，暂不补；保留线路毛利 20% |
| Dragon3（#148/#149/#150/#154/#155） | $44.08 | 充足，暂不补；毛利 20% |
| Token88（#139/#142/#143/#144） | $26.77 | 可用约 17 个模型，暂时不用补；低于 $10 再补 |
| xdcn（#162） | $5.68 | **余额偏低，建议补货**；Codex-1 倍率 0.1，按当前价毛利 20% |
| yunzhou（#156/#159） | $7.15 | **余额偏低，建议补货**；ChatGPT 0.08 / Claude-Kiro 0.20，按当前价毛利 20% |
| 玖观公益池（#220） | 约 $4.18 | 不急着现金充；继续每日签到，按次模型约 29% 毛利 |
| BMCCA 生图（#105） | 上次记录 ¥17.05 | 不急着充；0.13 元/刀，约 59% 毛利；大用量前再核余额 |

- **不建议充值**：RelayCore、CodeKey、hubcodex、Leo Studio、CaMeL、VectorGate、ChatAnywhere 付费池、DoCode、狸猫AI、GEN202（成本无法从现行价目核验、缓存证据不足或余额过低，对应付费模型已下架；账户旧余额保留但不继续投入）。
- 补货前提：按 1 元 = 1 美元额度且无加价，按现在 20% 毛利红线能保本；若上游充值汇率高于 1:1、或只有溢价套餐，先不要充。

## 验证

- 普通用户：登录、建 token、免费调用（0 额度）200、付费调用（有额度）200、付费调用（0 额度）403；邮箱验证码发送 200。
- 计费：默认/缓存优先等分组调用额度与 `ModelRatio × GroupRatio` 展示价一致；阶梯模型实扣与展示一致。
- 模型：97 个公开模型全部构建入 `/api/pricing`、`/limits`、`/models` 数据；`cache-first` 47 条能力可用。
- 健康检查：`/api/astra/health` operational。

## v1.12.3 追加修复（真实缓存与 6.3 线路）

- 真实流量暴露：`gpt-6.3-astra-TOG01` 在 2026-12-27 21:59–22:13 的 78 次真实请求（7.58M 输入）实际缓存命中仅 **36.5%**，远低于固定前缀探针的 98.6%。该口径不应作为“实测高命中”对外展示，且该模型是当时唯一在售 6.3 模型。
- 处理：已将 `gpt-6.3-astra-TOG01` 从公开目录与 `cache-first` 下架并清理模型/定价残留；公开目录 **96**（免费 40 / 付费 token 46 / 按次 10），`cache-first` **46**。
- 当时评估：历史 6.3 线路未达 85% 门槛，曾下架全部 6.3；v1.12.4 重新上架 9 条探针达标线路，`OLG01`（真实 74.63%）与 `AS`（真实 62.41%）未达门槛继续下架，`TOG01`（真实 37.3%）与探针垃圾线路一并下架。
- 缓存展示口径改为真实优先：
  - `/api/pricing` 的 `cache_hit_rate` 只来自 `cache_stats.py` 统计的近 30 天真实用户日志（排除 admin、内部/自动化账号、免费模型、样本 < 3000 input tokens）；
  - 固定前缀探针 `/brand/cache-probe.json` 仅作详情/卡片兜底，并明确标注「固定前缀探针」；有真实日志时优先真实日志；
  - 价格卡片文案改为「近30天真实缓存 x%」/「暂无真实样本」，不再把探针值写成实测缓存，也不再显示「无缓存样本·0%」。

## v1.12.4 修复（模型详情探针 / 恢复上游目录 / 真实缓存 / 定价与表达式幂等）

- **模型详情全部报错根因**：`/opt/astra/model_probe_records.py` 把探测后端写死为 `127.0.0.1:3012`，蓝绿切换后 active 端口变化时全部请求连接失败，并在 `model_probe_records.json` 缓存 300 秒错误。已改为运行时读取 `/opt/astra/deploy/active_port`，清空旧错误缓存并重启服务；6.3 全线路及文本模型探测恢复 `ok: true`，Playwright 实测点击模型卡片详情弹窗无 console/page/HTTP 错误。
- **恢复上游与目录**：从 22:24 前完整备份恢复上游渠道与能力，当前 75 个启用渠道、**185 条公开线路（82 个模型卡片：免费 36 / 付费 46）**，涵盖 RelayCore、CodeKey、hubcodex、ChatAnywhere 付费池、DoCode、狸猫、GEN202、Leo、CaMeL 等此前被禁用的上游；抽样探测恢复后的渠道，移除 `VectorGate`（唯一模型上游不支持）、`DoCode` 的失败模型 `deepseek-v4.1-flash-DC` 以及 3 个上游返回 400 的 `gpt-image-2.6-*` 失效生图别名，保留其余可用线路。
- **6.3 系列**：恢复 9 条非垃圾线路：`CH`（默认 ¥1.32/M）、`CO`（¥8.47）、`HUB`（¥7.56）、`RP`/`RR`（¥10.31）、`TOG03`（¥18.25）、`XDG01`（¥7.30）、`YZG01`（¥5.84）、`YZG02`（¥10.95），9 条探测全部 `ok`。`gpt-6.3-astra-TOG01`（真实 80 次/7.9M 输入命中 37.3%）、`TOG02` 等 10 个探针低缓存/高价垃圾线路已下架；`OLG01`（真实 74.63%）与 `AS`（真实 62.41%）未达 85% 高缓存线门槛，继续下架。当前 9 条 6.3 均无足够真实日志样本，不伪造命中率，卡片/详情显示「暂无真实样本」，有探针数据时明确标注「探针缓存」。
- **真实缓存统计**：`cache_stats.py` 只统计活跃付费模型的真实外部用户日志（排除 admin/内部/自动化，样本 input ≥3000 且至少 1 次缓存命中）；当前 `gpt-6.2-astra-CO` 88.12%（3 次）为有效真实样本。`/api/pricing` 只注入真实 `cache_hit_rate`；探针仅作为无真实样本时的兜底展示，并明确标注「探针缓存」，前端真实优先。`cache-first` 覆盖 118 款付费模型，描述为「真实日志优先，探针仅兜底」，不再把探针值冒充真实命中。
- **定价与毛利**：`repair_margins.py` 改为按默认分组（0.145×）定到 20% 毛利底线，剔除低于成本的 save/economy 等分组；对带倍率的 RelayCore 渠道（#97 0.15×、#101 0.07×、#112 0.07×）纳入成本核验；无法核验成本的渠道保留备份中的原售价，不再批量禁用。默认价回到成本线附近（如 `XDG01` ¥13.23→¥7.30，`YZG01` ¥18.82→¥5.84；6.3 系列最低 ¥1.32/M），已验证渠道保留分组均 ≥20% 毛利。
- **表达式幂等**：修复 `repair_margins.py` 给阶梯 `billing_expr` 重复套括号的 bug（此前 `claude-opus-5-6` 等嵌套 88 层）；新增剥离冗余外层括号并只在规范化表达式变化时写库，当前阶梯表达式均为 1–2 层，连续两次 dry-run 均为 `changes 0`。
- **API 验证**：`/api/status` 返回 `v1.12.4`；`/api/pricing` 返回 185 条线路；`/api/model-probe?model=` 对 9 条 6.3 线路全部返回 `ok: true`；Playwright `/models` 页面显示 82 个模型 / 36 免费 / 185 条线路，1440×900 无网络/控制台错误、无横向溢出，点击 `gpt-6.3-astra` 卡片正常打开详情并显示「探针缓存」标签与保守缓存估算。

## v1.12.5 缓存命中优化与低缓存单线路下架

- **只删具体低缓存线路，不删整个模型家族**：新增 `/opt/astra/cache_prune.py`，按 85% 缓存命中红线检查当前公开的 token 计价付费线路；命中判定优先近 30 天真实外部用户日志（`input_tokens≥30,000` 且 `requests≥3`），否则使用已标注的探针兜底数据（`hit<0.85`）。命中低于 85% 时只删除该 `model_name` 别名（如 `gpt-6.3-astra-XXX`）的 abilities 与探针条目，保留 `gpt-6.3-astra` 基座和其他后缀线路、模型元数据与定价选项（可恢复，不整族删除）。已用临时库模拟低缓存线路验证：仅目标线路 abilities 归零，同族其他线路保持正常。
- **真实缓存统计修复与刷新**：`cache_stats.py` 的 `sample_ok` 不再要求 `cache_requests≥1`，因此全 miss（0%）的真实日志也会如实显示并参与红线判断；`astra-cache-stats.timer` 由每分钟改为每 **15 秒**执行一次并自动运行 `cache_prune.py`；前端价格/缓存数据由 60 秒改为 **15 秒**自动重取，探针兜底数据 30 秒刷新，详情页同步。
- **缓存命中率提升**：共享缓存通道亲和（`shared-cache` const shared，按模型固定上游渠道并注入 `prompt_cache_key`）TTL 由 1 小时延长到 **12 小时**；多通道模型的默认渠道优先级对齐到探针最佳缓存通道（CodeKey #47、hubcodex #81、RelayCore 国模 #93 优先，其他同线路渠道保留为回退）；api 渠道缓存同步周期降为 15 秒（`SYNC_FREQUENCY=15`）。
- **当前数据**：生产当前有真实样本的活跃线路 `gpt-6.2-astra-CO` 命中 88.12%（3 次请求）保留；118 条探针/真实统计均 ≥85% 的线路保留在 `cache-first`（描述已改为「仅保留缓存命中≥85%，真实日志优先，探针兜底，低于85%仅下架该线路」）。此前下架的 6.3 低缓存线路与高成本线路不恢复；当前 9 条 6.3 线路均通过 85% 探针门槛且探测正常。
- **验证**：`cache-stats.json` 更新周期 15 秒、`updated_at` 持续刷新；`/api/status` 返回 `v1.12.5`；`/api/pricing` 仍为 185 条线路；`model-probe` 探测正常；模拟阈值下架测试通过。

### 6.3 实际请求缓存复测（v1.12.5 运营采样）

- 用 6.6k token 固定前缀连续发送 3 次真实 `/v1/chat/completions` 请求，读取上游返回的 `cached_tokens`：
  - `gpt-6.3-astra-CO`（CodeKey #46）：**99.95%**（6623/6626，达到理论上限，仅 3 tokens 未命中）
  - `gpt-6.3-astra-YZG01`（yunzhou #156）：**99.95%**（6628/6631）
  - `gpt-6.3-astra-HUB`（hubcodex #79）：**93.81%**（9472/10097，上游附加约 3.5k prompt 开销，实测命中保持 93.8%）
  - `gpt-6.3-astra-XDG01`（xdcn #162）：首次仅 29.39%，复测新前缀连续 4 次均为 0% → 按单线路下架（同族其他 `XDG01` 线路不受影响）
  - `gpt-6.3-astra-CH`（ChatAnywhere #217）：长上下文请求连续返回上游 403 `insufficient_quota` → 单线路下架并暂停渠道，待补货/签到后恢复
- 同步把剩余 3 条 6.3 的实测缓存值写入探针兜底数据（页面上明确标记「探针缓存」，不冒充真实用户流量），并将 CO 加入 `cache-first`；默认渠道优先级按实测最优固定在 #46 / #79。当前 6.3 在售保留 3 条：CO、HUB、YZG01。

## v1.12.6 实测毛利审计与亏损线路下架（2026-12-27）

- 用上游 `/api/log/self` 实际扣费核对每个公开别名收入（`ModelRatio × 0.145`），发现上游使用 `tiered_expr` 或 CNY 倍率（model_ratio 约为官方基准 7.3 倍）时，此前按「官方基准 × 分组倍率」重定价的假设低估了成本，部分别名实收低于成本：
  - dragon3 #155 国模：`glm-5.2-DRG08`、`kimi-k3.1-pro-DRG08`（成本≈收入 5.8 倍）、`deepseek-v4.1-flash-DRG08`、`MiniMax-M3-DRG08`（≈2.5 倍）
  - dragon3 #148：`gpt-6-luna-DRG01`（≈7.1 倍）；#149：`codex-auto-review-DRG02`（≈1.6 倍）
  - yunzhou #161 国模【稳定】：`kimi-k3.1-pro-YZG06`（3.2 倍）、`minimax-m4-YZG06`（4.4 倍）、`deepseek-v4-flash-YZG06`（4.5 倍）、`deepseek-v4.1-flash-YZG06`（2.8 倍）
  - xdcn #181 国模：`MiniMax-M4-XDG07`（4.9 倍）、`deepseek-v4.1-flash-XDG07`（6.3 倍）
- 处理：脚本 `scripts/ops/fix_loss_lines_20261227.py`（备份 `backups/one-api.db.bak-lossfix-20261227-231759`）下架上述 12 个别名（abilities/models/options/channel models 同步清理），空渠道 #149/#155/#161/#181 置 status=2 保留 Key 与余额；其余渠道/线路不动。
- 新增两条实测正毛利线路：`grok-4.6-DRG07`（#154，MR 1.724138，CR 3，缓存 0.25；实测一次 1255/269 tokens 上游扣 240 quota，本站实扣 300，约 20% 毛利）与 `deepseek-v4-pro-OLG12`（#177，MR 1.594237，CR 3，缓存 0.033333；实测 734/3 tokens 上游 147 quota、本站 172，约 14% 毛利），公网 `/v1/chat/completions` 均 200。
- 另修 `scripts/ops/upstream_discovery.py` 的新模型探测端点（`root` 已含 `/v1` 时不再拼接 `/v1/v1/chat/completions`）。
- 结果：`/api/pricing` 162 条线路、82 个模型卡片；`/api/status` v1.12.5；健康检查 operational。

### CH 线路恢复（按用户要求保留原价）

- 2026-12-27 23:25：按用户要求恢复 `gpt-6.3-astra-CH` 原线路、原能力、原定价（默认分组 ¥1.32/M 输入、¥6.6/M 输出，探针缓存 99.9%）与渠道 #217；同族其他 6.3 不受影响。
- 上游为 ChatAnywhere 免费点数 Key（个人非商业，7 天窗口），点数不足时冷请求会返回 403；实测短请求可命中约 3,480 个隐藏预设提示词缓存（99.7%–100%）。保留使用但随时可能因上游免费点数耗尽而不可用。

## v1.12.6 追加：CaMeL 公益池实际成本=官方价，已下架

- 用 CaMeL（#211）Cookie 会话读取 `/api/user/self` 与 `/api/log/self`：账户组 `default`，`group_ratio=1`，`model_ratio` 即官方价（gpt-6.3-astra=4、gpt-6.2-sol/6.1-sol/6-sol=1、qwen3.8-flash=0.4、deepseek-v4.1-flash=0.5），即成本≈官方标价，并非低价公益池。此前 `-CM` 公开别名按约 2–3% 官方价出售，实测成本是收入的 9–71 倍。
- 处理：脚本 `scripts/ops/fix_camel_loss_20261227.py`（备份 `backups/one-api.db.bak-camel-20261227-232901`）下架 6 个 `-CM` 别名并暂停 #211，保留 Key 与 ≈$6 余额。`/api/pricing` 160 条、健康检查 operational。
- 同批核对：Leo Studio（#210）实测 `gpt 福利分组` 成本/收入 0.29–0.67，毛利 33–70%，保留；VectorGate（#215）备注为 3 折成本 / 35% 官方价，约 14% 毛利，保留。
- hubcodex（枢码）控制台 API 为 `/api/v1/auth/login`，但登录强制 Turnstile 人机验证，无法脚本登录；余额仍待人工登录后读取。

## v1.12.6 追加：低价上游深挖与 CodeKey 真实成本重定价（2026-12-27 23:55）

- **CodeKey 真实成本核验**：用现有 key 调用上游 `GET /v1/usage`，按 `actual_cost / cost` 得到分组倍率：#44 Claude = 0.08x、**#45 Codex 备用1 = 0.06x**、#46 备用2 = 0.10x、#47 备用3 = 0.13x、#113 极速 CodeKey GPT = 0.13x；钱包余额 $16.96。CodeKey 官方充值店（`https://catfk.com/shop/3YA5HL9Q`，CodeKey-余额）1R = ¥1，TokenPrice 亦标注 ¥1=1刀；故 0.06x 实际成本为 **¥0.48/M 输入、¥2.40/M 输出、¥0.024/M 缓存读、¥0.60/M 缓存写**。
- **路由纠偏**：原 #46（0.10x，#46/#47/#113 中最高优）在降价后成本会高于售价，已将 `gpt-6.3-astra-CO` 从 #46/#47/#113 的 abilities 与渠道 `models/model_mapping` 移除，只保留 0.06x 的 #45，并给 #45 补 `cache-first` 能力；其他模型不动。备份 `backups/one-api.db.bak-codekey-co-prune-20261227-235518`。
- **重定价**：`gpt-6.3-astra-CO` 设为 ModelRatio=0.547945、CompletionRatio=5、CacheRatio=0.1、CreateCacheRatio=1.25；gpt-economy 组 **¥0.64/¥3.20（毛利 25%）**、缓存读 ¥0.064、缓存写 ¥0.80，gpt-default/cache-first 组 ¥1.16/¥5.80；`/api/pricing` 描述更新为 `本站 ¥0.64/¥3.20 · 约官方 1.1%`。备份 `backups/one-api.db.bak-codekey63-20261227-235248`。
- **缓存与实扣验证**：直连 #45 以 4.2k 字符固定前缀 3 连发，prompt 6348，第 2/3 次 cached 5911 = **93.12%**（≥85%）。通过公网 #45 小请求（3465 prompt / 5 completion，cached 3334）实测成功：日志 `model=gpt-6.3-astra-CO channel_id=45`，实扣 16 quota，测试用户已清理；`cache-probe.json` 中该线路兜底值由旧 #46 的 99.95% 改为保守 93.12%。
- **其他低价站实测（本轮真实注册）**：
  - `tk.8t.chat`：已注册 `badhope2026`，`openai-plus` 0.05x 约 ¥0.40/¥2.00/M（缓存 ¥0.02），无签到/无注册赠额，最小充值 ¥1，在线支付关闭（外部 `pay.ldxp.cn/shop/8token`），未充值未实测；若用户支付 ¥1 后可接入测试。
  - `ai.lgdfort.com`：已注册 `badhope2026`，`gpt-codex` 0.05x 约 ¥0.40/¥2.00/M，但签到赠额仅限 `Free` 组（gpt-6.3 不可用），需充值才能调用。
  - `ai.qiqiapi.top`：注册赠 $0.10，`gpt-特惠` 0.05x 约 ¥0.40/¥2.00/M；实测 6.3 响应 200，但重复 6.5k/9.9k prompt 缓存命中 **0%**、prompt 数异常增长且输出异常，**因缓存不达标拒绝接入**。
  - 其他问卷/公益站（ChatflowsAI、OmniAI、12ZX、OpenMinds）仍被邀请码 / Turnstile 阻挡；不绕过。
- **后续更低成本**：如能取得 CodeKey **Codex.特惠分组 0.04x** key（需控制台创建，注册有 Turnstile），成本可降至约 ¥0.32/¥1.60，售价可再降至约 ¥0.42/¥2.10（25% 毛利）。

## v1.12.7 更正：1:1 额度口径下 12 条「亏损」线路复测全部为正毛利，已恢复

- **错误原因**：`fix_loss_lines_20261227.py` 用上游 `/api/log/self` 的 quota 直接除以 500000 当作 USD，再与本站按 USD 计的收入比较。实际这批上游（Dragon3 / 云舟 / xdcn，与 CodeKey、RelayCore 相同）都是 **1 元 = 1 刀** 的 1:1 额度口径（充值 1R 到账 1 刀），不是 7.3 倍的真实美元。少乘了 7.3 的汇率系数，导致 12 条线路被误判为亏损并下架。
- **复测（quota ÷ 500000 = 元，收入 × 7.3 换算为元）**：kimi-k3.1-pro-DRG08 20.0%、glm-5.2-DRG08 20.0%、deepseek-v4.1-flash-DRG08 65.7%、MiniMax-M3-DRG08 66.1%、gpt-6-luna-DRG01 30–36%、codex-auto-review-DRG02 78.4%、kimi-k3.1-pro-YZG06 55.8%、minimax-m4-YZG06 40.1%、deepseek-v4-flash-YZG06 36.6%、deepseek-v4.1-flash-YZG06 58.4%、MiniMax-M4-XDG07 33.4%、deepseek-v4.1-flash-XDG07 14.3%。全部为正，无需下架；其中 8 条 delist 前原本就只在 internal 组、不公开（恢复后保持原样），公开的 4 条（codex-auto-review-DRG02、MiniMax-M3-DRG08、glm-5.2-DRG08、kimi-k3.1-pro-DRG08）已回到 `/api/pricing`。
- **处理**：`scripts/ops/undo_loss_fix_20261228.py --apply`（备份 `backups/one-api.db.bak-undolossfix-20261228-003156`）按备份 `one-api.db.bak-lossfix-20261227-231759` 恢复 12 条别名的 abilities / models / options（ModelRatio、CompletionRatio、CacheRatio、CreateCacheRatio、billing_expr、billing_mode）与 5 个渠道的 models / model_mapping / status=1。`/api/pricing` 165 条线路。
- **CaMeL 结论不变**：同口径重算（quota/500000 元 vs 收入×7.3）仍是负毛利（gpt-6.2-sol −47.5%、gpt-6-sol −302.6%、qwen3.8-flash −332.7%、gpt-6.1-sol −506.1%、deepseek-v4.1-flash −877.9%），维持 #211 暂停与 6 个 `-CM` 别名下架。
- **其余上游复核（1:1 口径）**：
  - RelayCore：`/v1/usage` 分组倍率 #32 Kimi 0.25、#33 DeepSeek 0.20、#39/#89 0.05、#90 0.08、#91 0.25、#93 0.14、#95 0.055、#97 0.1513、#101/#112 0.07；余额 $95.41。按 1:1 口径 gpt-6.3-astra-RC（0.07x）成本 ≈¥0.56/M、售价 ¥5.11/M（毛利 ~89%）；#32 kimi-k3.1-pro 成本 ¥0.44/M、售价 ¥2.29/M（毛利 ~81%）；#91 gpt-6-sol 成本 ¥0.50/M、售价 ¥2.75/M（毛利 ~82%）；原先担心的负毛利均为 USD 口径误判。
  - hubcodex：`/v1/usage` 分组倍率 #79 GPT-B 0.40、#80 GPT-C 0.80、#81 GPT-D 0.80；余额 $32.60。gpt-6.3-astra-HUB 成本 ¥3.2/M（B）/¥6.4/M（C、D），售价 ¥7.56/M（毛利 58% / 15%），保留；#80/#81 毛利偏薄，后续可只留 #79 做默认。
  - BMCCA（#105）：`account_cost` 4.43 刀 × 0.13 元/刀 = ¥0.58 / 96 张图，收入 ¥0.54 / 40 次 → 毛利约 55%；余额 88.06 刀（≈¥11.45）。
  - CodeKey：其余 `-CO` 别名（#45 0.06x）成本 6% 官方价，现价 14.5% 官方价，毛利约 59%；gpt-6.3-astra-CO 已在经济组 ¥0.64（毛利 25%）、默认组 ¥1.16（毛利 59%）。

## v1.12.8 按次聊天别名 1:1 修正与清理（2026-12-28 00:45）

- 问题：玖观 #220 上游模型名带 `[次][X]`（X 为按次成本，1 刀=1 元），此前 ModelPrice 按 `X×7.3×1.5` 定价（把刀当 USD），实测 ¥0.27–0.88/次 ≈ 官方 4–14 倍、比同款按 token 线路贵 22–117 倍；DoCode/狸猫/GEN202 的按次池同样贵 6–72 倍 → 没人买单。
- 处理 `scripts/ops/fix_percall_overprice_20261228.py`（备份 `backups/one-api.db.bak-percall-20261228-004210`）：
  - 保留并重定价（成本×1.5，1:1）：`gemini-4-neon-JG` ¥0.12/次、`grok-4.5-JG` ¥0.04/次、`qwen3.8-flash-JG` ¥0.08/次、`gemini-3.8-flash-LM` ¥0.05/次（官方约 1.8 倍）。
  - 下架 12 条按次聊天别名：玖观 6（claude-opus-5-JG、claude-sonnet-5-JG、kimi-k3-JG、glm-5.3-JG、grok-4.7-JG、gemini-3.8-flash-JG）、DoCode 3 条全下、狸猫 `deepseek-v4-flash-LM`、GEN202 2 条全下；清理孤儿 option `claude-opus-4.6-thinking-FK`、`deepseek-v3.2-pro-FK`。
  - 空池渠道 #231 DoCode、#234 GEN202 置 status=2（保留 Key/余额）；#220 留 3 条、#232 留 1 条。图片按次（BMCCA ¥0.013/张、RelayCore ¥0.19/张）不动。
- `/api/pricing` 165 → 154 条；按次聊天仅剩 4 条。充值建议同步更新：Leo Studio（¥0.026，约 2 天，2.3–2.7% 官方价、正毛利）值得续；DoCode / GEN202 不充（已停池）；玖观 ¥4.02 约 11 天，暂不用充。

## v1.12.9 模型广场修复（2026-12-28 01:10）

- **新增线路被拆成独立模型**：新渠道 #235 openlux Codex-Gpt-2 的别名 `gpt-6.3-astra-CG2` 因 `gen_tiers.py` 的 `normalize_base` 正则只认 `[A-Z]{2,4}` 后缀、不认 `CG2`（字母+数字），被当成 `gpt-6.3-astra-cg2` 独立模型排在广场第一张卡（价格 ¥4.29 显得突兀）。已修正则 `-(?:[A-Z]{2,4}\d{0,2})(?:G\d{2})?$`（前端 `fallbackBase` 同步），重新生成 tiers.json：`gpt-6.3-astra` 归并为 7 条线路（经济 CO、标准 CH、优选 CG2、…）；商品数 80 → 79。
- **供应商显示 "AI"**：30 个分组无 vendor（models 表 vendor_id=0 或无该行）→ 在 `gen_tiers.py` 增 `infer_vendor` 按前缀兜底（claude→Anthropic、gpt/codex→OpenAI、gemini→Google、grok→xAI、glm→智谱AI、qwen→阿里云、deepseek→DeepSeek、kimi→月之暗面、minimax→MiniMax、agnes→Agnes 等），无名 vendor 的分组 30 → 9（余下为免费小众模型）。
- **按次模型卡片价格显示 "- / 1M 输入"**：`ModelGroupCard` 对 quota_type=1 的线路走 `formatPrice('input')` 返回 `-`。改为 `formatRequestPrice` 并格式化为 `¥0.12 / 次`（gemini-4-neon-JG 等 4 条按次聊天 + 图片按次统一生效）。
- **翻页太长**：`DEFAULT_PRICING_PAGE_SIZE` 12 → 24，共 4 页（原 7 页）；桌面 1440 / 手机 390 无横向溢出、无 pageerror。
- 部署：`bun run build` 后把 `web/dist` 覆盖到 `/opt/astra/static`（index、icons、js/css/font/image/svg）；实测公网 `/models` 首卡 `gpt-6.3-astra · OpenAI · 7 条线路`，按次卡显示 `¥0.12 / 次`。


## v1.12.10 新低价标的落地：lgdfort 0.05x（2026-12-28 01:30）

- **标的与实测**：`ai.lgdfort.com` `gpt-codex` 分组 0.05x，约 **¥0.40/M 输入、¥2.00/M 输出、缓存读 ¥0.02/M**；支付宝充值 ¥5.00 后实测 `gpt-6.3-astra` 连续 3 次 200，固定前缀 1938 tokens 的第 2/3 次 `cached_tokens=1938`（**100%**），扣费 410/41/41 quota。账号 `badhope2026`（uid 2405），余额约 ¥5；注意未绑定 email/oidc，宽限期至 2026-12-31，到期前需绑定，否则 API relay 受限。
- **Astra 接入**：新增渠道 **#236 [LGD01] lgdfort Codex 0.05x**（`https://ai.lgdfort.com/v1/chat/completions`，status=1，priority=700，模型 `gpt-6.3-astra-LGD`）；abilities 覆盖 `gpt-economy/gpt-standard/gpt-default/cache-first/internal/universal-*`，`models` 表设置 ModelRatio=0.428082192、CompletionRatio=5、CacheRatio=0.1、CreateCacheRatio=1.25；gpt-economy 定价 **¥0.50/¥2.50**（约官方 0.9%，较 CO ¥0.64/¥3.20 再降 22%，成本 ¥0.40/¥2.00，毛利约 20%），`gpt-default/cache-first` 约 ¥0.91/¥4.53；description 已同步。
- **公网验收**：`GET https://astra.badhope.top/api/pricing` 出现 `gpt-6.3-astra-LGD`，描述 `本站 ¥0.50/¥2.50 · 约官方 0.9%`；临时测试令牌通过公网调用 2 次均成功（日志 channel_id=236，prompt 1277，quota 45/5，缓存命中生效），临时令牌已过期清理；未改其他线路/价格。


### LGD 接续：邮箱绑定与毛利测算（2026-12-28）

- **绑定已完成**：LGD 账号通过 `POST /api/verify`（scope `account.binding.bind` → proof_token）→ `POST /api/oauth/email/bind/start` → 邮箱验证码 → `POST /api/oauth/email/bind` 绑定 `3383432254@qq.com`；`/api/user/self` 返回 `binding_compliance.ok=true`，宽限期限制解除，账户余额约 ¥5（quota 2,499,223）。
- **单位成本**：LGD 0.05x，输入 **¥0.40/M**、输出 **¥2.00/M**、缓存读 **¥0.02/M**、缓存写约 **¥0.20/M**（上游 0.05x + cache 0.05）。
- **本站售价与毛利**（当前）：
  - `gpt-economy`：¥0.50/¥2.50，缓存读 ¥0.05、写 ¥0.625；输入/输出毛利率 20%，缓存读/写毛利率 60%/68%。
  - `gpt-default` / `cache-first`：约 ¥0.91/¥4.53（×1.8125），缓存读 ¥0.0906、写 ¥1.133；各项毛利率约 55.9%。
  - 典型高缓存场景（5M input，95% cache hit，0.2M output）：economy 成本 ¥0.595、收入 ¥0.8625、毛利 ¥0.2675（31.0%）；default/cache-first 收入约 ¥1.563，毛利约 ¥0.968（61.9%）。无缓存场景 economy 毛利率 20%。
- **结论**：保持经济组 ¥0.50/¥2.50 作为公开最低价引流（仍为正毛利），默认/缓存优先组按 1.8125× 作为主要利润区；不建议把经济组降到 0.50 以下（会侵蚀毛利）。其他低价站（鑫旺 0.045x 余额 0 且未测缓存、tk.8t.chat 0.05x 余额 0、Velunqi 0.05x 但输出成本 ¥5/M 不具价格竞争力）暂无法验证/不值得上架，本轮只上线 LGD。

## v1.12.10 模型广场表格视图修复（2026-12-28 02:20）

- 问题（`/models?view=table` 表格视图）：`ModelPriceCell` 把整段「官方原价 / 输入约官方% · 输出约官方% / 1亿典型 + 纯输入 + 纯输出 / 分组说明 / CNY / 1M Token」全部塞进「价格」列（列宽 180），行高被撑到 ~500px；同时 `DataTableView` 外框 `overflow-hidden`、没有横向滚动，右侧「分组」列被裁掉看不到。
- 处理：`ModelPriceCellOptions` 增 `compact`，表格列用 compact 渲染（只留 输入 / 输出 两行 + `约官方 x%`）；`PricingTable` 的 `DataTableView` 加 `tableContainerClassName='overflow-x-auto'`；列宽微调（类型 120、价格 150、缓存 100、供应商 110、标签 120）。
- 实测：table 宽 1235 / 容器 818 → 出现横向滚动条，可滑到「分组」列；24 行/页，无 pageerror，桌面无溢出。提交见 git log。

## v1.12.11 失效线路清理（2026-12-28 13:40）

- **ChatAnywhere（#16 / #217）**：`403 7天免费点数不足`（最后一次成功 12-27 23:23）。付费池 #217 的 `gpt-6.3-astra-CH`、`gpt-6.2-sol-CH` 和签到站 #16 的 `deepseek-v4.1-flash-CH` 下架，两渠道 status=2（Key 保留；等 7 天额度窗口重置后可恢复）。
- **lgdfort（#237 / #238，02:31 另一路接入）**：CN-Cheap 组 `503 No available channel for deepseek-v4-flash / mimo-v2.6-flash`，CN-lite 组 `403 用户额度不足 (-0.022272)`——账户余额读出仍有 ¥4.87，但这两组的预扣判定为负。`deepseek-v4-flash-LGD`、`mimo-v2.6-flash-LGD`、`kimi-k2.7-code-LGD` 下架，渠道 status=2。
- 处理：`scripts/ops/delist_dead_lines_20261228.py --apply`（备份 `backups/one-api.db.bak-deadlines-20261228-133558`）；`/api/pricing` 154 → 149 条，79 个模型 / 36 免费 / 43 付费。告警里其余 ERR 都是免费渠道偶发（Kilo、Z.ai、FLM、ZeroLimitAI、新疆幻城）。


## v1.12.12 银子API 0.039x 6.3 线路接入（2026-12-28 14:55）

- **上游**：银子API `api.yinziapi.top` · 分组 `上游3-gpt福利混池`（0.039×；gpt-6.3-astra mr=4/cr=5；缓存读取按输入价 5% 计费）。
- **实测**（充值 ¥2 到账后，同一 key）：
  - 缓存：4–5 万 token 固定前缀，首批稳态 99.97–99.98%，第二批稳态 87.1–90.8%（12 次里 1 次冷启动 miss）；剔除首条冷启动后本轮稳态 token 命中 **89.4%**（366,186 / 409,540）；
  - 缓存计费：48,699 prompt（48,690 cached）扣 394 quota；同长度未命中扣 7,586 quota → 缓存读≈输入价 5%；
  - 稳定：连续 8 次 chat 8/8 成功，平均 4.1s（最大 5.6s），流式 12 chunks + [DONE] 正常；
  - 质量：1234×5678=7006652、strawberry r=3、甲乙水管 12/5 全对，带 reasoning tokens；
  - 备注：福利混池内账号/tokenizer 漂移（同一文本 15.6k–50k tokens），偶发冷启动 miss。
- **接入**：渠道 **#240 [YZ01] 银子API 福利混池 0.039x**（`https://api.yinziapi.top/v1/chat/completions`，status=1，priority=710，`gpt-6.3-astra-YZ` → `gpt-6.3-astra`，group `universal-default,universal-standard,universal-economy,internal`）；abilities 8 行（universal-*/gpt-economy/gpt-standard/gpt-default/cache-first/internal）；options：`ModelRatio=0.33390411`（=0.39/14.6×12.5）、`CompletionRatio=5`、`CacheRatio=0.05`、`CreateCacheRatio=1.25`；description `OpenAI · 官方 ¥58.40/¥292.00 · 本站 ¥0.39/¥1.95 · 约官方 0.7%`；两份 `cache-probe.json` 加入 `gpt-6.3-astra-YZ: hit 0.894 / 89.4%`。
- **定价与毛利**：成本 0.039× → ¥0.312/¥1.56/M；`gpt-economy` **¥0.39/¥1.95**（毛利率 20%，较 LGD ¥0.50 再低 22%）；`gpt-standard` ×1.375 → ¥0.54/¥2.68；`gpt-default`/`cache-first` ×1.8125 → ¥0.71/¥3.53（毛利率约 56%）；缓存读 ¥0.0195/M（成本 ¥0.0156，毛利率 20%）。priority 710 > LGD 700 → 上述分组默认首选切到 YZ（LGD、CO 保留兜底）。
- **验收**：`GET /api/pricing` 147 条，出现 `gpt-6.3-astra-YZ`（enable_groups: gpt-default/gpt-economy/gpt-standard/cache-first）；公网调用 `gpt-6.3-astra-YZ` 返回 `15`，日志 channel_id=240（quota 2，17 prompt / 5 completion，group universal-default）。
- **备份**：`backups/one-api.db.bak-yzline-20261228-145128`。


## v1.12.13 银子API 福利混池其余模型接入（2026-12-28 15:05）

- **背景**：¥20 充值到账（quota 10,958,669）；用「上游3-gpt福利混池」(0.039×) 对分组内其余 14 款模型做固定前缀缓存探针（每款 3 次，120 行材料，剔除首条冷启动后算稳态 token 命中）。
- **探针结果**：
  - **上架 6 款**：`gpt-6.2-astra` 88.9%、`gpt-6-astra` 88.9%、`gpt-6.2-sol` 86.5%、`gpt-6.1-sol` 90.5%、`gpt-6.1-terra` 99.96%、`gpt-5.6-terra` 88.1%。
  - 未上：`gpt-6-sol` 两次复测稳态仅 64.8%（多次冷启动 miss）；`gpt-6-luna` 该组 404 无账号；`gpt-5.3-codex-spark`、`gpt-5.6-sol-openai-compact` 503 全忙；`gpt-5.6` mr=37.5（约官方 1.46×）；`gpt-5.6-sol` 银子 mr=2.5 是官方基准 2.0 的 1.25 倍（实际 0.0488×），repair_margins 按官方基准只能定到成本价（0 毛利），本轮不上。
- **接入**：沿用渠道 **#240**，models 增加 6 个别名（`gpt-6.2-astra-YZ` / `gpt-6-astra-YZ` / `gpt-6.2-sol-YZ` / `gpt-6.1-sol-YZ` / `gpt-6.1-terra-YZ` / `gpt-5.6-terra-YZ`），model_mapping 映射到各自上游模型名；每个别名 abilities 4 行（universal-default / gpt-default / cache-first / internal，priority 710）；`CompletionRatio` 5（5.6-terra 6）；`CacheRatio` 按上游实测缓存折扣（0.05 或 0.1）；`CreateCacheRatio` 1.25；ModelRatio 由 repair_margins 按 20% 毛利统一计算；description 由 refresh_catalog 自动生成。
- **售价（gpt-default / cache-first，毛利率 20%）**：`gpt-6.2-astra-YZ` **¥0.39/¥1.95**（原最低 ¥0.80）；`gpt-6-astra-YZ` **¥0.49/¥2.44**（原 ¥1.00）；`gpt-6.2-sol-YZ`、`gpt-6.1-sol-YZ` **¥0.10/¥0.49**（原 ¥0.13）；`gpt-5.6-terra-YZ` **¥0.10/¥0.59**（原 ¥0.16）；`gpt-6.1-terra-YZ` **¥0.05/¥0.24**（原 ¥0.16）。缓存读价 = 输入价×CacheRatio，同为 20% 毛利。
- **验收**：`/api/pricing` 147 → **153** 条，6 条 `-YZ` 均在 gpt-default/cache-first；公网调用 `gpt-6.2-astra-YZ` / `gpt-6.1-terra-YZ` / `gpt-6-astra-YZ` 均返回 15，日志 channel_id=240（quota 1）；repair_margins dry-run changes 0；两份 cache-probe 已写入对应 hit。
- **备份**：`backups/one-api.db.bak-yzmulti-20261228-150406`。插曲：首次写入把 5.6 系上游倍率误填成 6，`astra-catalog-refresh` 定时器的 repair_margins 已自动纠正为 0.046056 等正确值；`gpt-5.6-sol-YZ` 已删除。

## v1.12.15 低缓存线路恢复与前端警告（2026-12-28 15:40）

- **策略调整**：按用户要求，不再自动下架低缓存线路；`/opt/astra/cache_prune.py` 改为 warn-only 监视器（只写 `/opt/astra/state/cache_low_warnings.json`，绝不删除 abilities / channel models / probe / 定价元数据）。
- **恢复 11 条**：`claude-opus-5-5-TOG04`、`claude-sonnet-5-5-TOG04`、`codex-auto-review-TOG03`、`gpt-5.6-sol-TOG01`、`gpt-6.2-astra-TOG01`、`gpt-6.2-astra-TOG03`、`gpt-6.3-astra-CG2`、`gpt-6.3-astra-OLG02`、`gpt-6.3-astra-TOG01`、`gpt-6.3-astra-TOG02`、`gpt-6.3-astra-XDG01`。恢复至正常分组（`gpt-default` / `claude-default` / `other-default` + `universal-default` + `internal`），不放入 `cache-first`，保留 cache-first 的高命中池定位；缺失的 5 条模型元数据、选项与渠道映射从 `backups/one-api.db.bak-lowwarn-20261228-152156` 补齐。
- **低缓存标注**：`/brand/cache-probe.json` 对低缓存线路标记 `low:true` 与历史说明；有明确历史探针值的保留 `hit`（TOG02 79.8%、codex-auto-review-TOG03 73.6%、gpt-6.2-astra-TOG03 82.1%），无明确探针值的只标警告，不伪造数值。
- **前端**：模型卡片线路徽标显示 `! 低缓存 X%` / `! 低缓存`，卡片标题显示 `! N 条低缓存`，模型详情「性能」页增加 `! 缓存命中偏低` 提示横幅与 `!` 统计值，价格口径/计算器同步标 `!`。阈值 85%。
- **线上验收**：`/api/pricing` 162 条（78 个模型）；11 条全部回归；`/brand/cache-stats.json` 9 个模型，TOG01 真实稳态命中 36.71%、CG2/OLG02/Claude TOG04 0%；`/state/cache_low_warnings.json` 11 条；桌面模型广场首屏可见 `gpt-6.3-astra · 11 条线路 ! 5 条低缓存`、`claude-opus-5-5 · 6 条线路 ! 1 条低缓存`，详情性能页横幅与徽标正常。


## v1.12.14 内置缓存锚点（cache anchor）上线（2026-12-28 15:45）

- **背景**：真人流量缓存偏低——用户 吃不吃马铃薯 109 次 / 14.57M prompt 命中仅 32.6%（每次前缀都不同）。经用户批准，做「网关内置固定前缀」，让 6.3 流量稳定命中同一段前缀。
- **方案**：在 `channel_affinity_setting.rules` 的 `shared-cache` 规则 `param_override_template` 增加 operations：**当请求 JSON 的 `model` 以 `gpt-6.3-astra` 开头且存在 `messages` 数组时**，把一条固定 system 消息（锚点 v2，1546 字 / 实测 1116 tokens）prepend 到 messages 最前；条件不满足（/v1/responses 的 input、Claude 等其它格式或模型）则跳过，不影响其他流量。
- **锚点文件**：`/opt/astra/cache_anchor_v2.txt`；ops 模板：`/opt/astra/cache_anchor_ops_v2.json`。
- **离线测试**：先建 internal-only 通道 **#241 [YZ02] 银子API 缓存锚测试**（alias `gpt-6.3-astra-ANCH` → gpt-6.3-astra，param_override 同 ops，仅 internal 组可见，不进公开目录）：
  - v1（817 tokens）：< 1024 自动缓存阈值，cached 0；
  - v2（1128 tokens，含用户 12 tokens）：5/5 次 `cached_tokens=1125`（99.7%）；
  - 加上 `model` 前缀条件后再测 2 次仍 1128 / 1125。
- **上线**：shared-cache 规则模板加入同一 ops（配置 15 秒热加载生效）。
- **验收**：ops 令牌调 `gpt-6.3-astra-YZ` → prompt 12→**1128**，cached **1125**（99.7%），quota 仍 2；`gpt-6.3-astra-CO` prompt 4580（1116 锚点 + CodeKey 隐藏 ~3452）；`gpt-6-astra-YZ` 不受影响（prompt 12）。
- **影响**：每个 6.3 chat 请求 +1116 tokens（命中按 5% 计费 ≈56 token 当量；首个未命中全价 ≈¥0.0004）；内容为中性 system 协作约定，不改任务语义；未覆盖 /v1/responses（input 格式）与其他模型。用户 0 命中触发缓存红线，CG2、OLG02 两条 6.3 线路已被 cache_prune 下架（/api/pricing 153→151）。
- **备份**：`backups/one-api.db.bak-anchor-20261228-153955`（测试通道）、`backups/one-api.db.bak-anchor-prod-20261228-154530`（上线规则）。

### v1.12.15 追加：按最新定价规范回填低缓存线路（2026-12-28 15:50）

- **最新定价规则落地**：上游成本先核验币种（1:1 人民币额度渠道按 `ratio/FX`，OpenLux USD 计费渠道单独按 USD），所有 token 模型按无缓存最坏情况保留 20% 毛利底线；阶梯/动态模型统一转成含缓存读/写与 12h 缓存项的 `tiered_expr`，展示价与实扣一致；人工审计模型写入 `state/pricing_manual_guard.json`。
- **恢复线路定价归一**：执行 `scripts/ops/fix_pricing_edge_cases.py --apply`（同时把 `gpt-6.3-astra-XDG01` 纳入 `REGEN_EXPR_MODELS`），28 项变更、guard 28 个模型。5 条 6.3 恢复线路按新规范重算：
  - `gpt-6.3-astra-TOG01` ¥0.65/¥3.25（20% 毛利），`gpt-6.3-astra-TOG02` ¥1.50/¥7.50，`gpt-6.3-astra-CG2` ¥4.29/¥21.45，`gpt-6.3-astra-OLG02` ¥5.37/¥26.85，`gpt-6.3-astra-XDG01` ¥1.00/¥5.00；缓存读 0.05、缓存写 2.5，表达式含 `cc` / `cc12h`（上游支持时）。
  - 其余 6 条恢复线路由 `repair_margins.py` 按 20% 无缓存底线校验（`changes 0 drops 0`）：Claude TOG04 ¥0.32/¥1.60、¥0.16/¥0.80，codex-auto-review-TOG03 ¥0.06/¥0.36，gpt-5.6-sol-TOG01 ¥0.32/¥1.92，gpt-6.2-astra-TOG01 ¥0.65/¥3.25，gpt-6.2-astra-TOG03 ¥2.50/¥12.50。
- **缓存策略与低价共存**：`cache_strategy_sync.py` 改为 `warn_not_hide` 策略——低缓存线路保留普通公开分组，不再删除 public abilities；只从 `cache-first` 高命中池移除低缓存模型，并继续把 ≥85% 高命中付费模型镜像进 `cache-first`。`cache_policy_audit.json` 显示 `low_public_kept=11`、`changes=0`。
- **真实/探针分栏**：模型卡片与详情把「真实缓存（近30天外部用户，剔除首条冷启动）」与「探针缓存（固定前缀实测）」分开显示，任一项低于 85% 都加 `!` 警告；成本估算优先真实日志，探针仅在无真实样本时兜底。
- **元数据规范**：恢复 11 条线路的 `vendor/icon/tags/description` 对齐最新实价（OpenAI/Anthropic 图标、官方价、本站价、约官方百分比），不再保留旧描述中的过期价格。
- **验证**：`/api/pricing` 162 条、11 条低缓存全部在公开目录；`cache_low_warnings.json` 11 条；`cache-policy-audit.json` `low_public_kept=11`；`repair_margins.py --dry-run` `changes 0 drops 0`；修复脚本 `fix_pricing_edge_cases.py` 已同步登记到 `scripts/ops/`。

## v1.12.16 模型广场同时展示「真实缓存」与「探针缓存」（2026-12-28 16:05）

- 需求：用户要求把探针缓存与真实缓存都展示（此前是真实优先、探针兜底并只显示一个）。
- 实现：`lib/cache-probe.ts` 新增 `resolveCacheHits()` 返回 `{real, probe, primary}`；`resolveCacheHit()` 继续返回 primary（cost 估算口径不变：真实优先、探针兜底）。
  - 模型列表行（model-group-card）：`真实缓存 92%` 与 `探针缓存 89%` 并列两个 chip；低缓存仍标 `!`（真实 low 用真实值，探针 low 用探针值/note）。
  - 详情性能卡（model-details-performance）：`缓存命中` StatCard 两行 `真实 xx%` / `探针 xx%`。
  - 价格表（model-price-cell）与例子行（pricing/index）：`近30天真实缓存 xx% · 探针 xx%`；无数据显示 `—`。
- 服务端数据：前端读 `/brand/cache-probe.json` → 实际落在 `/opt/astra/static/cache-probe.json`（119 条，缺 CO/RC/YZG01 的探针）；已用 `/opt/astra/static/brand/cache-probe.json`（122 条）覆盖同步（备份 `cache-probe.json.bak-cachepair-*`），如今 CO 88.8 / RC 100 / YZG01 94 均能显示。
- 部署：`cd web && bun run build` → tar（排除 `./brand`，避免覆盖线上运行时探针文件）→ 解包到 `/opt/astra/static`；线上 index 引用 `index.566c998062.js`；无头浏览器验收：列表出现 `! 真实低缓存 0%`、`探针缓存 100%` 等 chip，例子行显示 `近30天真实缓存 92% · 探针 89%`。

## v1.12.17 良心API 福利池 0.06x 5 模型接入（2026-12-28 20:58）

- **充值到账**：用户支付宝扫码 ¥5，20:37 到账 quota 2,500,000；充值单 `USR12122NOlTcNwM1798459896` 状态 success。
- **上游实测**：`open-ai福利`（0.06×）6 个 `/v1/models` 中 `gpt-5.6-sol` 返回 404 未上架；其余 5 款 5487/5491 prompt 稳态缓存 **5484（99.9%）**，3 次调用 2/3 命中 99.9%（首条冷启动 60.6%）。
- **接入**：渠道 **#243 [LX01] 良心API 福利池 0.06x**（`https://liangxinapi.top/v1/chat/completions`，status=1，priority=705，UA 头伪装），5 个别名 `gpt-6.3-astra-LX` / `gpt-6.2-astra-LX` / `gpt-6-astra-LX` / `gpt-6.2-sol-LX` / `gpt-6.1-sol-LX` 一一映射上游原名；abilities：`universal-default` / `gpt-default` / `cache-first` / `internal` 各 5 行。
- **定价（20% 无缓存毛利底线，cache read 0.05/0.1，create cache 1.25，completion 5）**：`gpt-6.3-astra-LX`、`gpt-6.2-astra-LX` **¥0.60/¥3.00**；`gpt-6-astra-LX` **¥0.75/¥3.75**；`gpt-6.2-sol-LX`、`gpt-6.1-sol-LX` **¥0.15/¥0.75**。`repair_margins.py` 已登记 243:0.06，`changes 0 drops 0`。
- **验收**：`/api/pricing` 167 条；5 个 `-LX` 公网调用全部命中 channel_id=243，6.3 稳态 **5479/5482（99.9%）**、其余 **3476/3479（99.9%）**；`gpt-6.2-astra-LX` 8/8 稳定复测（曾一次瞬时上游 403，随后恢复）；`cache-probe.json` 双份写入探针 99.9%。
- **备份**：`backups/one-api.db.bak-lxline-20261228-205553`。

## v1.12.18 tk.8t 福利池 0.05x 5 模型接入（2026-12-28 22:00）

- **充值到账**：tk.8t 在线充值关闭，改走链动小铺购买 10 刀卡密；最低档 10 刀 ¥9.99 + ¥0.30 手续费 = **¥10.29**（订单 `LD2612280LM3Q7`），发货卡密已在 tk.8t `/api/user/topup` 兑换成功，到账 quota **5,000,000**（10 刀）。
- **上游实测**：`openai-plus`（0.05×）分组 5 个模型均 200：`gpt-6.3-astra`、`gpt-6.2-astra`、`gpt-6-astra`、`gpt-6.2-sol`、`gpt-6.1-sol`；另存在 `gpt-6-sol`、`gpt-5.6`、`gpt-6.1-terra`、`gpt-5.6-terra`、`gpt-5.6-sol` 等未接入。带固定 `prompt_cache_key` 的 5424-token 固定前缀稳态缓存（5–10 次均值）：6.3 **87.8%**、6.2-astra **89.2%**、6-astra **87.0%**、6.2-sol **87.1%**、6.1-sol **84.7%**（低于 85%，标 low）。未带 key / 冷启动时网关 2k 锚点实测 82–85%，已如实写入 cache-probe 的 `internal_hit` 与 note。
- **接入**：渠道 **#244 [TK01] tk.8t 福利池 0.05x**（`https://tk.8t.chat/v1/chat/completions`，type=8，status=1，priority=704，UA 头伪装），5 个别名 `-TK` 一一映射上游原名；abilities：`universal-default` / `gpt-default` / `cache-first` / `internal` 各 5 行；`request_policy` 默认通用来源注入 `prompt_cache_key`，生产流量经 logproxy 固定锚点 + 缓存键后 5 模型均 200。
- **定价（20% 无缓存毛利底线，cache read 0.05/0.1，create cache 1.25，completion 5）**：`gpt-6.3-astra-TK`、`gpt-6.2-astra-TK` **¥0.50/¥2.50**；`gpt-6-astra-TK` **¥0.62/¥3.10**；`gpt-6.2-sol-TK`、`gpt-6.1-sol-TK` **¥0.13/¥0.65**；`repair_margins.py` KNOWN 已登记 `244: 0.05`，dry-run `changes 0 drops 0`。6.3 描述沿用 6.2-astra 的实价格式手工写入。
- **验收**：`/api/pricing` 172 条（5 个 `-TK` 均上架，gpt-default / cache-first）；公网 `/brand/cache-probe.json` 可读到 5 个 `-TK` 条目；渠道 244 日志测试 5 模型全部成功；上游余额约 quota 4,909,518（≈$9.82，测试消耗约 $0.18）。
- **备份**：`backups/one-api.db.bak-tkline-20261228-215609`；`repair_margins.py.bak-tk`；`cache-probe.json.bak-tk-*`。

## v1.12.19 两条便宜上游扩展非 GPT 模型（Claude / GLM / Qwen）（2026-12-28 23:05）

- **tk.8t Claude Kiro 9 款上线（#246 [TK02]）**：用 `claude-kiro` 分组创建新 token，经 Anthropic 原生通道（type=14）base_url `http://127.0.0.1:3022/p/tk.8t.chat`；`cache_proxy.py` 的 `INJECT_HOSTS` 增加 `tk.8t.chat` 并重启 `astra-cache-proxy`，向 `/v1/messages` 注入 `cache_control`，实测 `cache_read` 约 2.3k / 输入 2.51k，网关 9 款缓存 **90.5–92.5%**（2 次调用均命中）。模型：`claude-opus-5-5-TK`、`claude-fable-5-2-TK`、`claude-fable-5-1-TK`、`claude-fable-5-TK`、`claude-opus-5-TK`、`claude-opus-4-8-TK`、`claude-opus-4-7-TK`、`claude-opus-4-6-TK`、`claude-sonnet-5-TK`。`claude-sonnet-5-5` 对非默认 temperature 返回 400，暂未上。
- **实际成本口径修正**：tk.8t `claude-kiro` 标称 0.09x，但用真实日志反算有效为 **0.10x**（官方 USD 价×0.10）；`repair_margins.py` KNOWN 记 `246: 0.10`，9 款售价：opus-5-5 **¥0.50/¥2.50**、fable-5-2 **¥1.00/¥5.00**、fable-5-1/fable-5 **¥1.25/¥6.25**、opus-5/4-8/4-7/4-6 **¥0.62/¥3.10**、sonnet-5 **¥0.25/¥1.25**（按无缓存 20% 毛利底线）。
- **良心API 国模 2 款上线（#247 [LX03] 0.15x）**：分组 `低价国模2`（描述“全天在线高稳定，95% 缓存”），`glm-5.3-LX` 与 `qwen4-max-LX` 各 6 次直测全部 200；稳态缓存 1344/1355（99.2%）/ 1280/1425（89.8%），网关 97.0% / 85.5%。售价 **glm-5.3-LX ¥1.50/¥5.25、qwen4-max-LX ¥1.87/¥5.61**（按 CNY 官价×0.15 成本 + 无缓存 20% 毛利手算，已加入 `state/pricing_manual_guard.json`，避免现有 CNY 官价公式少算 FX 导致亏损）。
- **验证与清理**：`/api/pricing` 183 条，新增 11 条均可见（Claude 9 + 国模 2）；`/brand/cache-probe.json` 已写入直测/网关数据；5 个 `-TK` GPT + 9 个 `-TK` Claude + 2 个 `-LX` 国模全部出现在 public pricing；`repair_margins.py` dry-run `models_audited 144 changes 0 drops 0 errors []`。
- **失败未接入**：良心API `特惠Claude-kiro` 0.06x 5 款初测缓存 95%，随后所有请求读超时（new-api 重试 245->245->245，3 分钟 `upstream error: do request failed`），已删除临时渠道 #245、5 个 `-LX` Claude 模型、abilities 与定价项；`福利国模` 3/6 模型 503；`awsq-free` 返回 53k–67k 异常 prompt 且 cache 仅约 48%，未接；`gemini官逆` usage 不计系统前缀、缓存无法验证，未接。tk.8t `ds-wb`、`GLM` 组全部 503，未接。
- **备份**：`backups/one-api.db.bak-extra-lines-20261228-225113`、`backups/one-api.db.bak-extra-adjust-20261228-230326`；`cache_proxy.py.bak-tkhost`；`repair_margins.py.bak-extralines`；`pricing_manual_guard.json.bak-extralines-*`；`cache-probe.json.bak-*`。

## v1.12.20 CNY 官价模型计价口径修复与全量复算（2026-12-28 23:20）

- **问题**：`repair_margins.py` 对非 USD 余额渠道一律用 `KNOWN[ch] / FX` 计成本，只有 USD 官方价的模型适用；CNY 官方价的国产模型被少算 7.3 倍成本，导致部分线路售价低于真实成本。用 LX `低价国模2` 实测账单校验（GLM-5.3、Qwen4-max 上游 quota）后确认。
- **修复**：成本系数改为：`ch in USD_PRICED_CHANNELS or cur == "CNY"` 时取 `KNOWN[ch]`，否则取 `KNOWN[ch] / FX`。CNY 官价按同币种 1:1 计成本，USD 官价继续按 1 CNY=1 USD 额度折算。
- **重算结果**（7 个历史 RN 国模按 20% 无缓存毛利修正）：`MiniMax-M4-RN` ¥1.02/¥3.95；`deepseek-v4-flash-RN`、`deepseek-v4.1-flash-1214-RN`、`deepseek-v4.1-flash-RN` ¥0.50/¥2.00；`glm-5.3-RN` ¥1.40/¥4.90；`glm-5.3-flash-RN` ¥0.14/¥0.49；`kimi-k3-RN` ¥6.25/¥32.69；`kimi-k3.1-pro-RN` ¥4.06/¥21.24。`glm-5.3-LX` 0.70855 与 `qwen4-max-LX` 0.885687 已移出 `state/pricing_manual_guard.json`，由统一公式继续计算，价格保持 ¥1.50/¥5.25 与 ¥1.87/¥5.61。
- **校验**：公网 `/api/pricing` 描述已刷新；`repair_margins.py` dry-run `models_audited 144 changes 0 drops 0 errors []`；`refresh_catalog.py` `ratio_changed=0 desc_changed=0`；数据一致性清理与运维脚本入仓见 `QUALITY_AUDIT_2026-12-28.md`「运维与定价口径收口」。
- **备份**：`repair_margins.py.bak-cnyfix`、`state/pricing_manual_guard.json.bak-cnyfix-*`、`backups/one-api.db.bak-cleanup-20261228-231456`。
