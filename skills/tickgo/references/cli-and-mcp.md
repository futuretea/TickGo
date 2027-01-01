# TickGo CLI 与 MCP 完整参考

本文件补充 [SKILL.md](../SKILL.md) 的命令参数、退出码、批次 JSON Schema 与 MCP 工具定义。

---

## 1. 全局标志与数据库路径解析

全局标志（`--db` / `--data-dir` / `--dev` / `--init` / `--tz`）可置于子命令**之前、两级子命令之间或子命令之后**（须位于 `--` 之前；`-v` / `--version` 仅作根级标志）。即使拆分在子命令前后，`--db` / `--data-dir` / `--dev` 仍严格互斥，且保留原有零建库保护与 `--` 透传语义：

| 全局标志 | 说明 |
|---|---|
| `--db <path>` | 显式指定 SQLite 文件路径（与 `--data-dir`、`--dev` 互斥） |
| `--data-dir <dir>` | 指定数据目录，解析为 `<dir>/tickgo.db` |
| `--dev` | 指向开发库（`<UserConfigDir>/TickGo Dev/tickgo.db`） |
| `--init` | 当正式库不存在且检测到开发库存在时，显式允许新建正式库 |
| `--tz <IANA>` | 指定时区（如 `Asia/Shanghai`），未传则回退本机时区 |
| `-v` / `--version` | 打印版本（零建库副作用） |

**路径优先级**：`--db` / `--data-dir` / `--dev` > `TICKGO_DB` > `TICKGO_DATA_DIR` > 默认正式库（`<UserConfigDir>/TickGo/tickgo.db`）。

**零建库保护**：
- 只读命令（`version`、`doctor`、`context`、`lists`、`tags`、`tasks list`、`tasks view`、`batch history`、`review`、`export`、`mcp --read-only`）与既有记录写命令（`tasks done`、`tasks update`、`batch preview`、`batch undo`）在目标库不存在时一律返回 `db_not_found`（退出码 `4`），绝不静默建库。
- `import` 先在内存中校验完整快照合法性，失败零建库副作用。

---

## 2. CLI 命令速查

| 命令 | 用途 | 关键参数 |
|---|---|---|
| `tickgo version [--json]` | 输出版本 | `--json` → `{"version": "..."}` |
| `tickgo doctor [--json]` | 诊断 DB 路径、SQLite 驱动、统计与 MCP 配置样例 | `--json` |
| `tickgo context [flags]` | 工作区有界快照（逾期/今日/未排期/日历负载/四象限/近期批次） | `--days <n>`（默认 7）、`--list <id\|name>`、`--max-per-bucket <n>`（默认 30）、`--json` |
| `tickgo lists [--json]` | 列出未删除自定义清单及活跃数与收集箱数 | `--json` → `{"inboxCount": n, "lists": [...]}` |
| `tickgo tags [--json]` | 列出活跃标签及关联任务数 | `--json` → `{"tags": [...]}` |
| `tickgo tasks list [flags]` | 筛选或全文搜索任务 | `--view today\|next7\|inbox\|all\|completed\|list\|tag`（设了 `--list`/`--tag`/`--query` 默认 `all`，否则 `today`）、`--list <id\|name>`、`--tag`、`--query`、`--include-completed`、`--offset <n>`、`--limit <n>`（默认 50，`0` 不限）、`--json`、`--fields <csv>`（需配 `--json`） |
| `tickgo tasks view <id> [--json]` | 查看单任务完整备注、排期、时间块、提醒、重复与子任务 | `--json` |
| `tickgo tasks done <id> [flags]` | 完成或重开任务（生成可撤销批次） | `--reopen`、`--json` |
| `tickgo tasks update <id> [flags]` | 原子更新任务字段（生成可撤销批次） | `--title`、`--notes`、`--append-notes`、`--priority 0-3`、`--status todo\|wont_do`、`--list <id\|name>`、`--clear-list`、`--due`、`--clear-due`、`--start`、`--duration 15-720`、`--clear-time-block`、`--remind`、`--clear-remind`、`--recurrence`、`--tags <csv>`、`--tag-ids <csv>`、`--clear-tags`、`--json` |
| `tickgo add [flags] <raw-text \| ->` | 内联语法快录任务（`-` 从 `stdin` 读） | `--list <id\|name>`、`--json` |
| `tickgo batch preview` | 事务试算并回滚验证批次 JSON | `--file <path>` 或 `--stdin`、`--json` |
| `tickgo batch apply` | 原子执行可撤销批次（支持 `--dry-run`） | `--file <path>` 或 `--stdin`、`--dry-run`、`--json` |
| `tickgo batch history` | 查看近期本地 AI/CLI 批次（滚动保留 50 条） | `--limit <n>`（默认 10）、`--json` |
| `tickgo batch undo [batch-id]` | 撤销最新或指定批次 | `--force`（覆盖批后修改冲突）、`--json` |
| `tickgo review [flags]` | 统计完成数、番茄专注与拖延信号 | `--days <n>`（默认 7）、`--list <id\|name>`、`--json` |
| `tickgo export [flags]` | 导出零凭据 JSON 快照（默认 `stdout`） | `--out <path>`、`--force`、`--json`（需配 `--out`） |
| `tickgo import [flags]` | 非破坏合并导入快照（不删除快照外本地数据） | `--file <path>` 或 `--stdin`、`--overwrite`、`--json` |
| `tickgo mcp [--read-only]` | 启动 JSON-RPC 2.0 `stdio` MCP Server | `--read-only`（只读开库、仅露 4 只读工具、拦写调用） |

**`--list <id|name>` 解析规则**（适用于 `context`、`tasks list`、`tasks update`、`add`、`review`）：先精确匹配未删除清单 ID（ID 优先于同名清单）；未命中时按大小写不敏感匹配未删除清单名，唯一命中即解析为对应 `listId`；命中多个重名清单时返回退出码 `2` 与 `ambiguous_list_name`（列出全部候选 ID 与名称）；未命中返回退出码 `4` 与 `not_found`。

`tasks list --fields` 允许字段白名单：`id,title,status,priority,quadrant,dueDate,dueAtMs,dueAllDay,dueTz,startAtMs,durationMin,timeBlock,remindAtMs,completedAtMs,createdAtMs,updatedAtMs,recurrenceRule,listId,tagIds,subtaskCount,subtaskDoneCount,notes`。

---

## 3. 退出码与结构化错误码

| 退出码 | 含义 | 常见 `error.code` |
|---|---|---|
| `0` | 成功 | — |
| `1` | 运行时错误 | `runtime_error` |
| `2` | 参数/语法/校验/禁止动作错误 | `usage_error`、`unknown_command`、`invalid_db_flags`、`dev_db_exists_hint`、`ambiguous_list_name`、`invalid_view`、`invalid_offset`、`invalid_json`、`input_too_large`、`validation_error`、`forbidden_action`、`invalid_snapshot` |
| `3` | 状态冲突 | `undo_conflict`（附 `batchId` 与 `conflicts[]`）、`already_undone`、`file_exists` |
| `4` | 资源或数据库不存在 | `db_not_found`、`file_not_found`、`not_found` |

带 `--json` 时，CLI 将错误 JSON 写至 `stderr`：`{"error":{"code":"...","message":"...","hint":"...","batchId":"...","conflicts":[...]}}`。

---

## 4. 原子批次 JSON Schema（`batch preview/apply` 与 `tickgo_batch_actions`）

顶层结构（单批上限 `100` 条操作，输入上限 `4 MiB`）：

```json
{
  "summary": "本周研发排期",
  "timezone": "Asia/Shanghai",
  "ops": [
    {
      "op": "create_list",
      "ref": "q3",
      "name": "Q3 交付",
      "color": "#6366f1"
    },
    {
      "op": "create_task",
      "ref": "t1",
      "title": "完成服务端公网安全加固",
      "listId": "@q3",
      "priority": 3,
      "dueDate": "2026-07-02",
      "startDate": "2026-07-02 09:30",
      "durationMin": 90,
      "remindDate": "2026-07-02 09:15",
      "tagNames": ["后端", "安全"],
      "subtasks": ["补齐限流测试", "同步契约文档"]
    },
    {
      "op": "add_subtasks",
      "taskId": "@t1",
      "titles": ["部署前执行 nginx -t"]
    }
  ]
}
```

### 允许的 7 种非删除操作（`op`）

| `op` | 必填字段 | 常用可选字段与约束 |
|---|---|---|
| `create_list` | `name` | `ref`、`color`（默认 `#6366f1`）、`icon` |
| `create_task` | `title` | `ref`、`listId`（支持 `@<list-ref>`）、`notes`、`priority`（`0–3`）、`status`（`todo\|done\|wont_do`，历史迁移可带 `completedDate`/`completedAtMs`）、`dueDate`/`dueAtMs`、`dueAllDay`、`startDate`/`startAtMs`、`durationMin`（`15–720`，默认 `60`）、`remindDate`/`remindAtMs`、`recurrenceRule`、`tagIds`、`tagNames`、`subtasks` |
| `quick_add` | `rawText` | `ref`、`listId`（支持 `@<list-ref>`） |
| `update_task` | `taskId`（支持 `@<task-ref>`）+ 至少一项变更 | `title`、`notes` 与 `appendNotes` 互斥、`priority`、`status`（仅 `todo\|wont_do`，禁止 `done`）、`listId`/`clearList`、`dueDate`/`dueAtMs`/`clearDue`、`startDate`/`startAtMs`/`durationMin`/`clearTimeBlock`、`remindDate`/`remindAtMs`/`clearRemind`、`recurrenceRule`、`setTagIds`/`setTagNames`/`clearTags` |
| `complete_task` | `taskId` | `done`（默认 `true`，`false` 为重开；重复任务完成会自动生成下一期 `spawnedId`） |
| `add_subtasks` | `taskId`、`titles`（非空数组） | `taskId` 支持 `@<task-ref>` |
| `set_subtask_done` | `subtaskId`、`done`（布尔） | 切换单条子任务勾选态 |

---

## 5. `stdio` MCP 工具矩阵

所有工具均在 `tools/list` 显式输出 `annotations`（`readOnlyHint`、`destructiveHint`、`idempotentHint`、`openWorldHint`，无 `omitempty`）。

| 工具名 | `readOnlyHint` | `--read-only` 可见 | 核心参数与返回要点 |
|---|---|---|---|
| `tickgo_workspace_context` | `true` | 是 | `horizonDays`(1–31), `listId`, `maxPerBucket`(1–200), `recentBatchLimit`(1–50), `timezone` |
| `tickgo_search_tasks` | `true` | 是 | `view`, `query`, `listId`, `tagId`, `includeCompleted`, `offset`(>=0), `limit`(1–200), `timezone`；返回 `{total, offset, truncated, tasks}` |
| `tickgo_get_task` | `true` | 是 | `taskId`（必填）；返回完整任务与有序子任务 |
| `tickgo_review_summary` | `true` | 是 | `days`(1–90), `listId`, `timezone`；返回完成列表、按任务/按天专注统计与拖延信号 |
| `tickgo_quick_add` | `false` | 否（调用返 `read_only_mode`） | `rawText`（必填）, `listId`, `timezone`；返回 `{batchId, task}` |
| `tickgo_batch_actions` | `false` | 否（含 `dryRun=true` 亦拦截） | `summary`（必填）, `ops`（必填）, `dryRun`, `timezone` |
| `tickgo_undo_batch` | `false` | 否（调用返 `read_only_mode`） | `batchId`（可选）, `force`；冲突时返回 `isError: true` + `code: "undo_conflict"`, `batchId`, `conflicts[]` |

**MCP 客户端配置样例**（可在宿主配置中传 `--dev` / `--tz` / `--read-only`）：

```json
{
  "mcpServers": {
    "tickgo": {
      "command": "tickgo",
      "args": ["mcp"]
    },
    "tickgo-readonly": {
      "command": "tickgo",
      "args": ["mcp", "--read-only"]
    }
  }
}
```
