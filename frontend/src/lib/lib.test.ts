import { afterEach, describe, expect, test } from "bun:test";
import {
  dateInputToMs,
  dateTimeLocalToMs,
  endOfDayMs,
  formatClock,
  formatDueBadge,
  formatFocusMinutes,
  formatSyncTimestamp,
  msToDateInput,
  msToDateTimeLocal,
  parseLocalDateParts,
} from "./date";
import { buildTimeBlockPatch } from "./timeBlock";
import { formatSyncError, formatUserError } from "./errors";
import { preventIMEFormSubmit } from "./keyboard";
import { runWithMyGoChannel } from "./mygoChannel";
import { parseQuickAddPreview } from "./quickaddPreview";
import { encodeRecurrenceRule, formatRecurrenceLabel, parseRecurrenceRule } from "./recurrence";
import { syncIconColorClass, syncStatusAccessibleSuffix } from "./syncDisplay";
import { PRIORITY_LIST, priorityMeta } from "./taskMeta";
import { checkInsecureRemoteHTTP } from "./url";

interface FakeChannel<T> {
  closed: number;
  emit: (ev: T) => void;
  close: () => void;
}

function installMyGoChannelStub() {
  const prev = (globalThis as Record<string, unknown>).__mygo;
  const created: Array<FakeChannel<unknown>> = [];
  (globalThis as Record<string, unknown>).__mygo = {
    runtime: {
      channel: (onmessage?: (ev: unknown) => void) => {
        const ch: FakeChannel<unknown> = {
          closed: 0,
          emit: (ev) => onmessage?.(ev),
          close: () => {
            ch.closed += 1;
          },
        };
        created.push(ch);
        return ch;
      },
    },
  };
  return {
    created,
    restore: () => {
      if (prev === undefined) {
        delete (globalThis as Record<string, unknown>).__mygo;
      } else {
        (globalThis as Record<string, unknown>).__mygo = prev;
      }
    },
  };
}

describe("lib helpers", () => {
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

  test("parseLocalDateParts, dateInputToMs, dateTimeLocalToMs, and ms formatters validate bounds and 4-digit years", () => {
    expect(parseLocalDateParts(" 1970-01-01 ")).toEqual({ year: 1970, month: 1, day: 1 });
    expect(parseLocalDateParts("2024-02-29")).toEqual({ year: 2024, month: 2, day: 29 });
    expect(parseLocalDateParts("9999-12-31")).toEqual({ year: 9999, month: 12, day: 31 });
    for (const bad of [
      "",
      "0002-12-28",
      "0000-12-28",
      "1969-12-31",
      "10000-01-01",
      "2026-02-29",
      "2026-02-31",
      "2026-04-31",
      "2026-13-01",
      "2026-00-10",
      "2026-1-5",
    ]) {
      expect(parseLocalDateParts(bad)).toBeNull();
      expect(dateInputToMs(bad)).toBeUndefined();
    }

    const ms = dateInputToMs("2026-08-21");
    expect(ms).toBeDefined();
    expect(msToDateInput(ms)).toBe("2026-08-21");
    const epochDay = dateInputToMs("1970-01-01");
    expect(epochDay).toBeDefined();
    expect((epochDay ?? 0) > 0).toBe(true);

    const dtMs = dateTimeLocalToMs("2026-12-28T09:30");
    expect(dtMs).toBe(new Date(2026, 11, 28, 9, 30, 0, 0).getTime());
    expect(msToDateTimeLocal(dtMs)).toBe("2026-12-28T09:30");
    expect(dateTimeLocalToMs("2026-12-28T09:30:45.5")).toBe(new Date(2026, 11, 28, 9, 30, 45, 500).getTime());
    expect(dateTimeLocalToMs("2026-12-28T09:30:45.05")).toBe(new Date(2026, 11, 28, 9, 30, 45, 50).getTime());
    for (const badDt of [
      "",
      "0002-12-28T09:00",
      "1969-12-31T23:59",
      "10000-01-01T00:00",
      "2026-02-31T09:00",
      "2026-12-28T24:00",
      "2026-12-28T09:60",
      "2026-12-28T09:30:60",
      "2026-12-28",
    ]) {
      expect(dateTimeLocalToMs(badDt)).toBeUndefined();
    }

    // 4-digit year padding prevents blanked inputs if legacy rows hold pre-1000 years; out-of-range/invalid returns "".
    const year2 = new Date(2000, 11, 28, 9, 5, 0, 0);
    year2.setFullYear(2);
    expect(msToDateInput(year2.getTime())).toBe("0002-12-28");
    expect(msToDateTimeLocal(year2.getTime())).toBe("0002-12-28T09:05");

    const year0 = new Date(2000, 0, 1, 0, 0, 0, 0);
    year0.setFullYear(0);
    expect(msToDateInput(year0.getTime())).toBe("");
    expect(msToDateTimeLocal(year0.getTime())).toBe("");
    expect(msToDateInput(Date.UTC(10000, 0, 2))).toBe("");
    expect(msToDateTimeLocal(Date.UTC(10000, 0, 2))).toBe("");
    expect(msToDateInput(Number.NaN)).toBe("");
    expect(msToDateTimeLocal(Number.POSITIVE_INFINITY)).toBe("");

    // buildTimeBlockPatch rejects pre-1970/rollover dates and enforces positive startAtMs matching Go ValidateTimeBlock.
    expect(buildTimeBlockPatch("0002-12-28", 9, 0, 60)).toBeNull();
    expect(buildTimeBlockPatch("1969-12-31", 9, 0, 60)).toBeNull();
    expect(buildTimeBlockPatch("2026-02-31", 9, 0, 60)).toBeNull();
    const epoch1970Midnight = new Date(1970, 0, 1, 0, 0, 0, 0).getTime();
    if (epoch1970Midnight <= 0) {
      expect(buildTimeBlockPatch("1970-01-01", 0, 0, 60)).toBeNull();
      expect(dateTimeLocalToMs("1970-01-01T00:00")).toBeUndefined();
    }
    const valid1970 = buildTimeBlockPatch("1970-01-02", 0, 0, 60);
    expect(valid1970).not.toBeNull();
    expect((valid1970!.startAtMs ?? 0) > 0).toBe(true);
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
    expect(formatUserError("生成计划失败", new Error('op[0]: unsupported or forbidden action op: "delete_task"'))).toContain(
      "已拦截不允许的操作"
    );
    expect(formatUserError("生成计划失败", new Error("action batch validation error: ops cannot be empty"))).toContain(
      "模型未生成可执行的任务变更"
    );
    expect(formatUserError("测试连接失败", new Error("dial tcp 127.0.0.1:11434: connect: connection refused"))).toContain(
      "无法连接到模型服务"
    );
    expect(
      formatUserError("生成计划失败", new Error("AI generation failed: AI response was truncated by output token limit (finish_reason=length)"))
    ).toContain("长度上限被截断");
    expect(
      formatUserError("生成计划失败", new Error("AI generation failed: AI response was blocked by provider content filter (finish_reason=content-filter)"))
    ).toContain("内容安全策略拦截");
    expect(
      formatUserError("生成计划失败", new Error("AI generation failed: AI response stopped due to an upstream provider error (finish_reason=error)"))
    ).toContain("异常终止");
    expect(
      formatUserError("生成计划失败", new Error("AI generation failed: stream transport error: unexpected EOF"))
    ).toContain("意外中断");
    expect(
      formatUserError("生成计划失败", new Error("AI generation failed: AI response stream ended before completion"))
    ).toContain("意外中断");
    // Backup snapshot unexpected EOF MUST still hit the backup snapshot pattern, never AI stream interruption.
    expect(
      formatUserError("导入备份失败", new Error("invalid backup snapshot: unexpected EOF"))
    ).toContain("备份文件格式无效或已损坏");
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

  test("parseQuickAddPreview recognizes fullwidth Chinese priority tokens matching Go backend", () => {
    expect(parseQuickAddPreview("提交评审 ！高 明天")).toEqual({
      priority: 3,
      priorityLabel: "高优先级",
      dueLabel: "明天",
      tags: [],
    });
    expect(parseQuickAddPreview("整理笔记 ！中")).toEqual({
      priority: 2,
      priorityLabel: "中优先级",
      tags: [],
    });
    expect(parseQuickAddPreview("杂项 ！低")).toEqual({
      priority: 1,
      priorityLabel: "低优先级",
      tags: [],
    });
    expect(parseQuickAddPreview("归档 ！无")).toEqual({
      priority: 0,
      priorityLabel: "无优先级",
      tags: [],
    });
  });

  test("formatSyncError localizes sync diagnostics without misattributing to Ollama and preserves custom messages", () => {
    const connRefused = formatSyncError(new Error("dial tcp 127.0.0.1:8080: connect: connection refused"));
    expect(connRefused).toContain("无法连接到同步服务器");
    expect(connRefused).not.toContain("Ollama");

    expect(formatSyncError(new Error("invalid credentials"))).toContain("邮箱或密码错误");
    expect(formatSyncError(new Error("email already exists"))).toContain("该邮箱已注册");
    expect(formatSyncError(new Error("password must be at least 8 characters"))).toContain("至少需要 8 位");
    expect(formatSyncError(new Error("session expired"))).toContain("登录凭据已失效");
    expect(formatSyncError(new Error("network timeout"))).toBe("network timeout");
    expect(formatSyncError("", "自定义兜底提示")).toBe("自定义兜底提示");
  });

  test("syncDisplay distinguishes offline warning color and exposes accessible status suffixes", () => {
    const base = {
      loggedIn: true,
      serverUrl: "https://sync.example.com",
      userEmail: "a@b.com",
      pendingCount: 0,
      lastSyncAtMs: 0,
      insecureHttpWarning: false,
    };
    expect(syncIconColorClass({ ...base, state: "offline" })).toBe("text-[var(--status-warning)]");
    expect(syncIconColorClass({ ...base, state: "syncing" })).toBe("text-[var(--accent)]");
    expect(syncIconColorClass({ ...base, state: "error" })).toBe("text-[var(--status-danger)]");
    expect(syncIconColorClass({ ...base, state: "auth_expired" })).toBe("text-[var(--status-danger)]");
    expect(syncIconColorClass({ ...base, state: "idle" })).toBe("text-[var(--status-success)]");
    expect(syncIconColorClass({ ...base, loggedIn: false, state: "local_only" })).toBe("text-[var(--text-tertiary)]");

    expect(syncStatusAccessibleSuffix({ ...base, loggedIn: false, state: "local_only" })).toBe("");
    expect(syncStatusAccessibleSuffix({ ...base, state: "idle" })).toBe("");
    expect(syncStatusAccessibleSuffix({ ...base, state: "offline" })).toBe("（离线）");
    expect(syncStatusAccessibleSuffix({ ...base, state: "auth_expired" })).toBe("（需重登）");
    expect(syncStatusAccessibleSuffix({ ...base, state: "error" })).toBe("（同步异常）");
    expect(syncStatusAccessibleSuffix({ ...base, state: "syncing" })).toBe("（同步中）");
  });

  test("preventIMEFormSubmit blocks Enter only during IME composition", () => {
    let prevented = 0;
    const makeEvt = (key: string, isComposing: boolean, keyCode = 13) =>
      ({
        key,
        nativeEvent: { isComposing, keyCode },
        preventDefault: () => {
          prevented += 1;
        },
      }) as unknown as React.KeyboardEvent;

    preventIMEFormSubmit(makeEvt("Enter", true, 229));
    expect(prevented).toBe(1);
    preventIMEFormSubmit(makeEvt("Enter", false, 229));
    expect(prevented).toBe(2);
    preventIMEFormSubmit(makeEvt("Enter", false, 13));
    expect(prevented).toBe(2);
    preventIMEFormSubmit(makeEvt("a", true, 229));
    expect(prevented).toBe(2);
  });
});

function trackAbortListeners(signal: AbortSignal) {
  const active = new Set<EventListenerOrEventListenerObject>();
  let added = 0;
  let removed = 0;
  const origAdd = signal.addEventListener.bind(signal);
  const origRemove = signal.removeEventListener.bind(signal);
  signal.addEventListener = ((type: string, listener: EventListenerOrEventListenerObject, opts?: boolean | AddEventListenerOptions) => {
    if (type === "abort") {
      added += 1;
      active.add(listener);
    }
    return origAdd(type, listener, opts);
  }) as typeof signal.addEventListener;
  signal.removeEventListener = ((type: string, listener: EventListenerOrEventListenerObject, opts?: boolean | EventListenerOptions) => {
    if (type === "abort" && active.delete(listener)) {
      removed += 1;
    }
    return origRemove(type, listener, opts);
  }) as typeof signal.removeEventListener;
  return {
    get added() { return added; },
    get removed() { return removed; },
    get activeCount() { return active.size; },
  };
}

describe("runWithMyGoChannel", () => {
  let restoreStub: (() => void) | null = null;

  afterEach(() => {
    restoreStub?.();
    restoreStub = null;
  });

  test("forwards stream events, closes channel, and detaches abort listener on resolve", async () => {
    const stub = installMyGoChannelStub();
    restoreStub = stub.restore;

    const controller = new AbortController();
    const listeners = trackAbortListeners(controller.signal);
    const received: string[] = [];

    const result = await runWithMyGoChannel<string, string>(
      async () => {
        stub.created[0].emit("chunk-1");
        stub.created[0].emit("chunk-2");
        return "ok";
      },
      controller.signal,
      (ev) => received.push(ev)
    );

    expect(result).toBe("ok");
    expect(received).toEqual(["chunk-1", "chunk-2"]);
    expect(stub.created.length).toBe(1);
    expect(stub.created[0].closed).toBe(1);
    expect(listeners.added).toBe(1);
    expect(listeners.removed).toBe(1);
    expect(listeners.activeCount).toBe(0);

    controller.abort();
    expect(stub.created[0].closed).toBe(1);
  });

  test("closes channel and detaches abort listener when invoke rejects", async () => {
    const stub = installMyGoChannelStub();
    restoreStub = stub.restore;

    const controller = new AbortController();
    const listeners = trackAbortListeners(controller.signal);
    let caught = "";
    try {
      await runWithMyGoChannel<string, string>(async () => {
        throw new Error("boom");
      }, controller.signal);
    } catch (err) {
      caught = err instanceof Error ? err.message : String(err);
    }

    expect(caught).toBe("boom");
    expect(stub.created[0].closed).toBe(1);
    expect(listeners.added).toBe(1);
    expect(listeners.removed).toBe(1);
    expect(listeners.activeCount).toBe(0);
    controller.abort();
    expect(stub.created[0].closed).toBe(1);
  });

  test("closes channel once on live abort signal and on pre-aborted signal", async () => {
    const stub = installMyGoChannelStub();
    restoreStub = stub.restore;

    const liveController = new AbortController();
    let release!: () => void;
    const pending = runWithMyGoChannel<string, string>(
      () => new Promise<string>((resolve) => {
        release = () => resolve("done");
      }),
      liveController.signal
    );
    expect(stub.created[0].closed).toBe(0);
    liveController.abort();
    expect(stub.created[0].closed).toBe(1);
    release();
    await pending;
    expect(stub.created[0].closed).toBe(1);

    const preAborted = new AbortController();
    preAborted.abort();
    let closedInsideInvoke = -1;
    await runWithMyGoChannel<string, string>(async () => {
      closedInsideInvoke = stub.created[1].closed;
      return "done";
    }, preAborted.signal);
    expect(closedInsideInvoke).toBe(1);
    expect(stub.created[1].closed).toBe(1);
  });
});
