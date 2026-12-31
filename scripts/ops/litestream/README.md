# Astra Litestream 秒级 WAL 复制

Litestream 0.3.13 持续把 `/opt/astra/one-api.db` 的 WAL 复制到本地 replica 目录
`/opt/astra/litestream-replica`（可选再叠加 S3 异地副本），目标 `sync-interval: 1s`。
脚本与 systemd 单元不含任何密钥；S3 凭据只通过服务器环境变量注入。

## 安装/升级（服务器执行）

```bash
# 下载固定版本 v0.3.13
curl -fsSL -o /tmp/litestream-v0.3.13.tar.gz \
  https://github.com/benbjohnson/litestream/releases/download/v0.3.13/litestream-v0.3.13-linux-amd64.tar.gz
tar -xzf /tmp/litestream-v0.3.13.tar.gz -C /tmp
install -m 0755 /tmp/litestream /usr/local/bin/litestream
/usr/local/bin/litestream version

# 渲染配置（模板占位替换为服务器真实路径）
sed -e 's#{{DB_PATH}}#/opt/astra/one-api.db#g' \
    -e 's#{{REPLICA_PATH}}#/opt/astra/litestream-replica#g' \
    litestream.yml.tmpl > /etc/astra-litestream.yml
chmod 600 /etc/astra-litestream.yml

# 安装并启动服务
install -m 0644 astra-litestream.service /etc/systemd/system/astra-litestream.service
systemctl daemon-reload
systemctl enable --now astra-litestream
systemctl is-active astra-litestream
```

配置里可选 S3 副本：去掉模板注释并填写 bucket/path/region，凭据只放在
`/etc/systemd/system/astra-litestream.service.d/credentials.conf`（`Environment=...`，chmod 600），
不要提交到任何公开仓库。

## 恢复演练

```bash
# 恢复最新快照+WAL 到临时目录，做 integrity_check 与 users/channels/tokens/options 行数比对，
# 写入 /opt/astra/litestream-drill.json，不触碰线上数据库。
ASTRA_LITESTREAM_CONFIG=/etc/astra-litestream.yml \
ASTRA_LITESTREAM_DB_PATH=/opt/astra/one-api.db \
ASTRA_LITESTREAM_REPLICA_PATH=/opt/astra/litestream-replica \
ASTRA_LITESTREAM_DRILL_REPORT=/opt/astra/litestream-drill.json \
scripts/ops/litestream/astra-litestream-restore.sh
```

## 状态 API

`GET /api/astra/agent/backup/litestream`（RootAuth）返回复制状态、最近副本时间与延迟秒数、
WAL 大小、replica 文件数/体积、服务状态；不返回任何 S3 URL 或密钥。

可用环境变量覆盖默认路径：

- `ASTRA_LITESTREAM_DB_PATH`（默认 `/opt/astra/one-api.db`）
- `ASTRA_LITESTREAM_REPLICA_PATH`（默认 `/opt/astra/litestream-replica`）
- `ASTRA_LITESTREAM_CONFIG`（默认 `/etc/astra-litestream.yml`）
- `ASTRA_LITESTREAM_SERVICE`（默认 `astra-litestream`；设为 `off` 可跳过 systemctl 查询）
- `ASTRA_LITESTREAM_STALE_SECONDS`（默认 `30`，超过则状态为 `stale`）
