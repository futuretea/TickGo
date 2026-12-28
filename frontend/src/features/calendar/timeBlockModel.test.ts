import { describe, expect, test } from "bun:test";
import type { TaskView } from "../../generated/mygo";
import { buildReschedulePatch } from "./calendarModel";
import {
  buildDemoteToAllDayPatch,
  buildTimeBlockPatch,
  clampSingleDayTimeBlock,
  computeOverlapLayout,
  formatDurationLabel,
  formatTimeRange,
  hasTimeBlock,
  resolveTimelineStartHour,
  splitDayTasks,
} from "./timeBlockModel";

function makeTask(overrides: Partial<TaskView> = {}): TaskView {
  return {
    id: "tb-1",
    title: "Time block task",
    status: "todo",
    priority: 2,
    dueAllDay: false,
    sortOrder: 1,
    createdAtMs: 1000,
    updatedAtMs: 1000,
    updatedByDevice: "dev-1",
    serverSeq: 0,
    tagIds: [],
    subtaskCount: 0,
    subtaskDoneCount: 0,
    ...overrides,
  };
}

describe("timeBlockModel utilities", () => {
  test("clamps single-day time blocks and rejects invalid dates", () => {
    expect(clampSingleDayTimeBlock(23, 30, 90)).toEqual({ startMinuteOfDay: 23 * 60 + 30, durationMin: 30 });
    expect(clampSingleDayTimeBlock(23, 55, 60)).toEqual({ startMinuteOfDay: 23 * 60 + 45, durationMin: 15 });
    expect(buildTimeBlockPatch("invalid-date", 9, 0, 60)).toBeNull();
    expect(buildDemoteToAllDayPatch("invalid-date")).toBeNull();

    const patch = buildTimeBlockPatch("2026-12-28", 9, 30, 90);
    const wantStart = new Date(2026, 11, 28, 9, 30, 0, 0).getTime();
    expect(patch).toEqual({
      startAtMs: wantStart,
      durationMin: 90,
      dueAtMs: wantStart + 90 * 60_000,
      dueAllDay: false,
    });

    // Midnight-ending block (23:00 + 60m) caps dueAtMs at local 23:59:59.999 of the same day.
    const latePatch = buildTimeBlockPatch("2026-12-28", 23, 0, 60);
    expect(latePatch).toEqual({
      startAtMs: new Date(2026, 11, 28, 23, 0, 0, 0).getTime(),
      durationMin: 60,
      dueAtMs: new Date(2026, 11, 28, 23, 59, 59, 999).getTime(),
      dueAllDay: false,
    });
  });

  test("preserves time-block HH:mm and duration when rescheduling across days in Month view", () => {
    const origStart = new Date(2026, 11, 27, 10, 30, 0, 0).getTime();
    const task = makeTask({ startAtMs: origStart, durationMin: 90, dueAtMs: origStart + 90 * 60_000 });
    expect(hasTimeBlock(task)).toBe(true);

    const moved = buildReschedulePatch(task, "2026-12-30");
    const wantStart = new Date(2026, 11, 30, 10, 30, 0, 0).getTime();
    expect(moved).toEqual({
      startAtMs: wantStart,
      durationMin: 90,
      dueAtMs: wantStart + 90 * 60_000,
      dueAllDay: false,
    });
  });

  test("splits all-day vs timed tasks, expands early start hour, and packs overlapping blocks into columns", () => {
    const start04 = new Date(2026, 11, 28, 4, 0, 0, 0).getTime();
    const start09 = new Date(2026, 11, 28, 9, 0, 0, 0).getTime();
    const start0930 = new Date(2026, 11, 28, 9, 30, 0, 0).getTime();
    const start11 = new Date(2026, 11, 28, 11, 0, 0, 0).getTime();

    const tAllDay = makeTask({ id: "all", dueAllDay: true, dueAtMs: new Date(2026, 11, 28, 23, 59, 59, 999).getTime() });
    const tEarly = makeTask({ id: "early", startAtMs: start04, durationMin: 60 });
    const tA = makeTask({ id: "a", startAtMs: start09, durationMin: 60 });
    const tB = makeTask({ id: "b", startAtMs: start0930, durationMin: 60 });
    const tC = makeTask({ id: "c", startAtMs: start11, durationMin: 45 });

    const { allDay, timed } = splitDayTasks([tC, tAllDay, tB, tA, tEarly]);
    expect(allDay.map((t) => t.id)).toEqual(["all"]);
    expect(timed.map((t) => t.id)).toEqual(["early", "a", "b", "c"]);

    const byDate = new Map<string, TaskView[]>([["2026-12-28", [tAllDay, tEarly, tA, tB, tC]]]);
    expect(resolveTimelineStartHour(byDate, ["2026-12-28"])).toBe(4);

    const laid = computeOverlapLayout([tA, tB, tC], 6, 52);
    const byId = new Map(laid.map((b) => [b.task.id, b]));
    expect(byId.get("a")?.colCount).toBe(2);
    expect(byId.get("b")?.colCount).toBe(2);
    expect(byId.get("a")?.colIndex).not.toBe(byId.get("b")?.colIndex);
    expect(byId.get("c")?.colCount).toBe(1);
    expect(byId.get("c")?.colIndex).toBe(0);
    expect(formatTimeRange(start09, 90)).toBe("09:00 – 10:30");
    expect(formatDurationLabel(45)).toBe("45 分钟");
    expect(formatDurationLabel(90)).toBe("1.5 小时");
    expect(formatDurationLabel(120)).toBe("2 小时");
    expect(formatDurationLabel(50)).toBe("50 分钟");

    // Back-to-back 15m blocks pack side-by-side so visual minimum height never paints one over the other.
    const t15a = makeTask({ id: "m1", startAtMs: new Date(2026, 11, 28, 9, 0, 0, 0).getTime(), durationMin: 15 });
    const t15b = makeTask({ id: "m2", startAtMs: new Date(2026, 11, 28, 9, 15, 0, 0).getTime(), durationMin: 15 });
    const laid15 = computeOverlapLayout([t15a, t15b], 6, 52);
    expect(laid15.map((b) => b.colCount)).toEqual([2, 2]);
    expect(laid15[0].colIndex).not.toBe(laid15[1].colIndex);
  });
});
