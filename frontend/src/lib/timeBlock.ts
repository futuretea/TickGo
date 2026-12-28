import type { TaskUpdateInput, TaskView } from "../generated/mygo";
import { dateInputToMs, msToDateInput } from "./date";

export const DEFAULT_TIME_BLOCK_MINUTES = 60;
export const MIN_TIME_BLOCK_MINUTES = 15;
export const MAX_TIME_BLOCK_MINUTES = 720;

export const TIME_BLOCK_DURATION_OPTIONS = [
  { minutes: 15, label: "15 分钟" },
  { minutes: 30, label: "30 分钟" },
  { minutes: 45, label: "45 分钟" },
  { minutes: 60, label: "1 小时" },
  { minutes: 90, label: "1.5 小时" },
  { minutes: 120, label: "2 小时" },
  { minutes: 180, label: "3 小时" },
  { minutes: 240, label: "4 小时" },
  { minutes: 360, label: "6 小时" },
] as const;

const DATE_KEY_RE = /^(\d{4})-(\d{2})-(\d{2})$/;

function parseLocalDateParts(dateKey: string): { year: number; month: number; day: number } | null {
  const m = DATE_KEY_RE.exec(dateKey.trim());
  if (!m) return null;
  const year = Number(m[1]);
  const month = Number(m[2]);
  const day = Number(m[3]);
  const d = new Date(year, month - 1, day, 12, 0, 0, 0);
  if (d.getFullYear() !== year || d.getMonth() !== month - 1 || d.getDate() !== day) return null;
  return { year, month, day };
}

export function hasTimeBlock(task: Pick<TaskView, "startAtMs" | "durationMin">): boolean {
  return Boolean(task.startAtMs && task.durationMin && task.durationMin >= MIN_TIME_BLOCK_MINUTES);
}

export function getTaskScheduleDateKey(task: Pick<TaskView, "startAtMs" | "durationMin" | "dueAtMs">): string {
  if (hasTimeBlock(task)) return msToDateInput(task.startAtMs);
  return msToDateInput(task.dueAtMs);
}

export function clampSingleDayTimeBlock(
  hour: number,
  minute: number,
  requestedDurationMin: number
): { startMinuteOfDay: number; durationMin: number } {
  const rawStart = Math.max(0, Math.min(23 * 60 + 45, hour * 60 + minute));
  const desired = Math.max(
    MIN_TIME_BLOCK_MINUTES,
    Math.min(MAX_TIME_BLOCK_MINUTES, requestedDurationMin || DEFAULT_TIME_BLOCK_MINUTES)
  );
  const maxRemaining = 24 * 60 - rawStart;
  const durationMin = Math.max(MIN_TIME_BLOCK_MINUTES, Math.min(desired, maxRemaining));
  return { startMinuteOfDay: rawStart, durationMin };
}

/**
 * Builds a single-day time-block patch synchronized with dueAtMs and dueAllDay=false.
 * Caps dueAtMs at local 23:59:59.999 of targetDateKey so blocks ending at midnight (24:00)
 * remain on the same calendar day across Today/Next7 views, due badges, and DueDateField.
 */
export function buildTimeBlockPatch(
  targetDateKey: string,
  hour: number,
  minute: number,
  durationMin = DEFAULT_TIME_BLOCK_MINUTES
): TaskUpdateInput | null {
  const parts = parseLocalDateParts(targetDateKey);
  if (!parts) return null;
  const clamped = clampSingleDayTimeBlock(hour, minute, durationMin);
  const startH = Math.floor(clamped.startMinuteOfDay / 60);
  const startM = clamped.startMinuteOfDay % 60;
  const startAtMs = new Date(parts.year, parts.month - 1, parts.day, startH, startM, 0, 0).getTime();
  const dayEndMs = new Date(parts.year, parts.month - 1, parts.day, 23, 59, 59, 999).getTime();
  const dueAtMs = Math.min(startAtMs + clamped.durationMin * 60_000, dayEndMs);
  return {
    startAtMs,
    durationMin: clamped.durationMin,
    dueAtMs,
    dueAllDay: false,
  };
}

/** Builds a patch that demotes a time-blocked task into an all-day task on targetDateKey. */
export function buildDemoteToAllDayPatch(targetDateKey: string): TaskUpdateInput | null {
  const dueAtMs = dateInputToMs(targetDateKey);
  if (!dueAtMs) return null;
  return { dueAtMs, dueAllDay: true, clearTimeBlock: true };
}

export function formatClockHM(hour: number, minute: number): string {
  return `${String(hour).padStart(2, "0")}:${String(minute).padStart(2, "0")}`;
}

export function formatTimeRange(startAtMs: number, durationMin: number): string {
  const start = new Date(startAtMs);
  const end = new Date(startAtMs + durationMin * 60_000);
  return `${formatClockHM(start.getHours(), start.getMinutes())} – ${formatClockHM(end.getHours(), end.getMinutes())}`;
}

export function msToTimeInput(ms?: number): string {
  if (!ms) return "";
  const d = new Date(ms);
  return formatClockHM(d.getHours(), d.getMinutes());
}

export function formatDurationLabel(minutes: number): string {
  if (minutes < 60) return `${minutes} 分钟`;
  const hours = minutes / 60;
  if (Number.isInteger(hours)) return `${hours} 小时`;
  if (minutes % 30 === 0) return `${hours.toFixed(1)} 小时`;
  const h = Math.floor(minutes / 60);
  const m = minutes % 60;
  return `${h} 小时 ${m} 分钟`;
}
