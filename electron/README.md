# Astra Electron Desktop App

Astra 原生桌面壳：内嵌 Go 后端与前端静态资源，支持 Windows、macOS、Linux；移动端继续使用已上线的 PWA（`manifest.webmanifest` + Web Push，通过浏览器「添加到主屏幕」安装）。

## 开发

需要 Go、Bun、Node.js 22 和 Electron 依赖：

```bash
# 仓库根目录：后端
go run main.go

# 仓库根目录：前端（5173）
make dev-web

# electron/：桌面壳（开发模式连接 5173，后端 3000）
cd electron
npm ci
npm run dev-app
```

开发模式数据目录为仓库内 `data/astra.db`（即 `../data/astra.db`）。

## 打包

一键构建当前平台的完整安装包（前端 + 内嵌后端 + Electron）：

```bash
cd electron
./build.sh
```

也可以单独打包（先准备好仓库根目录 `astra`，Windows 为 `astra.exe`）：

```bash
npm run build:win    # NSIS 安装包 + Portable exe
npm run build:mac    # DMG + ZIP
npm run build:linux  # AppImage + deb
node scripts/checksums.js
```

产物位于 `electron/dist/`，校验和由 `scripts/checksums.js` 写入 `SHA256SUMS-*.txt`。`build.sh` 会从根目录 `VERSION` 同步版本号。

## 签名与公证（CI）

`.github/workflows/electron-build.yml` 在推送 `v*` tag 时构建 Windows / macOS / Linux 三端，并自动上传 GitHub Release：

- **Windows 签名**：配置仓库 Secrets `WIN_CSC_LINK`（PFX 证书，base64 或文件路径）与 `WIN_CSC_KEY_PASSWORD`；缺省时构建未签名安装包并在日志说明。
- **macOS 签名**：配置 `MAC_CSC_LINK`（Developer ID Application 证书）与 `MAC_CSC_KEY_PASSWORD`；
- **macOS 公证**：配置 `APPLE_ID` + `APPLE_APP_SPECIFIC_PASSWORD` + `APPLE_TEAM_ID`，或 `APPLE_API_KEY` + `APPLE_API_KEY_ID` + `APPLE_API_ISSUER`（App Store Connect API Key）；由 `scripts/notarize.js` 在签名后执行，未配置时自动跳过。
- **Linux**：无需代码签名，产物为 AppImage 与 deb。
- 需要签名校验的步骤在证书未配置时也会自动跳过，不会伪造签名结果。

签名证书与 Apple 凭据属于仓库 Secrets，不写入仓库或日志。

## 运行时说明

- 后端默认监听 `127.0.0.1:3000`；端口被占用时自动选择空闲端口，也可用环境变量 `ASTRA_DESKTOP_PORT` 指定首选端口。
- 仅允许单实例运行；关闭窗口后驻留系统托盘，托盘菜单可重新显示或退出。
- 外部链接由系统默认浏览器打开，窗口内导航仅允许本地应用源。
- 数据目录：
  - macOS：`~/Library/Application Support/Astra/data/`
  - Windows：`%APPDATA%/Astra/data/`
  - Linux：`~/.config/Astra/data/`
- 数据目录内的 `astra.db` 即完整本地数据，可直接备份。

## 移动端

移动端不提供独立原生壳；使用已部署的 PWA：浏览器访问 Astra → 添加到主屏幕 → 在站点设置中开启「浏览器推送通知」即可获得系统通知（Web Push）。相关接口与 Service Worker 已包含在 Web 应用中。