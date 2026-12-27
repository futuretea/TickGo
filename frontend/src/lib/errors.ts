/** Translates common raw English backend validation errors into crisp Chinese UI copy. */
const ERROR_PATTERNS: Array<[RegExp, string]> = [
  [/tag name cannot be empty/i, "标签名不能为空，请输入具体名称"],
  [/tag name is too long/i, "标签名过长，请精简后再试"],
  [/list name cannot be empty/i, "清单名不能为空"],
  [/list name is too long/i, "清单名过长，请精简后再试"],
  [/task title cannot be empty/i, "任务标题不能为空"],
  [/task title is too long/i, "任务标题过长，请精简后再试"],
  [/subtask title cannot be empty/i, "子任务内容不能为空"],
  [/invalid priority/i, "优先级取值无效"],
  [/invalid recurrence/i, "重复规则格式无效"],
  [/not found/i, "目标记录不存在或已被删除"],
];

export function formatUserError(prefix: string, err: unknown): string {
  const raw = err instanceof Error ? err.message : typeof err === "string" ? err : "";
  const cleaned = raw.trim();
  if (!cleaned) return `${prefix}，请稍后重试。`;
  for (const [pattern, localized] of ERROR_PATTERNS) {
    if (pattern.test(cleaned)) {
      return `${prefix}：${localized}`;
    }
  }
  return `${prefix}：${cleaned}`;
}
