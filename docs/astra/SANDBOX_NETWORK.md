# Astra Agent 沙箱网络与出站白名单

## 目标

- 任务沙箱（`run_command`、后台命令、`run_python`）不能直接连接任意网络。
- 只允许通过本机代理 `127.0.0.99:3128` 出站。
- 代理只允许白名单域名、仅 80/443，且解析后的目标 IP 必须是公网 IP。
- 防御 SSRF：拒绝 loopback、RFC1918、CGNAT、链路本地、组播、保留地址及云元数据地址（包括 `169.254.169.254`、`fd00:ec2::254`）。

## 实现

- 代理：`cmd/xj-egress-proxy/`，独立 systemd 服务 `astra-egress-proxy`（生产环境名为 `xj-egress-proxy`）。
- 沙箱：`controller/xj_agent_workspace.go` 的 `xjAgentSandboxNetworkProps()` 给 `systemd-run` 注入：
  - `PrivateNetwork=no`
  - `RestrictAddressFamilies=AF_INET AF_INET6`
  - `IPAddressDeny=any`
  - `IPAddressAllow=127.0.0.99/32`
  - `HTTP_PROXY` / `HTTPS_PROXY` / `ALL_PROXY` 及小写变量指向 `http://127.0.0.99:3128`
- PDF 解析沙箱固定代码继续保持 `PrivateNetwork=yes` 完全断网。

## 默认域名白名单

`github.com`、`githubusercontent.com`、`githubassets.com`、`pypi.org`、`pythonhosted.org`、`npmjs.org`、`npmjs.com`、`yarnpkg.com`、`nodejs.org`、`golang.org`、`proxy.golang.org`、`sum.golang.org`、`go.dev`、`pkg.go.dev`、`rust-lang.org`、`crates.io`、`deb.debian.org`、`security.debian.org`、`archive.ubuntu.com`、`security.ubuntu.com`、`cdn.jsdelivr.net`、`unpkg.com`。

每个条目自动匹配其子域名（例如 `github.com` 覆盖 `api.github.com`）。IP 字面量不在域名白名单内，直接拒绝。

自定义白名单：

```bash
systemctl edit astra-egress-proxy
# [Service]
# Environment=XJ_EGRESS_ALLOW=github.com,pypi.org,registry.npmjs.org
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
