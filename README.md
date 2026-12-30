# TickGo

基于 [`egoist/mygo`](https://github.com/egoist/mygo)（系统原生 WebView + Typed TypeScript IPC）与自建 Go 同步后端构建的**个人离线优先待办与专注应用**，参考滴答清单的核心体验，面向桌面端（macOS / Windows / Linux）与移动端（iOS / Android）同源设计。

## 核心能力

- **核心待办**：收集箱、今天、最近 7 天、全部、已完成（含不做归档 `wont_do`）、自定义清单、多标签、4 级优先级、独立子任务清单、截止日期、提醒时间、基础重复规则（按天/周/月/年 + 间隔）及支持中文与符号的本地全文搜索（SQLite FTS5 + LIKE）。
- **日历与时间块排程**：月视图 / 周视图与周时间轴，支持待排期抽屉、跨日期与时段拖拽排程、15–720 分钟任务时间块（向后兼容旧库只读打开），以及按清单筛选与已完成切换。
- **四象限（Eisenhower Matrix）**：与 4 级优先级同源映射（I 重要且紧急 / II 重要不紧急 / III 不重要但紧急 / IV 不重要不紧急），桌面端支持跨象限拖拽，移动端支持下拉快捷切换与按清单筛选。
- **番茄专注**：Go 侧防休眠与时钟漂移倒计时引擎（专注 / 短休 / 长休）、关联任务专注、今日 / 近 7 天 / 累计专注统计；桌面端菜单栏支持等宽实时倒计时与快捷暂停/结束。
- **可选内嵌 AI 助手（默认关闭）**：基于原生多厂商 Go SDK 支持 OpenAI、Anthropic、Google Gemini、OpenRouter、DeepSeek、Ollama 及自定义 OpenAI-Compatible 端点与动态 `/models` 发现，支持自然语言规划/排期/拆解/周期复盘、流式思考进度、写前全字段 Diff 预览确认与本地可撤销批次账本（冲突检测保护）；API Key 按预设与 Origin 隔离存系统 Keychain，不入云同步。
- **本机 CLI 与 `stdio` MCP Server**：独立 `tickgo` 命令行支持 `--version`/`version`、`context`、`lists`、`tags`、`tasks list/view/done/update`（含 `--offset` 分页与单步可撤销写入）、`add`、`batch preview/apply/history/undo`（冲突透出结构化 `conflicts` 明细）、`review`、`export/import`、`doctor` 及零外部依赖 JSON-RPC 2.0 `stdio` `mcp` 服务（带标准只读/写入 `annotations` 与进程级 `--read-only` 只读模式），与桌面端共享本地 WAL 数据库并通过 `PRAGMA data_version` 自动跨进程刷新 UI。
- **本地 JSON 快照导出与导入**：一键导出不含凭据的活跃领域数据快照（清单、标签、任务、子任务、专注记录），支持导入前预览确认与跳过/覆盖冲突策略，非破坏合并且自动入云同步队列。
- **桌面原生与移动触控**：
  - 桌面端：系统托盘（关闭主窗自动隐藏到托盘）、到期/番茄结束系统通知、全局快捷键 `Cmd/Ctrl+Shift+Space` 唤起悬浮快录面板（支持 `!高/!中/!低`、`#标签`、`今天/明天/后天/下周`），顶层渲染异常兜底与一键恢复。
  - 移动端：响应式底栏导航、浮动快速添加底表、触觉反馈（`mygo.Haptics`）、切后台自动申请系统保活时间刷新同步队列（`mygo.Power.KeepRunning`）、断网恢复自动重连同步（`mygo.Network`）。
- **自建离线多端实时同步**：
  - 客户端本地 SQLite（`mygo/plugins/sqlite`，全平台免 CGO）+ Outbox 合并推送 + 服务端单调 `server_seq` 增量拉取 + WebSocket 轻量唤醒。
  - Argon2id 密码哈希 + 15 分钟 HS256 Access JWT + 30 天 Refresh Token 轮换与复用家族吊销，客户端凭据仅存系统 Keychain/Keystore（不落明文文件、不暴露给 WebView）。

## 环境要求

- **Go**: `1.27.5+`（仓库 [.tool-versions](.tool-versions) 与 [go.mod](go.mod) 已固定为 `1.27.5`）
- **Bun**: `1.4+`
- **桌面端**：macOS 13+（Apple Silicon / `darwin-arm64`，自带 WKWebView 免 CGO）；Windows 需 WebView2；Linux 需 GTK 4.14+ 与 WebKitGTK 6.0。
- **移动端（可选）**：iOS 需完整 Xcode；Android 需 Android Studio（SDK + NDK）。可用 `bun run doctor` 一键体检。

## 本地开发

```bash
bun install

# 终端 1（可选，如仅调试离线本地功能可跳过）：启动自建同步后端（默认 127.0.0.1:8080，开启开放注册）
bun run dev:server

# 验证同步后端健康状态（返回 {"status":"ok","db":"ok",...}）
curl -fsS http://127.0.0.1:8080/healthz

# 终端 2：启动桌面端（热重载 Go + Vite + 自动生成 frontend/src/generated/mygo.ts）
bun run dev
```

桌面端启动后可在「同步设置」中保持默认地址 `http://127.0.0.1:8080` 直接注册测试账号并登录（dev 模式默认使用内存凭据存储，不会反复弹出系统 Keychain 授权）。

多实例本地联调同步（在同一台电脑同时跑两台“设备”）：

```bash
# 实例 A：通过 bun run dev 启动，同时托管 Vite 开发服务器（http://localhost:5173）
TICKGO_DATA_DIR=/tmp/tickgo-dev-a bun run dev

# 实例 B：复用实例 A 的 Vite 服务启动第二窗口（未设置 MYGO_DEV_URL 时会返回 No frontend 404）
MYGO_DEV_URL=http://localhost:5173 TICKGO_DATA_DIR=/tmp/tickgo-dev-b go run ./cmd/app
```

> 若未运行 `bun run dev`，也可先执行 `bun run build:web`，再通过 `MYGO_FRONTEND_DIST=frontend/dist TICKGO_DATA_DIR=/tmp/tickgo-dev-b go run ./cmd/app` 加载静态构建产物。

本机 CLI 与 MCP 调试：

```bash
bun run build:cli
./build/tickgo --version
./build/tickgo doctor --json        # 默认探测正式版数据库路径（存在 dev 库时会输出 devDbExistsHint: true）
./build/tickgo --dev doctor --json  # 指向 bun run dev 使用的 TickGo Dev 开发库
./build/tickgo --dev context --json
./build/tickgo --dev tags --json
./build/tickgo --dev mcp            # 默认 7 工具读写模式
./build/tickgo --dev mcp --read-only # 进程级只读模式（仅暴露 4 个只读工具且禁止建库与写调用）
```

移动端调试（需先通过 `bun run doctor` 确认 Xcode / Android SDK 就绪）：

```bash
bun run dev:ios
bun run dev:android
```

测试与架构门禁：

```bash
bun run test
bun run guard   # 需本机已安装 tea-guard
```

## 服务端自建部署

`cmd/server` 完全不依赖 `egoist/mygo`，是零外部数据库、纯静态（`CGO_ENABLED=0`）的单二进制同步服务，常驻内存约 **15–25 MB**，适合 1C512M / 1C1G 轻量 VPS、树莓派或 NAS。内置公网部署基础防护（Argon2id 全局并发上限防 OOM、认证 IP / 登录邮箱 / 同步 / 健康检查分层限流、每请求读写超时、单用户与全局 WebSocket 连接数上限、受信代理源 IP 校验、容器镜像默认关闭开放注册），所有运行日志以结构化 `slog` 文本输出至 `stderr`（脱敏不记录凭据与查询串）。

### 方式 1：一键安装 / 升级脚本（推荐）

[deploy/install-server.sh](deploy/install-server.sh) 支持 **裸机 systemd** 与 **Docker Compose（含可选自动 HTTPS）** 双模式，自动校验 `SHA256SUMS.txt`、幂等升级（不覆写已有配置）、账号密码不落 `.env` 明文，并自动执行健康探活验收：

```bash
# A) 裸机单二进制 + systemd + 每日自动备份（低内存占用，约 15–25 MB）
curl -fsSL https://raw.githubusercontent.com/futuretea/TickGo/main/deploy/install-server.sh | \
  sudo bash -s -- --mode binary --email you@example.com

# B) Docker Compose + 自动 Let's Encrypt HTTPS/WSS（填好已解析的域名即可）
curl -fsSL https://raw.githubusercontent.com/futuretea/TickGo/main/deploy/install-server.sh | \
  bash -s -- --mode docker --domain sync.example.com --email you@example.com

# 先预演确认将执行的操作（不改宿主机）：
curl -fsSL https://raw.githubusercontent.com/futuretea/TickGo/main/deploy/install-server.sh | \
  bash -s -- --dry-run --mode binary --email you@example.com
```

> 常用选项：`--version server-v0.1.0` 固定服务端版本、`--binary ./build/tickgo-server-linux-amd64` 离线安装、`--uninstall` 卸载（默认保留数据库与 Docker volume）。

### 方式 2：手工 Docker Compose（零编译）

服务器上**无需 clone 仓库或安装 Go**，获取 [docker-compose.yml](docker-compose.yml) 与 [.env.example](.env.example) 后按需配置即可启动：

```bash
# 在目标部署目录下载编排与配置模板
curl -fsSLO https://raw.githubusercontent.com/futuretea/TickGo/main/docker-compose.yml
curl -fsSLO https://raw.githubusercontent.com/futuretea/TickGo/main/.env.example
cp .env.example .env

# 编辑 .env：填写首次自动建号的 TICKGO_ADMIN_EMAIL / TICKGO_ADMIN_PASSWORD（保持 TICKGO_ALLOW_REGISTRATION=false）
# 注意：首次启动建号并确认登录成功后，建议同时清空 .env 中的两项初始凭据，避免明文密码留存磁盘

# A) 机器已有 Nginx / Caddy / Cloudflare Tunnel 时（仅监听 127.0.0.1:8080）：
docker compose up -d

# B) 独立 VPS 一键带自动 Let's Encrypt HTTPS/WSS（在 .env 填好 TICKGO_DOMAIN）：
docker compose --profile tls up -d

# 如需在已 clone 的本地源码目录从源码构建镜像：
docker compose -f docker-compose.yml -f deploy/compose.local-build.yml up -d --build
```

> 数据持久化默认使用 Docker named volume（镜像内固定 `UID/GID 10001:10001`），避免 Linux 宿主机 bind-mount 权限报错；内置 `tickgo-server healthcheck` 自适应端口探活。

### 方式 3：Linux 裸机单二进制 + systemd（低内存占用）

从 GitHub Releases 下载对应架构静态二进制（`tickgo-server-linux-amd64` / `tickgo-server-linux-arm64`），或在本地仓库交叉编译：

```bash
bun run build:server:linux        # linux/amd64 -> build/tickgo-server-linux-amd64
bun run build:server:linux-arm64  # linux/arm64 -> build/tickgo-server-linux-arm64
```

在目标 Linux 主机上准备 systemd 服务单元（若未 clone 仓库，可先下载 [deploy/systemd/tickgo-server.service](deploy/systemd/tickgo-server.service)），并将下面命令中的二进制路径替换为实际文件位置：

```bash
sudo useradd --system --home-dir /var/lib/tickgo --shell /usr/sbin/nologin tickgo
sudo install -m 0755 build/tickgo-server-linux-amd64 /usr/local/bin/tickgo-server
sudo install -d -m 0750 -o root -g tickgo /etc/tickgo

# 写入裸机环境配置（裸机服务端读取 TICKGO_ADDR / TICKGO_DB_PATH，不读取 Docker 专用的 TICKGO_BIND_HOST / TICKGO_PORT）
sudo tee /etc/tickgo/server.env >/dev/null <<'EOF'
TICKGO_ADDR=127.0.0.1:8080
TICKGO_DB_PATH=/var/lib/tickgo/tickgo-server.db
TICKGO_ALLOW_REGISTRATION=false
TICKGO_TRUST_PROXY=true
EOF
sudo chown root:tickgo /etc/tickgo/server.env
sudo chmod 0640 /etc/tickgo/server.env

# 已 clone 仓库时从本地安装 unit 文件；若未 clone 仓库，改用下方单条 curl 直接安装：
sudo install -m 0644 deploy/systemd/tickgo-server.service /etc/systemd/system/tickgo-server.service
# 未 clone 仓库替代命令：
# sudo curl -fsSL -o /etc/systemd/system/tickgo-server.service https://raw.githubusercontent.com/futuretea/TickGo/main/deploy/systemd/tickgo-server.service && sudo chmod 0644 /etc/systemd/system/tickgo-server.service
sudo systemctl daemon-reload && sudo systemctl enable --now tickgo-server
```

服务启动后，按下一节「账号与运维命令」使用 `user create --password-stdin` 创建首个账号（无需将明文密码写入 `/etc/tickgo/server.env`）。

生产环境强烈建议前置 HTTPS/WSS 反向代理，仓库已提供参考配置模板：
- Caddy（自动 HTTPS + WSS）：[deploy/caddy/Caddyfile](deploy/caddy/Caddyfile)
- Nginx（含 `/api/v1/sync/ws` WebSocket 升级头与 `X-Forwarded-For`）：[deploy/nginx/tickgo.conf](deploy/nginx/tickgo.conf)

## 服务端运维与配置

### 账号与运维命令

同一二进制内置全部常用运维子命令（支持 `--help` / `--version` / `--env-file`）。

**裸机 systemd 模式**（`/var/lib/tickgo` 权限为 `0700 tickgo:tickgo`，请以 `tickgo` 用户运行，避免权限拒绝或以 `root` 写库破坏 WAL 文件属主）：

```bash
# 查看所有账号、活跃会话与同步条目数
sudo -u tickgo tickgo-server user list --db /var/lib/tickgo/tickgo-server.db

# 管道传入密码（避免密码暴露在进程参数 ps 中；如需同时避开 shell 历史，可用 read -rs 或 --password-file）
printf '%s\n' 'your-strong-password' | sudo -u tickgo tickgo-server user create --email you@example.com --password-stdin --db /var/lib/tickgo/tickgo-server.db

# 重置密码（单事务更新并自动吊销该账号全部旧会话）
printf '%s\n' 'new-strong-password' | sudo -u tickgo tickgo-server user reset-password --email you@example.com --password-stdin --db /var/lib/tickgo/tickgo-server.db

# 删除账号及级联同步数据
sudo -u tickgo tickgo-server user delete --email old@example.com --yes --db /var/lib/tickgo/tickgo-server.db

# 探活（传入 --env-file 以复用 /etc/tickgo/server.env 中的自定义 TICKGO_ADDR）
sudo -u tickgo tickgo-server healthcheck --env-file /etc/tickgo/server.env
```

**Docker Compose 模式**（容器内自动复用 `TICKGO_DB_PATH` 与 `TICKGO_ADDR`）：

```bash
docker compose exec -T tickgo-server tickgo-server user list
printf '%s\n' 'your-strong-password' | docker compose exec -T tickgo-server tickgo-server user create --email you@example.com --password-stdin
printf '%s\n' 'new-strong-password' | docker compose exec -T tickgo-server tickgo-server user reset-password --email you@example.com --password-stdin
docker compose exec -T tickgo-server tickgo-server user delete --email old@example.com --yes
docker compose exec -T tickgo-server tickgo-server healthcheck
```

### 在线一致性备份与自动轮转

支持服务运行时通过 `VACUUM INTO` 生成 WAL 安全快照，并支持按目录自动命名与保留最近 N 份。裸机 systemd 可配合 [deploy/systemd/tickgo-backup.service](deploy/systemd/tickgo-backup.service) 与 [deploy/systemd/tickgo-backup.timer](deploy/systemd/tickgo-backup.timer) 每日定时执行：

```bash
# 裸机单次指定文件（以 tickgo 用户执行，避免新建目录或文件归属 root）
sudo -u tickgo tickgo-server backup --db /var/lib/tickgo/tickgo-server.db --out /var/lib/tickgo/backups/tickgo.db

# 裸机自动时间戳 + 仅保留最近 14 份
sudo -u tickgo tickgo-server backup --db /var/lib/tickgo/tickgo-server.db --dir /var/lib/tickgo/backups --keep 14

# Docker Compose 容器内在线备份（写入 /data volume 下的 backups 目录）
docker compose exec -T tickgo-server tickgo-server backup --dir /data/backups --keep 14
```

### 核心环境变量

| 变量 | 默认值 | 说明 |
| --- | --- | --- |
| `TICKGO_ADDR` | `127.0.0.1:8080` | 监听地址（容器内默认为 `0.0.0.0:8080`；亦可用 `--addr`） |
| `TICKGO_DB_PATH` | `./tickgo-server.db` | 服务端 SQLite 路径（自动开启 WAL，文件权限 `0600`；亦可用 `--db`） |
| `TICKGO_ALLOW_REGISTRATION` | `true`（`Dockerfile` / `.env.example` / Compose / systemd 默认 `false`） | 是否允许 `/api/v1/auth/register` 开放注册；无效布尔值会直接报错退出 |
| `TICKGO_TRUST_PROXY` | `false`（`.env.example` / Compose / systemd 默认 `true`） | 位于反代后设为 `true` 以从 `X-Forwarded-For` 提取客户端 IP；默认仅信任 loopback 与私网代理（覆盖本机反代及 Docker Compose 网桥），非受信来源伪造头会被忽略 |
| `TICKGO_TRUSTED_PROXIES` | 空（`TRUST_PROXY=true` 时默认 loopback + RFC1918/ULA） | 可选逗号分隔的受信代理 IP/CIDR 白名单（如共享内网收窄为 `127.0.0.1/32,::1/128` 或追加 Cloudflare 等外部反代网段；非法格式启动即报错；亦可用 `--trusted-proxies`） |
| `TICKGO_ADMIN_EMAIL` / `TICKGO_ADMIN_PASSWORD[_FILE]` | 空 | 可选首次启动自动建号（幂等，已存在时跳过且不覆写密码；两者须成对设置） |
| `TICKGO_JWT_SECRET[_FILE]` | 自动生成并持久化于 DB | 可选，至少 32 字节的 JWT 签名密钥 |

> Docker Compose 编排专用变量（`TICKGO_BIND_HOST`、`TICKGO_PORT`、`TICKGO_DOMAIN`、`TICKGO_IMAGE`、`TZ`）见 [.env.example](.env.example)，仅作用于 Compose 模板，不被裸机 `tickgo-server` 读取。

## 客户端打包与发布自动化

服务端与客户端采用独立标签发版，避免跨工作流并发创建 Release：

- **服务端发布**：推送 `server-v*`（或 `v*`）触发 [.github/workflows/release-server.yml](.github/workflows/release-server.yml)，通过服务端测试后发布 `linux/amd64` + `linux/arm64` 静态二进制与 `SHA256SUMS.txt` 至 GitHub Releases，并推送多架构镜像到 `ghcr.io/futuretea/tickgo-server`。
- **客户端发布（macOS arm64 + CLI）**：推送 `client-v*` 触发 [.github/workflows/release-client.yml](.github/workflows/release-client.yml)（亦可在 GitHub Actions 手动执行 `workflow_dispatch` 预演构建但不发正式 Release；工作流配置 `make_latest: false` 以避免覆盖服务端 `releases/latest`），在 `macos-latest` 验证全仓测试与绑定零漂移后，发布：
  - `tickgo-<version>-darwin-arm64.dmg`（macOS 13+ Apple Silicon 桌面客户端）
  - `tickgo-<version>-darwin-arm64.tar.gz`（自包含 CLI/MCP 归档，内含 `tickgo` 与 `libSqlitecore.dylib`）
  - `SHA256SUMS.txt`

### macOS 安装说明（未公证构建）

当前发布流产出的 `.dmg` 使用 ad-hoc 签名（未接入 Apple Developer 公证）。从浏览器下载后首次启动若被 macOS Gatekeeper 提示拦截，可通过以下任一方式放行：

1. 在「系统设置 → 隐私与安全性」底部点击「仍要打开」；或
2. 拖入 `/Applications` 后在终端移除隔离属性：`xattr -cr /Applications/TickGo.app`。

### 自包含 CLI 安装说明

`tickgo-<version>-darwin-arm64.tar.gz` 内包含 `tickgo` 与 `libSqlitecore.dylib` 两个文件，运行时 `tickgo` 会直接从自身所在目录加载动态库。请将两文件**一起解压到同一目录**并将该目录加入 `PATH`（不要只软链单个 `tickgo` 文件到其他目录，或显式设置 `MYGO_NATIVE_SQLITECORE=/path/to/libSqlitecore.dylib`）：

```bash
mkdir -p ~/.local/share/tickgo-cli
tar -xzf tickgo-<version>-darwin-arm64.tar.gz -C ~/.local/share/tickgo-cli
# 若归档经浏览器下载并触发 macOS Gatekeeper 拦截，可移除解压目录隔离属性：
# xattr -cr ~/.local/share/tickgo-cli
export PATH="$HOME/.local/share/tickgo-cli:$PATH"   # 可写入 ~/.zshrc 使其跨会话生效
tickgo doctor --json
```

### 配套 Agent Skill（`skills/tickgo`）

仓库内置面向日常使用 `tickgo` CLI / MCP 的 Agent Skill：[skills/tickgo/SKILL.md](skills/tickgo/SKILL.md)（含完整命令、批次 Schema 与 MCP 工具参考 [skills/tickgo/references/cli-and-mcp.md](skills/tickgo/references/cli-and-mcp.md)），规范 Agent 执行「先 `doctor`/`context` 探路、批量排期先 `preview` 确认再 `apply`、撤销冲突先展示再决定是否 `--force`、只读场景用 `mcp --read-only`」工作流。

如需在本地 Claude Code / Codex / Antigravity 等支持 Agent Skills 的客户端启用，可将目录软链或复制到对应全局目录：

```bash
# 示例：链接到通用 ~/.agents/skills 目录（或 ~/.claude/skills/tickgo）
mkdir -p ~/.agents/skills
ln -s "$(pwd)/skills/tickgo" ~/.agents/skills/tickgo
```

### 本地打包

```bash
# 打包当前桌面平台（macOS 下输出 build/darwin-arm64/TickGo.app 与 build/darwin-arm64/tickgo-<version>-arm64.dmg）
bun run build
```

如需构建 Windows / Linux 安装包或 iOS `.ipa` / Android `.apk`/`.aab`，可在 [mygo.config.ts](mygo.config.ts) 补齐对应平台的签名证书与 Team/Keystore 配置后运行 `bun run build`（或 `./node_modules/.bin/mygo build`）。

## 已知边界（当前范围外）

- 暂不含外部 CalDAV/ICS 日历订阅、习惯打卡、附件上传与多人共享清单。
- 移动端提醒当前使用进程存活期本地轮询通知；App 被系统彻底杀进程后的服务端远程推送（APNs/FCM）需额外配置开发者证书与推送凭据，留作后续扩展。
