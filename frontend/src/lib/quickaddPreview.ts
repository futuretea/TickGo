import type { Priority } from "../generated/mygo";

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
