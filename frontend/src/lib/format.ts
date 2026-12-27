import type { Priority } from "../generated/mygo";

export interface PriorityMeta {
  value: Priority;
  label: string;
  shortLabel: string;
  quadrantLabel: string;
  color: string;
  border: string;
  badgeBg: string;
}

export const PRIORITY_LIST: PriorityMeta[] = [
  {
    value: 3,
    label: "高优先级",
    shortLabel: "!高",
    quadrantLabel: "I 重要且紧急",
    color: "text-rose-700 dark:text-rose-400",
    border: "border-rose-500 dark:border-rose-400",
    badgeBg: "bg-rose-500/10 text-rose-700 dark:bg-rose-500/16 dark:text-rose-300",
  },
  {
    value: 2,
    label: "中优先级",
    shortLabel: "!中",
    quadrantLabel: "II 重要不紧急",
    color: "text-amber-700 dark:text-amber-400",
    border: "border-amber-500 dark:border-amber-400",
    badgeBg: "bg-amber-500/12 text-amber-800 dark:bg-amber-500/18 dark:text-amber-300",
  },
  {
    value: 1,
    label: "低优先级",
    shortLabel: "!低",
    quadrantLabel: "III 不重要但紧急",
    color: "text-sky-700 dark:text-sky-400",
    border: "border-sky-500 dark:border-sky-400",
    badgeBg: "bg-sky-500/10 text-sky-700 dark:bg-sky-500/16 dark:text-sky-300",
  },
  {
    value: 0,
    label: "无优先级",
    shortLabel: "!无",
    quadrantLabel: "IV 不重要不紧急",
    color: "text-[var(--text-secondary)]",
    border: "border-slate-400/80 dark:border-slate-500",
    badgeBg: "bg-[var(--bg-surface-muted)] text-[var(--text-secondary)]",
  },
];

export const LIST_COLORS: Array<{ value: string; name: string }> = [
  { value: "#1f5fe0", name: "钴蓝" },
  { value: "#0284c7", name: "天蓝" },
  { value: "#0f8a5f", name: "松绿" },
  { value: "#d97706", name: "琥珀" },
  { value: "#dc2626", name: "朱红" },
  { value: "#db2777", name: "玫红" },
  { value: "#475569", name: "板岩灰" },
  { value: "#64748b", name: "石墨灰" },
];

export function priorityMeta(priority: Priority): PriorityMeta {
  return PRIORITY_LIST.find((p) => p.value === priority) ?? PRIORITY_LIST[3];
}

export function localTimezone(): string {
  try {
    return Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC";
  } catch {
    return "UTC";
  }
}

/** Returns local end-of-day timestamp (23:59:59.999) for today + addDays. */
export function endOfDayMs(addDays = 0, now: Date = new Date()): number {
  const d = new Date(now.getFullYear(), now.getMonth(), now.getDate() + addDays, 23, 59, 59, 999);
  return d.getTime();
}

export function dateInputToMs(val: string): number | undefined {
  if (!val) return undefined;
  const [y, m, d] = val.split("-").map(Number);
  if (!y || !m || !d) return undefined;
  return new Date(y, m - 1, d, 23, 59, 59, 999).getTime();
}

export function msToDateInput(ms?: number): string {
  if (!ms) return "";
  const d = new Date(ms);
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
}

export function msToDateTimeLocal(ms?: number): string {
  if (!ms) return "";
  const d = new Date(ms);
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

export function formatDueBadge(
  dueAtMs?: number,
  done = false,
  now: Date = new Date()
): { text: string; overdue: boolean } | null {
  if (!dueAtMs) return null;
  const todayStart = new Date(now.getFullYear(), now.getMonth(), now.getDate()).getTime();
  const due = new Date(dueAtMs);
  const dueStart = new Date(due.getFullYear(), due.getMonth(), due.getDate()).getTime();
  const diffDays = Math.round((dueStart - todayStart) / 86_400_000);

  if (diffDays === 0) return { text: "今天", overdue: false };
  if (diffDays === 1) return { text: "明天", overdue: false };
  if (diffDays === -1) return { text: "昨天", overdue: !done };
  const sameYear = due.getFullYear() === now.getFullYear();
  const label = new Intl.DateTimeFormat("zh-CN", {
    year: sameYear ? undefined : "numeric",
    month: "numeric",
    day: "numeric",
  }).format(due);
  if (diffDays < 0) return { text: `${label} (已过期)`, overdue: !done };
  return { text: label, overdue: false };
}

export function formatSyncTimestamp(ms: number, now: Date = new Date()): string {
  const d = new Date(ms);
  const sameDay =
    d.getFullYear() === now.getFullYear() &&
    d.getMonth() === now.getMonth() &&
    d.getDate() === now.getDate();
  if (sameDay) {
    return new Intl.DateTimeFormat("zh-CN", {
      hour: "2-digit",
      minute: "2-digit",
      second: "2-digit",
    }).format(d);
  }
  const sameYear = d.getFullYear() === now.getFullYear();
  return new Intl.DateTimeFormat("zh-CN", {
    year: sameYear ? undefined : "numeric",
    month: "numeric",
    day: "numeric",
    hour: "2-digit",
    minute: "2-digit",
  }).format(d);
}

export interface RecurrenceRuleObj {
  freq: "daily" | "weekly" | "monthly" | "yearly";
  interval: number;
  weekdays?: number[];
  untilMs?: number;
}

export function parseRecurrenceRule(raw?: string): RecurrenceRuleObj | null {
  if (!raw) return null;
  try {
    const parsed = JSON.parse(raw) as Partial<RecurrenceRuleObj>;
    if (
      parsed.freq === "daily" ||
      parsed.freq === "weekly" ||
      parsed.freq === "monthly" ||
      parsed.freq === "yearly"
    ) {
      return {
        freq: parsed.freq,
        interval: Math.min(365, Math.max(1, Number(parsed.interval) || 1)),
        weekdays: Array.isArray(parsed.weekdays) ? parsed.weekdays : undefined,
        untilMs: typeof parsed.untilMs === "number" ? parsed.untilMs : undefined,
      };
    }
    return null;
  } catch {
    return null;
  }
}

export function encodeRecurrenceRule(rule: RecurrenceRuleObj | null): string {
  if (!rule) return "";
  const normalized: RecurrenceRuleObj = {
    freq: rule.freq,
    interval: Math.min(365, Math.max(1, Math.round(rule.interval) || 1)),
  };
  if (rule.weekdays && rule.weekdays.length > 0) {
    normalized.weekdays = rule.weekdays;
  }
  if (typeof rule.untilMs === "number") {
    normalized.untilMs = rule.untilMs;
  }
  return JSON.stringify(normalized);
}

export function formatRecurrenceLabel(raw?: string): string | null {
  const r = parseRecurrenceRule(raw);
  if (!r) return null;
  const unit = { daily: "天", weekly: "周", monthly: "月", yearly: "年" }[r.freq];
  return r.interval === 1 ? `每${unit}` : `每 ${r.interval} ${unit}`;
}

export function formatClock(sec: number): string {
  const clamped = Math.max(0, Math.floor(sec));
  const mm = Math.floor(clamped / 60);
  const ss = clamped % 60;
  return `${String(mm).padStart(2, "0")}:${String(ss).padStart(2, "0")}`;
}

export function formatFocusMinutes(sec: number): string {
  const mins = Math.round(Math.max(0, sec) / 60);
  if (mins < 60) return `${mins} 分钟`;
  const h = Math.floor(mins / 60);
  const m = mins % 60;
  return m === 0 ? `${h} 小时` : `${h} 小时 ${m} 分钟`;
}

/** Reports whether rawURL points to a non-loopback cleartext HTTP endpoint. */
export function checkInsecureRemoteHTTP(rawURL: string): boolean {
  try {
    const u = new URL(rawURL.trim());
    if (u.protocol !== "http:") return false;
    const host = u.hostname.toLowerCase();
    return host !== "localhost" && host !== "127.0.0.1" && host !== "::1" && host !== "[::1]";
  } catch {
    return false;
  }
}

/** Detects active IME composition so Enter/Escape do not cut off Chinese input. */
export function isIMEComposing(e: { isComposing?: boolean; keyCode?: number; nativeEvent?: { isComposing?: boolean; keyCode?: number } }): boolean {
  return Boolean(
    e.isComposing ||
      e.keyCode === 229 ||
      e.nativeEvent?.isComposing ||
      e.nativeEvent?.keyCode === 229
  );
}
