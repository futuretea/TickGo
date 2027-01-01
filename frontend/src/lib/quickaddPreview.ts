import type { Priority } from "../generated/mygo";
import { endOfDayMs } from "./date";
import type { QuickAddContextDefaults } from "./types";

export type DraftDueMode = "default" | "today" | "tomorrow" | "nextWeek" | "none";

export const PRIORITY_DOT: Record<Priority, string> = {
  3: "bg-rose-500",
  2: "bg-amber-500",
  1: "bg-sky-500",
  0: "bg-[var(--text-tertiary)]",
};

export const DUE_OPTIONS: Array<{ mode: Exclude<DraftDueMode, "default">; label: string; hint?: string }> = [
  { mode: "today", label: "今天" },
  { mode: "tomorrow", label: "明天" },
  { mode: "nextWeek", label: "下周", hint: "7 天后" },
  { mode: "none", label: "不设日期" },
];

export function buildQuickAddOverrides(
  priority: Priority,
  dueMode: DraftDueMode,
  defaultListId?: string
): QuickAddContextDefaults {
  const overrides: QuickAddContextDefaults = { defaultPriority: priority };
  if (defaultListId !== undefined) {
    overrides.defaultListId = defaultListId || undefined;
  }
  if (dueMode === "today") return { ...overrides, defaultDueAtMs: endOfDayMs(0), defaultDueAllDay: true };
  if (dueMode === "tomorrow") return { ...overrides, defaultDueAtMs: endOfDayMs(1), defaultDueAllDay: true };
  if (dueMode === "nextWeek") return { ...overrides, defaultDueAtMs: endOfDayMs(7), defaultDueAllDay: true };
  if (dueMode === "none") return { ...overrides, defaultDueAtMs: undefined, defaultDueAllDay: false };
  return overrides;
}

export function resolveEffectiveDueMode(
  dueMode: DraftDueMode,
  isTodayView: boolean
): Exclude<DraftDueMode, "default"> {
  if (dueMode !== "default") return dueMode;
  return isTodayView ? "today" : "none";
}

export function resolveDueChip(
  dueMode: DraftDueMode,
  isTodayView: boolean
): { label: string; active: boolean } {
  const effective = resolveEffectiveDueMode(dueMode, isTodayView);
  if (effective === "today") return { label: "今天", active: true };
  if (effective === "tomorrow") return { label: "明天", active: true };
  if (effective === "nextWeek") return { label: "下周", active: true };
  return { label: "日期", active: false };
}

export interface QuickAddPreview {
  priority?: Priority;
  priorityLabel?: string;
  dueLabel?: string;
  tags: string[];
}

const PRIORITY_TOKENS: Record<string, { value: Priority; label: string }> = {
  "!高": { value: 3, label: "高优先级" },
  "！高": { value: 3, label: "高优先级" },
  "!3": { value: 3, label: "高优先级" },
  "!high": { value: 3, label: "高优先级" },
  "!中": { value: 2, label: "中优先级" },
  "！中": { value: 2, label: "中优先级" },
  "!2": { value: 2, label: "中优先级" },
  "!med": { value: 2, label: "中优先级" },
  "!medium": { value: 2, label: "中优先级" },
  "!低": { value: 1, label: "低优先级" },
  "！低": { value: 1, label: "低优先级" },
  "!1": { value: 1, label: "低优先级" },
  "!low": { value: 1, label: "低优先级" },
  "!无": { value: 0, label: "无优先级" },
  "！无": { value: 0, label: "无优先级" },
  "!0": { value: 0, label: "无优先级" },
  "!none": { value: 0, label: "无优先级" },
};

const DUE_TOKENS: Record<string, string> = {
  今天: "今天",
  today: "今天",
  明天: "明天",
  tomorrow: "明天",
  后天: "后天",
  下周: "下周",
  nextweek: "下周",
};

/** Lightweight client-side preview mirroring backend inline quick-add tokens. */
export function parseQuickAddPreview(raw: string): QuickAddPreview {
  const preview: QuickAddPreview = { tags: [] };
  const seenTags = new Set<string>();
  const tokens = raw.trim().split(/\s+/).filter(Boolean);

  for (const tok of tokens) {
    const lower = tok.toLowerCase();
    const prio = PRIORITY_TOKENS[lower];
    if (prio) {
      preview.priority = prio.value;
      preview.priorityLabel = prio.label;
      continue;
    }
    const due = DUE_TOKENS[lower];
    if (due) {
      preview.dueLabel = due;
      continue;
    }
    if (tok.startsWith("#") && tok.length > 1) {
      const name = tok.slice(1).trim();
      const key = name.toLowerCase();
      if (name && !seenTags.has(key)) {
        seenTags.add(key);
        preview.tags.push(name);
      }
    }
  }
  return preview;
}
