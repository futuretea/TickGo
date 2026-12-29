export const MIN_VALID_YEAR = 1970;
export const MAX_VALID_YEAR = 9999;

export interface LocalDateParts {
  year: number;
  month: number;
  day: number;
}

const DATE_INPUT_RE = /^(\d{4})-(\d{2})-(\d{2})$/;
const DATETIME_LOCAL_RE = /^(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2})(?::(\d{2})(?:\.(\d{1,3}))?)?$/;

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

/** Strictly parses YYYY-MM-DD within [MIN_VALID_YEAR, MAX_VALID_YEAR] without calendar rollover or 2-digit year coercion. */
export function parseLocalDateParts(val: string): LocalDateParts | null {
  const m = DATE_INPUT_RE.exec(val.trim());
  if (!m) return null;
  const year = Number(m[1]);
  const month = Number(m[2]);
  const day = Number(m[3]);
  if (year < MIN_VALID_YEAR || year > MAX_VALID_YEAR || month < 1 || month > 12 || day < 1 || day > 31) {
    return null;
  }
  const d = new Date(year, month - 1, day, 12, 0, 0, 0);
  if (d.getFullYear() !== year || d.getMonth() !== month - 1 || d.getDate() !== day) {
    return null;
  }
  return { year, month, day };
}

export function dateInputToMs(val: string): number | undefined {
  const parts = parseLocalDateParts(val);
  if (!parts) return undefined;
  const ms = new Date(parts.year, parts.month - 1, parts.day, 23, 59, 59, 999).getTime();
  return Number.isFinite(ms) && ms > 0 ? ms : undefined;
}

/** Strictly parses YYYY-MM-DDTHH:mm(:ss(.SSS)) local datetime strings into positive epoch ms. */
export function dateTimeLocalToMs(val: string): number | undefined {
  const m = DATETIME_LOCAL_RE.exec(val.trim());
  if (!m) return undefined;
  const parts = parseLocalDateParts(`${m[1]}-${m[2]}-${m[3]}`);
  if (!parts) return undefined;
  const hour = Number(m[4]);
  const minute = Number(m[5]);
  const second = m[6] ? Number(m[6]) : 0;
  const millis = m[7] ? Number(m[7].padEnd(3, "0")) : 0;
  if (hour > 23 || minute > 59 || second > 59) return undefined;
  const ms = new Date(parts.year, parts.month - 1, parts.day, hour, minute, second, millis).getTime();
  return Number.isFinite(ms) && ms > 0 ? ms : undefined;
}

export function msToDateInput(ms?: number): string {
  if (!ms || !Number.isFinite(ms)) return "";
  const d = new Date(ms);
  const year = d.getFullYear();
  if (!Number.isFinite(year) || year < 1 || year > MAX_VALID_YEAR) return "";
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${String(year).padStart(4, "0")}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
}

export function msToDateTimeLocal(ms?: number): string {
  if (!ms || !Number.isFinite(ms)) return "";
  const d = new Date(ms);
  const year = d.getFullYear();
  if (!Number.isFinite(year) || year < 1 || year > MAX_VALID_YEAR) return "";
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${String(year).padStart(4, "0")}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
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
