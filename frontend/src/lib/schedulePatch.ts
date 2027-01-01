import type { TaskUpdateInput, TaskView } from "../generated/mygo";
import { dateInputToMs, msToDateInput, parseLocalDateParts } from "./date";
import {
  buildDemoteToAllDayPatch,
  buildTimeBlockPatch,
  DEFAULT_TIME_BLOCK_MINUTES,
  formatClockHM,
  getTaskScheduleDateKey,
  hasTimeBlock,
} from "./timeBlock";

export type ScheduleTaskLike = Pick<
  TaskView,
  "status" | "dueAtMs" | "dueAllDay" | "startAtMs" | "durationMin" | "remindAtMs"
>;

export interface RescheduleResult {
  patch: TaskUpdateInput;
  reminderShiftedToMs?: number;
}

export interface ReminderSyncState {
  status: "none" | "synced" | "out_of_sync" | "expired";
  isExpired?: boolean;
  suggestedMs?: number;
  suggestedLabel?: string;
}

export interface ReminderQuickPreset {
  id: string;
  label: string;
  remindAtMs: number;
}

function buildLocalMsOnDateKey(
  dateKey: string,
  hour: number,
  minute: number,
  second = 0,
  millis = 0
): number | undefined {
  const parts = parseLocalDateParts(dateKey);
  if (!parts) return undefined;
  const ms = new Date(parts.year, parts.month - 1, parts.day, hour, minute, second, millis).getTime();
  return Number.isFinite(ms) && ms > 0 ? ms : undefined;
}

function resolveShiftedSameDayRemindMs(
  task: ScheduleTaskLike,
  basePatch: TaskUpdateInput
): number | undefined {
  if (!task.remindAtMs) return undefined;

  if (basePatch.startAtMs && hasTimeBlock(task) && task.startAtMs) {
    const offsetMs = task.remindAtMs - task.startAtMs;
    const candidate = basePatch.startAtMs + offsetMs;
    return Number.isFinite(candidate) && candidate > 0 ? candidate : undefined;
  }

  const targetDateKey = basePatch.startAtMs
    ? msToDateInput(basePatch.startAtMs)
    : msToDateInput(basePatch.dueAtMs);
  if (!targetDateKey) return undefined;

  const origRemind = new Date(task.remindAtMs);
  return buildLocalMsOnDateKey(
    targetDateKey,
    origRemind.getHours(),
    origRemind.getMinutes(),
    origRemind.getSeconds(),
    origRemind.getMilliseconds()
  );
}

/**
 * Merges an automatic reminder shift into basePatch only when the task's existing reminder falls
 * on the same local calendar day as its original schedule. Cross-day reminders and due clears are
 * never altered silently.
 */
export function applySameDayReminderShift(
  task: ScheduleTaskLike,
  basePatch: TaskUpdateInput
): RescheduleResult {
  if (
    !task.remindAtMs ||
    basePatch.clearDue ||
    basePatch.clearRemind ||
    basePatch.remindAtMs !== undefined
  ) {
    return { patch: basePatch };
  }

  const origDateKey = getTaskScheduleDateKey(task);
  if (!origDateKey || msToDateInput(task.remindAtMs) !== origDateKey) {
    return { patch: basePatch };
  }

  const nextRemindMs = resolveShiftedSameDayRemindMs(task, basePatch);
  if (!nextRemindMs || nextRemindMs === task.remindAtMs) {
    return { patch: basePatch };
  }

  return {
    patch: { ...basePatch, remindAtMs: nextRemindMs },
    reminderShiftedToMs: nextRemindMs,
  };
}

function buildDateMoveBasePatch(
  task: ScheduleTaskLike,
  targetDateKey: string,
  demoteTimeBlock: boolean
): TaskUpdateInput | null {
  if (demoteTimeBlock && hasTimeBlock(task)) {
    return buildDemoteToAllDayPatch(targetDateKey);
  }
  if (hasTimeBlock(task) && task.startAtMs) {
    const orig = new Date(task.startAtMs);
    return buildTimeBlockPatch(targetDateKey, orig.getHours(), orig.getMinutes(), task.durationMin);
  }
  if (!task.dueAllDay && task.dueAtMs) {
    const orig = new Date(task.dueAtMs);
    const nextMs = buildLocalMsOnDateKey(
      targetDateKey,
      orig.getHours(),
      orig.getMinutes(),
      orig.getSeconds(),
      orig.getMilliseconds()
    );
    return nextMs ? { dueAtMs: nextMs, dueAllDay: false } : null;
  }
  const endMs = dateInputToMs(targetDateKey);
  return endMs ? { dueAtMs: endMs, dueAllDay: true } : null;
}

export function buildRescheduleWithReminder(
  task: ScheduleTaskLike,
  targetDateKey: string,
  options?: { demoteTimeBlock?: boolean }
): RescheduleResult | null {
  const basePatch = buildDateMoveBasePatch(task, targetDateKey, Boolean(options?.demoteTimeBlock));
  if (!basePatch) return null;
  return applySameDayReminderShift(task, basePatch);
}

export function buildSlotRescheduleWithReminder(
  task: ScheduleTaskLike,
  targetDateKey: string,
  hour: number,
  minute: number,
  durationMin?: number
): RescheduleResult | null {
  const dur = durationMin ?? (hasTimeBlock(task) && task.durationMin ? task.durationMin : DEFAULT_TIME_BLOCK_MINUTES);
  const basePatch = buildTimeBlockPatch(targetDateKey, hour, minute, dur);
  if (!basePatch) return null;
  return applySameDayReminderShift(task, basePatch);
}

export function formatShortDateTime(ms: number, now: Date = new Date()): string {
  const d = new Date(ms);
  const todayKey = msToDateInput(now.getTime());
  const tomorrowKey = msToDateInput(new Date(now.getFullYear(), now.getMonth(), now.getDate() + 1, 12).getTime());
  const targetKey = msToDateInput(ms);
  const timeStr = formatClockHM(d.getHours(), d.getMinutes());
  if (targetKey === todayKey) return `今天 ${timeStr}`;
  if (targetKey === tomorrowKey) return `明天 ${timeStr}`;
  const prefix =
    d.getFullYear() === now.getFullYear()
      ? `${d.getMonth() + 1}月${d.getDate()}日`
      : `${d.getFullYear()}年${d.getMonth() + 1}月${d.getDate()}日`;
  return `${prefix} ${timeStr}`;
}

export function formatReminderShiftToast(remindAtMs: number, now: Date = new Date()): string {
  return `已同步将提醒平移至 ${formatShortDateTime(remindAtMs, now)}`;
}

export function buildReminderQuickPresets(
  task: ScheduleTaskLike,
  now: Date = new Date()
): ReminderQuickPreset[] {
  const anchorDateKey = getTaskScheduleDateKey(task) || msToDateInput(now.getTime());
  const presets: ReminderQuickPreset[] = [];
  const push = (id: string, label: string, ms?: number) => {
    if (ms && Number.isFinite(ms) && ms > 0) presets.push({ id, label, remindAtMs: ms });
  };

  if (hasTimeBlock(task) && task.startAtMs) {
    push("before-15m", "开始前 15 分钟", task.startAtMs - 15 * 60_000);
    push("before-1h", "开始前 1 小时", task.startAtMs - 60 * 60_000);
    push("same-day-9", "当天 09:00", buildLocalMsOnDateKey(anchorDateKey, 9, 0));
    return presets;
  }

  push("same-day-9", "当天 09:00", buildLocalMsOnDateKey(anchorDateKey, 9, 0));
  push("same-day-18", "当天 18:00", buildLocalMsOnDateKey(anchorDateKey, 18, 0));
  const parts = parseLocalDateParts(anchorDateKey);
  if (getTaskScheduleDateKey(task) && parts) {
    const prevDate = new Date(parts.year, parts.month - 1, parts.day - 1, 9, 0, 0, 0);
    push("prev-day-9", "提前 1 天 09:00", prevDate.getTime());
  } else {
    const inOneHour = new Date(now.getTime() + 60 * 60_000);
    inOneHour.setSeconds(0, 0);
    push("in-1h", "1 小时后", inOneHour.getTime());
  }
  return presets;
}

function resolveSuggestedSyncMs(task: ScheduleTaskLike, scheduleDateKey: string): number | undefined {
  if (hasTimeBlock(task) && task.startAtMs) {
    const before15 = task.startAtMs - 15 * 60_000;
    return msToDateInput(before15) === scheduleDateKey ? before15 : task.startAtMs;
  }
  if (!scheduleDateKey) return undefined;
  const orig = task.remindAtMs ? new Date(task.remindAtMs) : null;
  return buildLocalMsOnDateKey(scheduleDateKey, orig ? orig.getHours() : 9, orig ? orig.getMinutes() : 0);
}

export function computeReminderSyncState(
  task: ScheduleTaskLike,
  nowMs: number = Date.now()
): ReminderSyncState {
  if (task.status !== "todo" || !task.remindAtMs) {
    return { status: "none" };
  }
  const scheduleDateKey = getTaskScheduleDateKey(task);
  const remindDateKey = msToDateInput(task.remindAtMs);
  const now = new Date(nowMs);

  if (scheduleDateKey && remindDateKey !== scheduleDateKey) {
    const suggestedMs = resolveSuggestedSyncMs(task, scheduleDateKey);
    return {
      status: "out_of_sync",
      isExpired: task.remindAtMs < nowMs,
      suggestedMs,
      suggestedLabel: suggestedMs ? formatShortDateTime(suggestedMs, now) : undefined,
    };
  }

  if (task.remindAtMs < nowMs) {
    return { status: "expired" };
  }
  return { status: "synced" };
}

/** Captures the minimal TaskUpdateInput needed to restore a postponed task's prior schedule & reminder. */
export function buildOverdueRestorePatch(task: ScheduleTaskLike): TaskUpdateInput {
  const patch: TaskUpdateInput = {};
  if (hasTimeBlock(task) && task.startAtMs && task.durationMin) {
    patch.startAtMs = task.startAtMs;
    patch.durationMin = task.durationMin;
    patch.dueAtMs = task.dueAtMs;
    patch.dueAllDay = false;
  } else if (task.dueAtMs) {
    patch.dueAtMs = task.dueAtMs;
    patch.dueAllDay = task.dueAllDay;
    patch.clearTimeBlock = true;
  } else {
    patch.clearDue = true;
  }

  if (task.remindAtMs) {
    patch.remindAtMs = task.remindAtMs;
  } else {
    patch.clearRemind = true;
  }
  return patch;
}
