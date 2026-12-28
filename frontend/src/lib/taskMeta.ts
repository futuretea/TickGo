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
