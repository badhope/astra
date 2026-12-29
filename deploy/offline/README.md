# Astra 离线安装包

离线包面向无法访问外网或不便现场构建的 Linux 服务器，包含已内嵌前端的 Astra 主程序、CLI 与沙箱出站代理二进制，以及安装脚本、systemd 模板和说明文档。

## 构建

在联网的构建机上执行：

```bash
cd web && VITE_REACT_APP_VERSION="$(cat ../VERSION)" bun run build && cd ..
scripts/build-offline-bundle.sh --goos linux --goarch amd64
```

产物位于 `dist/astra-offline-<版本>-linux-amd64.tar.gz`，同时输出 SHA256。目标机需要 systemd 与 glibc（推荐 Debian 12 / Ubuntu 22.04+）。

## 安装

```bash
sha256sum astra-offline-v0.0.201-linux-amd64.tar.gz   # 与构建输出核对
tar -xzf astra-offline-v0.0.201-linux-amd64.tar.gz
cd astra-offline-v0.0.201-linux-amd64
sudo ./offline/install.sh --port 3000
```

安装器行为：

- 校验包内 `SHA256SUMS`（防止传输损坏）；
- 安装二进制到 `/opt/astra/bin`，创建系统用户 `astra` 与数据/日志/产物/运行目录；`--no-systemd` 可改为当前用户目录安装（如 `--prefix ~/astra`）；
- 生成 `/etc/astra/astra.env`（权限 0640，首次随机生成 `SESSION_SECRET`，不会覆盖已有文件）；
- 安装并启动 `astra.service`；默认同时安装并启动 `astra-egress-proxy.service`，生成 `/etc/astra-egress-secret`（`root:astraegress 0440`），供 Agent 沙箱出站白名单使用；`--skip-egress` 可跳过；
- 首次启动默认使用 SQLite（数据在 `/opt/astra/data`），首次创建管理员 `root / 123456`，**登录后请立即修改密码**。

常用参数：`--prefix /opt/astra`、`--port 3000`、`--user astra`、`--no-start`、`--skip-egress`、`--no-systemd`。

## 升级与卸载

- 升级：解压新版本离线包后重新执行 `sudo ./offline/install.sh`，会替换二进制并重启服务，保留 `/opt/astra/data`、`/etc/astra/astra.env` 与代理密钥。
- 卸载：`sudo systemctl disable --now astra astra-egress-proxy && sudo rm -rf /opt/astra /etc/systemd/system/astra.service /etc/systemd/system/astra-egress-proxy.service`（如需保留数据请先备份 `/opt/astra/data`）。

## 演示环境模板

见 `deploy/demo/README.md`。
