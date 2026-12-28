import { describe, expect, test } from "bun:test";
import { formatUserError, isAIConfigError } from "./errors";
import {
  checkInsecureRemoteHTTP,
  dateInputToMs,
  encodeRecurrenceRule,
  endOfDayMs,
  formatClock,
  formatDueBadge,
  formatFocusMinutes,
  formatRecurrenceLabel,
  formatSyncTimestamp,
  msToDateInput,
  parseRecurrenceRule,
  PRIORITY_LIST,
  priorityMeta,
} from "./format";
import { parseQuickAddPreview } from "./quickaddPreview";

describe("format helpers", () => {
  test("priority metadata covers all 4 Eisenhower quadrants deterministically", () => {
    expect(PRIORITY_LIST.map((p) => p.value)).toEqual([3, 2, 1, 0]);
    expect(priorityMeta(3).quadrantLabel).toContain("重要且紧急");
    expect(priorityMeta(0).quadrantLabel).toContain("不重要不紧急");
  });

  test("formatDueBadge handles today, tomorrow, yesterday, overdue, and cross-year dates", () => {
    const now = new Date(2026, 5, 15, 10, 0, 0, 0); // 2026-06-15 local
    expect(formatDueBadge(undefined, false, now)).toBeNull();

    const today = endOfDayMs(0, now);
    expect(formatDueBadge(today, false, now)).toEqual({ text: "今天", overdue: false });

    const tomorrow = endOfDayMs(1, now);
    expect(formatDueBadge(tomorrow, false, now)).toEqual({ text: "明天", overdue: false });

    const yesterday = endOfDayMs(-1, now);
    expect(formatDueBadge(yesterday, false, now)).toEqual({ text: "昨天", overdue: true });
    expect(formatDueBadge(yesterday, true, now)).toEqual({ text: "昨天", overdue: false });

    const past = endOfDayMs(-5, now);
    const pastBadge = formatDueBadge(past, false, now);
    expect(pastBadge?.overdue).toBe(true);
    expect(pastBadge?.text).toContain("已过期");

    const nextYear = new Date(2027, 0, 10, 23, 59, 59, 999).getTime();
    const nextYearBadge = formatDueBadge(nextYear, false, now);
    expect(nextYearBadge?.overdue).toBe(false);
    expect(nextYearBadge?.text).toContain("2027");
  });

  test("dateInputToMs and msToDateInput round-trip local calendar dates", () => {
    const ms = dateInputToMs("2026-08-21");
    expect(ms).toBeDefined();
    expect(msToDateInput(ms)).toBe("2026-08-21");
    expect(dateInputToMs("")).toBeUndefined();
  });

  test("recurrence parse/encode/format clamps interval and preserves weekdays and untilMs", () => {
    expect(parseRecurrenceRule("")).toBeNull();
    expect(parseRecurrenceRule("{invalid")).toBeNull();
    expect(formatRecurrenceLabel(`{"freq":"daily","interval":1}`)).toBe("每天");
    expect(formatRecurrenceLabel(`{"freq":"weekly","interval":2}`)).toBe("每 2 周");

    const encoded = encodeRecurrenceRule({
      freq: "weekly",
      interval: 500,
      weekdays: [1, 3, 5],
      untilMs: 1_800_000_000_000,
    });
    const reparsed = parseRecurrenceRule(encoded);
    expect(reparsed).toEqual({
      freq: "weekly",
      interval: 365,
      weekdays: [1, 3, 5],
      untilMs: 1_800_000_000_000,
    });
  });

  test("formatClock, formatFocusMinutes, and formatSyncTimestamp handle edge cases", () => {
    expect(formatClock(0)).toBe("00:00");
    expect(formatClock(-10)).toBe("00:00");
    expect(formatClock(1500)).toBe("25:00");
    expect(formatFocusMinutes(0)).toBe("0 分钟");
    expect(formatFocusMinutes(1500)).toBe("25 分钟");
    expect(formatFocusMinutes(3600)).toBe("1 小时");
    expect(formatFocusMinutes(5400)).toBe("1 小时 30 分钟");

    const now = new Date(2026, 5, 15, 14, 30, 0, 0);
    const prevDay = new Date(2026, 5, 14, 9, 15, 0, 0).getTime();
    expect(formatSyncTimestamp(prevDay, now)).toContain("14");
  });

  test("checkInsecureRemoteHTTP flags remote HTTP and permits loopback or HTTPS", () => {
    expect(checkInsecureRemoteHTTP("http://sync.example.com")).toBe(true);
    expect(checkInsecureRemoteHTTP("http://192.168.1.20:8080")).toBe(true);
    expect(checkInsecureRemoteHTTP("http://localhost:8080")).toBe(false);
    expect(checkInsecureRemoteHTTP("http://127.0.0.1:8080")).toBe(false);
    expect(checkInsecureRemoteHTTP("http://[::1]:8080")).toBe(false);
    expect(checkInsecureRemoteHTTP("https://sync.example.com")).toBe(false);
    expect(checkInsecureRemoteHTTP("not-a-url")).toBe(false);
  });

  test("formatUserError localizes raw domain and AI errors without misclassifying AI 404s", () => {
    expect(formatUserError("创建标签失败", new Error("tag name cannot be empty"))).toBe(
      "创建标签失败：标签名不能为空，请输入具体名称"
    );
    expect(formatUserError("保存任务失败", new Error("task title cannot be empty"))).toBe(
      "保存任务失败：任务标题不能为空"
    );
    expect(formatUserError("加载失败", new Error("task not found"))).toBe("加载失败：目标记录不存在或已被删除");
    expect(formatUserError("测试连接失败", new Error(`model "qwen3:8b" not found`))).toContain("未找到指定模型");
    expect(formatUserError("拉取模型列表失败", new Error("models endpoint returned HTTP 404: 404 page not found"))).toContain(
      "未找到指定模型或接口路径"
    );
    expect(isAIConfigError(new Error(`model "qwen3:8b" not found`))).toBe(true);
    expect(isAIConfigError(new Error("models endpoint returned HTTP 404: 404 page not found"))).toBe(true);
    expect(isAIConfigError(new Error("task not found"))).toBe(false);
    expect(isAIConfigError(new Error('op[0] (update_task): task "0195" not found'))).toBe(false);
    expect(isAIConfigError(new Error("action batch not found"))).toBe(false);
    expect(formatUserError("生成计划失败", new Error('op[0]: unsupported or forbidden action op: "delete_task"'))).toContain(
      "已拦截不允许的操作"
    );
    expect(formatUserError("生成计划失败", new Error("action batch validation error: ops cannot be empty"))).toContain(
      "模型未生成可执行的任务变更"
    );
    expect(formatUserError("测试连接失败", new Error("dial tcp 127.0.0.1:11434: connect: connection refused"))).toContain(
      "无法连接到模型服务"
    );
    expect(formatUserError("保存任务失败", new Error("自定义错误"))).toBe("保存任务失败：自定义错误");
    expect(formatUserError("保存任务失败", "")).toBe("保存任务失败，请稍后重试。");
  });

  test("parseQuickAddPreview extracts priority, due date, and deduplicated tags", () => {
    expect(parseQuickAddPreview("准备周报 !高 #工作 #工作 明天")).toEqual({
      priority: 3,
      priorityLabel: "高优先级",
      dueLabel: "明天",
      tags: ["工作"],
    });
    expect(parseQuickAddPreview("普通任务")).toEqual({ tags: [] });
  });
});
