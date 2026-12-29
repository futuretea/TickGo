> **消费协议与 skill 接线规则**：见 [AGENTS.md](AGENTS.md)（变更边界或原语须同次更新 [CONTRACT.md](CONTRACT.md)）。

# TickGo 审查契约

**典型失败形态**：离线优先同步丢数或跨租户串数据、无头服务端被误引入 `egoist/mygo`/CGO 依赖、以及静态架构门禁与代码现实漂移。

---

## 真实付过代价的坑

仅收录本仓库真实发生过返工、缺陷或审查打回的教训：

1. **绑定生成期触发 SQLite/FFI 副作用（`cmd/app/main.go`）**：在 `mygo.App.Run()` 之前初始化本地 SQLite 或运行时会导致 `mygo dev` / `mygo generate` 绑定生成失败；必须保持 `bindServices` 与 `WhenReady` 分离，将全部有副作用初始化放在 `startRuntime` 内（commit `33d5662`）。
2. **后台保活异步申请竞态与离线误保活（`internal/client/platform/{desktop,mobile}.go`、`cmd/app/main.go`）**：在 `go func()` 内再调用 `mygo.Power.KeepRunning` 会错过前台切后台的 OS 申请窗口，且未登录云同步的本地离线模式切后台不应申请保活；必须在调用线程同步获取释放函数后再启 goroutine，并在 `OnDidResignActive` 跳过未登录态（commit `1aa1039`）。
3. **QuickAdd 逻辑双份漂移与重复 `#tag` 漏入标题（`internal/domain/quickadd.go`、`internal/client/{store,service}`）**：曾出现重复 `#tag` 未被 `continue` 消费而拼进任务标题，以及 `TaskService.QuickAddInContext` 与 `Store.QuickAddTask` 各自维护一套解析+建标签逻辑；须统一走 `Store.QuickAddTask` 并先校验标题再创建标签（commit `1aa1039`、`06e6d53`）。
4. **番茄钟绑定已删/已完成任务 ID（`internal/client/service/pomodoro.go`）**：`StartFocus` 直接透传前端传入的 `taskID` 会让倒计时关联失效任务；必须先查库确认任务存在且为 `todo` 状态，否则回退自由专注清空 `taskID`（commit `1aa1039`）。
5. **前端目录循环依赖与 hook 错放目录（`frontend/src/**`）**：曾因 `mygo.ts` 与 `App.tsx` 同处 `frontend/src/`、`components`/`hooks` 向上引用 `features/sidebar/Sidebar` 的 `NavMode`、以及 `useDialogA11y.ts` 放在 `components/` 造成目录环与命名混杂；生成绑定固定放 `frontend/src/generated/`、共享类型放 `frontend/src/lib/types.ts`、hook 放 `frontend/src/hooks/`（commit `ed38dc4`）。
6. **前端交互状态串写与堆叠弹窗击穿（`frontend/src/features/**`、`frontend/src/hooks/**`）**：真实返工过的回归点包括——切任务未先 flush 任务 A 编辑会覆写任务 B、并发输入期间保存返回覆盖最新草稿、写失败清空用户草稿、从四象限/番茄钟发起搜索清空 `searchQuery`、移动端详情层内按 Escape 同时关闭确认框与底层的任务详情、错误提示被 compact 详情遮罩遮挡（commit `9c4cea9`、`034f1e6`；均已有 `frontend/src/test/{ux,regressions}.test.tsx` 回归保护）。
7. **`tea-guard.yaml` 字段与扫描边界误配（`tea-guard.yaml`、`.tea-guard/tests/**`）**：`forbid_imports` 排除测试用 `except_from`（非 `exclude`），`isolate` 不支持 `hint`；未把 `.tea-guard/tests/**` 加入顶层 `exclude` 会让 `tea-guard report` 把故意违规的夹具算进目录环；保留匹配 0 文件的 glob（如迁走 `mygo.ts` 后仍留 `frontend/src/*.ts`）会触发 `ZOMBIE` 与 `meta/empty-rule-match`（commit `2d6d65f`）。

---

## 本仓库审查 Pass

每次代码审查在通用质量之外，按改动范围执行以下本仓强制检查：

1. **控熵与架构门禁 Pass**：运行 `bun run guard`（`tea-guard check --all --format agent && tea-guard test --format agent`）须退出 0、0 error、0 warning 且全部夹具通过；`tea-guard report --format agent` 须保持 `dir_cycles=0`、无新增 `ZOMBIE`、零 `tea-guard:ignore`。
2. **全量测试与无头构建 Pass**：运行 `bun run test`（`go test -race -count=1 ./...`、`go vet ./...`、`tsc --noEmit`、`bun test`）与 `bun run build:web && go build ./... && bun run build:server`（证实 `cmd/server` 保持 `CGO_ENABLED=0` 无头可编译）。
3. **绑定一致性 Pass**（改 `internal/client/service/**`、其 IPC 签名暴露的 `internal/domain`/`internal/client/{ai,store,pomodoro,syncer}`/`internal/syncproto` 导出类型，或 `mygo.config.ts` 时）：重新运行 `bun run generate`（等价于 `./node_modules/.bin/mygo generate`），确认 `frontend/src/generated/mygo.ts` 与 Go 绑定完全一致、无手工修改痕迹。
4. **同步、并发与鉴权安全 Pass**（改 `internal/client/{store,syncer,secrets}/**` 或 `internal/server/{api,auth,store}/**` 时）：逐条对照 `CONTRACT.md` 核对事务边界（`*Tx` helper 复用外层事务不吞错）、锁序（`syncMu` → `refreshMu` → `mu`）、`sessionEpoch` 竞态保护、`RotateSession` 单事务重放整族吊销、多租户 `WHERE user_id = ?` 过滤，以及错误/日志不泄露 token 或密码。
5. **前端交互与无障碍 Pass**（改 `frontend/src/**` 可见 UI 或状态流时）：核对新增/改动弹窗复用 `useDialogA11y`、写失败不丢草稿、无嵌套交互按钮与裸 `outline-none`；必要时先启动 `bun run dev` 并按其输出的浏览器桥接端口运行 `TICKGO_URL="http://localhost:<port>" bun run verify:browser`（需本机安装 `agent-browser`）核查桌面/快录/移动端视口。
6. **项目级 Skill 接线**：当前仓库无项目级 skill 目录（后续在 `.agents/skills` 等目录新增项目级 skill 时，按包目录补挂「改本包前 **MUST** 加载 `$[<skill-name>]`」）。

---

## 仓库级严重级校准（与通用 P0/P1/P2 的差异）

| 级别 | 本仓库强制校准项 |
|------|-----------------|
| **P0（阻断）** | 绕过 `CONTRACT.md` 安全/持久化原语（token 或密码写入 SQLite/日志/WebView、服务端引入 `mygo` 或 `internal/client`、服务端同步 SQL 遗漏 `user_id` 租户隔离、削弱 `RotateSession` 重放整族吊销或 `deviceID`/过期校验、破坏 `syncMu`→`refreshMu`→`mu` 锁序或快照裁剪 `sync_outbox` 保护）；为让检查变绿而私自添加 `tea-guard:ignore`、放宽 `tea-guard.yaml` 阈值或删除负向夹具。 |
| **P1（显著缺陷）** | 改动架构边界或新增/修改原语未在同一次改动内更新 `CONTRACT.md`；破坏 `frontend/src/generated/mygo.ts` 零漂移（改 Go 服务未重生成或手改生成文件）；破坏前端 6 层单向依赖、兄弟 feature 隔离或 `dir_cycles=0`；引入 `tea-guard.yaml` 死 glob 或破坏 `bun run test` 对未装 `tea-guard` 环境的独立性。 |
| **P2（延后改进）** | 仅因契约文档措辞宽于当前控制圈产生的非实质边缘表述差异，或测试断言细节优化建议（不涉及上述边界与原语绕过）。 |

---

## 跳过路径

以下路径在常规代码审查中跳过风格与常规重构 finding（仅在对应专项 Pass 核查其一致性或有效性）：

- `frontend/src/generated/mygo.ts`：`mygo generate` 自动生成物，禁止手改，仅核对重生成零漂移。
- `.tea-guard/tests/**`：`tea-guard test` 规则自测夹具（包含故意构造的违规 `fail/` 样例），仅核对夹具覆盖有效性。
- `bun.lock`、`go.sum`：依赖锁文件。
- `build/`、`frontend/dist/`、`.mygo/`：本地构建与运行缓存产物（已被 `.gitignore` 忽略）。
