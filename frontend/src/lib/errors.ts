/** Translates common raw English backend validation and AI provider errors into crisp Chinese UI copy. */
const ERROR_PATTERNS: Array<[RegExp, string]> = [
  // Specific AI provider / HTTP / policy patterns MUST come before generic record not-found patterns.
  [/unsupported or forbidden action op/i, "已拦截不允许的操作（AI 助手禁止执行删除任务等破坏性变更）"],
  [/ops cannot be empty/i, "模型未生成可执行的任务变更，请补充更具体的描述后重试"],
  [/ai assistant is disabled/i, "AI 助手尚未启用，请先在「模型设置」中开启"],
  [/keychain storage is unavailable/i, "系统钥匙串暂不可用，请检查系统权限设置"],
  [/google gemini preset does not accept/i, "Google Gemini 预设不支持 Claude/Anthropic 模型，请切换到 Anthropic 或 OpenRouter 预设"],
  [/redirects are blocked/i, "接口发生了重定向，为保护密钥已阻止该请求，请填入最终直连地址"],
  [/baseUrl|invalid provider preset/i, "模型接口地址或服务预设格式无效，请检查「模型设置」"],
  [/model name cannot be empty|model name is not configured/i, "请先填写或拉取选择模型名称"],
  [/model\s+["'`]?[^"'`\n]+["'`]?\s+not found|models endpoint returned http 404|http 404/i, "未找到指定模型或接口路径，请检查模型名称或点击「拉取模型」确认"],
  [/http 401|http 403|unauthorized|invalid api key|incorrect api key|authentication/i, "鉴权失败，请检查「模型设置」中的 API Key 与接口权限"],
  [/http 429|rate limit|too many requests/i, "模型服务请求过于频繁或额度受限，请稍后重试"],
  [/connection refused|no such host|dial tcp|connectex/i, "无法连接到模型服务，请确认本地 Ollama 已启动或接口地址正确"],
  [/context deadline exceeded|client\.timeout exceeded/i, "请求超时，请稍后重试或切换响应更快的模型"],
  [/did not contain (?:a valid json object|structured output)|parse ai (?:proposal|review) json/i, "模型返回格式无法解析，请重试或更换支持结构化输出的模型"],
  [/exceeded \d+ byte limit/i, "模型响应体积超出安全上限，请缩小范围后重试"],
  [/exceeds \d+ bytes/i, "输入内容超出长度限制，请精简后再试"],
  [/rawText cannot be empty/i, "请先输入需要整理的内容"],
  [/taskId is required/i, "请先选择一个要拆解的未完成任务"],
  [/already been undone/i, "该批变更已经撤销过了"],

  // Domain validation & local record errors
  [/tag name cannot be empty/i, "标签名不能为空，请输入具体名称"],
  [/tag name is too long/i, "标签名过长，请精简后再试"],
  [/list name cannot be empty/i, "清单名不能为空"],
  [/list name is too long/i, "清单名过长，请精简后再试"],
  [/task title cannot be empty/i, "任务标题不能为空"],
  [/task title is too long/i, "任务标题过长，请精简后再试"],
  [/subtask title cannot be empty/i, "子任务内容不能为空"],
  [/invalid priority/i, "优先级取值无效"],
  [/invalid recurrence/i, "重复规则格式无效"],
  [/(?:^|[\s:])(?:task|list|tag|subtask|action batch|batch)\b[^\n]*not found|^not found$/i, "目标记录不存在或已被删除"],
];

const AI_CONFIG_ERROR_RE =
  /ai assistant is disabled|keychain|google gemini preset|redirects are blocked|baseUrl|invalid provider preset|model name|model\s+["'`]?[^"'`\n]+["'`]?\s+not found|models endpoint returned http 404|http 40[134]|unauthorized|invalid api key|incorrect api key|authentication|connection refused|no such host|dial tcp/i;

export function isAIConfigError(err: unknown): boolean {
  const raw = err instanceof Error ? err.message : typeof err === "string" ? err : "";
  return AI_CONFIG_ERROR_RE.test(raw);
}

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
