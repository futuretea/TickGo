/** Translates common raw English backend validation and AI provider errors into crisp Chinese UI copy. */
const ERROR_PATTERNS: Array<[RegExp, string]> = [
  // Specific backup snapshot patterns MUST precede generic AI / domain validation rules.
  [/unsupported snapshot version/i, "备份文件版本不受支持，请使用当前版本 TickGo 导出的 JSON 备份"],
  [/snapshot exceeds \d+ bytes/i, "备份文件超出 32 MB 体积上限，未对现有数据做任何修改"],
  [/invalid backup snapshot/i, "备份文件格式无效或已损坏，未对现有数据做任何修改"],

  // Specific AI provider / HTTP / policy patterns MUST come before generic record not-found patterns.
  [/unsupported or forbidden action op/i, "已拦截不允许的操作（AI 助手禁止执行删除任务等破坏性变更）"],
  [/ops cannot be empty/i, "模型未生成可执行的任务变更，请补充更具体的描述后重试"],
  [/ai assistant is disabled/i, "AI 助手尚未启用，请先在「设置 → AI 模型」中开启"],
  [/keychain storage is unavailable/i, "系统钥匙串暂不可用，请检查系统权限设置"],
  [/google gemini preset does not accept/i, "Google Gemini 预设不支持 Claude/Anthropic 模型，请切换到 Anthropic 或 OpenRouter 预设"],
  [/redirects are blocked/i, "接口发生了重定向，为保护密钥已阻止该请求，请填入最终直连地址"],
  [/baseUrl|invalid provider preset/i, "模型接口地址或服务预设格式无效，请检查「设置 → AI 模型」"],
  [/model name cannot be empty|model name is not configured/i, "请先填写或选择模型名称"],
  [/model\s+["'`]?[^"'`\n]+["'`]?\s+not found|models endpoint returned http 404|http 404/i, "未找到指定模型或接口路径，请检查模型名称或点击「获取模型列表」确认"],
  [/http 401|http 403|unauthorized|invalid api key|incorrect api key|authentication/i, "鉴权失败，请检查「设置 → AI 模型」中的 API Key 与接口权限"],
  [/http 429|rate limit|too many requests/i, "模型服务请求过于频繁或额度受限，请稍后重试"],
  [/connection refused|no such host|dial tcp|connectex/i, "无法连接到模型服务，请确认本地 Ollama 已启动或接口地址正确"],
  [/context deadline exceeded|client\.timeout exceeded/i, "请求超时，请稍后重试或切换响应更快的模型"],
  [/finish_reason=length|truncated by output token limit/i, "模型输出达到长度上限被截断，已拦截不完整结果，请缩小输入范围或拆分为更小批次后重试"],
  [/finish_reason=content-filter|blocked by provider content filter/i, "模型服务的内容安全策略拦截了本次响应，请调整描述后重试"],
  [/finish_reason=error|upstream provider error/i, "模型服务在生成中途返回异常终止，已拦截不完整结果，请稍后重试"],
  [/stream ended before completion|stream transport error|unexpected eof/i, "模型连接在生成完成前意外中断，已拦截不完整结果，请稍后重试"],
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
  [/durationMin must be between|durationMin cannot be set without startAtMs|startAtMs must be positive/i, "时间块时段设置无效（时长需在 15–720 分钟之间）"],
  [/(?:^|[\s:])(?:task|list|tag|subtask|action batch|batch)\b[^\n]*not found|^not found$/i, "目标记录不存在或已被删除"],
];

const SYNC_ERROR_PATTERNS: Array<[RegExp, string]> = [
  [/already belongs to a different account/i, "当前本地数据已绑定其他同步账号，请使用独立数据目录或清理本地数据后再切换账号"],
  [/server url must be|invalid server url|unsupported protocol scheme/i, "自建服务器地址格式无效，请填写完整的 http:// 或 https:// 地址"],
  [/keychain storage is unavailable/i, "系统钥匙串暂不可用，请检查系统权限设置"],
  [/token.*reuse|session.*revoked|auth_expired|refresh token.*(?:expired|invalid|revoked)|session expired/i, "登录凭据已失效，请重新登录以恢复多端同步"],
  [/invalid (?:email or password|credentials)|http 401|unauthorized/i, "邮箱或密码错误，请核对后重试"],
  [/password[^\n]*(?:at least|too short|8 characters)/i, "密码长度至少需要 8 位"],
  [/email[^\n]*(?:already|exists|registered|taken)|http 409|conflict/i, "该邮箱已注册，请直接切换到「登录已有账号」"],
  [/registration[^\n]*(?:disabled|closed|not allowed)|http 403|forbidden/i, "服务端已关闭新账号注册，请使用已有账号登录或联系管理员"],
  [/connection refused|no such host|dial tcp|connectex/i, "无法连接到同步服务器，请确认服务已启动且地址正确"],
  [/context deadline exceeded|client\.timeout exceeded/i, "连接同步服务器超时，请检查网络或服务器状态后重试"],
  [/http 5\d\d|internal server error|bad gateway|service unavailable/i, "同步服务器暂时异常，请稍后重试"],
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

/** Translates known Go syncer authentication/network diagnostics into actionable Chinese UI copy. */
export function formatSyncError(err: unknown, fallback = "操作失败，请稍后重试。"): string {
  const raw = err instanceof Error ? err.message : typeof err === "string" ? err : "";
  const cleaned = raw.trim();
  if (!cleaned) return fallback;
  for (const [pattern, localized] of SYNC_ERROR_PATTERNS) {
    if (pattern.test(cleaned)) {
      return localized;
    }
  }
  return cleaned;
}
