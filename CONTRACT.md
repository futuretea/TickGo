# TickGo 仓库架构与原语契约

本文件定义 TickGo 已落地的系统级模块边界、唯一原语闸口与关键不变量；设计敏感改动或触及原语边界前必读，变更架构边界或原语时须在同一次改动内同步更新。

---

## 系统级模块边界与依赖视图

依赖方向由根目录 [tea-guard.yaml](tea-guard.yaml) 与 `.tea-guard/tests/` 静态强制（`bun run guard`）：

```mermaid
graph TB
    subgraph GoBackend["Go 模块边界（dir 粒度无环：graph/no-cycles）"]
        CmdApp["cmd/app"] --> SecretsPkg["internal/client/secrets"]
        CmdApp --> AppClientPkg["internal/client/{ai,platform,pomodoro,reminder,service,syncer}"]
        CmdApp --> ClientStore["internal/client/store"]
        CmdApp --> SharedLeaf["internal/domain & internal/syncproto（零出度叶包）"]
        AppClientPkg --> ClientAnalytics["internal/client/analytics（由 ai / cli / mcp 导入）"]
        AppClientPkg --> SkillsLeaf["skills（embed.FS 零出度叶包）"]
        AppClientPkg --> ClientStore
        AppClientPkg --> SharedLeaf
        CmdTickgo["cmd/tickgo"] --> CLIPkg["internal/client/cli"]
        CLIPkg --> MCPPkg["internal/client/mcp"]
        CLIPkg --> ClientAnalytics
        CLIPkg --> ClientStore
        CLIPkg --> SharedLeaf
        MCPPkg --> ClientAnalytics
        MCPPkg --> ClientStore
        MCPPkg --> SharedLeaf
        ClientAnalytics --> ClientStore
        ClientAnalytics --> SharedLeaf
        ClientStore --> SharedLeaf
        CmdSrv["cmd/server"] --> ServerAPI["internal/server/api"]
        CmdSrv --> ServerAuth["internal/server/auth"]
        CmdSrv --> ServerStore["internal/server/store"]
        CmdSrv --> SharedLeaf
        ServerAPI --> ServerHub["internal/server/hub"]
        ServerAPI --> ServerAuth
        ServerAPI --> ServerStore
        ServerAPI --> SharedLeaf
        ServerHub --> SharedLeaf
        ServerStore --> SharedLeaf
    end

    subgraph Frontend["前端 6 层单向分层（graph/layer/frontend-layers + graph/no-cycles）"]
        AppLayer["app: frontend/src/*.tsx"] --> Features["features: frontend/src/features/*（兄弟互隔：graph/isolate/frontend-features）"]
        AppLayer --> Components["components: frontend/src/components/**"]
        AppLayer --> Hooks["hooks: frontend/src/hooks/**"]
        AppLayer --> Lib["lib: frontend/src/lib/**（唯一运行时 Channel 桥接：lib/mygoChannel.ts）"]
        Features --> Components
        Features --> Hooks
        Components --> Hooks
        Features --> Lib
        Components --> Lib
        Hooks --> Lib
        AppLayer --> Generated["generated: frontend/src/generated/**"]
        Features --> Generated
        Components --> Generated
        Hooks --> Generated
        Lib --> Generated
    end
```

### 硬边界规则

| 边界 | 约束 | 强制门禁规则 |
|------|------|-------------|
| 服务端无头独立 | `cmd/server/**` 与 `internal/server/**` 禁止依赖 `github.com/egoist/mygo`、`internal/client` 与 `charm.land/fantasy`，保障 `CGO_ENABLED=0` 无头单二进制构建 | `graph/forbid/server-no-mygo`、`graph/forbid/server-no-client`、`graph/forbid/server-no-ai-sdk` |
| 客户端与服务端解耦 | `cmd/app/**`、`cmd/tickgo/**` 与 `internal/client/**` 非测试代码禁止依赖 `internal/server`，跨端通信仅经 `internal/syncproto`（测试文件通过 `except_from` 豁免以支持进程内 `httptest` 联调） | `graph/forbid/client-no-server` |
| 客户端 AI 引擎解耦 | `internal/client/ai/**` 禁止依赖 `github.com/egoist/mygo` 与 `internal/client/syncer`（凭据与流式回调分别经消费端 `SecretStore` / `StreamSink` 注入） | `graph/forbid/ai-no-mygo`、`graph/forbid/ai-no-syncer` |
| 前端 6 层单向依赖 | 严格遵循 `generated` ← `lib` ← `hooks` ← `components` ← `features` ← `app`，禁止反向依赖 | `graph/layer/frontend-layers` |
| 前端 `mygo-runtime` 传输收口 | 除 `frontend/src/generated/**` 与 `frontend/src/lib/mygoChannel.ts` 外，禁止任何 `frontend/src/**` 直接导入 `mygo-runtime` | `graph/forbid/frontend-no-raw-mygo-runtime` |
| 前端特性子域隔离 | `frontend/src/features/*/**` 兄弟目录禁止互相引用，共享类型下沉至 `frontend/src/lib/types.ts`，共享 UI 放入 `frontend/src/components/` | `graph/isolate/frontend-features` |
| 全仓目录级无环 | Go（`cmd/**`、`internal/**`）与前端非测试源码（`frontend/src/**`）均保持 `dir` 粒度零循环 | `graph/no-cycles` |
| 生产代码体量上限 | 非测试源码（排除 `frontend/src/generated/**`）单文件 ≤ 600 行、单函数 ≤ 80 行、圈复杂度 ≤ 15 | `size`（`tea-guard.yaml`） |

---

## 既有原语与唯一闸口

改动下列能力时必须复用既有唯一入口，禁止绕过或另起平行实现。下表提供快速索引，详细不变量与禁止项见各分域细则。

| 原语 / 能力 | 唯一入口路径 | 核心职责 |
|------------|-------------|---------|
| 客户端凭据存储 | `internal/client/secrets/secrets.go`、`cmd/app/main.go`（`newSecretStore`） | 生产 Keychain / 开发内存隔离，零明文落盘与前端暴露 |
| App 内嵌 AI 引擎与安全调用 | `internal/client/ai/*`、`internal/client/service/ai.go` | 多厂商 SDK、白名单同源传输、预览确认与冲突保护撤销 |
| 快速添加持久化 | `internal/client/store/quickadd.go`（`Store.QuickAddTask` / `quickAddTaskTx`） | 内联语法解析、校验、去重标签与视图上下文继承唯一入口 |
| AI / CLI 原子批次写、只读投影与撤销账本 | `internal/client/store/{actions*.go,queries.go}`、`internal/client/analytics/*`、`internal/client/cli/dbpath.go` | 7 种非删除动作、回滚试算、原子批次写与跨实体冲突撤销 |
| 本机 CLI / `stdio` MCP 与跨进程刷新 | `cmd/tickgo/`、`internal/client/cli/`、`internal/client/mcp/`、`cmd/app/watcher.go`、`internal/client/service/{integration.go,integration_uninstall.go}`、`skills/embed.go`、`scripts/build-client.sh` | 薄入口 CLI、零依赖 JSON-RPC `stdio` MCP、App 内置打包/一键接入与安全卸载及 `data_version` 监听 |
| 客户端本地 JSON 快照导出与导入 | `internal/client/store/portability_*.go`、`internal/client/service/app.go`、`internal/client/cli/portability.go`、`frontend/src/features/backup/DataPortabilityModal.tsx` | 零凭据导出、入库前线缆限额校验与非破坏事务合并 |
| 客户端本地写、时间块与全量快照裁剪 | `internal/client/store/{sync.go,sync_apply.go}` 与各实体写事务 | 原子写业务表/`tasks_fts`/`sync_outbox`、时间块校验与防误删裁剪 |
| 客户端同步并发与生命周期 | `internal/client/syncer/{syncer.go,http.go,ws.go}`、`cmd/app/main.go` | 固定锁序、令牌轮换顺序、WS 控制帧解耦与前后台重连探活 |
| 服务端会话轮换与重放防护 | `internal/server/store/auth.go`、`internal/server/auth/{jwt.go,password.go}` | 单事务会话轮换、重放整族吊销、改密清会话与 Argon2id |
| 服务端多租户同步存储 | `internal/server/store/sync.go`、`internal/server/api/sync.go` | `user_id` 租户隔离、删号拦截、确定性 LWW 与 `ErrResyncRequired` |
| 服务端公网防护、脱敏日志与 HTTP 超时 | `internal/server/api/{server.go,auth.go,sync.go,proxy.go}`、`internal/server/hub/hub.go`、`cmd/server/{config.go,serve.go}` | 受信代理源校验、Argon2id 并发闸门、5 组分层限流、WS 原子容量上限、每请求截止与脱敏 `slog` 日志 |
| 桌面/移动启动与后台保活 | `cmd/app/main.go`、`internal/client/platform/{desktop.go,mobile.go}` | `WhenReady` 延后初始化与切后台同步申请保活 |
| 前端 IPC 绑定、通道桥接、跨层类型与堆叠弹窗 | `frontend/src/generated/mygo.ts`、`frontend/src/lib/{mygoChannel.ts,types.ts}`、`frontend/src/hooks/useDialogA11y.ts` | 单向生成绑定、流式 Channel 收口、跨层类型与顶层 Escape 栈 |

### 客户端凭据与内嵌 AI

- **客户端凭据存储**（`internal/client/secrets/secrets.go`：`SecretStore` / `KeychainSecrets` / `MemorySecrets`；`cmd/app/main.go`：`newSecretStore`）
  - 生产构建（`mygo.IsDev() == false`）默认严格将 Access/Refresh Token 与 AI API Key（按 `ai_api_key:<preset>` + Origin 隔离）聚合写入系统 Keychain/Keystore 的单条 Vault 项（`vault_v1`，多实例按 `<deviceID>:vault_v1` 前缀隔离，共享单条 `mygo.MaxSecretSize` 2,560 字节容量上限）并辅以互斥串行的进程内读缓存，保证启动期跨模块/并发读取仅触发一次系统钥匙串访问；升级自 `<=0.1.3` 的旧单条凭据在首次读取时惰性迁移至 Vault，仅在旧项删除成功后才记为已清理（迁移写失败绝不删旧项；旧项删失败不跳过后续 `Delete` 重试以防凭据复活；Vault 读 I/O 错误或损坏时不污染缓存、不静默覆写且错误文本不回显明文字节）。
  - 本地 `mygo dev`（`mygo.IsDev() == true`）或显式 `TICKGO_MEMORY_SECRETS=1` 时走纯进程内存 `MemorySecrets` 以避免 ad-hoc 热重载反复弹系统钥匙串；`TICKGO_MEMORY_SECRETS=0` 可在 dev 中显式切回系统钥匙串。
  - 未登录云同步或当前预设未绑定 `KeyOrigin` 时，启动与配置读取惰性跳过钥匙串访问；全路径均不落明文文件、不写入 SQLite、不暴露给 WebView。
  - `syncer` 与 `ai` 均持消费端 3 方法 `SecretStore` 窄接口脱钩 `mygo`，由 `cmd/app` 统一注入。
  - **禁止**：将 token/password/apiKey 写入 `sync_meta`、日志文件或经 IPC 传回前端；跨 Preset/Origin 继承 AI 密钥；在 Vault 读 I/O 失败或损坏时静默覆写旧凭据或泄漏明文；让生产构建默认回退 `MemorySecrets`。

- **App 内嵌 AI 引擎与安全调用**（`internal/client/ai/{config.go,client.go,providers.go,schemas.go,models.go,prompts.go,diffview.go,engine.go}`、`internal/client/service/ai.go`）
  - 基于 `charm.land/fantasy` 原生多厂商 AI SDK（OpenAI Responses/Chat、Anthropic、Google Gemini、OpenRouter、DeepSeek/Ollama/Custom OpenAI-Compatible）与动态 `/models` 发现，默认关闭（`enabled=false`）。
  - `SaveConfig` 持锁先写 Keychain 再写纯本地 `sync_meta`（`SetMeta` 失败时做 Keychain 补偿）；`ValidateBaseURL` 仅许 `http`/`https` 并拒内嵌凭据/Query/Fragment。
  - 每请求 `safeRoundTripper` 钉死同源、采用白名单重建出站请求头并按当前预设仅注入单个凭据头（彻底阻断宿主机环境变量凭据与 `OPENAI_CUSTOM_HEADERS` 泄漏）、清除 URL `?key=`、禁 3xx 重定向（`http.ErrUseLastResponse`）、限制响应/流体积（2 MiB / 4 MiB）且上游错误先脱敏后截断。
  - 流式思考与进度经 `*mygo.Channel[ai.StreamEvent]` 推送；`ReviewRequest` 支持可选 `listId` 透传复盘隔离。
  - 全部写提案经原生结构化工具调用（开放时间块/提醒/非覆写 `appendNotes`，不向内嵌 LLM 暴露 `create_task` 历史 `done`）与 `Store.PreviewActionBatch`（含全字段 Diff 与高影响警告，其中 `appendNotes` 不触发覆写警告），由用户确认后再调 `ApplyProposal`。
  - `UndoBatch` 返回强类型 `UndoBatchOutcome`：批后若任一受影响实体发生并发修改或删除，阻断静默覆盖并返回冲突详情，须经用户显式确认才允许强制撤销。
  - **禁止与门禁**：`graph/forbid/ai-no-mygo`、`graph/forbid/ai-no-syncer`、`graph/forbid/server-no-ai-sdk`；禁止跟随重定向或泄漏宿主机环境变量密钥与自定义请求头；禁止未预览确认直接调用 `ApplyActionBatch`；禁止 `SaveConfig` 触发云同步 `onMutate`。

### 本地存储、批次账本、CLI/MCP 与快照导入导出

- **快速添加持久化**（`internal/client/store/quickadd.go`：`Store.QuickAddTask` / `quickAddTaskTx`）
  - 唯一解析内联语法、前置 `domain.ValidateTaskTitle`、去重合并默认/内联标签并继承当前视图默认上下文（含日历时段 `DefaultStartAtMs` / `DefaultDurationMin`）的入口；`TaskService.QuickAddInContext` 与批次 `quick_add` 均复用本闸口。
  - **禁止**：在 `internal/client/service/`、`actions*.go` 或其他入口重复拼装 `domain.ParseQuickAdd` + `CreateTag` + `CreateTaskWithInput`。

- **AI / CLI 原子批次写、只读投影与撤销账本**（`internal/client/store/{actions.go,actions_types.go,actions_ops.go,actions_helpers.go,actions_schedule.go,actions_undo.go,queries.go}`、`internal/client/analytics/{context.go,review.go}`、`internal/client/cli/dbpath.go`）
  - 闭集 7 种非删除动作（删除在类型与校验边界不可表达）。
  - `ActionOp` 支持时间块（`startDate`/`startAtMs`/`durationMin *int`/`clearTimeBlock`，显式 `durationMin` 前置校验 15–720 分钟并与 `domain.ValidateTimeBlock` / `DueAtMs` / `DueAllDay` 保持一致）、提醒（`remindDate`/`remindAtMs`/`clearRemind`）、`update_task` 非覆写式 `appendNotes`（与 `notes` 互斥且禁空）及 `create_task` 历史迁移 `status`（`todo`/`done`/`wont_do`）与 `completedDate`/`completedAtMs`（`update_task` 仍禁止直接设 `status=done`）。
  - `PreviewActionBatch` 经真实事务 `ROLLBACK` 零副作用试算；`ApplyActionBatch` 单事务原子写业务表、`tasks_fts`、`sync_outbox` 与纯本地 `ai_action_batches`（保留最新 50 批、不入同步）。
  - `UndoActionBatch` 覆盖 `tasks`/`tags`/`task_tags`/`subtasks`/`lists` 冲突检测、按防孤儿顺序写回且严格使用单调递增 `updated_at_ms` 兼容 LWW。
  - `analytics` 仅经 `*store.Store` 公开只读方法聚合工作区快照与复盘统计（零写权限与裸 `*sqlite.Tx`）；`BuildReviewSummary` 支持可选 `listId` 隔离完成任务（经 `ListCompletedTasksInListSince` 在 SQL 层先过滤再 `LIMIT`）、关联专注（`FocusSessionRow.TaskListID` 保留已软删任务历史标题并过滤已软删清单）与拖延信号；`OpenReadOnly` 与 `cli.ResolveDBPath` 对缺失库零建库。
  - **禁止**：在批次动作中暴露永久删除操作；放宽 `update_task` 设 `status=done` 或绕过时间块/互斥前置校验；将 `ai_action_batches` 写入 `sync_outbox`；在撤销时倒退 `updated_at_ms` 或绕过跨实体冲突检查静默覆盖；向 `store` 外暴露裸 `*sqlite.Tx`。

- **本机 CLI / `stdio` MCP 与跨进程刷新**（`cmd/tickgo/`、`internal/client/cli/`、`internal/client/mcp/`、`cmd/app/watcher.go`、`internal/client/service/{integration.go,integration_uninstall.go}`、`skills/embed.go`、`scripts/build-client.sh`）
  - `cmd/tickgo/main.go` 仅保留薄入口，CLI 命令编排、格式化与 DB 路径解析归属 `internal/client/cli/`（含零 DB 副作用的 `--version`/`-v`/`version [--json]`、只读 `lists` 固定 `{"inboxCount","lists":[...]}` 与 `tags` 固定 `{"tags":[...]}` 非空数组契约、`review --list`、`tasks list --offset/--limit 0/--fields` 无整型溢出分页、`tasks done [--reopen]` 与 `tasks update` 经 `openExistingWritableDB` + `Store.ApplyActionBatch` 执行、撤销冲突在 `--json` 下透出结构化 `batchId`/`conflicts` 数组，且只读与既有记录写命令对缺失库零建库）。
  - 零外部依赖 JSON-RPC 2.0 `stdio` MCP（`stdout` 严禁混入日志、4 MiB 限流），默认全部 7 个工具在 `tools/list` 显式输出非 `omitempty` 的标准 `annotations`（`readOnlyHint`/`destructiveHint`/`idempotentHint`/`openWorldHint`：4 个只读工具 `readOnlyHint: true`，3 个写工具含 `tickgo_batch_actions` 强制 `readOnlyHint: false`）以对接宿主 Agent 只读护栏；`tickgo_search_tasks` 支持无溢出 `offset` 分页（返回 `total`/`offset`/`truncated`/`tasks`），`tickgo_undo_batch` 冲突错误透出结构化 `batchId`/`conflicts` 数组。
  - `tickgo mcp --read-only` 实施三层进程级只读护栏：以 `store.OpenReadOnly` 打开既有库（缺失库返回 `exitNotFound` 且零建库）、以工具定义 `Annotations.ReadOnlyHint` 为单一事实源在 `tools/list` 仅暴露 4 个只读工具、并在 `tools/call` 拦截全部写工具（含 `tickgo_batch_actions(dryRun=true)`）返回确定性 `read_only_mode` 错误而不触碰底层只读 SQLite 写事务（未知工具名仍返回 JSON-RPC `-32602`）。
  - 本地开发脚本 `build:cli` 禁用 `-trimpath` 以保持 `mygo/plugins/sqlite` `libSqlitecore` 原生库定位（`MYGO_NATIVE_SQLITECORE` / 可执行文件同目录 / 本机缓存）；桌面打包入口 `scripts/build-client.sh`（被 `bun run build` 与 `.github/workflows/release-client.yml` 共用，解析 `-platform`/`-version`/`-o`/`-sign` 并校验版本号；macOS 未显式传 `-sign` 时支持 `TICKGO_SIGN_IDENTITY` 或自动选用已信任的本机 `"TickGo Local Dev"` 代码签名证书以维持钥匙串 ACL 跨版本连续性，其中无 Apple Team ID 的本机自签名证书跳过 `--options runtime` 直接重签内嵌动态库/CLI 与 `.app`，避免 Hardened Runtime Library Validation 拦截 `dlopen(libSqlitecore.dylib)`）以 `-trimpath` 编译 `cmd/tickgo` 暂存至平台资源目录（macOS 为 `resources/darwin-<arch>/tickgo`，Linux/Windows 为防与主程序名冲突的 `resources/<goos>-<goarch>/tickgo-cli[.exe]`），由 `mygo build` 随包复制到 `TickGo.app/Contents/Resources/tickgo`（或非 macOS 程序同目录，与 `libSqlitecore` 并列并随包签名，经外部 symlink 调用时由 `mygo` 自动 `EvalSymlinks` 定位同目录动态库），并在退出时自动清理暂存文件；Release 同步复用该二进制与动态库产出独立 `.tar.gz` 归档。
  - `AppService` 外部 Agent 一键接入与安全卸载（`AgentIntegration`、`InstallCLISymlink`、`UninstallCLISymlink`、`InstallAgentSkill`、`UninstallAgentSkill`）通过 `skills/embed.go`（`embed.FS`）作为 Skill 单一事实源（并在桌面端返回 `SkillPreview` 供安装前预审）离线写入固定白名单目标目录（`~/.agents/skills/tickgo`、`~/.claude/skills/tickgo`、`~/.gemini/config/skills/tickgo`），在 `WhenReady` 前零文件系统副作用，CLI 探测通过 `os.SameFile` 排除当前运行的 GUI 主进程并依据 `mygo.IsDev()` 支持开发态 `build/tickgo`，写与卸载操作均经 `integrationMu` 串行；安装使用随机临时软链名原子切换，卸载仅移除指向 TickGo CLI 的软链及白名单内受管 `SKILL.md` / `references/cli-and-mcp.md` 并在目录为空时才清理空目录，拒绝覆写或删除既有非软链 CLI 文件、非 TickGo 软链、任何层级的软链 Skill 路径（含 `references/` 与子文件）、冲突普通文件或用户自定义文件，且不触发 `sync_outbox` 或访问 Keychain。
  - `cmd/app` 仅在 `WhenReady` 后由单协程轮询 `PRAGMA data_version` 并借 `wakeCh` 非阻塞激活检查，检测到外部提交后广播 `DataChanged` 并唤醒同步。
  - **禁止**：向 `mcp` `stdout` 输出非协议文本；给 MCP `annotations` 布尔字段加 `omitempty` 或将可写工具误标为 `readOnlyHint: true`；在 `tasks done`/`tasks update` 中绕过 `Store.ApplyActionBatch` 或对缺失库静默建库；让 `mcp --read-only` 静默建库、放行写工具（含 `dryRun=true`）或泄漏底层只读 SQLite 报错；给本地 `build:cli` 添加 `-trimpath`；发布不含 `libSqlitecore.dylib` 的裸 CLI 二进制或向 `InstallAgentSkill`/`UninstallAgentSkill` 开放任意路径参数；覆写或删除用户既有非软链 CLI 文件、非 TickGo 软链、软链 Skill 目录或目录内用户自建文件；在 `WhenReady` 前或在 UI 主线程直接执行外部 SQLite 轮询。

- **客户端本地 JSON 快照导出与导入**（`internal/client/store/{portability_export.go,portability_validate.go,portability_import.go}`、`internal/client/service/app.go`、`internal/client/cli/portability.go`、`frontend/src/features/backup/DataPortabilityModal.tsx`）
  - 仅导出活跃领域表（`lists`/`tags`/`tasks`/`subtasks`/`task_tags`/`focus_sessions`），零凭据泄漏；`tickgo export` 经 `OpenReadOnly` 零副作用导出。
  - 导入前由 `ParseAndValidateSnapshot` 校验版本、32 MiB 体积上限、同步线缆上限（ID ≤ 128 字节、单记录 ≤ 256 KiB、任务/标签 ID 禁含 `:`）、实体字段与防重 ID（且 CLI 先校验再开库零建库副作用）。
  - 单 SQLite 事务内按父先于子顺序非破坏合并（不删除无关本地记录、复用 `domain.ValidateTagName` 重映射同规范名标签防 UNIQUE 冲突），全部写入行经 `enqueueOutboxTx` 进入同步队列。
  - **禁止**：将 `sync_meta`、token、AI API Key 或 `ai_action_batches` 写入导出快照；未校验直接落库或让超限记录毒化 `sync_outbox`；在导入时删除快照外本地数据或绕过 `enqueueOutboxTx`。

- **客户端本地写、时间块与全量快照裁剪**（`internal/client/store/sync.go`：`enqueueOutboxTx`；各实体写入事务 `s.db.TransactionFunc`：`lists.go`/`tasks.go`/`tasks_batch.go`/`tasks_undo.go`/`tags.go`/`subtasks.go`/`focus.go`/`quickadd.go`/`portability_import.go`；`internal/client/store/sync_apply.go`：`pruneMissingSnapshotRowsTx`、`applyRemoteTagTx`）
  - 本地变更与 `tasks_fts`、`sync_outbox` 在同一 SQLite 事务内原子提交；重复任务单步撤销（`Store.UndoTaskComplete` / `TaskService.UndoComplete`）在单事务内以单调递增 `updated_at_ms` 恢复原任务（仅允许 `todo`/`wont_do`），`spawnNextOccurrenceTx` 将派生任务及其克隆 `subtasks`/`task_tags` 统一打上派生时间戳与本机 `deviceID`，撤销时仅当派生周期任务仍为 `todo`、`updated_at_ms` 严格匹配、其 `subtasks` 与 `task_tags` 均无任何新增/编辑/勾选/删除或异机变更、且无活跃关联 `focus_sessions` 时才经 `softDeleteTaskCascadeTx` 级联软删并入 `sync_outbox`，否则保留派生任务不静默覆盖。
  - `Task` 可选时间块（`StartAtMs`/`DurationMin`，v4 迁移，经 `domain.ValidateTimeBlock` 校验 15–720 分钟并与 `DueAtMs`/`DueAllDay` 保持一致）向后兼容旧客户端与服务端透明 JSON 同步；`OpenReadOnly` 探测列存在性对未迁移旧库零写兼容。
  - 远端标签写入统一走 `domain.ValidateTagName`（畸形名称安全降级至 `item.ID` 不阻塞拉取）并分配无冲突 `normalized_name`，槽位释放后按 `id ASC` 确定性本地自愈（不改 `updated_at_ms`、不入 `sync_outbox`）。
  - 全量快照裁剪按子表先于父表外键顺序执行、同步清 `tasks_fts`，且绝不误删仍在 `sync_outbox` 等待推送的本地记录。
  - **禁止**：绕过 `enqueueOutboxTx` 直写业务表；破坏时间块字段一致性或旧库只读兼容；让远端标签绕过规范化或因 `normalized_name` 冲突阻塞同步；自愈标签时写入 `sync_outbox`；打乱快照裁剪外键顺序或跳过 `sync_outbox` 保护。

### 客户端同步与服务端安全原语

- **客户端同步并发与生命周期**（`internal/client/syncer/{syncer.go,http.go,ws.go}`、`cmd/app/main.go`）
  - 严格遵守 `syncMu` → `refreshMu` → `mu` 锁序（不在持 `mu` 时调用 `cancel()` 或执行网络/Keychain I/O）；首次登录须先 `EnqueueAllForInitialSync` 再落盘 `owner_user_id`。
  - `refreshTokens` 与 `storeAuthTokensAndResetWS` 均先写 `secretRefreshToken` 再写 `secretAccessToken`（轮换部分写失败时清理过期 access token 自愈防 `ErrTokenReuse`，登录部分写失败回滚 refresh token 且元数据落盘失败清理凭据）；Keychain 读 I/O 错误与缺失 token 严格分离不误判 `StateAuthExpired`。
  - 登录与 `Logout` 递增 `sessionEpoch` 并取消 `wsCancel`；`Close` 取消 `wsCancel`、置 `stopped=true` 并关闭 `stopCh`、`Run` 同步回收后台推送协程。
  - `connectAndListenWS` 异步派发同步至 `runDebouncedPushLoop` 保持 `conn.Read` 不饿死 Ping/Pong 控制帧，`dialSyncWS` 遇 401 刷新后立即重试一次。
  - `WakeReconnect`（网络恢复/休眠唤醒）强制取消在途 `wsCancel` 零退避重连；`ProbeOrReconnect`（窗口切回前台）经连接内受 `wsGen` 守卫并同步回收的单探活协程 `conn.Ping` 检测半开连接。
  - **禁止**：在持 `mu` 期间反向获取 `refreshMu`/`syncMu` 或执行 I/O；先写 `secretAccessToken` 再写 `secretRefreshToken`；将 Keychain 读 I/O 错误误判为 `errAuthExpired`；在 WS 读协程内同步阻塞 `SyncNow` 饿死控制帧；在 `ProbeOrReconnect` 无界派生探活协程或绕过 `sessionEpoch`/`wsGen`/`stopped` 校验改写连接状态；跳过跨账号本地库所有权拦截。

- **服务端会话轮换与重放防护**（`internal/server/store/auth.go`：`RotateSession`、`ResetUserPassword`、`DeleteUser`；`internal/server/auth/{jwt.go,password.go}`）
  - 单事务校验 `deviceID`、过期时间与吊销标记；收到已吊销 refresh token（重放）立即在同事务内吊销整个会话家族并返回 `ErrTokenReuse`。
  - `ResetUserPassword` 单事务更新密码哈希并吊销该用户全部活跃会话；`DeleteUser` 单事务删除账号并级联清理该用户会话与同步表；密码统一 Argon2id，令牌在库中仅存哈希。
  - **禁止**：在事务外拆步执行查旧/吊销/签新或重置密码后遗留旧会话；跳过 `deviceID` 绑定或明文存储 refresh token。

- **服务端多租户同步存储**（`internal/server/store/sync.go`：`ApplyPush`、`PullChanges`；`internal/server/api/sync.go`：`authenticateRequest`）
  - 全部读写 SQL 显式限定 `WHERE user_id = ?`；`authenticateRequest` 与 `ApplyPush`/`PullChanges` 均在同事务/入口校验账号仍存在（缺失返回 `ErrNotFound`→`401 UNAUTHORIZED`，瞬态 DB 错误保持 `500`），防止已删账号触发空 `full=1` 快照裁剪或外键 500。
  - `ApplyPush` 单事务确定性 LWW（`domain.CompareVersion`）与单调 `seq_alloc`；`PullChanges` 落后 `min_available_seq` 且非全量快照时返回 `ErrResyncRequired`，全量末页将 `NextSeq` 钳位至 `>= min_available_seq`。
  - **禁止**：省去 `user_id` 过滤条件、绕过已删账号存在性校验或 `validateChangeRecord`；将非 `ErrNotFound` 存储错误误判为 `401`；在非全量拉取下吞掉 `ErrResyncRequired`。

- **服务端公网防护、脱敏日志与 HTTP 超时**（`internal/server/api/{server.go,auth.go,sync.go,proxy.go}`、`internal/server/hub/hub.go`、`cmd/server/{config.go,serve.go}`）
  - **受信代理源 IP 解析**：`ParseTrustedProxies` / `ParseTrustedProxiesCSV` 在 `parseServeConfig` 与 `api.New` 双入口强校验 IP/CIDR（拒绝非法段与 IPv6 `%zone` 后缀，空串按未配置处理）；`TrustProxy=true` 未显式指定 `TrustedProxies` 时默认仅信任 loopback 与 RFC1918/ULA 私网段（`127.0.0.0/8`、`::1/128`、`10.0.0.0/8`、`172.16.0.0/12`、`192.168.0.0/16`、`fc00::/7`）；peer IP 经 `.WithZone("").Unmap()` 规范化后仅命中信任集合时从右向左扫描 `X-Forwarded-For` 跳过受信代理跳，遇非法或带 `%zone` 值立即回退规范 peer IP 且不降级读 `X-Real-IP`；启动 `Info` 日志输出 `trusted_proxies` 生效策略，未开 `TrustProxy` 却配置白名单时发出 `Warn`。
  - **Argon2id 并发闸门与 5 组独立限流**：`hashPasswordBounded` / `verifyPasswordBounded` 通过默认容量 `3` 的非阻塞信号量 `kdfSem`（`defer` 必释放）仅包裹 `HashPassword` 与 `VerifyPassword`（覆盖真实用户与 `dummyArgonHash`），满额直返 `429 RATE_LIMITED` + `Retry-After: 1`；5 组独立 `auth.RateLimiter`（`authIPLimiter` `20/m burst 12`、`loginEmailLimiter` `10/m burst 6` 且位于 `GetUserByEmail` 前抗枚举、`syncIPLimiter` `600/m burst 240`、`syncUserLimiter` `300/m burst 200` 对齐客户端 `maxPullPages=200`、`healthLimiter` `120/m burst 60`）超限统一返回 `429 RATE_LIMITED` 与整数秒 `Retry-After`。
  - **WS 原子容量准入**：`hub.NewWithLimits` / `Hub.TryRegister` 在单互斥锁内原子校验单用户（默认 `16`）与全局（默认 `256`）上限，于 `websocket.Accept` 升级前占位，满额直返 `429 RATE_LIMITED` 且不驱逐既有连接；`defer unregister()`（`sync.Once`）晚于 `conn.CloseNow()` 释放槽位并在 `Accept` 失败路径零泄漏。
  - **每请求截止、安全响应头与脱敏日志**：`buildHTTPServer` 固定 `ReadHeaderTimeout: 10s`、`IdleTimeout: 60s`、`ReadTimeout: 0`、`WriteTimeout: 0` 并将 `ErrorLog` 桥接至 `slog`；`ServeHTTP` 入口经 `http.ResponseController` 按路径施加每请求读写截止（`/api/v1/sync/{push,pull}` 用 `SyncTimeout: 30s`，其余含 `/api/v1/sync/ws` 握手期用 `AuthTimeout: 15s`），并复用 Go `net/http` 在 `finishRequest` 与 `Hijack()` 后自动归零底层连接截止的语义；`statusResponseWriter` 保持 `Hijack`/`Flush`/`Unwrap` 透传；`writeJSON` 统一写 `X-Content-Type-Options: nosniff`，`/api/v1/auth/` 前缀统一写 `Cache-Control: no-store`；`logRequest` 仅记录 `method`/`path`（不含查询串、请求头与请求体）/`status`/`duration_ms`/`client_ip`（先判 `5xx→Error` 与 `429→Warn`，再将 `/healthz < 500` 降为 `Debug`）；`writeInternalError` 仅记录 `op`/`method`/`path`/`client_ip`/`err`。
  - **禁止**：在错误响应或日志中记录 token、密码、查询串或请求体明文；无条件信任非受信 peer 的 `X-Forwarded-For`/`X-Real-IP` 或将非法/带 `%zone` 字符串作为限流桶键；绕过 `kdfSem` 直接在登录/注册 HTTP 路径执行 Argon2id 或把 `loginEmailLimiter` 移到 `GetUserByEmail` 之后引入邮箱枚举侧信道；在 `websocket.Accept` 之后才检查 WS 容量或在 `Accept` 前手工清空握手截止；引入未透传 `Hijack`/`Unwrap` 的响应包装或为 `http.Server` 设置非零全局 `ReadTimeout`/`WriteTimeout`；将 `Dockerfile` 默认改为开启开放注册。

### 桌面/移动启动与前端收口

- **桌面/移动启动与后台保活**（`cmd/app/main.go`：`bindServices` / `startRuntime`；`internal/client/platform/{desktop.go,mobile.go}`：`RunBackgroundTask`）
  - 服务绑定早于 `mygo.App.Run()`，SQLite 与运行时初始化全部推迟至 `WhenReady`（确保 `mygo generate` / `mygo dev` 无副作用）。
  - `RunBackgroundTask` 在前台切后台时同步申请 `mygo.Power.KeepRunning` 再异步执行，纯本地离线模式切后台不申请系统保活。
  - **禁止**：在 `WhenReady` 之前打开 SQLite 或触发 FFI；在 goroutine 内部延迟申请 `KeepRunning`。

- **前端 IPC 绑定、通道桥接、跨层类型与堆叠弹窗**（`frontend/src/generated/mygo.ts`、`frontend/src/lib/mygoChannel.ts`、`frontend/src/lib/types.ts`、`frontend/src/hooks/useDialogA11y.ts`）
  - `mygo.ts` 由 `bun run generate`（等价于 `./node_modules/.bin/mygo generate`）唯一产出（路径定义于 `mygo.config.ts`）；流式 `mygo-runtime` `Channel` 创建与 `AbortSignal` 取消/释放统一收口至 `lib/mygoChannel.ts`（`runWithMyGoChannel`）。
  - 跨层共享类型归属 `lib/types.ts`；所有模态窗/抽屉复用 `useDialogA11y` 统一协调顶层 Escape 栈、busy 锁与 Tab 焦点环。
  - **禁止与门禁**：`graph/forbid/frontend-no-raw-mygo-runtime`、`graph/layer/frontend-layers`；禁止手改 `frontend/src/generated/mygo.ts`；禁止在 `components/` 或 `hooks/` 向上导入 `features/`；禁止各弹窗私自监听全局 `Escape` 破坏堆叠关闭顺序。

---

## 关键跨端与配置不变量

- **单向生成同步**：修改 Go 绑定服务（`internal/client/service/**`）、其 IPC 签名暴露的跨包导出类型（`internal/domain/**`、`internal/client/{ai,store,pomodoro,syncer}/**`、`internal/syncproto/**`）或 `mygo.config.ts` 后，必须重新运行 `bun run generate`（等价于 `./node_modules/.bin/mygo generate`）并同步提交更新后的 `frontend/src/generated/mygo.ts`。
- **离线优先与测试独立性**：根目录 `package.json` 的 `test` 脚本不强绑 `tea-guard` 二进制（避免阻断未安装 `tea-guard` 的环境）；控熵与规则自测通过独立脚本 `bun run guard` 执行。
- **防假绿治理**：`tea-guard.yaml` 开启 `governance.on_empty_rule / on_stale_ignore / on_stale_override: error`，仓库保持零 `tea-guard:ignore`、零未授权外置 `plugins`、零死 glob。
