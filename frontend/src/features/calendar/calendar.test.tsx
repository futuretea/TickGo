import { describe, expect, mock, test } from "bun:test";
import { fireEvent, render, waitFor } from "@testing-library/react";
import type { List, TaskUpdateInput, TaskView } from "../../generated/mygo";
import { CalendarView } from "./CalendarView";
import { buildReschedulePatch, parseDateKey, toDateKey } from "./calendarModel";

const workList: List = {
  id: "list-work",
  name: "工作",
  color: "#1f5fe0",
  sortOrder: 1,
  archived: false,
  updatedAtMs: 1,
  updatedByDevice: "dev-1",
  serverSeq: 0,
};

function makeTask(overrides: Partial<TaskView> = {}): TaskView {
  return {
    id: "t-1",
    title: "示例任务",
    status: "todo",
    priority: 2,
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

function makeDropEvent(taskId: string) {
  return {
    dataTransfer: {
      getData: (type: string) => (type === "text/plain" ? taskId : ""),
    },
  };
}

describe("CalendarView interactions, rescheduling, quick-add, and fault invariants", () => {
  test("navigates month/week scales, respects 回到今天 accessible name, and avoids nested interactive controls", () => {
    const todayTask = makeTask({ id: "t-today", title: "年度总结", dueAtMs: localEndMs(2026, 12, 27) });
    const view = render(
      <CalendarView
        tasks={[todayTask]}
        lists={[workList]}
        selectedTaskId={null}
        includeCompleted={false}
        syncStatus={null}
        initialDateKey="2026-12-27"
        onSelectTask={() => {}}
        onToggleComplete={async () => {}}
        onToggleIncludeCompleted={() => {}}
        onRescheduleTask={async () => true}
        onQuickAddToDate={async () => true}
        onOpenMobileDrawer={() => {}}
        onOpenSync={() => {}}
      />
    );

    expect(view.getByRole("heading", { level: 1 }).textContent).toBe("2026 年 12 月");
    expect(view.getByRole("button", { name: "回到今天" })).toBeTruthy();
    expect(view.container.querySelectorAll('[role="button"] button, button button').length).toBe(0);

    fireEvent.click(view.getByRole("button", { name: "下一月" }));
    expect(view.getByRole("heading", { level: 1 }).textContent).toBe("2027 年 1 月");

    fireEvent.click(view.getByRole("button", { name: "回到今天" }));
    expect(view.getByRole("heading", { level: 1 }).textContent).toBe("2026 年 12 月");

    fireEvent.click(view.getByRole("button", { name: "周" }));
    expect(view.getByRole("heading", { level: 1 }).textContent).toBe("2026 年 12 月 21 日 - 27 日");

    fireEvent.click(view.getByRole("button", { name: "下一周" }));
    expect(view.getByRole("heading", { level: 1 }).textContent).toContain("2027 年 1 月 3 日");
  });

  test("reschedules via drag-drop and drawer keyboard button, ignores invalid/same-day drops, and clears due only in unscheduled zone", () => {
    const timedMs = new Date(2026, 11, 27, 9, 15, 0, 0).getTime();
    const timedTask = makeTask({ id: "t-timed", title: "早会复盘", dueAtMs: timedMs, dueAllDay: false });
    const overdueTask = makeTask({ id: "t-over", title: "补交报销", dueAtMs: localEndMs(2026, 12, 24) });
    const unschedTask = makeTask({ id: "t-unsched", title: "阅读设计文档" });

    const onReschedule = mock(async (_id: string, _patch: TaskUpdateInput) => true);

    const view = render(
      <CalendarView
        tasks={[timedTask, overdueTask, unschedTask]}
        lists={[workList]}
        selectedTaskId={null}
        includeCompleted={false}
        syncStatus={null}
        initialDateKey="2026-12-27"
        onSelectTask={() => {}}
        onToggleComplete={async () => {}}
        onToggleIncludeCompleted={() => {}}
        onRescheduleTask={onReschedule}
        onQuickAddToDate={async () => true}
        onOpenMobileDrawer={() => {}}
        onOpenSync={() => {}}
      />
    );

    // Drawer badge counts both overdue (1) + unscheduled (1) = 2 and clarifies overdue presence
    const drawerBtn = view.getByRole("button", { name: "待排期与已过期 (2)" });
    fireEvent.click(drawerBtn);

    // Keyboard/touch accessible button schedules unscheduled task onto selectedDateKey (2026-12-27)
    fireEvent.click(view.getByRole("button", { name: /将「阅读设计文档」排期到/ }));
    expect(onReschedule).toHaveBeenCalledWith("t-unsched", {
      dueAtMs: localEndMs(2026, 12, 27),
      dueAllDay: true,
    });

    // Drag timed task onto 2026-12-30 preserves 09:15 local time and dueAllDay: false
    const targetCell = view.container.querySelector('[data-date-key="2026-12-30"]')!;
    fireEvent.drop(targetCell, makeDropEvent("t-timed"));
    expect(onReschedule).toHaveBeenCalledWith("t-timed", {
      dueAtMs: new Date(2026, 11, 30, 9, 15, 0, 0).getTime(),
      dueAllDay: false,
    });

    // Same-day drop and unknown taskId drop are no-ops
    const callCountBeforeNoops = onReschedule.mock.calls.length;
    const sameDayCell = view.container.querySelector('[data-date-key="2026-12-27"]')!;
    fireEvent.drop(sameDayCell, makeDropEvent("t-timed"));
    fireEvent.drop(targetCell, makeDropEvent("non-existent-id"));
    expect(onReschedule.mock.calls.length).toBe(callCountBeforeNoops);

    // Dropping a scheduled task onto the "待排期任务" section clears its due date,
    // while dropping onto "已过期任务" section or dropping an already-unscheduled task does nothing
    const overdueSection = view.getByLabelText("已过期任务");
    fireEvent.drop(overdueSection, makeDropEvent("t-timed"));
    expect(onReschedule.mock.calls.length).toBe(callCountBeforeNoops);

    const unschedSection = view.getByLabelText("待排期任务");
    fireEvent.drop(unschedSection, makeDropEvent("t-unsched"));
    expect(onReschedule.mock.calls.length).toBe(callCountBeforeNoops);

    fireEvent.drop(unschedSection, makeDropEvent("t-timed"));
    expect(onReschedule).toHaveBeenCalledWith("t-timed", { clearDue: true });
    expect(onReschedule.mock.calls.length).toBe(callCountBeforeNoops + 1);
  });

  test("selected-date quick-add inherits date & list filter, preserves draft on failed write, and blocks double submit", async () => {
    let resolveSubmit!: (ok: boolean) => void;
    const onQuickAdd = mock(
      (_raw: string, _dueAtMs: number, _listId?: string) =>
        new Promise<boolean>((resolve) => {
          resolveSubmit = resolve;
        })
    );

    const view = render(
      <CalendarView
        tasks={[]}
        lists={[workList]}
        selectedTaskId={null}
        includeCompleted={false}
        syncStatus={null}
        initialDateKey="2026-12-27"
        onSelectTask={() => {}}
        onToggleComplete={async () => {}}
        onToggleIncludeCompleted={() => {}}
        onRescheduleTask={async () => true}
        onQuickAddToDate={onQuickAdd}
        onOpenMobileDrawer={() => {}}
        onOpenSync={() => {}}
      />
    );

    // Filter to work list and pick 2026-12-29
    fireEvent.change(view.getByLabelText("按清单筛选日历"), { target: { value: "list-work" } });
    fireEvent.click(view.getByRole("button", { name: "选择 2026-12-29" }));

    const input = view.getByLabelText(/添加任务到12 月 29 日/) as HTMLInputElement;
    fireEvent.change(input, { target: { value: "评审方案 !高 #架构" } });
    expect(view.getByText("高优先级")).toBeTruthy();
    expect(view.getByText("#架构")).toBeTruthy();

    // Submit twice while in-flight -> second submit ignored (I2)
    fireEvent.submit(input.closest("form")!);
    fireEvent.submit(input.closest("form")!);
    expect(onQuickAdd).toHaveBeenCalledTimes(1);
    expect(onQuickAdd).toHaveBeenCalledWith("评审方案 !高 #架构", localEndMs(2026, 12, 29), "list-work");

    // Failed write preserves draft (I2)
    resolveSubmit(false);
    await waitFor(() => {
      expect(input.value).toBe("评审方案 !高 #架构");
      expect((view.getByRole("button", { name: "添加" }) as HTMLButtonElement).disabled).toBe(false);
    });

    // Retry succeeds and clears draft
    fireEvent.submit(input.closest("form")!);
    resolveSubmit(true);
    await waitFor(() => expect(input.value).toBe(""));
  });

  test("filters by list with stale-list reconciliation, opens detail on click, and handles failed reschedule without throwing", async () => {
    const workTask = makeTask({ id: "t-work", listId: "list-work", title: "工作任务", dueAtMs: localEndMs(2026, 12, 27) });
    const inboxTask = makeTask({ id: "t-inbox", title: "收集箱任务", dueAtMs: localEndMs(2026, 12, 27) });
    const onSelectTask = mock(() => {});
    const onRescheduleFail = mock(async () => false);

    const view = render(
      <CalendarView
        tasks={[workTask, inboxTask]}
        lists={[workList]}
        selectedTaskId={null}
        includeCompleted={false}
        syncStatus={null}
        initialDateKey="2026-12-27"
        onSelectTask={onSelectTask}
        onToggleComplete={async () => {}}
        onToggleIncludeCompleted={() => {}}
        onRescheduleTask={onRescheduleFail}
        onQuickAddToDate={async () => true}
        onOpenMobileDrawer={() => {}}
        onOpenSync={() => {}}
      />
    );

    const filter = view.getByLabelText("按清单筛选日历") as HTMLSelectElement;
    fireEvent.change(filter, { target: { value: "list-work" } });
    expect(view.queryAllByText("工作任务").length > 0).toBe(true);
    expect(view.queryByText("收集箱任务")).toBeNull();

    fireEvent.click(view.getAllByRole("button", { name: "工作任务" })[0]);
    expect(onSelectTask).toHaveBeenCalledWith("t-work");

    // Deleting list reconciles filter back to "all"
    view.rerender(
      <CalendarView
        tasks={[{ ...workTask, listId: undefined }, inboxTask]}
        lists={[]}
        selectedTaskId={null}
        includeCompleted={false}
        syncStatus={null}
        initialDateKey="2026-12-27"
        onSelectTask={onSelectTask}
        onToggleComplete={async () => {}}
        onToggleIncludeCompleted={() => {}}
        onRescheduleTask={onRescheduleFail}
        onQuickAddToDate={async () => true}
        onOpenMobileDrawer={() => {}}
        onOpenSync={() => {}}
      />
    );
    expect((view.getByLabelText("按清单筛选日历") as HTMLSelectElement).value).toBe("all");
    expect(view.queryAllByText("收集箱任务").length > 0).toBe(true);

    // Failed reschedule returns false cleanly without crashing (I1)
    const targetCell = view.container.querySelector('[data-date-key="2026-12-28"]')!;
    fireEvent.drop(targetCell, makeDropEvent("t-inbox"));
    await waitFor(() => expect(onRescheduleFail).toHaveBeenCalledTimes(1));
  });

  test("expands +N overflow day agenda with dismiss button and supports WeekGrid drag-drop rescheduling", () => {
    const fourTasks = [1, 2, 3, 4].map((n) =>
      makeTask({ id: `t-${n}`, title: `当日任务 ${n}`, priority: (4 - n) as 0 | 1 | 2 | 3, dueAtMs: localEndMs(2026, 12, 27) })
    );
    const onReschedule = mock(async (_id: string, _patch: TaskUpdateInput) => true);

    const view = render(
      <CalendarView
        tasks={fourTasks}
        lists={[workList]}
        selectedTaskId={null}
        includeCompleted={false}
        syncStatus={null}
        initialDateKey="2026-12-27"
        onSelectTask={() => {}}
        onToggleComplete={async () => {}}
        onToggleIncludeCompleted={() => {}}
        onRescheduleTask={onReschedule}
        onQuickAddToDate={async () => true}
        onOpenMobileDrawer={() => {}}
        onOpenSync={() => {}}
      />
    );

    fireEvent.click(view.getByRole("button", { name: "+1 更多" }));
    expect(view.getByRole("button", { name: "收起当天任务列表" })).toBeTruthy();
    fireEvent.click(view.getByRole("button", { name: "收起当天任务列表" }));
    expect(view.queryByRole("button", { name: "收起当天任务列表" })).toBeNull();

    // Switch to WeekGrid and drag t-1 from 2026-12-27 to 2026-12-23
    fireEvent.click(view.getByRole("button", { name: "周" }));
    const weekTarget = view.container.querySelector('[data-date-key="2026-12-23"]')!;
    fireEvent.drop(weekTarget, makeDropEvent("t-1"));
    expect(onReschedule).toHaveBeenCalledWith("t-1", { dueAtMs: localEndMs(2026, 12, 23), dueAllDay: true });
  });

  test("clicking empty desktop cell/column selects date without nested buttons, renders wont_do & aria-current, and preserves selected-day contrast", () => {
    const selectedTask = makeTask({ id: "t-sel", title: "已选中任务", dueAtMs: localEndMs(2026, 12, 27) });
    const wontDoTask = makeTask({ id: "t-wont", title: "搁置任务", status: "wont_do", dueAtMs: localEndMs(2026, 12, 24) });
    const unschedTask = makeTask({ id: "t-unsched", title: "待排期条目" });
    const onSelectTask = mock(() => {});

    const view = render(
      <CalendarView
        tasks={[selectedTask, wontDoTask, unschedTask]}
        lists={[workList]}
        selectedTaskId="t-sel"
        includeCompleted={true}
        syncStatus={null}
        initialDateKey="2026-12-27"
        onSelectTask={onSelectTask}
        onToggleComplete={async () => {}}
        onToggleIncludeCompleted={() => {}}
        onRescheduleTask={async () => true}
        onQuickAddToDate={async () => true}
        onOpenMobileDrawer={() => {}}
        onOpenSync={() => {}}
      />
    );

    // Zero nested interactive buttons inside role="button" or button
    expect(view.container.querySelectorAll('[role="button"] button, button button').length).toBe(0);

    // Clicking empty cell body of 2026-12-29 selects 2026-12-29
    const emptyMonthCell = view.container.querySelector('[data-date-key="2026-12-29"]')!;
    fireEvent.click(emptyMonthCell);
    expect(view.getByLabelText(/添加任务到12 月 29 日/)).toBeTruthy();

    // Clicking inner task button selects task without changing date
    const taskBtn = view.getAllByRole("button", { name: "已选中任务" })[0];
    expect(taskBtn.getAttribute("aria-current")).toBe("true");
    fireEvent.click(taskBtn);
    expect(onSelectTask).toHaveBeenCalledWith("t-sel");
    expect(view.getByLabelText(/添加任务到12 月 29 日/)).toBeTruthy();

    // UnscheduledDrawer excludes wont_do from overdue count (only 1 unscheduled task) and displays target date
    fireEvent.click(view.getByRole("button", { name: "待排期 (1)" }));
    expect(view.getByText(/点击「排入此日」排期至/)).toBeTruthy();
    expect(view.getByRole("button", { name: /将「待排期条目」排期到12 月 29 日/ })).toBeTruthy();
    expect(view.queryByLabelText("已过期任务")).toBeNull();

    // Switch to WeekGrid -> click empty body of 2026-12-28 column selects 2026-12-28
    fireEvent.click(view.getByRole("button", { name: "周" }));
    const weekCol = view.container.querySelector('[data-date-key="2026-12-28"]')!;
    fireEvent.click(weekCol);
    expect(view.getByLabelText(/添加任务到12 月 28 日/)).toBeTruthy();

    // CompactWeekStrip selected day uses crisp text-white (no text-white/85 or text-white/90 contrast regressions)
    const selectedStripBtn = view.getByRole("button", { name: /^选择 2026-12-28，/ });
    expect(selectedStripBtn.innerHTML).not.toContain("text-white/85");
    expect(selectedStripBtn.innerHTML).not.toContain("text-white/90");

    // Navigate to week containing 2026-12-24 and verify wont_do badge renders without overdue warning
    fireEvent.click(view.getByRole("button", { name: "上一周" }));
    fireEvent.click(view.getByRole("button", { name: "选择 2026-12-24" }));
    expect(view.getAllByText("不做了").length > 0).toBe(true);
    expect(view.queryByText("已过期")).toBeNull();
  });

  test("week timeline renders time blocks, supports drag-drop onto time slots, all-day demotion, and slot-targeted quick-add", async () => {
    const start09 = new Date(2026, 11, 27, 9, 0, 0, 0).getTime();
    const timedBlock = makeTask({
      id: "t-block",
      title: "架构评审",
      startAtMs: start09,
      durationMin: 90,
      dueAtMs: start09 + 90 * 60_000,
      dueAllDay: false,
    });
    const unsched = makeTask({ id: "t-unsched", title: "写集成测试" });

    const onReschedule = mock(async (_id: string, _patch: TaskUpdateInput) => true);
    const onQuickAdd = mock(async (_raw: string, _due: number, _list?: string, _tb?: { startAtMs: number; durationMin: number }) => true);

    const view = render(
      <CalendarView
        tasks={[timedBlock, unsched]}
        lists={[workList]}
        selectedTaskId={null}
        includeCompleted={false}
        syncStatus={null}
        initialDateKey="2026-12-27"
        onSelectTask={() => {}}
        onToggleComplete={async () => {}}
        onToggleIncludeCompleted={() => {}}
        onRescheduleTask={onReschedule}
        onQuickAddToDate={onQuickAdd}
        onOpenMobileDrawer={() => {}}
        onOpenSync={() => {}}
      />
    );

    // Switch to Week timeline view.
    fireEvent.click(view.getByRole("button", { name: "周" }));
    expect(view.container.querySelector('[data-time-block-id="t-block"]')).toBeTruthy();
    expect(view.getAllByText("09:00 – 10:30").length > 0).toBe(true);
    // Zero nested interactive controls inside timeline blocks or slots.
    expect(view.container.querySelectorAll('[role="button"] button, button button').length).toBe(0);

    // Drag unscheduled task onto 2026-12-23 14:00 slot -> schedules 60m time block.
    const slot23_14 = view.container.querySelector('[data-slot-date="2026-12-23"][data-slot-hour="14"]')!;
    fireEvent.drop(slot23_14, makeDropEvent("t-unsched"));
    const want14Start = new Date(2026, 11, 23, 14, 0, 0, 0).getTime();
    expect(onReschedule).toHaveBeenCalledWith("t-unsched", {
      startAtMs: want14Start,
      durationMin: 60,
      dueAtMs: want14Start + 60 * 60_000,
      dueAllDay: false,
    });

    // Drag existing 90m time block onto 2026-12-24 11:00 slot -> preserves 90m duration.
    const slot24_11 = view.container.querySelector('[data-slot-date="2026-12-24"][data-slot-hour="11"]')!;
    fireEvent.drop(slot24_11, makeDropEvent("t-block"));
    const want11Start = new Date(2026, 11, 24, 11, 0, 0, 0).getTime();
    expect(onReschedule).toHaveBeenCalledWith("t-block", {
      startAtMs: want11Start,
      durationMin: 90,
      dueAtMs: want11Start + 90 * 60_000,
      dueAllDay: false,
    });

    // Dropping a time-blocked task onto the All-Day header demotes it to all-day (clearTimeBlock: true).
    const allDay25 = view.container.querySelector('[data-date-key="2026-12-25"]')!;
    fireEvent.drop(allDay25, makeDropEvent("t-block"));
    expect(onReschedule).toHaveBeenCalledWith("t-block", {
      dueAtMs: localEndMs(2026, 12, 25),
      dueAllDay: true,
      clearTimeBlock: true,
    });

    // Clicking a time slot targets the top quick-add bar to that slot and sets aria-pressed.
    const slotBtn = view.getByRole("button", { name: "选择 2026-12-23 14:00 时段" });
    expect(slotBtn.getAttribute("aria-pressed")).toBe("false");
    fireEvent.click(slotBtn);
    expect(slotBtn.getAttribute("aria-pressed")).toBe("true");
    const input = view.getByLabelText(/添加任务到.*14:00/) as HTMLInputElement;
    fireEvent.change(input, { target: { value: "写架构文档" } });
    fireEvent.submit(input.closest("form")!);
    await waitFor(() => {
      expect(onQuickAdd).toHaveBeenCalledWith(
        "写架构文档",
        want14Start + 60 * 60_000,
        undefined,
        { startAtMs: want14Start, durationMin: 60 }
      );
    });

    // Starting a drag applies pointer-events-none to TimeBlockCard so drops can land on occupied slots.
    const blockEl = view.container.querySelector('[data-time-block-id="t-block"]')!;
    expect(blockEl.className).not.toContain("pointer-events-none");
    fireEvent.dragStart(blockEl, { dataTransfer: { setData: () => {}, effectAllowed: "move" } });
    expect(blockEl.className).toContain("pointer-events-none");
    fireEvent.dragEnd(blockEl);
    expect(blockEl.className).not.toContain("pointer-events-none");
  });

  test("overlapping multi-column time blocks switch to compact readable layout without nested buttons", () => {
    const t0 = new Date(2026, 11, 27, 10, 0, 0, 0).getTime();
    const t1 = new Date(2026, 11, 27, 10, 15, 0, 0).getTime();
    const longTask = makeTask({
      id: "t-ov-1",
      title: "深度编码评审",
      listId: workList.id,
      startAtMs: t0,
      durationMin: 90,
      dueAtMs: t0 + 90 * 60_000,
      dueAllDay: false,
    });
    const shortA = makeTask({
      id: "t-ov-2",
      title: "15分钟站会",
      startAtMs: t0,
      durationMin: 15,
      dueAtMs: t0 + 15 * 60_000,
      dueAllDay: false,
    });
    const shortB = makeTask({
      id: "t-ov-3",
      title: "15分钟快审",
      startAtMs: t1,
      durationMin: 15,
      dueAtMs: t1 + 15 * 60_000,
      dueAllDay: false,
    });

    const view = render(
      <CalendarView
        tasks={[longTask, shortA, shortB]}
        lists={[workList]}
        selectedTaskId={null}
        includeCompleted={false}
        syncStatus={null}
        initialDateKey="2026-12-27"
        onSelectTask={() => {}}
        onToggleComplete={async () => {}}
        onToggleIncludeCompleted={() => {}}
        onRescheduleTask={async () => true}
        onQuickAddToDate={async () => true}
        onOpenMobileDrawer={() => {}}
        onOpenSync={() => {}}
      />
    );

    fireEvent.click(view.getByRole("button", { name: "周" }));
    // All 3 overlapping cards render readable titles and expose full time+title tooltips.
    const card1 = view.container.querySelector('[data-time-block-id="t-ov-1"]')!;
    const card2 = view.container.querySelector('[data-time-block-id="t-ov-2"]')!;
    const card3 = view.container.querySelector('[data-time-block-id="t-ov-3"]')!;
    expect(card1.textContent).toContain("深度编码评审");
    expect(card2.textContent).toContain("15分钟站会");
    expect(card3.textContent).toContain("15分钟快审");
    expect(card1.querySelector('button[title*="10:00 – 11:30 深度编码评审"]')).toBeTruthy();
    expect(view.container.querySelectorAll('[role="button"] button, button button').length).toBe(0);
  });

  test("MonthGrid displays time-block start time on month chips and full range in day agenda rows", () => {
    const startMs = new Date(2026, 11, 27, 9, 30, 0, 0).getTime();
    const tbTask = makeTask({
      id: "t-month-tb",
      title: "月历时间块",
      listId: workList.id,
      startAtMs: startMs,
      durationMin: 60,
      dueAtMs: startMs + 60 * 60_000,
      dueAllDay: false,
    });

    const view = render(
      <CalendarView
        tasks={[tbTask]}
        lists={[workList]}
        selectedTaskId={null}
        includeCompleted={false}
        syncStatus={null}
        initialDateKey="2026-12-27"
        onSelectTask={() => {}}
        onToggleComplete={async () => {}}
        onToggleIncludeCompleted={() => {}}
        onRescheduleTask={async () => true}
        onQuickAddToDate={async () => true}
        onOpenMobileDrawer={() => {}}
        onOpenSync={() => {}}
      />
    );

    // Desktop month chip shows start clock and compact/expanded agenda row shows full time range.
    expect(view.getAllByText(/09:30/).length >= 2).toBe(true);
    expect(view.getByText("09:30 – 10:30")).toBeTruthy();
  });

  test("WeekTimeGrid caps all-day preview to 2 items with explicit +N 更多 expand/collapse toggle", () => {
    const due = localEndMs(2026, 12, 27);
    const tasks = [
      makeTask({ id: "t-ad-1", title: "全天任务一", dueAtMs: due, dueAllDay: true }),
      makeTask({ id: "t-ad-2", title: "全天任务二", dueAtMs: due, dueAllDay: true }),
      makeTask({ id: "t-ad-3", title: "全天任务三", dueAtMs: due, dueAllDay: true }),
      makeTask({ id: "t-ad-4", title: "全天任务四", dueAtMs: due, dueAllDay: true }),
    ];
    const view = render(
      <CalendarView
        tasks={tasks}
        lists={[workList]}
        selectedTaskId={null}
        includeCompleted={false}
        syncStatus={null}
        initialDateKey="2026-12-27"
        onSelectTask={() => {}}
        onToggleComplete={async () => {}}
        onToggleIncludeCompleted={() => {}}
        onRescheduleTask={async () => true}
        onQuickAddToDate={async () => true}
        onOpenMobileDrawer={() => {}}
        onOpenSync={() => {}}
      />
    );
    fireEvent.click(view.getByRole("button", { name: "周" }));
    const moreBtn = view.getByRole("button", { name: "+2 更多" });
    expect(moreBtn.getAttribute("aria-expanded")).toBe("false");
    fireEvent.click(moreBtn);
    const collapseBtn = view.getByRole("button", { name: "收起" });
    expect(collapseBtn.getAttribute("aria-expanded")).toBe("true");
    expect(view.getAllByText("全天任务四").length >= 1).toBe(true);
    const scrollList = view.container.querySelector('[data-allday-list="2026-12-27"]')!;
    expect(scrollList.className).toContain("max-h-52");
    expect(scrollList.className).toContain("overflow-y-auto");
    expect(scrollList.contains(collapseBtn)).toBe(false);
  });

  test("calendarModel parseDateKey and buildReschedulePatch reject pre-1970 keys and pad 4-digit years", () => {
    expect(parseDateKey("0002-12-28")).toBeNull();
    expect(parseDateKey("1969-12-31")).toBeNull();
    expect(buildReschedulePatch({ dueAtMs: localEndMs(2026, 12, 27), dueAllDay: false }, "0002-12-28")).toBeNull();
    const year2 = new Date(2000, 11, 28, 12, 0, 0, 0);
    year2.setFullYear(2);
    expect(toDateKey(year2)).toBe("0002-12-28");
  });

  test("drag rescheduling in CalendarView shifts same-day reminder atomically with toast and preserves cross-day reminder", () => {
    const onReschedule = mock(async (_id: string, _patch: TaskUpdateInput, _opts?: { successToast?: string }) => true);
    const sameDayTask = makeTask({
      id: "task-same",
      title: "同日提醒任务",
      startAtMs: new Date(2026, 11, 27, 10, 0, 0, 0).getTime(),
      durationMin: 60,
      dueAtMs: new Date(2026, 11, 27, 11, 0, 0, 0).getTime(),
      dueAllDay: false,
      remindAtMs: new Date(2026, 11, 27, 9, 45, 0, 0).getTime(),
    });
    const crossDayTask = makeTask({
      id: "task-cross",
      title: "跨日提醒任务",
      dueAtMs: localEndMs(2026, 12, 27),
      dueAllDay: true,
      remindAtMs: new Date(2026, 11, 26, 9, 0, 0, 0).getTime(),
    });

    const view = render(
      <CalendarView
        tasks={[sameDayTask, crossDayTask]}
        lists={[workList]}
        selectedTaskId={null}
        includeCompleted={false}
        syncStatus={null}
        initialDateKey="2026-12-27"
        onSelectTask={() => {}}
        onToggleComplete={async () => {}}
        onToggleIncludeCompleted={() => {}}
        onRescheduleTask={onReschedule}
        onQuickAddToDate={async () => true}
        onOpenMobileDrawer={() => {}}
        onOpenSync={() => {}}
      />
    );

    const targetCell = view.container.querySelector('[data-date-key="2026-12-29"]')!;
    fireEvent.drop(targetCell, { dataTransfer: { getData: () => "task-same" } });
    expect(onReschedule).toHaveBeenCalledTimes(1);
    const sameCall = onReschedule.mock.calls[0];
    expect(sameCall[0]).toBe("task-same");
    expect(sameCall[1]).toEqual({
      startAtMs: new Date(2026, 11, 29, 10, 0, 0, 0).getTime(),
      durationMin: 60,
      dueAtMs: new Date(2026, 11, 29, 11, 0, 0, 0).getTime(),
      dueAllDay: false,
      remindAtMs: new Date(2026, 11, 29, 9, 45, 0, 0).getTime(),
    });
    expect(sameCall[2]?.successToast ?? "").toContain("09:45");

    onReschedule.mockClear();
    fireEvent.drop(targetCell, { dataTransfer: { getData: () => "task-cross" } });
    expect(onReschedule).toHaveBeenCalledWith("task-cross", {
      dueAtMs: localEndMs(2026, 12, 29),
      dueAllDay: true,
    });
  });
});
