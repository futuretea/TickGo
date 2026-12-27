import { describe, expect, test } from "bun:test";
import type { TaskView } from "../generated/mygo";
import {
  bucketTasksByDate,
  buildMonthCells,
  buildReschedulePatch,
  buildWeekCells,
  parseDateKey,
  shiftDateKey,
  shiftMonthAnchor,
  toDateKey,
} from "./calendar";

function makeTask(overrides: Partial<TaskView> = {}): TaskView {
  return {
    id: "t-1",
    title: "示例任务",
    status: "todo",
    priority: 0,
    dueAllDay: true,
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

function localEndMs(y: number, m: number, d: number): number {
  return new Date(y, m - 1, d, 23, 59, 59, 999).getTime();
}

describe("calendar date utilities", () => {
  test("toDateKey and parseDateKey round-trip local calendar dates and reject invalid keys", () => {
    const d = new Date(2026, 11, 27, 23, 59, 59, 999);
    expect(toDateKey(d)).toBe("2026-12-27");

    const parsed = parseDateKey("2026-12-27");
    expect(parsed).not.toBeNull();
    expect(parsed!.getFullYear()).toBe(2026);
    expect(parsed!.getMonth()).toBe(11);
    expect(parsed!.getDate()).toBe(27);
    expect(parsed!.getHours()).toBe(12);

    expect(parseDateKey("")).toBeNull();
    expect(parseDateKey("2026-02-30")).toBeNull();
    expect(parseDateKey("not-a-date")).toBeNull();
  });

  test("buildMonthCells aligns weeks Monday-first across year and leap-year boundaries", () => {
    // Dec 2026 starts Tuesday -> leading Mon 2026-11-30, ends Thu 2026-12-31 -> trailing Sun 2027-01-03 (5 weeks = 35 cells)
    const dec2026 = buildMonthCells("2026-12-27", "2026-12-27");
    expect(dec2026.length).toBe(35);
    expect(dec2026[0]).toEqual({
      dateKey: "2026-11-30",
      dayNumber: 30,
      inCurrentMonth: false,
      isToday: false,
      isWeekend: false,
    });
    expect(dec2026[dec2026.length - 1]).toEqual({
      dateKey: "2027-01-03",
      dayNumber: 3,
      inCurrentMonth: false,
      isToday: false,
      isWeekend: true,
    });
    const todayCell = dec2026.find((c) => c.dateKey === "2026-12-27");
    expect(todayCell).toEqual({
      dateKey: "2026-12-27",
      dayNumber: 27,
      inCurrentMonth: true,
      isToday: true,
      isWeekend: true,
    });

    // Feb 2024 is a leap year (29 days); Aug 2026 starts Saturday -> needs 6 weeks (42 cells)
    const feb2024 = buildMonthCells("2024-02-10", "2026-12-27");
    expect(feb2024.some((c) => c.dateKey === "2024-02-29" && c.inCurrentMonth)).toBe(true);
    const feb2026 = buildMonthCells("2026-02-10", "2026-12-27");
    expect(feb2026.some((c) => c.dateKey === "2026-02-29")).toBe(false);
    const aug2026 = buildMonthCells("2026-08-01", "2026-12-27");
    expect(aug2026.length).toBe(42);
  });

  test("buildWeekCells generates Monday-to-Sunday 7-day range including Sunday anchor and year crossings", () => {
    // 2026-12-27 is Sunday -> Mon 2026-12-21 .. Sun 2026-12-27
    const week = buildWeekCells("2026-12-27", "2026-12-27");
    expect(week.map((c) => c.dateKey)).toEqual([
      "2026-12-21",
      "2026-12-22",
      "2026-12-23",
      "2026-12-24",
      "2026-12-25",
      "2026-12-26",
      "2026-12-27",
    ]);
    expect(week[5].isWeekend).toBe(true);
    expect(week[6].isToday).toBe(true);

    // Cross-year week containing 2026-12-31 (Thu) -> Mon 2026-12-28 .. Sun 2027-01-03
    const crossYear = buildWeekCells("2026-12-31", "2026-12-27");
    expect(crossYear[0].dateKey).toBe("2026-12-28");
    expect(crossYear[6].dateKey).toBe("2027-01-03");
  });

  test("shiftMonthAnchor and shiftDateKey handle month/year rollovers and snap back to today in current month", () => {
    expect(shiftMonthAnchor("2026-12-27", 1, "2026-12-27")).toBe("2027-01-01");
    expect(shiftMonthAnchor("2027-01-15", -1, "2026-12-27")).toBe("2026-12-27");
    expect(shiftMonthAnchor("2026-01-31", 1, "2026-12-27")).toBe("2026-02-01");
    expect(shiftDateKey("2026-12-31", 1)).toBe("2027-01-01");
    expect(shiftDateKey("2027-01-01", -1)).toBe("2026-12-31");
  });

  test("bucketTasksByDate places overdue active tasks in both byDate and overdue, excludes completed from overdue/unscheduled, and sorts deterministically", () => {
    const overdueTodo = makeTask({
      id: "overdue-todo",
      title: "过期未完成",
      priority: 2,
      dueAtMs: localEndMs(2026, 12, 25),
    });
    const pastDone = makeTask({
      id: "past-done",
      title: "过去已完成",
      status: "done",
      priority: 3,
      dueAtMs: localEndMs(2026, 12, 25),
    });
    const todayLow = makeTask({
      id: "today-low",
      title: "今天低优",
      priority: 1,
      dueAtMs: localEndMs(2026, 12, 27),
      createdAtMs: 2000,
    });
    const todayHigh = makeTask({
      id: "today-high",
      title: "今天高优",
      priority: 3,
      dueAtMs: localEndMs(2026, 12, 27),
      createdAtMs: 1000,
    });
    const todayDone = makeTask({
      id: "today-done",
      title: "今天已完成",
      status: "done",
      priority: 3,
      dueAtMs: localEndMs(2026, 12, 27),
    });
    const unscheduledTodo = makeTask({ id: "unsched-todo", title: "待排期任务", priority: 2 });
    const unscheduledDone = makeTask({ id: "unsched-done", title: "已完成无日期", status: "done" });

    const res = bucketTasksByDate(
      [overdueTodo, pastDone, todayLow, todayHigh, todayDone, unscheduledTodo, unscheduledDone],
      "2026-12-27"
    );

    // Overdue unfinished task is visible BOTH on its original past date AND in overdue list
    expect(res.byDate.get("2026-12-25")?.map((t) => t.id)).toEqual(["overdue-todo", "past-done"]);
    expect(res.overdue.map((t) => t.id)).toEqual(["overdue-todo"]);

    // Today's bucket sorts incomplete high -> incomplete low -> done
    expect(res.byDate.get("2026-12-27")?.map((t) => t.id)).toEqual([
      "today-high",
      "today-low",
      "today-done",
    ]);

    // Unscheduled includes only active tasks without dueAtMs
    expect(res.unscheduled.map((t) => t.id)).toEqual(["unsched-todo"]);
  });

  test("buildReschedulePatch preserves all-day vs timed semantics and rejects invalid target dates", () => {
    expect(buildReschedulePatch({ dueAllDay: true }, "bad-date")).toBeNull();
    expect(buildReschedulePatch({ dueAllDay: true }, "2026-02-31")).toBeNull();

    // All-day and unscheduled tasks become all-day at target 23:59:59.999
    const allDayPatch = buildReschedulePatch({ dueAtMs: localEndMs(2026, 12, 27), dueAllDay: true }, "2026-12-30");
    expect(allDayPatch).toEqual({ dueAtMs: localEndMs(2026, 12, 30), dueAllDay: true });

    const fromUnsched = buildReschedulePatch({ dueAtMs: undefined, dueAllDay: false }, "2027-01-02");
    expect(fromUnsched).toEqual({ dueAtMs: localEndMs(2027, 1, 2), dueAllDay: true });

    // Timed task (dueAllDay === false with dueAtMs) keeps original local HH:mm:ss.SSS
    const origTimed = new Date(2026, 11, 27, 14, 30, 15, 250).getTime();
    const timedPatch = buildReschedulePatch({ dueAtMs: origTimed, dueAllDay: false }, "2027-01-05");
    expect(timedPatch).not.toBeNull();
    expect(timedPatch!.dueAllDay).toBe(false);
    const moved = new Date(timedPatch!.dueAtMs!);
    expect(moved.getFullYear()).toBe(2027);
    expect(moved.getMonth()).toBe(0);
    expect(moved.getDate()).toBe(5);
    expect(moved.getHours()).toBe(14);
    expect(moved.getMinutes()).toBe(30);
    expect(moved.getSeconds()).toBe(15);
    expect(moved.getMilliseconds()).toBe(250);
  });
});
