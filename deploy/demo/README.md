# Astra 演示环境模板

用于本地演示、培训或售前展示，**不要直接暴露到公网**。

## 方式一：Docker Compose（推荐）

```bash
docker compose -f deploy/demo/docker-compose.demo.yml up -d --build
# 浏览器打开 http://localhost:3000
docker compose -f deploy/demo/docker-compose.demo.yml logs -f
docker compose -f deploy/demo/docker-compose.demo.yml down
```

- 默认使用 SQLite 单容器，数据保存在 Docker 卷 `astra_demo_data`，无需准备 PostgreSQL / Redis。
- 仅绑定 `127.0.0.1`，可通过 `ASTRA_DEMO_PORT=3001` 调整端口；通过环境变量 `ASTRA_DEMO_SESSION_SECRET` 覆盖演示会话密钥。
- 初始管理员 `root / 123456`，登录后请立即修改；`docker compose ... down -v` 可清空演示数据。

## 方式二：本地二进制（无需 Docker）

```bash
./build.sh                          # 或直接使用离线包解压后的 bin/astra，并设置 ASTRA_BIN
scripts/demo.sh start               # 启动本地演示（SQLite + 随机生成会话密钥）
scripts/demo.sh status
scripts/demo.sh logs
scripts/demo.sh stop
scripts/demo.sh reset               # 停止并删除 .astra-demo 演示数据
```

- 状态目录默认 `.astra-demo/`（`ASTRA_DEMO_STATE_DIR` 可改），监听 `ASTRA_DEMO_PORT`（默认 3000）。
- 演示数据与正式环境完全隔离；脚本不会读取或修改任何生产配置。
