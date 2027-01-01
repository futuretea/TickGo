import type { TaskStatus, TaskView } from "../generated/mygo";
import { msToDateInput, parseLocalDateParts } from "./date";
import { formatClockHM, getTaskScheduleDateKey } from "./timeBlock";

export type GroupedTaskView = "today" | "next7";

export interface TaskGroup {
  key: string;
  label: string;
  kind: "overdue" | "day" | "completed";
  tasks: TaskView[];
}

const WEEKDAY_CN = ["日", "一", "二", "三", "四", "五", "六"] as const;

function nextDateKey(dateKey: string): string {
  const parts = parseLocalDateParts(dateKey);
  if (!parts) return "";
  const next = new Date(parts.year, parts.month - 1, parts.day + 1, 12, 0, 0, 0);
  return msToDateInput(next.getTime());
}

function formatDayBucketLabel(dateKey: string, todayKey: string, tomorrowKey: string): string {
  if (dateKey === todayKey) return "今天";
  if (dateKey === tomorrowKey) return "明天";
  const parts = parseLocalDateParts(dateKey);
  if (!parts) return dateKey;
  const d = new Date(parts.year, parts.month - 1, parts.day, 12, 0, 0, 0);
  return `${parts.month}月${parts.day}日 · 周${WEEKDAY_CN[d.getDay()]}`;
}

function sortByPriorityDesc(tasks: TaskView[]): TaskView[] {
  return [...tasks].sort((a, b) => b.priority - a.priority);
}

/**
 * Groups Today / Next 7 Days tasks chronologically while keeping priority DESC inside each bucket.
 * Non-todo tasks (when includeCompleted is enabled) are isolated into a trailing "已完成" group
 * so historical completed tasks never pollute the top "已过期" section.
 */
export function groupTasksForView(
  view: GroupedTaskView,
  tasks: TaskView[],
  todayKey: string
): TaskGroup[] {
  const overdue: TaskView[] = [];
  const dayBuckets = new Map<string, TaskView[]>();
  const completed: TaskView[] = [];

  for (const task of tasks) {
    if (task.status !== "todo") {
      completed.push(task);
      continue;
    }
    const dateKey = getTaskScheduleDateKey(task);
    if (dateKey && dateKey < todayKey) {
      overdue.push(task);
      continue;
    }
    const bucketKey = view === "today" ? todayKey : dateKey || todayKey;
    const existing = dayBuckets.get(bucketKey);
    if (existing) existing.push(task);
    else dayBuckets.set(bucketKey, [task]);
  }

  const tomorrowKey = nextDateKey(todayKey);
  const groups: TaskGroup[] = [];

  if (overdue.length > 0) {
    groups.push({ key: "overdue", label: "已过期", kind: "overdue", tasks: sortByPriorityDesc(overdue) });
  }

  const sortedDayKeys = [...dayBuckets.keys()].sort((a, b) => a.localeCompare(b));
  for (const dayKey of sortedDayKeys) {
    const items = dayBuckets.get(dayKey);
    if (!items || items.length === 0) continue;
    groups.push({
      key: dayKey,
      label: formatDayBucketLabel(dayKey, todayKey, tomorrowKey),
      kind: "day",
      tasks: sortByPriorityDesc(items),
    });
  }

  if (completed.length > 0) {
    groups.push({ key: "completed", label: "已完成", kind: "completed", tasks: completed });
  }

  return groups;
}

export function formatCompletedTimestamp(
  completedAtMs: number | undefined,
  updatedAtMs: number | undefined,
  status: TaskStatus,
  now: Date = new Date()
): string | null {
  if (status === "todo") return null;
  const ts = completedAtMs ?? updatedAtMs;
  if (!ts || !Number.isFinite(ts) || ts <= 0) return null;

  const prefix = status === "wont_do" ? "归档于" : "完成于";
  const d = new Date(ts);
  const timeStr = formatClockHM(d.getHours(), d.getMinutes());
  const todayKey = msToDateInput(now.getTime());
  const yesterdayKey = msToDateInput(new Date(now.getFullYear(), now.getMonth(), now.getDate() - 1, 12).getTime());
  const targetKey = msToDateInput(ts);

  if (targetKey === todayKey) return `${prefix} 今天 ${timeStr}`;
  if (targetKey === yesterdayKey) return `${prefix} 昨天 ${timeStr}`;
  const dateLabel =
    d.getFullYear() === now.getFullYear()
      ? `${d.getMonth() + 1}月${d.getDate()}日`
      : `${d.getFullYear()}年${d.getMonth() + 1}月${d.getDate()}日`;
  return `${prefix} ${dateLabel} ${timeStr}`;
}
