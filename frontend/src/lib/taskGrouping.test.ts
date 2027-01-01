import { describe, expect, it } from "bun:test";
import type { TaskView } from "../generated/mygo";
import { formatCompletedTimestamp, groupTasksForView } from "./taskGrouping";

function makeTask(overrides: Partial<TaskView> & { id: string; title: string }): TaskView {
  return {
    notes: "",
    status: "todo",
    priority: 0,
    dueAllDay: true,
    sortOrder: 0,
    createdAtMs: 1000,
    updatedAtMs: 1000,
    updatedByDevice: "test-dev",
    serverSeq: 0,
    tagIds: [],
    subtaskCount: 0,
    subtaskDoneCount: 0,
    ...overrides,
  };
}

function endOfDay(year: number, month: number, day: number): number {
  return new Date(year, month - 1, day, 23, 59, 59, 999).getTime();
}

describe("taskGrouping", () => {
  it("groups Today into overdue and today (priority DESC within each) and isolates completed tasks at the end", () => {
    const tasks: TaskView[] = [
      makeTask({ id: "t-old-done", title: "上周已完成", status: "done", priority: 3, dueAtMs: endOfDay(2026, 6, 10) }),
      makeTask({ id: "t-today-low", title: "今天低优", priority: 1, dueAtMs: endOfDay(2026, 6, 15) }),
      makeTask({ id: "t-over-low", title: "昨天低优", priority: 1, dueAtMs: endOfDay(2026, 6, 14) }),
      makeTask({ id: "t-over-high", title: "前天高优", priority: 3, dueAtMs: endOfDay(2026, 6, 13) }),
      makeTask({ id: "t-today-high", title: "今天高优", priority: 3, dueAtMs: endOfDay(2026, 6, 15) }),
      makeTask({ id: "t-wont", title: "不做了归档", status: "wont_do", priority: 2, dueAtMs: endOfDay(2026, 6, 14) }),
    ];

    const groups = groupTasksForView("today", tasks, "2026-06-15");
    expect(groups.map((g) => g.kind)).toEqual(["overdue", "day", "completed"]);
    expect(groups[0].label).toBe("已过期");
    expect(groups[0].tasks.map((t) => t.id)).toEqual(["t-over-high", "t-over-low"]);
    expect(groups[1].label).toBe("今天");
    expect(groups[1].tasks.map((t) => t.id)).toEqual(["t-today-high", "t-today-low"]);
    expect(groups[2].label).toBe("已完成");
    expect(groups[2].tasks.map((t) => t.id)).toEqual(["t-old-done", "t-wont"]);
  });

  it("groups Next 7 Days chronologically so future high-priority tasks do not jump ahead of today", () => {
    const tasks: TaskView[] = [
      makeTask({ id: "t-day4-high", title: "4天后高优", priority: 3, dueAtMs: endOfDay(2026, 6, 19) }),
      makeTask({ id: "t-today-low", title: "今天低优", priority: 1, dueAtMs: endOfDay(2026, 6, 15) }),
      makeTask({ id: "t-tomorrow", title: "明天任务", priority: 2, dueAtMs: endOfDay(2026, 6, 16) }),
      makeTask({ id: "t-overdue", title: "已过期任务", priority: 0, dueAtMs: endOfDay(2026, 6, 14) }),
      makeTask({ id: "t-done-hist", title: "历史已完成", status: "done", priority: 3, dueAtMs: endOfDay(2026, 6, 12) }),
    ];

    const groups = groupTasksForView("next7", tasks, "2026-06-15");
    expect(groups.map((g) => g.key)).toEqual(["overdue", "2026-06-15", "2026-06-16", "2026-06-19", "completed"]);
    expect(groups[1].label).toBe("今天");
    expect(groups[2].label).toBe("明天");
    expect(groups[3].label).toContain("6月19日");
    expect(groups[4].tasks.map((t) => t.id)).toEqual(["t-done-hist"]);
  });

  it("formats completed and wont_do timestamps with fallback to updatedAtMs and returns null for todo", () => {
    const now = new Date(2026, 5, 15, 16, 0, 0, 0);
    const todayDone = new Date(2026, 5, 15, 14, 30, 0, 0).getTime();
    const yesterdayArchive = new Date(2026, 5, 14, 9, 5, 0, 0).getTime();
    const earlierDone = new Date(2026, 2, 12, 18, 20, 0, 0).getTime();

    expect(formatCompletedTimestamp(todayDone, todayDone, "todo", now)).toBeNull();
    expect(formatCompletedTimestamp(todayDone, todayDone, "done", now)).toBe("完成于 今天 14:30");
    expect(formatCompletedTimestamp(undefined, yesterdayArchive, "wont_do", now)).toBe("归档于 昨天 09:05");
    expect(formatCompletedTimestamp(earlierDone, earlierDone, "done", now)).toBe("完成于 3月12日 18:20");
  });
});
