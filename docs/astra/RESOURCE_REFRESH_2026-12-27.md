# 2026-12-27 资源盘点、模型实测与免费媒体接入（v1.12.0）

本轮把历史积累的公益站、免费密钥、余额池和免费图片/视频能力统一收口到 Astra 的线上状态，并完成一次全量模型实测与毛利修复。

## 1. 免费图片与视频

### Agnes 免费图片

- 模型：`agnes-image-2.5-flash`、`agnes-image-2.1-flash`（免费分组 + 各公开分组）。
- 调用：`POST /v1/images/generations`，OpenAI Images 兼容。
- 验证：经 Astra 使用免费分组令牌实测均返回 200，约 8.6–8.8 秒，返回 Agnes CDN 图片 URL。
- 计费：`ModelRatio=0`、`CompletionRatio=1`，不收 `ModelPrice`（免费模型不能写 0 元固定价）。

### Agnes 免费视频

- 模型：`agnes-video-2.5-flash`。
- 插件：`plugins/tasks/agnes/plugin.js`（任务插件 `agnes` v1.0.0，`openai_video` 协议）。
- 调用：`POST /v1/videos`，查询 `GET /v1/videos/:id`，内容 `GET /v1/videos/:id/content`。
- 参数：`seconds` 4–12 秒；`size` 720P；`mode` 可自动识别 `text` / `keyframe` / `reference`；`aspect_ratio` 默认 16:9。
- 验证：经 Astra `POST /v1/videos` 提交任务 `task_hnnYeBHpmD1sFG6dASReGvpqx8Z1qImB`，任务状态 `SUCCESS`、进度 100%，`/content` 返回 `video/mp4` 200；上游任务与媒体 URL 均已落库。
- 注意：OpenAI Videos 兼容路径是 `/v1/videos`；`/v1/video/generations` 目前返回 400（插件 usage 枚举校验差异），不要按旧路径调用。
- 计费：限时免费 720P（`ModelRatio=0`、`CompletionRatio=1`，无固定价）。

### 未接入的候选

- Pollinations 匿名图片接口可用但仅约每 45 秒 1 张、稳定性较弱，暂不进入免费主池。
- fal.ai 网页每日额度需要登录控制台领取、API Credits 为 $0 且需要绑卡，当前不能直接作为 API 渠道接入。

## 2. 免费池与签到

- 清理 16 个失效渠道与 31 个死免费别名；保留的免费池共 39 个模型（含免费文本、Agnes 图片与视频）。
- `probe_free.py` 已支持免费图片模型通过 Images 接口实测、视频模型读取最近成功任务记录；最近一次探测 36/39 正常，3 个偶发失败为上游 429/空返回，属瞬时可用性波动。
- 签到自动化：`astra-auto-checkin.timer` 每日 00:05（Asia/Shanghai）执行 `/opt/astra/checkin_auto.py`；`astra-checkin-reminder.timer` 每日 08:00 发送汇总提醒；`astra-gongyi-accounts.timer` 每日 20:30 同步账号状态。
- 今日已自动签到：可萌 api456、VectorGate、Gcmod、VCAI；玖观今日已签到并领取 138,055 额度（密码已修复同步）。
- 人工项/阻塞项：星见雅（人机验证）、新疆幻城（微信小程序答题）、WoofAPI（Turnstile）、渡舟AI（需邀请 2 人）、rua.chat（欠款）、CaMeL（身份认证）、橘子API（登录会话满）、肖恩AI / SharedChat（登录态过期）、Velunqi（账号异常）。

## 3. 模型可用性与目录

- 全量付费模型实测 269 个：217 正常、52 失败；结合上游复核与并发限流区分后，清理了所有明确失效渠道与模型别名。
- 新增并实测可用：`claude-sonnet-5-6`、`claude-opus-5-6`（渠道 TOG05 / Claude-kiro，均 200）；
- 7 个按次图片模型（`gpt-image-2.5/2.6` 系列）实测可用；
- Kilo 免费池新增 `intellect-4-KL`、`lfm-3-1.7b-KL`，均 200；
- 当前公开模型定价 202 条（含 39 个免费分组模型）；模型状态文件同步最新真实实测。

### 已禁用/删除的失效渠道与原因

| 渠道 | 原因 | 处理 |
| --- | --- | --- |
| 19 第三方签到站 xinjianya | Cloudflare 530 origin down | 禁用 |
| 146 / 147 TOG08 / TOG09 | 上游无有效渠道 | 禁用 |
| 207 A6API | 个人智能路由池无活跃候选，且成本高于官方价上限 | 禁用 |
| 209 GcmodAi | 上游 503 暂停服务 | 禁用 |
| 212 渡舟AI | 上游余额不足 | 禁用，需充值/邀请解锁 |
| 213 API520 | 上游额度 0 | 禁用，需补货 |
| 214 SharedChat | 登录态过期，今日 Codex 额度未领取 | 禁用，需重新登录 |
| 96 RelayCore 生图对话 | 上游分组不支持 `gemini-nano-banana-3` | 删除 |
| 其余历史失效渠道 | 403/封禁/无分组权限/余额清零 | 已清理 |

### 后续需要人工/补货关注

- A6API 需恢复活跃上游商家并重新核价；
- 渡舟AI、API520、SharedChat、GcmodAi 需重新登录/补余额/等上游恢复后再评估；
- 玖观上游偶发 `balance circuit open`，已移除当前不可用变体，保留其余可用模型；
- Woof 余额本次巡检约 ¥543.7（正常），无需立即充值。

## 4. 毛利与价格修复

- `repair_margins.py` 的 `KNOWN` 渠道成本映射已更新为当前活跃上游渠道与真实分组倍率，不再沿用已删除的旧渠道 50–70。
- 非表达式计费模型：重定价 19 个，下架 15 个在官方价 80% 上限内无法覆盖成本 + 10% 毛利的型号；复跑 dry-run 无待处理项。
- 表达式计费（`billing_expr`）模型：对 51 个模型按最低分组倍率统一补足 10% 毛利（外层系数放大），下架 3 个即使按官方价上限仍亏损的型号；`repair_tiered.py` 与结果报告保留在服务器运维目录，不进入公开仓。
- `refresh_catalog.py` 每分钟同步分组与价格页数据，`cost_watch.py` 每 6 小时继续比对上游价格变动。

## 5. 运维脚本更新

- `probe_free.py`：支持 Image/Video 模型分类、Images 接口复测、视频任务成功记录读取，并把错误详情写入状态。
- `upstream_guard.py`：探针改为 `max_tokens=16`，自动跳过图片/视频专用模型，渠道 base URL 兼容 `/v1` 结尾；最近一轮 67 OK、2 个瞬时超时。
- `checkin_reminder.py`：告警与提醒文案全部改为 Astra 品牌；旧 `auto_checkin.py` / `auto_checkin_config.json` 已删除。
- 旧品牌残留扫描范围与运维文档同步继续清理。

## 6. 本版（v1.12.0）代码与插件

- 新增 `plugins/tasks/agnes/plugin.js`，记录 Agnes 视频任务插件源码。
- `common/model.go`：将 `prefix:agnes-image` 纳入图片生成模型识别，定价接口展示 `image_generation` 端点。
- 版本号更新为 `v1.12.0`，保持正常 SemVer。
- 公开仓不含任何渠道 Key、账号密码、上游成本表或私有运维脚本。