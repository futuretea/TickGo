---
name: tickgo
phase: implement
description: "通过 tickgo CLI / MCP 管理本地待办、排期、批次撤销与复盘；触发: tickgo, 待办管理, 番茄复盘, 任务排期."
metadata:
  relationship: standalone-specialist
  priority: medium
  consumes:
    - tickgo-workspace-request
  produces:
    - tickgo-task-action-result
---

# TickGo 本地待办与专注工作流

## 适用范围

用于通过本机 `tickgo` CLI 或 `stdio` MCP Server 查询、录入、更新、批量排期、撤销、备份与复盘 TickGo 离线优先待办库。写入落库后，运行中的桌面端会经 `PRAGMA data_version` 自动刷新界面并按既定策略入云同步队列。

**明确不做**：不使用 `sqlite3` 等外部工具直改 `tickgo.db`；不尝试通过 CLI/MCP 永久删除任务或清单（原语层禁止永久删除，须由用户在 TickGo App 内确认删除）；不操作云同步凭据或 `tickgo-server` 服务端运维。

完整命令参数、退出码、批次 JSON Schema 与 7 个 MCP 工具定义见 [references/cli-and-mcp.md](references/cli-and-mcp.md)。

---

## 核心原则

1. **先探测库路径，再执行读写**：**MUST** 在首次使用 CLI 操作前运行 `tickgo doctor --json` 核查目标库是否存在与 `devDbExistsHint`（防止误将正式库与 `--dev` 开发库混写，或触发隐式建库）；若当前宿主已挂载 TickGo MCP 工具，优先直接调用 MCP 工具，无需重复拉起 CLI。
2. **结构化读取与按需分页**：CLI 查询 **SHOULD** 始终带 `--json`，大列表配合 `--fields`、`--offset`、`--limit` 控制输出体积（MCP 使用 `tickgo_search_tasks` 的 `offset` / `limit`）；需要完整备注与子任务时再调用 `tasks view <id> --json` 或 `tickgo_get_task`。
3. **只读优先，批量变更先预览后确认**：纯查询与周期复盘优先走只读命令（缺失库零建库）或 `tickgo mcp --read-only`（仅暴露 4 个只读工具并阻断写调用）。涉及多任务排期、跨清单调整或新建多步任务树时，**MUST** 先运行 `tickgo batch preview --stdin --json` 或 `tickgo_batch_actions(dryRun=true)` 校验并向用户展示变更摘要，确认后再执行 `apply`；单条明确指令（`add` / `tasks done` / `tasks update`）可直接执行并返回 `batchId` 以便撤销。
4. **严禁绕过原语直写 SQLite 或伪造删除**：**MUST NOT** 直接对 `tickgo.db` 执行 SQL 写入（会绕过 `tasks_fts` 全文索引、`sync_outbox` 与 `ai_action_batches` 撤销账本），所有变更改走 `tickgo` CLI / MCP；标记“不做”改用 `--status wont_do`，回滚误操作改用 `batch undo` / `tickgo_undo_batch`，需要永久删除时提示用户在 App 内操作。
5. **撤销冲突先展示、获确认再强覆**：当 `batch undo` 或 `tickgo_undo_batch` 返回 `undo_conflict`（CLI 退出码 `3`）并给出 `batchId` 与 `conflicts` 明细时，**MUST** 先向用户列出批后被修改的实体与原因，不得静默追加 `--force` / `force: true`；仅在用户明确同意覆盖后续改动后才强制撤销。

---

## 操作流程

### 步骤 1：确认通道与目标数据库

- **MCP 通道**：若会话已暴露 `tickgo_*` 工具，直接按步骤 2–4 调用（只读审查或信息汇总场景推荐用 `tickgo mcp --read-only` 挂载）。
- **CLI 通道**：先执行健康与路径探测：

```bash
tickgo doctor --json
```

- 仅存在开发库时（`devDbExistsHint: true`），确认用户意图后加全局标志 `--dev`（如 `tickgo --dev context --json` 或 `tickgo context --dev --json`）；指定自定义库路径使用 `--db <path>` 或 `--data-dir <dir>`（三者互斥，可置于子命令前、两级子命令之间或子命令后，须位于 `--` 之前）。未建库时写操作遇到 `dev_db_exists_hint` 报错，须由用户确认改用 `--dev` 或显式 `--init`。

### 步骤 2：全局盘点、筛选与复盘

```bash
# 工作区概览（逾期 / 今日 / 未排期 / 未来 7 天日历负载 / 清单与标签）
tickgo context --days 7 --json

# 枚举自定义清单与标签（获取准确 listId / tagId）
tickgo lists --json
tickgo tags --json

# 分页检索并裁剪字段
tickgo tasks list --view next7 --offset 0 --limit 30 --json --fields id,title,priority,dueDate,timeBlock,listId
tickgo tasks view <task-id> --json

# 周期完成与番茄专注复盘（支持按清单 ID 或唯一清单名隔离）
tickgo review --days 7 --json
tickgo review --days 14 --list <id|name> --json
```

### 步骤 3：单步写入与原子批次排期

- **快速录入**（支持 `!高/!中/!低`、`#标签`、`今天/明天/后天/下周`）：
  ```bash
  tickgo add --json "明天 评审架构方案 !高 #工作"
  ```
- **单任务完成 / 重开 / 局部更新**（均自动记入可撤销批次；追加备注优先 `--append-notes` 避免覆写原备注）：
  ```bash
  tickgo tasks done <task-id> --json
  tickgo tasks done <task-id> --reopen --json
  tickgo tasks update <task-id> --priority 3 --due "2026-07-02" --start "2026-07-02 10:00" --duration 60 --append-notes "确认依赖风险" --json
  ```
- **多步原子批次（先 `preview`，用户确认后再 `apply`）**：通过 `create_list`、`create_task`、`quick_add`、`update_task`、`complete_task`、`add_subtasks`、`set_subtask_done` 7 种非删除操作组合，同批内可用 `"ref"` + `"@<ref>"` 引用前序新建清单或任务（字段规格与完整 JSON 示例见 [references/cli-and-mcp.md](references/cli-and-mcp.md)）：
  ```bash
  tickgo batch preview --stdin --json <<'EOF'
  {"summary":"拆解周报任务","ops":[{"op":"create_task","ref":"t1","title":"整理本周进展","dueDate":"2026-07-03","priority":2},{"op":"add_subtasks","taskId":"@t1","titles":["汇总完成项","列出下周风险"]}]}
  EOF
  # 确认 effects 无误后再执行：
  tickgo batch apply --file plan.json --json
  ```

### 步骤 4：撤销、备份与迁移

```bash
# 查看最近本地批次并按需撤销（默认撤销最近一条未撤销批次）
tickgo batch history --limit 10 --json
tickgo batch undo --json
tickgo batch undo <batch-id> --json

# 零凭据导出与非破坏合并导入（导入跳过冲突 ID；需覆盖时加 --overwrite）
tickgo export --out ./tickgo-backup.json --json
tickgo import --file ./tickgo-backup.json --json
```

---

## 注意事项

- **全局标志位置与 `--list <id|name>` 解析**：`--db`、`--data-dir`、`--dev`、`--init`、`--tz` 可放在子命令**之前、两级子命令之间或子命令之后**（须位于 `--` 之前，如 `tickgo context --dev --json`、`tickgo tasks --dev list --list 工作 --json`、`tickgo mcp --dev --read-only`），且 `--db`/`--data-dir`/`--dev` 跨位置拆分仍严格互斥；`context` / `tasks list` / `tasks update` / `add` / `review` 的 `--list <id|name>` 优先精确匹配清单 ID，其次按大小写不敏感唯一匹配未删除清单名，重名返回退出码 `2`（`ambiguous_list_name`）并列出全部候选 ID，未命中返回退出码 `4`（`not_found`）。
- **状态与字段互斥**：`tasks update` 与批次 `update_task` 不可直接将 `status` 设为 `done`（须改用 `tasks done` 或 `complete_task`）；`notes` 与 `appendNotes` 互斥；时间块 `--duration` / `durationMin` 须在 `15–720` 分钟内。
- **MCP `stdout` 纯净性**：`tickgo mcp` 使用换行分隔 JSON-RPC 2.0 通信，诊断信息输出至 `stderr`；编写启动包装脚本时不得向 `stdout` 打印额外文本。
- **macOS 发行包与内置 CLI 依赖**：正式版 `.dmg` 已在 `TickGo.app/Contents/Resources/` 内同时打包 `tickgo` 与 `libSqlitecore.dylib`，通过软链（如 App 内一键链接的 `~/.local/bin/tickgo`）调用时会自动 `EvalSymlinks` 解析同目录动态库；独立 `.tar.gz` CLI 归档中的 `tickgo` 与 `libSqlitecore.dylib` 须保持在同一目录（或显式设置 `MYGO_NATIVE_SQLITECORE`）。
- **退出码速查**：`0` 成功、`1` 运行时错误、`2` 用法/参数/校验/重名清单错误（含 `ambiguous_list_name`）、`3` 冲突（`undo_conflict` / `file_exists` / `already_undone`）、`4` 目标或数据库不存在（`db_not_found` / `not_found`）。
