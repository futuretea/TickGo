import type { List, ProviderPreset, TaskView, UndoConflictItem } from "../../generated/mygo";

export interface PresetMeta {
  id: ProviderPreset;
  label: string;
  baseUrl: string;
  model: string;
  keyHint: string;
}

export const PRESETS: PresetMeta[] = [
  { id: "ollama", label: "Ollama (本地)", baseUrl: "http://127.0.0.1:11434/v1", model: "qwen3:8b", keyHint: "本地 Ollama 通常无需填写，可留空…" },
  { id: "deepseek", label: "DeepSeek", baseUrl: "https://api.deepseek.com", model: "deepseek-flash", keyHint: "输入 DeepSeek API Key（仅存系统钥匙串）…" },
  { id: "openai", label: "OpenAI", baseUrl: "https://api.openai.com/v1", model: "gpt-6.2-sol", keyHint: "输入 OpenAI API Key（支持 Responses API）…" },
  { id: "anthropic", label: "Anthropic", baseUrl: "https://api.anthropic.com", model: "claude-sonnet-5-6", keyHint: "输入 Anthropic API Key（原生 Messages API）…" },
  { id: "google", label: "Google Gemini", baseUrl: "https://generativelanguage.googleapis.com", model: "gemini-3.8-flash", keyHint: "输入 Google AI Studio API Key（原生 Gemini API）…" },
  { id: "openrouter", label: "OpenRouter", baseUrl: "https://openrouter.ai/api/v1", model: "deepseek/deepseek-flash", keyHint: "输入 OpenRouter API Key（聚合多厂商模型）…" },
  { id: "custom", label: "自定义", baseUrl: "", model: "", keyHint: "如 OpenAI 兼容网关需要鉴权请输入 Bearer Key…" },
];

export function presetById(id: ProviderPreset): PresetMeta {
  return PRESETS.find((p) => p.id === id) ?? PRESETS[0];
}

export function presetDisplayLabel(id: ProviderPreset): string {
  return presetById(id).label;
}

export function urlOrigin(raw: string): string {
  try {
    const u = new URL(raw.trim());
    return `${u.protocol.toLowerCase()}//${u.host.toLowerCase()}`;
  } catch {
    return "";
  }
}

export function truncateLabel(text: string, maxChars = 48): string {
  const trimmed = text.trim();
  const chars = Array.from(trimmed);
  if (chars.length <= maxChars) return trimmed;
  return `${chars.slice(0, maxChars).join("")}…`;
}

export interface ScheduleScopeSummary {
  total: number;
  overdue: number;
  unscheduled: number;
}

export function summarizeScheduleScope(
  tasks: TaskView[],
  listId: string,
  now: Date = new Date()
): ScheduleScopeSummary {
  const todayStart = new Date(now.getFullYear(), now.getMonth(), now.getDate()).getTime();
  let total = 0;
  let overdue = 0;
  let unscheduled = 0;
  for (const t of tasks) {
    if (t.status !== "todo") continue;
    if (listId && t.listId !== listId) continue;
    total += 1;
    if (!t.dueAtMs) {
      unscheduled += 1;
    } else if (t.dueAtMs < todayStart) {
      overdue += 1;
    }
  }
  return { total, overdue, unscheduled };
}

const ENTITY_TYPE_LABELS: Record<string, string> = {
  task: "任务",
  task_tags: "任务",
  subtasks: "任务",
  subtask: "子任务",
  list: "清单",
  tag: "标签",
};

const CONFLICT_REASON_MAP: Array<[RegExp, string]> = [
  [/\bsubtasks on created task changed after batch\b/i, "该新建任务下的子任务在应用后已被人工修改过"],
  [/\btags on created task changed after batch\b/i, "该新建任务的标签在应用后已被人工修改过"],
  [/\btask tags modified after batch\b/i, "该任务的标签在应用后已被人工修改过"],
  [/\b(?:created )?subtask modified after batch\b/i, "该子任务在应用后已被人工修改过"],
  [/\b(?:created )?subtask deleted after batch\b/i, "该子任务在应用后已被删除"],
  [/\bcreated task modified after batch\b/i, "该新建任务在应用后已被人工编辑过"],
  [/\btask modified after batch\b/i, "该任务在应用后已被人工编辑过"],
  [/\b(?:created )?task deleted after batch\b/i, "该任务在应用后已被删除"],
  [/\b(?:created )?list modified after batch\b/i, "该清单在应用后已被人工编辑过"],
  [/\b(?:original |created )?list deleted after batch\b/i, "该清单在应用后已被删除"],
  [/\b(?:original )?tag deleted after batch\b/i, "该标签在应用后已被删除"],
];

function shortId(id: string): string {
  const trimmed = id.trim();
  return trimmed.length > 12 ? `${trimmed.slice(0, 8)}…` : trimmed;
}

export interface FormattedConflictItem {
  label: string;
  reason: string;
  rawId: string;
}

function isTaskKeyedEntity(entityType: string): boolean {
  return entityType === "task" || entityType === "task_tags" || entityType === "subtasks";
}

export function formatUndoConflictItem(
  item: UndoConflictItem,
  tasks: TaskView[],
  lists: List[]
): FormattedConflictItem {
  const typeLabel = ENTITY_TYPE_LABELS[item.entityType] ?? "记录";
  const matchedTask = isTaskKeyedEntity(item.entityType) ? tasks.find((t) => t.id === item.entityId) : undefined;
  const matchedList = item.entityType === "list" ? lists.find((l) => l.id === item.entityId) : undefined;
  const displayName = matchedTask?.title || matchedList?.name;
  const label = displayName
    ? `${typeLabel}「${truncateLabel(displayName, 36)}」`
    : `${typeLabel}（${shortId(item.entityId)}）`;

  const postBatchListMatch = item.reason.match(/list contains post-batch task\s+(\S+)/i);
  if (postBatchListMatch) {
    const childId = postBatchListMatch[1];
    const childTask = tasks.find((t) => t.id === childId);
    const childName = childTask?.title
      ? `「${truncateLabel(childTask.title, 32)}」`
      : `（${shortId(childId)}）`;
    return {
      label,
      reason: `批后该清单下新增了任务${childName}`,
      rawId: item.entityId,
    };
  }

  for (const [pattern, localized] of CONFLICT_REASON_MAP) {
    if (pattern.test(item.reason)) {
      return { label, reason: localized, rawId: item.entityId };
    }
  }
  return { label, reason: item.reason, rawId: item.entityId };
}
