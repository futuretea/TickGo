import { useMemo } from "react";
import {
  ListService,
  PomodoroService,
  SyncService,
  TagService,
  TaskService,
  type BatchTaskPatch,
  type Snapshot,
  type Task,
  type TaskStatus,
  type TaskUpdateInput,
  type TaskView,
} from "../generated/mygo";
import { formatUserError } from "../lib/errors";
import { endOfDayMs, formatDueBadge, localTimezone, msToDateInput } from "../lib/date";
import { buildOverdueRestorePatch, buildRescheduleWithReminder } from "../lib/schedulePatch";
import { hasTimeBlock } from "../lib/timeBlock";
import type { ConfirmRequest, QuickAddContextDefaults } from "../lib/types";
import type { WorkspaceState } from "./useWorkspace";

type RunMutationFn = <T>(prefix: string, fn: () => Promise<T>) => Promise<T | undefined>;

function isDesktopViewport(): boolean {
  return typeof window === "undefined" || typeof window.matchMedia !== "function"
    ? true
    : window.matchMedia("(min-width: 1024px)").matches;
}

function prefersReducedMotion(): boolean {
  return (
    typeof window !== "undefined" &&
    typeof window.matchMedia === "function" &&
    window.matchMedia("(prefers-reduced-motion: reduce)").matches
  );
}

export function getActiveQuickAddDefaults(navMode: WorkspaceState["navMode"]): QuickAddContextDefaults {
  if (navMode.kind !== "tasks") return {};
  if (navMode.view === "today" || navMode.view === "next7") {
    return { defaultDueAtMs: endOfDayMs(0), defaultDueAllDay: true };
  }
  if (navMode.view === "list" && navMode.listId) return { defaultListId: navMode.listId };
  if (navMode.view === "tag" && navMode.tagId) return { defaultTagIds: [navMode.tagId] };
  return {};
}

function resolveCalendarPlacementToast(
  created: Pick<Task, "dueAtMs" | "startAtMs" | "durationMin">,
  overrides?: QuickAddContextDefaults
): string | null {
  const targetKey = msToDateInput(overrides?.defaultStartAtMs ?? overrides?.defaultDueAtMs);
  const actualKey = msToDateInput(hasTimeBlock(created) ? created.startAtMs : created.dueAtMs);
  const droppedSlot = Boolean(overrides?.defaultStartAtMs) && !hasTimeBlock(created);
  const dateChanged = Boolean(targetKey && actualKey && actualKey !== targetKey);
  if (!dateChanged && !droppedSlot) return null;
  const label = formatDueBadge(created.dueAtMs, false)?.text ?? actualKey;
  if (!label) return null;
  return droppedSlot ? `已添加到「${label}」（全天，未沿用所选时段）` : `已添加到「${label}」`;
}

export function resolveCreatedPlacementToast(
  navMode: WorkspaceState["navMode"],
  searchQuery: string,
  created: Pick<Task, "dueAtMs" | "startAtMs" | "durationMin">,
  overrides?: QuickAddContextDefaults
): string | null {
  if (searchQuery.trim()) return "已添加到收集箱";
  if (navMode.kind === "calendar") return resolveCalendarPlacementToast(created, overrides);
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

function notifyCreatedPlacement(ws: WorkspaceState, created: Task, overrides?: QuickAddContextDefaults) {
  const msg = resolveCreatedPlacementToast(ws.navMode, ws.searchQuery, created, overrides);
  if (msg) ws.showToast(msg);
}

function findWorkspaceTask(ws: WorkspaceState, id: string): Pick<Task, "id" | "status" | "title"> | undefined {
  for (const list of [ws.tasks, ws.allActiveTasks, ws.searchTasks]) {
    const found = list?.find((t) => t.id === id);
    if (found) return found;
  }
  return ws.detail?.id === id ? ws.detail : undefined;
}

function shouldAnimateCompletion(ws: WorkspaceState, id: string): boolean {
  const existing = findWorkspaceTask(ws, id);
  if (!existing || existing.status === "done") return false;
  return typeof window !== "undefined" && typeof window.matchMedia === "function" && !prefersReducedMotion();
}

function formatToastTaskLabel(title: string): string {
  return title.length > 24 ? `${title.slice(0, 24)}…` : title;
}

function notifyCompletionFeedback(
  ws: WorkspaceState,
  res: { task: Task; spawnedTask?: Task },
  onUndo: () => void
) {
  if (res.spawnedTask) {
    const due = formatDueBadge(res.spawnedTask.dueAtMs, false);
    ws.showToast({
      message: due ? `已完成，已自动创建下一次任务（${due.text}）` : "已完成，已自动创建下一次重复任务",
      actionLabel: "撤销",
      onAction: onUndo,
    });
    return;
  }
  if (res.task.status !== "done") {
    ws.markCompleting?.(res.task.id, false);
    ws.dismissToast?.();
    return;
  }
  ws.showToast({ message: `已完成「${formatToastTaskLabel(res.task.title)}」`, actionLabel: "撤销", onAction: onUndo });
}

function createToggleCompleteHandler(ws: WorkspaceState, tz: string, run: RunMutationFn) {
  const undoComplete = async (
    id: string,
    priorStatus: TaskStatus,
    spawned?: Pick<Task, "id" | "updatedAtMs">
  ) => {
    ws.markCompleting?.(id, false);
    if (spawned) {
      const undone = await run("撤销完成失败", () =>
        TaskService.undoComplete(id, spawned.id, spawned.updatedAtMs, priorStatus)
      );
      if (!undone) return;
      ws.showToast(
        undone.spawnedRetained
          ? "已撤销完成（新周期任务已被编辑，已保留）"
          : undone.spawnedDeleted
            ? "已撤销完成并移除新生成的重复任务"
            : "已撤销完成"
      );
    } else {
      const updated = await run("撤销完成失败", () => TaskService.update(id, { status: priorStatus }));
      if (!updated) return;
      ws.showToast("已撤销完成");
    }
    void ws.refreshDetailIfSelected?.(id);
    ws.scheduleRefresh(30);
  };

  return async (id: string) => {
    const existing = findWorkspaceTask(ws, id);
    const priorStatus: TaskStatus = existing?.status === "wont_do" ? "wont_do" : "todo";
    const animateCompletion = shouldAnimateCompletion(ws, id);
    if (animateCompletion) ws.markCompleting?.(id, true);
    const res = await run("更新任务状态失败", () => TaskService.toggleComplete(id, tz));
    if (!res) {
      ws.markCompleting?.(id, false);
      return;
    }
    notifyCompletionFeedback(ws, res, () => {
      void undoComplete(id, priorStatus, res.spawnedTask);
    });
    void ws.refreshDetailIfSelected?.(id);
    ws.scheduleRefresh(animateCompletion && res.task.status === "done" ? 260 : 30);
  };
}

function createUpdateTaskHandler(ws: WorkspaceState, run: RunMutationFn) {
  const undoWontDo = async (id: string) => {
    const restored = await run("恢复待办失败", () => TaskService.update(id, { status: "todo" }));
    if (!restored) return;
    ws.showToast("已恢复为待办");
    void ws.refreshDetailIfSelected?.(id);
    ws.scheduleRefresh(30);
  };

  return async (
    id: string,
    patch: TaskUpdateInput,
    opts?: { successToast?: string }
  ): Promise<boolean> => {
    const existing = findWorkspaceTask(ws, id);
    const updated = await run("保存任务失败", () => TaskService.update(id, patch));
    if (!updated) return false;
    if (patch.status === "wont_do" && existing?.status !== "wont_do") {
      ws.showToast({
        message: `已标为不做了「${formatToastTaskLabel(updated.title)}」`,
        actionLabel: "撤销",
        onAction: () => {
          void undoWontDo(id);
        },
      });
    } else if (patch.status === "todo") {
      ws.dismissToast?.();
    } else if (opts?.successToast) {
      ws.showToast(opts.successToast);
    }
    ws.scheduleRefresh();
    await ws.refreshDetailIfSelected(id);
    return true;
  };
}

function createPostponeOverdueHandler(ws: WorkspaceState, run: RunMutationFn) {
  return async (overdueTasks: TaskView[]): Promise<boolean> => {
    const candidates = overdueTasks.filter((t) => t.status === "todo");
    if (candidates.length === 0) return false;
    const todayKey = msToDateInput(Date.now());
    const patches: BatchTaskPatch[] = [];
    const restoreById = new Map<string, TaskUpdateInput>();

    for (const task of candidates) {
      const moved = buildRescheduleWithReminder(task, todayKey);
      if (!moved) continue;
      patches.push({ id: task.id, requireTodo: true, patch: moved.patch });
      restoreById.set(task.id, buildOverdueRestorePatch(task));
    }
    if (patches.length === 0) return false;

    const res = await run("顺延过期任务失败", () => TaskService.batchUpdate(patches));
    if (!res) return false;
    if (res.updated.length === 0) {
      ws.showToast("没有需要顺延的待办任务");
      ws.scheduleRefresh();
      return false;
    }

    const undoPatches: BatchTaskPatch[] = res.updated.map((updated) => ({
      id: updated.id,
      expectedUpdatedAtMs: updated.updatedAtMs,
      patch: restoreById.get(updated.id) ?? {},
    }));

    const undoPostpone = async () => {
      const undone = await run("撤销顺延失败", () => TaskService.batchUpdate(undoPatches));
      if (!undone) return;
      const msg =
        undone.skippedIds.length > 0
          ? `已撤销顺延 ${undone.updated.length} 条（${undone.skippedIds.length} 条因后续修改已保留）`
          : `已撤销顺延，恢复 ${undone.updated.length} 条任务原日期`;
      ws.showToast(msg);
      ws.scheduleRefresh(30);
      if (ws.selectedTaskIdRef.current) void ws.refreshDetailIfSelected(ws.selectedTaskIdRef.current);
    };

    const skipped = res.skippedIds.length;
    ws.showToast({
      message:
        skipped > 0
          ? `已将 ${res.updated.length} 条过期任务顺延到今天（${skipped} 条已变更跳过）`
          : `已将 ${res.updated.length} 条过期任务顺延到今天`,
      actionLabel: "撤销",
      onAction: () => {
        void undoPostpone();
      },
    });
    ws.scheduleRefresh(30);
    if (ws.selectedTaskIdRef.current) void ws.refreshDetailIfSelected(ws.selectedTaskIdRef.current);
    return true;
  };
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
        defaultStartAtMs: merged.defaultStartAtMs,
        defaultDurationMin: merged.defaultDurationMin,
        defaultTagIds: merged.defaultTagIds,
      })
    );
    if (!created) return false;
    ws.scheduleRefresh();
    notifyCreatedPlacement(ws, created, overrides);
    if (isDesktopViewport() && ws.navMode.kind === "tasks") ws.selectTask(created.id);
    return true;
  };

  const toggleComplete = createToggleCompleteHandler(ws, tz, run);
  const updateTask = createUpdateTaskHandler(ws, run);
  const postponeOverdueTasks = createPostponeOverdueHandler(ws, run);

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

  return { quickAddTask, toggleComplete, updateTask, postponeOverdueTasks, deleteTaskConfirmed };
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
    setTaskTags: async (taskId: string, tagIds: string[]): Promise<boolean> => {
      if (await run("更新标签失败", () => TaskService.setTags(taskId, tagIds).then(() => true))) {
        await afterDetailMutation(taskId);
        return true;
      }
      return false;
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
  const startFocusForTask = (taskId: string, durationMin = 25, onStarted?: () => void) => {
    const runStart = async () => {
      const snap = await run("启动番茄专注失败", () => PomodoroService.startFocus(taskId, durationMin));
      if (!snap) return;
      ws.setPomodoro(snap);
      ws.scheduleRefresh();
      onStarted?.();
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
          const stopped = await run("结束当前番茄失败", () => PomodoroService.stop());
          if (!stopped) return;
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
      ws.setError(formatUserError(prefix, err), false);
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
