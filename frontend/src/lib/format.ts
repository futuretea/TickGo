import type { Priority } from "../mygo";

export const LIST_COLORS = [
  "#6366f1",
  "#3b82f6",
  "#0ea5e9",
  "#10b981",
  "#f59e0b",
  "#ef4444",
  "#ec4899",
  "#8b5cf6",
] as const;

export interface PriorityMeta {
  value: Priority;
  label: string;
  shortLabel: string;
  quadrantLabel: string;
  ringClass: string;
  textClass: string;
  badgeClass: string;
}

export const PRIORITY_LIST: PriorityMeta[] = [
  {
    value: 3,
    label: "高优先级",
    shortLabel: "高",
    quadrantLabel: "重要且紧急",
    ringClass: "border-rose-500 text-rose-600 dark:border-rose-400",
    textClass: "text-rose-600 dark:text-rose-400",
    badgeClass: "bg-rose-50 text-rose-700 border-rose-200 dark:bg-rose-950/60 dark:text-rose-300 dark:border-rose-800",
  },
  {
    value: 2,
    label: "中优先级",
    shortLabel: "中",
    quadrantLabel: "重要不紧急",
    ringClass: "border-amber-500 text-amber-600 dark:border-amber-400",
    textClass: "text-amber-600 dark:text-amber-400",
    badgeClass: "bg-amber-50 text-amber-700 border-amber-200 dark:bg-amber-950/60 dark:text-amber-300 dark:border-amber-800",
  },
  {
    value: 1,
    label: "低优先级",
    shortLabel: "低",
    quadrantLabel: "不重要但紧急",
    ringClass: "border-sky-500 text-sky-600 dark:border-sky-400",
    textClass: "text-sky-600 dark:text-sky-400",
    badgeClass: "bg-sky-50 text-sky-700 border-sky-200 dark:bg-sky-950/60 dark:text-sky-300 dark:border-sky-800",
  },
  {
    value: 0,
    label: "无优先级",
    shortLabel: "无",
    quadrantLabel: "不重要不紧急",
    ringClass: "border-slate-300 text-slate-400 dark:border-slate-600",
    textClass: "text-slate-500 dark:text-slate-400",
    badgeClass: "bg-slate-100 text-slate-600 border-slate-200 dark:bg-slate-800 dark:text-slate-300 dark:border-slate-700",
  },
];

export function getPriorityMeta(p: Priority): PriorityMeta {
  return PRIORITY_LIST.find((m) => m.value === p) ?? PRIORITY_LIST[3];
}

export function localTimezone(): string {
  try {
    return Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC";
  } catch {
    return "UTC";
  }
}

export function startOfDay(date: Date): Date {
  return new Date(date.getFullYear(), date.getMonth(), date.getDate(), 0, 0, 0, 0);
}

export function endOfDayMs(offsetDays = 0): number {
  const now = new Date();
  const d = new Date(now.getFullYear(), now.getMonth(), now.getDate() + offsetDays, 23, 59, 0, 0);
  return d.getTime();
}

export function dateInputToMs(dateStr: string): number | undefined {
  if (!dateStr) return undefined;
  const [y, m, d] = dateStr.split("-").map(Number);
  if (!y || !m || !d) return undefined;
  return new Date(y, m - 1, d, 23, 59, 0, 0).getTime();
}

export function msToDateInput(ms?: number): string {
  if (!ms) return "";
  const d = new Date(ms);
  const y = d.getFullYear();
  const m = String(d.getMonth() + 1).padStart(2, "0");
  const day = String(d.getDate()).padStart(2, "0");
  return `${y}-${m}-${day}`;
}

export function formatDueBadge(ms?: number): { text: string; overdue: boolean; isToday: boolean } | null {
  if (!ms) return null;
  const due = new Date(ms);
  const todayStart = startOfDay(new Date()).getTime();
  const dueStart = startOfDay(due).getTime();
  const diffDays = Math.round((dueStart - todayStart) / 86_400_000);

  if (diffDays === 0) return { text: "今天", overdue: false, isToday: true };
  if (diffDays === 1) return { text: "明天", overdue: false, isToday: false };
  if (diffDays === -1) return { text: "昨天", overdue: true, isToday: false };

  const label = `${due.getMonth() + 1}月${due.getDate()}日`;
  return {
    text: diffDays < 0 ? `${label} (已过期)` : label,
    overdue: diffDays < 0,
    isToday: false,
  };
}

export interface RecurrenceRule {
  freq: "daily" | "weekly" | "monthly" | "yearly";
  interval: number;
}

export function parseRecurrenceRule(raw?: string): RecurrenceRule | null {
  if (!raw) return null;
  try {
    const parsed = JSON.parse(raw) as Partial<RecurrenceRule>;
    if (
      parsed.freq === "daily" ||
      parsed.freq === "weekly" ||
      parsed.freq === "monthly" ||
      parsed.freq === "yearly"
    ) {
      return { freq: parsed.freq, interval: Math.max(1, Number(parsed.interval) || 1) };
    }
  } catch {
    return null;
  }
  return null;
}

export function formatRecurrenceLabel(raw?: string): string | null {
  const rule = parseRecurrenceRule(raw);
  if (!rule) return null;
  const unitMap: Record<RecurrenceRule["freq"], string> = {
    daily: "天",
    weekly: "周",
    monthly: "月",
    yearly: "年",
  };
  return rule.interval === 1 ? `每${unitMap[rule.freq]}` : `每 ${rule.interval} ${unitMap[rule.freq]}`;
}

export function msToDatetimeLocal(ms?: number): string {
  if (!ms) return "";
  const d = new Date(ms);
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

export function datetimeLocalToMs(val: string): number | undefined {
  if (!val) return undefined;
  const parsed = new Date(val).getTime();
  return Number.isNaN(parsed) ? undefined : parsed;
}

export function formatClock(sec: number): string {
  const safe = Math.max(0, Math.floor(sec));
  const m = Math.floor(safe / 60);
  const s = safe % 60;
  return `${String(m).padStart(2, "0")}:${String(s).padStart(2, "0")}`;
}

export function formatFocusMinutes(totalSec: number): string {
  const mins = Math.round(totalSec / 60);
  if (mins < 60) return `${mins} 分钟`;
  const h = Math.floor(mins / 60);
  const m = mins % 60;
  return m > 0 ? `${h} 小时 ${m} 分钟` : `${h} 小时`;
}
