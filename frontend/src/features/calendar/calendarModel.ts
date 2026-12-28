import type { TaskUpdateInput, TaskView } from "../../generated/mygo";
import { dateInputToMs } from "../../lib/date";
import { buildTimeBlockPatch, getTaskScheduleDateKey, hasTimeBlock } from "./timeBlockModel";

export interface CalendarCell {
  dateKey: string;
  dayNumber: number;
  inCurrentMonth: boolean;
  isToday: boolean;
  isWeekend: boolean;
}

export interface CalendarTaskBuckets {
  byDate: Map<string, TaskView[]>;
  overdue: TaskView[];
  unscheduled: TaskView[];
}

export const WEEKDAY_HEADERS = ["一", "二", "三", "四", "五", "六", "日"] as const;

const DATE_KEY_RE = /^(\d{4})-(\d{2})-(\d{2})$/;

export function toDateKey(d: Date): string {
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
}

/** Parses YYYY-MM-DD into local midday (12:00) so day stepping is immune to DST shifts. */
export function parseDateKey(key: string): Date | null {
  const match = DATE_KEY_RE.exec(key.trim());
  if (!match) return null;
  const year = Number(match[1]);
  const month = Number(match[2]);
  const day = Number(match[3]);
  const d = new Date(year, month - 1, day, 12, 0, 0, 0);
  if (d.getFullYear() !== year || d.getMonth() !== month - 1 || d.getDate() !== day) {
    return null;
  }
  return d;
}

function makeCell(d: Date, currentMonth: number, todayKey: string): CalendarCell {
  const dateKey = toDateKey(d);
  const dow = d.getDay();
  return {
    dateKey,
    dayNumber: d.getDate(),
    inCurrentMonth: d.getMonth() === currentMonth,
    isToday: dateKey === todayKey,
    isWeekend: dow === 0 || dow === 6,
  };
}

/** Builds Monday-first full weeks (28, 35, or 42 cells) covering the anchor's calendar month. */
export function buildMonthCells(anchorKey: string, todayKey: string): CalendarCell[] {
  const anchor = parseDateKey(anchorKey) ?? parseDateKey(todayKey) ?? new Date();
  const year = anchor.getFullYear();
  const month = anchor.getMonth();

  const firstOfMonth = new Date(year, month, 1, 12, 0, 0, 0);
  const leadingDays = (firstOfMonth.getDay() + 6) % 7;
  const daysInMonth = new Date(year, month + 1, 0, 12, 0, 0, 0).getDate();
  const totalCells = Math.ceil((leadingDays + daysInMonth) / 7) * 7;

  const cells: CalendarCell[] = [];
  for (let i = 0; i < totalCells; i++) {
    const d = new Date(year, month, 1 - leadingDays + i, 12, 0, 0, 0);
    cells.push(makeCell(d, month, todayKey));
  }
  return cells;
}

/** Builds Monday-to-Sunday 7-day cells containing anchorKey. */
export function buildWeekCells(anchorKey: string, todayKey: string): CalendarCell[] {
  const anchor = parseDateKey(anchorKey) ?? parseDateKey(todayKey) ?? new Date();
  const mondayOffset = (anchor.getDay() + 6) % 7;
  const year = anchor.getFullYear();
  const month = anchor.getMonth();
  const mondayDay = anchor.getDate() - mondayOffset;

  const cells: CalendarCell[] = [];
  for (let i = 0; i < 7; i++) {
    const d = new Date(year, month, mondayDay + i, 12, 0, 0, 0);
    cells.push(makeCell(d, month, todayKey));
  }
  return cells;
}

/** Shifts anchor by deltaMonths, snapping back to todayKey if landing on today's month. */
export function shiftMonthAnchor(anchorKey: string, deltaMonths: number, todayKey: string): string {
  const anchor = parseDateKey(anchorKey) ?? parseDateKey(todayKey) ?? new Date();
  const target = new Date(anchor.getFullYear(), anchor.getMonth() + deltaMonths, 1, 12, 0, 0, 0);
  const today = parseDateKey(todayKey);
  if (today && target.getFullYear() === today.getFullYear() && target.getMonth() === today.getMonth()) {
    return todayKey;
  }
  return toDateKey(target);
}

export function shiftDateKey(dateKey: string, deltaDays: number): string {
  const d = parseDateKey(dateKey) ?? new Date();
  return toDateKey(new Date(d.getFullYear(), d.getMonth(), d.getDate() + deltaDays, 12, 0, 0, 0));
}

function compareCalendarTasks(a: TaskView, b: TaskView): number {
  const aInactive = a.status === "todo" ? 0 : 1;
  const bInactive = b.status === "todo" ? 0 : 1;
  if (aInactive !== bInactive) return aInactive - bInactive;
  if (a.priority !== b.priority) return b.priority - a.priority;
  const aDue = a.dueAtMs ?? Number.MAX_SAFE_INTEGER;
  const bDue = b.dueAtMs ?? Number.MAX_SAFE_INTEGER;
  if (aDue !== bDue) return aDue - bDue;
  return b.createdAtMs - a.createdAtMs;
}

/** Groups tasks by local date key; overdue unfinished tasks appear in both byDate and overdue. */
export function bucketTasksByDate(tasks: TaskView[], todayKey: string): CalendarTaskBuckets {
  const byDate = new Map<string, TaskView[]>();
  const overdue: TaskView[] = [];
  const unscheduled: TaskView[] = [];

  for (const task of tasks) {
    const key = getTaskScheduleDateKey(task);
    if (!key) {
      if (task.status === "todo") unscheduled.push(task);
      continue;
    }
    const list = byDate.get(key);
    if (list) list.push(task);
    else byDate.set(key, [task]);

    if (task.status === "todo" && key < todayKey) {
      overdue.push(task);
    }
  }

  for (const list of byDate.values()) list.sort(compareCalendarTasks);
  overdue.sort(compareCalendarTasks);
  unscheduled.sort(compareCalendarTasks);
  return { byDate, overdue, unscheduled };
}

/** Builds a reschedule patch preserving local time-of-day (and time-block duration) for timed tasks; returns null for invalid dates. */
export function buildReschedulePatch(
  task: Pick<TaskView, "dueAtMs" | "dueAllDay" | "startAtMs" | "durationMin">,
  targetDateKey: string
): TaskUpdateInput | null {
  const parsed = parseDateKey(targetDateKey);
  if (!parsed) return null;

  if (hasTimeBlock(task) && task.startAtMs) {
    const orig = new Date(task.startAtMs);
    return buildTimeBlockPatch(targetDateKey, orig.getHours(), orig.getMinutes(), task.durationMin);
  }

  if (!task.dueAllDay && task.dueAtMs) {
    const orig = new Date(task.dueAtMs);
    const nextMs = new Date(
      parsed.getFullYear(),
      parsed.getMonth(),
      parsed.getDate(),
      orig.getHours(),
      orig.getMinutes(),
      orig.getSeconds(),
      orig.getMilliseconds()
    ).getTime();
    return { dueAtMs: nextMs, dueAllDay: false };
  }

  const endMs = dateInputToMs(targetDateKey);
  if (!endMs) return null;
  return { dueAtMs: endMs, dueAllDay: true };
}

export function formatMonthHeading(anchorKey: string): string {
  const d = parseDateKey(anchorKey) ?? new Date();
  return `${d.getFullYear()} 年 ${d.getMonth() + 1} 月`;
}

export function formatWeekHeading(weekCells: CalendarCell[]): string {
  if (weekCells.length === 0) return "";
  const first = parseDateKey(weekCells[0].dateKey);
  const last = parseDateKey(weekCells[weekCells.length - 1].dateKey);
  if (!first || !last) return "";
  const startStr = `${first.getFullYear()} 年 ${first.getMonth() + 1} 月 ${first.getDate()} 日`;
  if (first.getFullYear() === last.getFullYear() && first.getMonth() === last.getMonth()) {
    return `${startStr} - ${last.getDate()} 日`;
  }
  if (first.getFullYear() === last.getFullYear()) {
    return `${startStr} - ${last.getMonth() + 1} 月 ${last.getDate()} 日`;
  }
  return `${startStr} - ${last.getFullYear()} 年 ${last.getMonth() + 1} 月 ${last.getDate()} 日`;
}

export function formatSelectedDateLabel(dateKey: string, todayKey: string): string {
  const d = parseDateKey(dateKey);
  if (!d) return dateKey;
  const weekdayIdx = (d.getDay() + 6) % 7;
  const base = `${d.getMonth() + 1} 月 ${d.getDate()} 日 · 周${WEEKDAY_HEADERS[weekdayIdx]}`;
  return dateKey === todayKey ? `${base}（今天）` : base;
}
