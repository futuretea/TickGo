# TickGo

基于 [`egoist/mygo`](https://github.com/egoist/mygo)（系统原生 WebView + Typed TypeScript IPC）与自建 Go 同步后端构建的**个人离线优先待办与专注应用**，参考滴答清单的核心体验，面向桌面端（macOS / Windows / Linux）与移动端（iOS / Android）同源设计。

## 核心能力

- **核心待办**：收集箱、今天、最近 7 天、全部、已完成、自定义清单、多标签、4 级优先级、独立子任务清单、截止日期、提醒时间、基础重复规则（按天/周/月/年 + 间隔）及支持中文与符号的本地全文搜索（SQLite FTS5 + LIKE）。
- **四象限（Eisenhower Matrix）**：与 4 级优先级同源映射（I 重要且紧急 / II 重要不紧急 / III 不重要但紧急 / IV 不重要不紧急），桌面端支持跨象限拖拽，移动端支持下拉快捷切换与按清单筛选。
- **番茄专注**：Go 侧防休眠漂移倒计时引擎（专注 / 短休 / 长休）、关联任务专注、今日 / 近 7 天 / 累计专注统计；桌面端菜单栏支持等宽实时倒计时与快捷暂停/结束。
- **桌面原生与移动触控**：
  - 桌面端：系统托盘（关闭主窗自动隐藏到托盘）、到期/番茄结束系统通知、全局快捷键 `Cmd/Ctrl+Shift+Space` 唤起悬浮快录面板（支持 `!高/!中/!低`、`#标签`、`今天/明天/后天/下周`）。
  - 移动端：响应式底栏导航、浮动快速添加底表、触觉反馈（`mygo.Haptics`）、切后台自动申请系统保活时间刷新同步队列（`mygo.Power.KeepRunning`）、断网恢复自动重连同步（`mygo.Network`）。
- **自建离线多端实时同步**：
  - 客户端本地 SQLite（`mygo/plugins/sqlite`，全平台免 CGO）+ Outbox 合并推送 + 服务端单调 `server_seq` 增量拉取 + WebSocket 轻量唤醒。
  - Argon2id 密码哈希 + 15 分钟 HS256 Access JWT + 30 天 Refresh Token 轮换与复用家族吊销，客户端凭据仅存系统 Keychain/Keystore（不落明文文件、不暴露给 WebView）。

## 环境要求

- **Go**: `1.27.3+`（仓库 [.tool-versions](.tool-versions) 已固定为 `1.27.5`）
- **Bun**: `1.4+`
- **桌面端**：macOS 12+ 自带 WKWebView（免 CGO）；Windows 需 WebView2；Linux 需 GTK 4.14+ 与 WebKitGTK 6.0。
- **移动端（可选）**：iOS 需完整 Xcode；Android 需 Android Studio（SDK + NDK）。可用 `bun run doctor` 一键体检。

## 本地开发

```bash
bun install

# 终端 1：启动自建同步后端（默认 127.0.0.1:8080）
bun run dev:server

# 终端 2：启动桌面端（热重载 Go + Vite + 自动生成 frontend/src/generated/mygo.ts）
bun run dev
```

多实例本地联调同步（在同一台电脑同时跑两台“设备”）：

```bash
TICKGO_DATA_DIR=/tmp/tickgo-dev-a bun run dev
TICKGO_DATA_DIR=/tmp/tickgo-dev-b go run ./cmd/app
```

移动端调试（需先通过 `bun run doctor` 确认 Xcode / Android SDK 就绪）：

```bash
bun run dev:ios
bun run dev:android
```

测试与类型检查：

```bash
bun run test
go vet ./...
```

## 服务端自建部署

`cmd/server` 完全不依赖 `egoist/mygo`，可编译为纯无头单二进制（`CGO_ENABLED=0`）或单容器运行。

### 方式 1：Docker Compose（推荐）

```bash
docker compose up -d --build
```

生产环境强烈建议前置 Caddy 或 Nginx 提供 HTTPS/WSS（以 Caddy 为例）：

```caddyfile
sync.example.com {
    reverse_proxy 127.0.0.1:8080
}
```

### 方式 2：单二进制运行

```bash
# 编译当前平台或 Linux amd64 二进制
bun run build:server
bun run build:server:linux

# 1. 先通过 CLI 创建个人账号（密码建议用环境变量传入，避免留在 shell 历史）
TICKGO_USER_PASSWORD="your-strong-password" ./build/tickgo-server create-user \
  --email you@example.com \
  --db /var/lib/tickgo/tickgo-server.db

# 2. 关闭开放注册后启动服务
TICKGO_ALLOW_REGISTRATION=false \
TICKGO_TRUST_PROXY=true \
TICKGO_DB_PATH=/var/lib/tickgo/tickgo-server.db \
./build/tickgo-server
```

### 环境变量

| 变量 | 默认值 | 说明 |
| --- | --- | --- |
| `TICKGO_ADDR` | `127.0.0.1:8080` | 监听地址（容器内默认为 `0.0.0.0:8080`） |
| `TICKGO_DB_PATH` | `./tickgo-server.db` | 服务端 SQLite 文件路径（自动开启 WAL，文件权限 `0600`） |
| `TICKGO_ALLOW_REGISTRATION` | `true` | 是否允许 `/api/v1/auth/register` 开放注册；个人自用建号后建议设 `false` |
| `TICKGO_TRUST_PROXY` | `false` | 位于可信单层反向代理（Caddy/Nginx）后设为 `true`，按最右侧 `X-Forwarded-For` 限流 |
| `TICKGO_JWT_SECRET` | 自动生成并持久化于 DB | 可选，至少 32 字节的 JWT 签名密钥 |

### SQLite 在线一致性备份

支持在服务运行时通过 `VACUUM INTO` 生成完整一致性备份（WAL 安全）：

```bash
./build/tickgo-server backup \
  --db /var/lib/tickgo/tickgo-server.db \
  --out /backups/tickgo-$(date +%Y%m%d-%H%M%S).db
```

## 客户端打包

```bash
# 打包当前桌面平台（macOS 下输出 build/darwin-arm64/TickGo.app 与 .dmg）
bun run build
```

如需构建 Windows / Linux 安装包或 iOS `.ipa` / Android `.apk`/`.aab`，可在 [mygo.config.ts](mygo.config.ts) 补齐对应平台的签名证书与 Team/Keystore 配置后运行 `mygo build`。

## 已知边界（首版范围外）

- 暂不含日历时间块拖拽排程、外部 CalDAV/ICS 日历订阅、习惯打卡、附件上传与多人共享清单。
- 移动端提醒当前使用本地调度通知；App 被系统彻底杀进程后的服务端远程推送（APNs/FCM）需额外配置开发者证书与推送凭据，留作后续扩展。
