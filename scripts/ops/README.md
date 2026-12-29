# Astra 运维脚本（服务器 `/opt/astra` 对应源码）

本目录保存线上运行的关键运维脚本，仓库为源码来源；修改后需同步到服务器对应路径并执行语法检查。

| 文件 | 服务器路径 | 用途 |
|---|---|---|
| `dispatch.py` | `/opt/astra/ops/dispatch.py` | 统一运维调度器（systemd `astra-ops.timer`，每 5 分钟）：按间隔统一调度模型广场数据、省钱账本、渠道巡检、上游余额哨兵、价格变动、超时订单关闭、模型目录刷新、免费模型探测、日志清理、上游发现、公益账号同步，统一写 `static/ops-status.json` |
| `request_policy.py` | `/opt/astra/request_policy.py` | 网关请求策略：固定缓存锚点注入（锚点文件 `cache_anchor.txt`）与提示词/安全策略 |
| `cache_anchor.txt` | `/opt/astra/cache_anchor.txt` | 唯一一份固定缓存前缀锚点文本 |
| `repair_margins.py` | `/opt/astra/repair_margins.py` | 按上游有效倍率与官方价重算无缓存 20% 毛利价格；CNY 官价与 USD 官价分别按真实币种口径计成本；默认 dry-run，`--apply` 写入 |
| `refresh_catalog.py` | `/opt/astra/refresh_catalog.py` | 刷新模型描述、超官方价保护、触发分组/缓存策略/定价/限额数据构建 |
| `build_limits.py` | `/opt/astra/build_limits.py` | 从 `/api/pricing` 生成 `/limits` 对比数据 |
| `sync_family_groups.py` | `/opt/astra/sync_family_groups.py` | 将模型镜像到各家族公开分组 |
| `cache_proxy.py` | `/opt/astra/cache_proxy.py` | Claude 请求 cache_control 注入代理（3022）；`INJECT_HOSTS` 控制可注入上游 |
| `logproxy.py` | `/opt/astra/logproxy.py` | 公网 API 入口（3001）：限流、日志脱敏、请求规范化与固定缓存锚点 |
| `token_crypto.py` | `/opt/astra/token_crypto.py` | 令牌密钥加密/解密辅助（密钥来自运行环境/本机文件，不写入仓库） |
| `astra-deploy.sh` | `/opt/astra/deploy/astra-deploy.sh` | 蓝绿部署、前端资源同步、切换 active_port、写入 VERSION |
| `gen_stream_conf.py` | `/opt/astra/deploy/gen_stream_conf.py` | 生成 nginx upstream 主备配置 |

常用校验：

```bash
python3 /opt/astra/repair_margins.py            # dry-run，应输出 changes 0 drops 0
python3 /opt/astra/refresh_catalog.py           # 刷新目录/描述/限额
bash -n /opt/astra/deploy/astra-deploy.sh
systemctl is-active astra-api@$(cat /opt/astra/deploy/active_port) astra-logproxy astra-cache-proxy
```

注意：脚本均从数据库与运行环境读取配置，不包含上游密钥、登录密码或 API Key。