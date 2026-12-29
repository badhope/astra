# Astra Agent 沙箱网络与出站白名单

## 目标

- 任务沙箱（`run_command`、后台命令、`run_python`、`read_pdf`）默认使用 bubblewrap 容器级命名空间隔离，且不能直接连接任意网络。
- 只允许通过本机代理 `127.0.0.99:3128` 出站。
- 代理只允许白名单域名、仅 80/443，且解析后的目标 IP 必须是公网 IP。
- 防御 SSRF：拒绝 loopback、RFC1918、CGNAT、链路本地、组播、保留地址及云元数据地址（包括 `169.254.169.254`、`fd00:ec2::254`）。

## 实现

- 代理：`cmd/astra-egress-proxy/`，独立 systemd 服务 `astra-egress-proxy`；旧服务名 `astra-egress-proxy` 已停用（仅保留 binary 软链兼容）。
- 沙箱：`controller/astra_agent_workspace.go` 的 `astraAgentSandboxNetworkProps(taskId)` 给 `systemd-run` 注入：
  - `PrivateNetwork=no`
  - `RestrictAddressFamilies=AF_INET AF_INET6`
  - `IPAddressDeny=any`
  - `IPAddressAllow=127.0.0.99/32`
  - `HTTP_PROXY` / `HTTPS_PROXY` / `ALL_PROXY` 及小写变量指向 `http://127.0.0.99:3128`（任务带额外白名单时带任务级签名令牌）
  - `ReadWritePaths` 额外挂载当前用户隔离的依赖缓存目录
- PDF 解析沙箱固定代码继续保持 `PrivateNetwork=yes` 完全断网。

## 容器级任务隔离（bubblewrap）

- 执行后端由 `ASTRA_AGENT_SANDBOX_BACKEND` 控制：`auto`（默认，有 `bwrap` 时优先容器隔离，否则回退 systemd 沙箱）、`bwrap` / `container`（强制容器隔离，缺少 `bwrap` 直接报错 fail closed）、`systemd`（强制旧 systemd 沙箱，仅排障/兼容用）。
- 生产机需安装 `bubblewrap`（Debian：`apt-get install -y bubblewrap`）。API 与 Worker 任一执行沙箱命令的进程都需要 `bwrap` 在 PATH 中。
- `run_command` 前后台、`run_python`、`read_pdf` 经 `systemd-run` 启动 services 后，由 `bwrap` 在执行进程内创建新的 PID / IPC / UTS / cgroup 命名空间，并 `--cap-drop ALL --die-with-parent --new-session`。
- 文件系统隔离：容器根目录从空 tmpfs 构建，只读挂载 `/usr`（含 Python/Node/Go 运行时与依赖）、白名单 `/etc` 文件（SSL 证书、ld.so.cache、passwd/group、nsswitch、hosts、时区等）；宿主 `/opt`、`/root`、`/var`、`/home`、`/etc/astra-*` 不可见。
- 独立 `/dev`、`/proc`、`/tmp`；任务工作区只绑定到容器内 `/work`，作为唯一可写工作目录；环境变量 `HOME`、`TMPDIR`、`MPLCONFIGDIR` 等宿主工作区路径自动重写为 `/work/...`。
- 依赖缓存目录 `/var/lib/astra-agent-cache/u<用户>`（或 `ASTRA_AGENT_CACHE_ROOT`）按需绑定到容器内同一路径并保持可写，仍按用户隔离。
- 资源与网络控制不变：外层 `systemd-run` 继续提供 `MemoryMax`/`MemorySwapMax`/`CPUQuota`/`TasksMax`/`RuntimeMaxSec` 与 `IPAddressDeny=any` + `IPAddressAllow=127.0.0.99/32`；容器进程不直接获得出站网络，只能经白名单代理访问。
- 验证：`go test ./controller -run 'TestAstraAgentContainer'`；生产可执行 `ASTRA_AGENT_SANDBOX_BACKEND=bwrap` 运行测试，确认容器内 `/opt/astra`、`/etc/astra-token.key`、`/var/lib/astra-agent-runs` 不可见且 `/work` 写入可见。

## 任务级网络白名单

任务创建接口（`POST /api/astra/agent/tasks`）和 CLI（`--allow-domain`）支持 `network_allowlist` 字段：最多 20 个公网域名，仅接受普通完整主机名，拒绝 IP 字面量、通配符、端口、路径和内网保留域名。

- 任务级白名单是**追加**在全局默认依赖白名单之上；未填写时只允许默认白名单。
- API 进程从 `/etc/astra-egress-secret`（可用 `ASTRA_EGRESS_TOKEN_SECRET_FILE` 覆盖）读取共享密钥，为任务签发 HMAC-SHA256 令牌，格式为 `v1.<payload>.<signature>`，载荷仅含任务 ID、附加域名、签发与过期时间（默认 24 小时）。
- 令牌作为代理地址的 Basic 认证密码注入沙箱环境（用户名 `astra-task`）；代理不查询数据库，只校验签名、有效期与域名格式，然后合并全局与任务级白名单。
- 未携带代理鉴权时按全局白名单处理；携带但格式错误、签名无效、过期、密钥未配置时直接返回 `407 Proxy Authentication Required`，不会静默降级。
- 额外域名依然受端口（80/443）与公网 IP 校验约束，不能绕过内网/云元数据拦截。
- `/__health` 返回 `task_allowlist_ready` 表示代理是否已加载令牌密钥。
- 若任务带额外白名单但共享密钥缺失/无效，沙箱命令会明确报错而不是静默忽略白名单。

生成或轮换密钥：

```bash
od -An -tx1 -N32 /dev/urandom | tr -d ' \n' > /etc/astra-egress-secret
chown root:astraegress /etc/astra-egress-secret
chmod 0440 /etc/astra-egress-secret
systemctl restart astra-egress-proxy
```

API/Worker 以 root 读取同一密钥文件，无需额外重启即可生效；轮换后旧任务令牌在最长 24 小时内失效，代理重启后旧令牌立即失效。

## 依赖缓存（pip / npm / go / uv / yarn）

- 缓存根目录：`/var/lib/astra-agent-cache`（可用 `ASTRA_AGENT_CACHE_ROOT` 覆盖），按用户隔离为 `u<user_id>/{pip,npm,go-build,go-mod,uv,yarn,xdg}`，避免跨用户缓存投毒。
- 沙箱通过 `PIP_CACHE_DIR`、`UV_CACHE_DIR`、`npm_config_cache` / `NPM_CONFIG_CACHE`、`YARN_CACHE_FOLDER`、`GOMODCACHE`、`GOCACHE`、`XDG_CACHE_HOME` 使用缓存目录，并将其加入 `systemd-run` 的 `ReadWritePaths`。
- 目录属主为 `astraagent:astraagent`；Worker/API 需要在其 systemd unit 的 `ReadWritePaths` 中加入 `/var/lib/astra-agent-cache`，否则缓存准备失败时任务会自动降级为无缓存执行（不影响正常任务）。
- 容量控制：默认上限 4 GiB（`ASTRA_AGENT_CACHE_MAX_BYTES` 可调，范围 1 MiB–64 GiB）；Worker 每 6 小时检查一次，超过上限时按最久未修改优先清理普通文件，直到降至上限的 80%，跳过符号链接与最近 10 分钟修改的文件，避免破坏正在进行的下载/构建。
- 缓存按用户复用，同一用户的任务可共享；不会把其他用户的缓存目录挂载进沙箱。

## 生产 systemd 配置要点

- 代理服务：`Environment=ASTRA_EGRESS_TOKEN_SECRET_FILE=/etc/astra-egress-secret`，密钥文件 `root:astraegress` 且 `0440`。
- API 与 Worker 服务：`ReadWritePaths=/opt/astra /var/lib/astra-agent-cache`（Worker 还需保留 `/var/lib/astra-agent-runs`）。
- 沙箱内用 `task_allowlist` 验证示例：

```bash
# 用任务令牌请求额外域名（应通过白名单检查；无令牌应 403）
curl -x "http://astra-task:<TOKEN>@127.0.0.99:3128" -sI https://api.example.com | head -1
curl -x http://127.0.0.99:3128 -s -o /dev/null -w '%{http_code}\n' https://api.example.com
# 带伪造令牌应 407
curl -x "http://astra-task:bad@127.0.0.99:3128" -s -o /dev/null -w '%{http_code}\n' https://github.com
```

## 默认域名白名单

`github.com`、`githubusercontent.com`、`githubassets.com`、`pypi.org`、`pythonhosted.org`、`npmjs.org`、`npmjs.com`、`yarnpkg.com`、`nodejs.org`、`golang.org`、`proxy.golang.org`、`sum.golang.org`、`go.dev`、`pkg.go.dev`、`rust-lang.org`、`crates.io`、`deb.debian.org`、`security.debian.org`、`archive.ubuntu.com`、`security.ubuntu.com`、`cdn.jsdelivr.net`、`unpkg.com`。

每个条目自动匹配其子域名（例如 `github.com` 覆盖 `api.github.com`）。IP 字面量不在域名白名单内，直接拒绝。

自定义白名单：

```bash
systemctl edit astra-egress-proxy
# [Service]
# Environment=ASTRA_EGRESS_ALLOW=github.com,pypi.org,registry.npmjs.org
systemctl restart astra-egress-proxy
```

## 验证

```bash
curl --noproxy '*' http://127.0.0.99:3128/__health
# 允许：
curl -x http://127.0.0.99:3128 -sI https://github.com | head -1
# 拒绝（403）：
curl -x http://127.0.0.99:3128 -s -o /dev/null -w '%{http_code}\n' http://169.254.169.254/latest/meta-data/
curl -x http://127.0.0.99:3128 -s -o /dev/null -w '%{http_code}\n' http://127.0.0.1:3000/api/status
```

在沙箱内（模拟 `systemd-run` 参数）也可验证：通过代理访问 `https://github.com` 返回 200；不设代理访问 `127.0.0.1:3000` 或外网失败。
