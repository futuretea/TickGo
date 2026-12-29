import { describe, expect, mock, test } from "bun:test";
import { fireEvent, render } from "@testing-library/react";
import type { TaskDetail, TaskUpdateInput } from "../../generated/mygo";
import { ScheduleRecurrenceSection } from "./ScheduleRecurrenceSection";

function makeDetail(overrides: Partial<TaskDetail> = {}): TaskDetail {
  return {
    id: "task-1",
    title: "测试任务",
    status: "todo",
    priority: 1,
    dueAllDay: true,
    dueAtMs: new Date(2026, 11, 28, 23, 59, 59, 999).getTime(),
    sortOrder: 1,
    createdAtMs: 1000,
    updatedAtMs: 1000,
    updatedByDevice: "dev-1",
    serverSeq: 0,
    tagIds: [],
    subtaskCount: 0,
    subtaskDoneCount: 0,
    subtasks: [],
    ...overrides,
  };
}

describe("ScheduleRecurrenceSection time block editing", () => {
  test("sets start time, adjusts duration, shifts time block when date changes, and clears time block back to all-day", () => {
    const onUpdate = mock(async (_id: string, _patch: TaskUpdateInput) => true);

    const view = render(<ScheduleRecurrenceSection detail={makeDetail()} onUpdateTask={onUpdate} />);

    // Duration selector is disabled until a start time is set.
    const durSelect = view.getByLabelText("时间块时长") as HTMLSelectElement;
    expect(durSelect.disabled).toBe(true);

    // Setting start time to 10:30 schedules a 60m time block on 2026-12-28.
    const timeInput = view.getByLabelText("时间块开始时间") as HTMLInputElement;
    fireEvent.change(timeInput, { target: { value: "10:30" } });
    const wantStart = new Date(2026, 11, 28, 10, 30, 0, 0).getTime();
    expect(onUpdate).toHaveBeenCalledWith("task-1", {
      startAtMs: wantStart,
      durationMin: 60,
      dueAtMs: wantStart + 60 * 60_000,
      dueAllDay: false,
    });

    // Re-render with active time block -> duration selector enables and updates duration.
    const activeDetail = makeDetail({
      startAtMs: wantStart,
      durationMin: 60,
      dueAtMs: wantStart + 60 * 60_000,
      dueAllDay: false,
    });
    view.rerender(<ScheduleRecurrenceSection detail={activeDetail} onUpdateTask={onUpdate} />);
    expect((view.getByLabelText("时间块时长") as HTMLSelectElement).disabled).toBe(false);

    fireEvent.change(view.getByLabelText("时间块时长"), { target: { value: "90" } });
    expect(onUpdate).toHaveBeenCalledWith("task-1", {
      startAtMs: wantStart,
      durationMin: 90,
      dueAtMs: wantStart + 90 * 60_000,
      dueAllDay: false,
    });

    // Changing due date preserves 10:30 start time & duration on the new date.
    fireEvent.change(view.getByLabelText("截止日期"), { target: { value: "2026-12-30" } });
    const shiftedStart = new Date(2026, 11, 30, 10, 30, 0, 0).getTime();
    expect(onUpdate).toHaveBeenCalledWith("task-1", {
      startAtMs: shiftedStart,
      durationMin: 60,
      dueAtMs: shiftedStart + 60 * 60_000,
      dueAllDay: false,
    });

    // Clicking 清除时段 converts task back to all-day on 2026-12-28.
    fireEvent.click(view.getByRole("button", { name: "清除时段" }));
    expect(onUpdate).toHaveBeenCalledWith("task-1", {
      clearTimeBlock: true,
      dueAtMs: new Date(2026, 11, 28, 23, 59, 59, 999).getTime(),
      dueAllDay: true,
    });

    // Midnight-clamped non-preset duration (50m at 23:10) injects matching <option> and anchors DueDateField to startAtMs.
    const lateStart = new Date(2026, 11, 28, 23, 10, 0, 0).getTime();
    const lateDetail = makeDetail({
      startAtMs: lateStart,
      durationMin: 50,
      dueAtMs: new Date(2026, 11, 28, 23, 59, 59, 999).getTime(),
      dueAllDay: false,
    });
    view.rerender(<ScheduleRecurrenceSection detail={lateDetail} onUpdateTask={onUpdate} />);
    expect((view.getByLabelText("时间块时长") as HTMLSelectElement).value).toBe("50");
    expect((view.getByLabelText("截止日期") as HTMLInputElement).value).toBe("2026-12-28");

    // Empty time onChange on an unscheduled Inbox task is a strict no-op (never silently assigns today's due date).
    const inboxDetail = makeDetail({ dueAtMs: undefined, dueAllDay: false, startAtMs: undefined, durationMin: 0 });
    const countBefore = onUpdate.mock.calls.length;
    view.rerender(<ScheduleRecurrenceSection detail={inboxDetail} onUpdateTask={onUpdate} />);
    fireEvent.change(view.getByLabelText("时间块开始时间"), { target: { value: "" } });
    expect(onUpdate.mock.calls.length).toBe(countBefore);
  });

  test("explains disabled duration selector and default today behavior when no time block is set", () => {
    const inboxDetail = makeDetail({ dueAtMs: undefined, dueAllDay: false, startAtMs: undefined, durationMin: 0 });
    const view = render(<ScheduleRecurrenceSection detail={inboxDetail} onUpdateTask={async () => true} />);
    expect(view.getByText(/先选择开始时间/)).toBeTruthy();
  });
});
