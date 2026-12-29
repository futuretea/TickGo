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

`cmd/server` 完全不依赖 `egoist/mygo`，是零外部数据库、纯静态（`CGO_ENABLED=0`）的单二进制同步服务，常驻内存仅约 **15–25 MB**，适合 1C512M / 1C1G 轻量 VPS、树莓派或 NAS。

### 方式 0：一键安装 / 升级脚本（推荐）

[deploy/install-server.sh](deploy/install-server.sh) 支持 **裸机 systemd** 与 **Docker Compose（含可选自动 HTTPS）** 双模式，自动校验 `SHA256SUMS.txt`、幂等升级（不覆写已有配置）、账号密码不落 `.env` 明文，并自动执行健康探活验收：

```bash
# A) 裸机单二进制 + systemd + 每日自动备份（极致低消耗，~15–25 MB 内存）
curl -fsSL https://raw.githubusercontent.com/futuretea/TickGo/main/deploy/install-server.sh | \
  sudo bash -s -- --mode binary --email you@example.com

# B) Docker Compose + 自动 Let's Encrypt HTTPS/WSS（填好已解析的域名即可）
curl -fsSL https://raw.githubusercontent.com/futuretea/TickGo/main/deploy/install-server.sh | \
  bash -s -- --mode docker --domain sync.example.com --email you@example.com

# 先预演确认将执行的操作（不改宿主机）：
curl -fsSL https://raw.githubusercontent.com/futuretea/TickGo/main/deploy/install-server.sh | \
  bash -s -- --dry-run --mode binary --email you@example.com
```

> 常用选项：`--version server-v0.1.0` 固定版本、`--binary ./build/tickgo-server-linux-amd64` 离线安装、`--uninstall` 卸载（默认保留数据库与 Docker volume）。

### 方式 1：手工 Docker Compose（零编译）

服务器上**无需 clone 仓库或安装 Go**，只需复制 [docker-compose.yml](docker-compose.yml) 与 [.env.example](.env.example)：

```bash
cp .env.example .env
# 编辑 .env：填写首次自动建号的 TICKGO_ADMIN_EMAIL / TICKGO_ADMIN_PASSWORD（保持 TICKGO_ALLOW_REGISTRATION=false）

# A) 机器已有 Nginx / Caddy / Cloudflare Tunnel 时（仅监听 127.0.0.1:8080）：
docker compose up -d

# B) 独立 VPS 一键带自动 Let's Encrypt HTTPS/WSS（在 .env 填好 TICKGO_DOMAIN）：
docker compose --profile tls up -d

# 如需从本地源码构建镜像：
docker compose -f docker-compose.yml -f deploy/compose.local-build.yml up -d --build
```

> 数据持久化默认使用 Docker named volume（镜像内固定 `UID/GID 10001:10001`），避免 Linux 宿主机 bind-mount 权限报错；内置 `tickgo-server healthcheck` 自适应端口探活。

### 方式 2：Linux 裸机单二进制 + systemd（极致低消耗）

从 GitHub Releases 下载对应架构静态二进制（`tickgo-server-linux-amd64` / `tickgo-server-linux-arm64`），或本地编译：

```bash
bun run build:server:linux        # linux/amd64
bun run build:server:linux-arm64  # linux/arm64
```

按 [deploy/systemd/tickgo-server.service](deploy/systemd/tickgo-server.service) 安装服务：

```bash
sudo useradd --system --home-dir /var/lib/tickgo --shell /usr/sbin/nologin tickgo
sudo install -m 0755 build/tickgo-server-linux-amd64 /usr/local/bin/tickgo-server
sudo install -d -m 0750 -o root -g tickgo /etc/tickgo
sudo install -m 0640 -o root -g tickgo .env.example /etc/tickgo/server.env
sudo $EDITOR /etc/tickgo/server.env
sudo install -m 0644 deploy/systemd/tickgo-server.service /etc/systemd/system/tickgo-server.service
sudo systemctl daemon-reload && sudo systemctl enable --now tickgo-server
```

生产环境强烈建议前置 HTTPS/WSS 反向代理，仓库已提供即抄即用模板：
- Caddy（自动 HTTPS + WSS）：[deploy/caddy/Caddyfile](deploy/caddy/Caddyfile)
- Nginx（含 `/api/v1/sync/ws` WebSocket 升级头与 `X-Forwarded-For`）：[deploy/nginx/tickgo.conf](deploy/nginx/tickgo.conf)

### 账号与运维命令

同一二进制内置全部常用运维子命令（支持 `--help` / `--version` / `--env-file`）：

```bash
# 查看所有账号、活跃会话与同步条目数
tickgo-server user list --db /var/lib/tickgo/tickgo-server.db

# 交互/管道创建账号（不把密码留在 shell 历史）
printf '%s\n' 'your-strong-password' | tickgo-server user create --email you@example.com --password-stdin --db /var/lib/tickgo/tickgo-server.db

# 重置密码（单事务更新并自动吊销该账号全部旧会话）
printf '%s\n' 'new-strong-password' | tickgo-server user reset-password --email you@example.com --password-stdin --db /var/lib/tickgo/tickgo-server.db

# 删除账号及级联同步数据
tickgo-server user delete --email old@example.com --yes --db /var/lib/tickgo/tickgo-server.db

# 探活（自动复用 TICKGO_ADDR）
tickgo-server healthcheck
```

### 在线一致性备份与自动轮转

支持服务运行时通过 `VACUUM INTO` 生成 WAL 安全快照，并支持按目录自动命名与保留最近 N 份：

```bash
# 单次指定文件
tickgo-server backup --db /var/lib/tickgo/tickgo-server.db --out /backups/tickgo.db

# 自动时间戳 + 仅保留最近 14 份（可配合 deploy/systemd/tickgo-backup.{service,timer} 每日定时执行）
tickgo-server backup --db /var/lib/tickgo/tickgo-server.db --dir /var/lib/tickgo/backups --keep 14
```

### 核心环境变量

| 变量 | 默认值 | 说明 |
| --- | --- | --- |
| `TICKGO_ADDR` | `127.0.0.1:8080` | 监听地址（容器内默认为 `0.0.0.0:8080`；亦可用 `--addr`） |
| `TICKGO_DB_PATH` | `./tickgo-server.db` | 服务端 SQLite 路径（自动开启 WAL，文件权限 `0600`；亦可用 `--db`） |
| `TICKGO_ALLOW_REGISTRATION` | `true`（`.env.example` 默认 `false`） | 是否允许 `/api/v1/auth/register` 开放注册；无效布尔值会直接报错退出 |
| `TICKGO_TRUST_PROXY` | `false` | 位于可信单层反代后设为 `true`，按最右侧 `X-Forwarded-For` 限流 |
| `TICKGO_ADMIN_EMAIL` / `TICKGO_ADMIN_PASSWORD[_FILE]` | 空 | 可选首次启动自动建号（幂等，已存在时跳过且不覆写密码） |
| `TICKGO_JWT_SECRET[_FILE]` | 自动生成并持久化于 DB | 可选，至少 32 字节的 JWT 签名密钥 |

### 发布自动化

推送 `v*` 或 `server-v*` 标签会自动触发 [.github/workflows/release-server.yml](.github/workflows/release-server.yml)，验证测试后发布 `linux/amd64` + `linux/arm64` 静态二进制与校验和至 GitHub Releases，并推送多架构镜像到 `ghcr.io/futuretea/tickgo-server`。

## 客户端打包

```bash
# 打包当前桌面平台（macOS 下输出 build/darwin-arm64/TickGo.app 与 .dmg）
bun run build
```

如需构建 Windows / Linux 安装包或 iOS `.ipa` / Android `.apk`/`.aab`，可在 [mygo.config.ts](mygo.config.ts) 补齐对应平台的签名证书与 Team/Keystore 配置后运行 `mygo build`。

## 已知边界（首版范围外）

- 暂不含日历时间块拖拽排程、外部 CalDAV/ICS 日历订阅、习惯打卡、附件上传与多人共享清单。
- 移动端提醒当前使用本地调度通知；App 被系统彻底杀进程后的服务端远程推送（APNs/FCM）需额外配置开发者证书与推送凭据，留作后续扩展。
