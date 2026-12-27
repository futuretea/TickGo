import { useMemo } from "react";
import {
  ListService,
  PomodoroService,
  SyncService,
  TagService,
  TaskService,
  type Priority,
  type Snapshot,
  type Task,
  type TaskUpdateInput,
} from "../mygo";
import type { ConfirmRequest } from "../components/ConfirmDialog";
import { endOfDayMs, formatDueBadge, localTimezone } from "../lib/format";
import type { WorkspaceState } from "./useWorkspace";

export interface QuickAddContextDefaults {
  defaultListId?: string;
  defaultPriority?: Priority;
  defaultDueAtMs?: number;
  defaultDueAllDay?: boolean;
  defaultTagIds?: string[];
}

type RunMutationFn = <T>(prefix: string, fn: () => Promise<T>) => Promise<T | undefined>;

function isDesktopViewport(): boolean {
  return typeof window === "undefined" || typeof window.matchMedia !== "function"
    ? true
    : window.matchMedia("(min-width: 1024px)").matches;
}

function getActiveQuickAddDefaults(navMode: WorkspaceState["navMode"]): QuickAddContextDefaults {
  if (navMode.kind !== "tasks") return {};
  if (navMode.view === "today") return { defaultDueAtMs: endOfDayMs(0), defaultDueAllDay: true };
  if (navMode.view === "list" && navMode.listId) return { defaultListId: navMode.listId };
  if (navMode.view === "tag" && navMode.tagId) return { defaultTagIds: [navMode.tagId] };
  return {};
}

export function resolveCreatedPlacementToast(
  navMode: WorkspaceState["navMode"],
  searchQuery: string,
  created: Pick<Task, "dueAtMs">
): string | null {
  if (searchQuery.trim()) return "已添加到收集箱";
  if (navMode.kind !== "tasks") return null;
  if (navMode.view === "completed") return "已添加到收集箱";
  if (navMode.view === "today") {
    if (!created.dueAtMs) return "已添加到收集箱（未设截止日期）";
    const badge = formatDueBadge(created.dueAtMs, false);
    if (badge && badge.text !== "今天" && !badge.overdue) return `已添加到「${badge.text}」`;
    return null;
  }
  if (navMode.view === "next7") {
    if (!created.dueAtMs) return "已添加到收集箱（未设截止日期）";
    if (created.dueAtMs > endOfDayMs(6)) {
      const badge = formatDueBadge(created.dueAtMs, false);
      return badge ? `已添加到「${badge.text}」` : "已添加到全部任务";
    }
  }
  return null;
}

function notifyCreatedPlacement(ws: WorkspaceState, created: Task) {
  const msg = resolveCreatedPlacementToast(ws.navMode, ws.searchQuery, created);
  if (msg) ws.showToast(msg);
}

function buildTaskActions(
  ws: WorkspaceState,
  tz: string,
  run: RunMutationFn,
  requestConfirm: (req: ConfirmRequest) => void
) {
  const quickAddTask = async (rawText: string, overrides?: QuickAddContextDefaults): Promise<boolean> => {
    const trimmed = rawText.trim();
    if (!trimmed) return false;
    const merged = { ...getActiveQuickAddDefaults(ws.navMode), ...overrides };
    const created = await run("创建任务失败", () =>
      TaskService.quickAddInContext({
        rawText: trimmed,
        timezone: tz,
        defaultListId: merged.defaultListId,
        defaultPriority: merged.defaultPriority ?? 0,
        defaultDueAtMs: merged.defaultDueAtMs,
        defaultDueAllDay: merged.defaultDueAllDay ?? false,
        defaultTagIds: merged.defaultTagIds,
      })
    );
    if (!created) return false;
    ws.scheduleRefresh();
    notifyCreatedPlacement(ws, created);
    if (isDesktopViewport()) ws.selectTask(created.id);
    return true;
  };

  const toggleComplete = async (id: string) => {
    const res = await run("更新任务状态失败", () => TaskService.toggleComplete(id, tz));
    if (!res) return;
    if (res.spawnedTask) {
      const due = formatDueBadge(res.spawnedTask.dueAtMs, false);
      ws.showToast(due ? `已完成，已自动创建下一次任务（${due.text}）` : "已完成，已自动创建下一次重复任务");
    }
    ws.scheduleRefresh();
  };

  const updateTask = async (id: string, patch: TaskUpdateInput): Promise<boolean> => {
    if (!(await run("保存任务失败", () => TaskService.update(id, patch)))) return false;
    ws.scheduleRefresh();
    await ws.refreshDetailIfSelected(id);
    return true;
  };

  const deleteTaskConfirmed = (id: string, title: string, subtaskCount = 0) => {
    const extra = subtaskCount > 0 ? `及其 ${subtaskCount} 个子任务` : "";
    requestConfirm({
      title: "删除任务",
      description: `确定永久删除任务「${title}」${extra}吗？此操作无法撤销。`,
      confirmLabel: "删除任务",
      tone: "danger",
      onConfirm: async () => {
        const ok = await run("删除任务失败", async () => {
          await TaskService.delete(id);
          return true;
        });
        if (!ok) return;
        if (ws.selectedTaskIdRef.current === id) ws.selectTask(null);
        ws.showToast("已删除任务");
        ws.scheduleRefresh();
      },
    });
  };

  return { quickAddTask, toggleComplete, updateTask, deleteTaskConfirmed };
}

function buildSubtaskAndTagActions(
  ws: WorkspaceState,
  run: RunMutationFn,
  requestConfirm: (req: ConfirmRequest) => void
) {
  const afterDetailMutation = async (taskId: string) => {
    ws.scheduleRefresh();
    await ws.refreshDetailIfSelected(taskId);
  };

  return {
    setTaskTags: async (taskId: string, tagIds: string[]) => {
      if (await run("更新标签失败", () => TaskService.setTags(taskId, tagIds).then(() => true))) {
        await afterDetailMutation(taskId);
      }
    },
    createSubtask: async (taskId: string, title: string): Promise<boolean> => {
      if (await run("添加子任务失败", () => TaskService.createSubtask(taskId, title))) {
        await afterDetailMutation(taskId);
        return true;
      }
      return false;
    },
    toggleSubtask: async (taskId: string, subtaskId: string) => {
      if (await run("切换子任务状态失败", () => TaskService.toggleSubtask(subtaskId))) {
        await afterDetailMutation(taskId);
      }
    },
    updateSubtaskTitle: async (taskId: string, subtaskId: string, title: string): Promise<boolean> => {
      if (await run("重命名子任务失败", () => TaskService.updateSubtaskTitle(subtaskId, title))) {
        await afterDetailMutation(taskId);
        return true;
      }
      return false;
    },
    deleteSubtaskConfirmed: (taskId: string, subtaskId: string, title: string) => {
      requestConfirm({
        title: "删除子任务",
        description: `确定删除子任务「${title}」吗？此操作无法撤销。`,
        confirmLabel: "删除子任务",
        tone: "danger",
        onConfirm: async () => {
          if (await run("删除子任务失败", () => TaskService.deleteSubtask(subtaskId).then(() => true))) {
            await afterDetailMutation(taskId);
          }
        },
      });
    },
  };
}

function buildOrganizationActions(
  ws: WorkspaceState,
  run: RunMutationFn,
  requestConfirm: (req: ConfirmRequest) => void
) {
  const deleteListConfirmed = (id: string, name: string, taskCount: number) => {
    const impact = taskCount > 0 ? `其中的 ${taskCount} 条未完成任务将自动移回「收集箱」。` : "该清单下暂无未完成任务。";
    requestConfirm({
      title: `删除清单「${name}」`,
      description: `${impact}此操作无法撤销。`,
      confirmLabel: "删除清单",
      tone: "danger",
      onConfirm: async () => {
        if (!(await run("删除清单失败", () => ListService.delete(id).then(() => true)))) return;
        if (ws.navMode.kind === "tasks" && ws.navMode.view === "list" && ws.navMode.listId === id) {
          ws.setNavMode({ kind: "tasks", view: "inbox" });
        }
        ws.showToast(`已删除清单「${name}」`);
        ws.scheduleRefresh();
      },
    });
  };

  const deleteTagConfirmed = (id: string, name: string, taskCount: number) => {
    const impact = taskCount > 0 ? `将从 ${taskCount} 条任务中移除标签 #${name}。` : `确定删除标签 #${name} 吗？`;
    requestConfirm({
      title: `删除标签 #${name}`,
      description: `${impact}此操作无法撤销。`,
      confirmLabel: "删除标签",
      tone: "danger",
      onConfirm: async () => {
        if (!(await run("删除标签失败", () => TagService.delete(id).then(() => true)))) return;
        if (ws.navMode.kind === "tasks" && ws.navMode.view === "tag" && ws.navMode.tagId === id) {
          ws.setNavMode({ kind: "tasks", view: "all" });
        }
        ws.showToast(`已删除标签 #${name}`);
        ws.scheduleRefresh();
      },
    });
  };

  return {
    createList: async (name: string, color: string): Promise<boolean> => {
      if (await run("创建清单失败", () => ListService.create({ name, color }))) {
        ws.scheduleRefresh();
        return true;
      }
      return false;
    },
    updateList: async (id: string, name: string, color: string): Promise<boolean> => {
      if (await run("更新清单失败", () => ListService.update(id, { name, color }))) {
        ws.scheduleRefresh();
        return true;
      }
      return false;
    },
    deleteListConfirmed,
    createTag: async (name: string) => {
      const created = await run("创建标签失败", () => TagService.create({ name }));
      if (created) ws.scheduleRefresh();
      return created;
    },
    updateTag: async (id: string, name: string): Promise<boolean> => {
      if (await run("重命名标签失败", () => TagService.update(id, { name }))) {
        ws.scheduleRefresh();
        return true;
      }
      return false;
    },
    deleteTagConfirmed,
  };
}

function buildFocusAndSyncActions(
  ws: WorkspaceState,
  run: RunMutationFn,
  requestConfirm: (req: ConfirmRequest) => void
) {
  const startFocusForTask = (taskId: string) => {
    const runStart = async () => {
      const snap = await run("启动番茄专注失败", () => PomodoroService.startFocus(taskId, 25));
      if (!snap) return;
      ws.setPomodoro(snap);
      ws.setNavMode({ kind: "pomodoro" });
    };
    if (ws.pomodoro && ws.pomodoro.state !== "idle") {
      const curLabel = ws.pomodoro.taskTitle ? `「${ws.pomodoro.taskTitle}」` : "当前计时";
      requestConfirm({
        title: "切换番茄专注任务",
        description: `正在进行${curLabel}（剩余 ${ws.pomodoro.trayText || "进行中"}）。切换前会先结束当前计时并保存已满 1 分钟的专注记录，是否继续？`,
        confirmLabel: "结束并切换",
        tone: "primary",
        onConfirm: async () => {
          await run("结束当前番茄失败", () => PomodoroService.stop());
          await runStart();
        },
      });
      return;
    }
    void runStart();
  };

  return {
    startFocusForTask,
    runPomodoroAction: async (prefix: string, action: () => Promise<Snapshot>) => {
      const snap = await run(prefix, action);
      if (snap) {
        ws.setPomodoro(snap);
        ws.scheduleRefresh();
      }
    },
    syncLogin: async (url: string, email: string, password: string) => {
      ws.setSyncStatus(await SyncService.login(url, email, password));
      ws.scheduleRefresh();
    },
    syncRegister: async (url: string, email: string, password: string) => {
      ws.setSyncStatus(await SyncService.register(url, email, password));
      ws.scheduleRefresh();
    },
    syncNow: async () => {
      ws.setSyncStatus(await SyncService.syncNow());
      ws.scheduleRefresh();
    },
    syncLogout: async () => {
      ws.setSyncStatus(await SyncService.logout());
      ws.scheduleRefresh();
    },
  };
}

export function useWorkspaceMutations(
  ws: WorkspaceState,
  requestConfirm: (req: ConfirmRequest) => void
) {
  const tz = useMemo(() => localTimezone(), []);

  const runMutation: RunMutationFn = async (prefix, fn) => {
    try {
      const res = await fn();
      ws.setError(null);
      return res;
    } catch (err) {
      const msg = err instanceof Error ? err.message : String(err ?? "");
      ws.setError(msg ? `${prefix}：${msg}` : `${prefix}，请稍后重试。`);
      return undefined;
    }
  };

  return {
    ...buildTaskActions(ws, tz, runMutation, requestConfirm),
    ...buildSubtaskAndTagActions(ws, runMutation, requestConfirm),
    ...buildOrganizationActions(ws, runMutation, requestConfirm),
    ...buildFocusAndSyncActions(ws, runMutation, requestConfirm),
  };
}
