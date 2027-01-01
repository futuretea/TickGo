import { describe, expect, mock, test } from "bun:test";
import { act, fireEvent, render } from "@testing-library/react";
import type { TaskDetail, TaskUpdateInput } from "../../generated/mygo";
import { classifyTemporalChange } from "../../hooks/useBufferedTemporalInput";
import {
  buildDetailTimeBlockPatch,
  buildDueDateChangePatch,
  ScheduleRecurrenceSection,
} from "./ScheduleRecurrenceSection";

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

    // Unset time-block opens via compact trigger; duration selector stays disabled until start time is set.
    fireEvent.click(view.getByRole("button", { name: "+ 时间块" }));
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
    fireEvent.click(view.getByRole("button", { name: "+ 时间块" }));
    expect(view.getByText(/先选择开始时间/)).toBeTruthy();
  });

  test("buffers partial year typing without 1902 corruption or time-block wipe and reverts on blur", async () => {
    const onUpdate = mock(async (_id: string, _patch: TaskUpdateInput) => true);
    const startMs = new Date(2026, 11, 28, 10, 30, 0, 0).getTime();
    const detail = makeDetail({
      startAtMs: startMs,
      durationMin: 60,
      dueAtMs: startMs + 60 * 60_000,
      dueAllDay: false,
      remindAtMs: new Date(2026, 11, 28, 9, 0, 0, 0).getTime(),
    });
    const view = render(<ScheduleRecurrenceSection detail={detail} onUpdateTask={onUpdate} />);

    const dueInput = view.getByLabelText("截止日期") as HTMLInputElement;
    expect(dueInput.min).toBe("1970-01-01");
    expect(dueInput.max).toBe("9999-12-31");

    // Typing '2' -> '0' -> '2' emits intermediate years < 1970; MUST NOT commit 1902 or wipe time block.
    fireEvent.change(dueInput, { target: { value: "0002-12-28" } });
    expect(dueInput.value).toBe("0002-12-28");
    fireEvent.change(dueInput, { target: { value: "0020-12-28" } });
    expect(dueInput.value).toBe("0020-12-28");
    fireEvent.change(dueInput, { target: { value: "0202-12-28" } });
    expect(dueInput.value).toBe("0202-12-28");
    expect(onUpdate).not.toHaveBeenCalled();

    // Debounced notes/updatedAtMs prop churn MUST NOT clobber an open year draft.
    view.rerender(<ScheduleRecurrenceSection detail={{ ...detail, notes: "草稿更新", updatedAtMs: 9999 }} onUpdateTask={onUpdate} />);
    expect(dueInput.value).toBe("0202-12-28");

    // Abandoning partial draft on blur reverts cleanly back to persisted date without saving.
    fireEvent.blur(dueInput);
    expect(dueInput.value).toBe("2026-12-28");
    expect(onUpdate).not.toHaveBeenCalled();

    // Completing valid 4-digit year '2027' commits immediately without blur and preserves 10:30 + 60m time block.
    fireEvent.change(dueInput, { target: { value: "0002-12-28" } });
    await act(async () => {
      fireEvent.change(dueInput, { target: { value: "2027-12-28" } });
      await Promise.resolve();
    });
    const wantStart = new Date(2027, 11, 28, 10, 30, 0, 0).getTime();
    expect(onUpdate).toHaveBeenCalledTimes(1);
    const shiftCall = onUpdate.mock.calls[0] as [string, TaskUpdateInput, { successToast?: string }?];
    expect(shiftCall[0]).toBe("task-1");
    expect(shiftCall[1]).toEqual({
      startAtMs: wantStart,
      durationMin: 60,
      dueAtMs: wantStart + 60 * 60_000,
      dueAllDay: false,
      remindAtMs: new Date(2027, 11, 28, 9, 0, 0, 0).getTime(),
    });
    expect(shiftCall[2]?.successToast ?? "").toContain("09:00");

    // RemindField rejects partial year '0002-12-28T09:00' without persisting Year-2 AD and commits valid 2027.
    onUpdate.mockClear();
    const remindInput = view.getByLabelText("本地提醒时间") as HTMLInputElement;
    expect(remindInput.min).toBe("1970-01-01T00:00");
    expect(remindInput.max).toBe("9999-12-31T23:59");
    fireEvent.change(remindInput, { target: { value: "0002-12-28T09:00" } });
    expect(remindInput.value).toBe("0002-12-28T09:00");
    expect(onUpdate).not.toHaveBeenCalled();
    fireEvent.blur(remindInput);
    expect(remindInput.value).toBe("2026-12-28T09:00");
    expect(onUpdate).not.toHaveBeenCalled();

    await act(async () => {
      fireEvent.change(remindInput, { target: { value: "2027-12-28T09:00" } });
      await Promise.resolve();
    });
    expect(onUpdate).toHaveBeenCalledTimes(1);
    expect(onUpdate).toHaveBeenCalledWith("task-1", {
      remindAtMs: new Date(2027, 11, 28, 9, 0, 0, 0).getTime(),
    });
  });

  test("guards single-segment badInput Backspace across due, remind, and time-block inputs while allowing explicit clear", async () => {
    const onUpdate = mock(async (_id: string, _patch: TaskUpdateInput) => true);
    const startMs = new Date(2026, 11, 28, 10, 30, 0, 0).getTime();
    const detail = makeDetail({
      startAtMs: startMs,
      durationMin: 60,
      dueAtMs: startMs + 60 * 60_000,
      dueAllDay: false,
      remindAtMs: new Date(2026, 11, 28, 9, 0, 0, 0).getTime(),
    });
    const view = render(<ScheduleRecurrenceSection detail={detail} onUpdateTask={onUpdate} />);

    const setBadInput = (el: HTMLInputElement, badInput: boolean) => {
      Object.defineProperty(el, "validity", {
        configurable: true,
        value: { badInput },
      });
    };

    const dueInput = view.getByLabelText("截止日期") as HTMLInputElement;
    const remindInput = view.getByLabelText("本地提醒时间") as HTMLInputElement;
    const timeInput = view.getByLabelText("时间块开始时间") as HTMLInputElement;

    // Single-segment Backspace (value="", validity.badInput=true) MUST NOT clear persisted fields.
    for (const [el, committed] of [
      [dueInput, "2026-12-28"],
      [remindInput, "2026-12-28T09:00"],
      [timeInput, "10:30"],
    ] as const) {
      setBadInput(el, true);
      fireEvent.change(el, { target: { value: "" } });
      expect(el.value).toBe("");
      expect(onUpdate).not.toHaveBeenCalled();

      // Blurring while badInput=true resets DOM value back to persisted value without firing any update.
      fireEvent.blur(el);
      expect(el.value).toBe(committed);
      setBadInput(el, false);
    }
    expect(onUpdate).not.toHaveBeenCalled();

    // Pure patch builders reject malformed times and invalid dates without falling through to all-day or clearDue.
    expect(buildDetailTimeBlockPatch("2026-12-28", "10:", 60)).toBeNull();
    expect(buildDetailTimeBlockPatch("2026-12-28", "25:00", 60)).toBeNull();
    expect(buildDueDateChangePatch(detail, "0002-12-28")).toBeNull();
    expect(buildDueDateChangePatch(makeDetail(), "0002-12-28")).toBeNull();
    expect(buildDueDateChangePatch(makeDetail(), "2026-02-31")).toBeNull();

    // Explicit native Clear (value="", validity.badInput=false) clears cleanly on all three inputs.
    await act(async () => {
      fireEvent.change(dueInput, { target: { value: "" } });
      fireEvent.change(remindInput, { target: { value: "" } });
      fireEvent.change(timeInput, { target: { value: "" } });
      await Promise.resolve();
    });
    expect(onUpdate).toHaveBeenCalledWith("task-1", { clearDue: true });
    expect(onUpdate).toHaveBeenCalledWith("task-1", { clearRemind: true });
    expect(onUpdate).toHaveBeenCalledWith("task-1", {
      clearTimeBlock: true,
      dueAtMs: new Date(2026, 11, 28, 23, 59, 59, 999).getTime(),
      dueAllDay: true,
    });
  });

  test("prevents cross-task draft bleed, preserves failed draft until blur, and reverts blur-while-in-flight failures", async () => {
    // 1. Direct classifier unit coverage across all 5 states.
    const isValid = (s: string) => s === "2027-01-01";
    expect(classifyTemporalChange("", true, "2026-12-28", false, isValid)).toBe("draft_empty");
    expect(classifyTemporalChange("", false, "", false, isValid)).toBe("noop_reset");
    expect(classifyTemporalChange("", false, "", true, isValid)).toBe("commit_clear");
    expect(classifyTemporalChange("", false, "2026-12-28", false, isValid)).toBe("commit_clear");
    expect(classifyTemporalChange("0002-12-28", false, "2026-12-28", false, isValid)).toBe("draft_invalid");
    expect(classifyTemporalChange("2027-01-01", false, "2027-01-01", false, isValid)).toBe("noop_reset");
    expect(classifyTemporalChange("2027-01-01", false, "2027-01-01", true, isValid)).toBe("commit_valid");
    expect(classifyTemporalChange("2027-01-01", false, "2026-12-28", false, isValid)).toBe("commit_valid");

    // 2. Switching Task A -> Task B -> Task A never resurrects Task A's abandoned partial draft.
    const taskA = makeDetail({ id: "task-a", dueAtMs: new Date(2026, 11, 28, 23, 59, 59, 999).getTime() });
    const taskB = makeDetail({ id: "task-b", dueAtMs: new Date(2026, 11, 29, 23, 59, 59, 999).getTime() });
    let resolveCommit!: (ok: boolean) => void;
    const onUpdate = mock(
      (_id: string, _patch: TaskUpdateInput) =>
        new Promise<boolean>((resolve) => {
          resolveCommit = resolve;
        })
    );

    const view = render(<ScheduleRecurrenceSection detail={taskA} onUpdateTask={onUpdate} />);
    const dueInput = view.getByLabelText("截止日期") as HTMLInputElement;
    fireEvent.change(dueInput, { target: { value: "0002-12-28" } });
    expect(dueInput.value).toBe("0002-12-28");

    view.rerender(<ScheduleRecurrenceSection detail={taskB} onUpdateTask={onUpdate} />);
    expect(dueInput.value).toBe("2026-12-29");
    view.rerender(<ScheduleRecurrenceSection detail={taskA} onUpdateTask={onUpdate} />);
    expect(dueInput.value).toBe("2026-12-28");

    // 3. Failed write while focused keeps draft until blur; blurring reverts to persisted value.
    fireEvent.change(dueInput, { target: { value: "2027-01-05" } });
    expect(dueInput.value).toBe("2027-01-05");
    await act(async () => {
      resolveCommit(false);
      await Promise.resolve();
    });
    expect(dueInput.value).toBe("2027-01-05");
    fireEvent.blur(dueInput);
    expect(dueInput.value).toBe("2026-12-28");

    // 4. Blurring while in flight and then failing reverts cleanly to persisted value instead of sticking.
    fireEvent.change(dueInput, { target: { value: "2027-01-06" } });
    expect(dueInput.value).toBe("2027-01-06");
    fireEvent.blur(dueInput);
    expect(dueInput.value).toBe("2027-01-06");
    await act(async () => {
      resolveCommit(false);
      await Promise.resolve();
    });
    expect(dueInput.value).toBe("2026-12-28");
  });

  test("collapses unset time-block, reminder, and recurrence into compact triggers, provides quick reminder presets, and couples same-day vs cross-day reminders", () => {
    const onUpdate = mock(async (_id: string, _patch: TaskUpdateInput, _opts?: { successToast?: string }) => true);
    const plain = makeDetail({
      dueAtMs: new Date(2026, 11, 28, 23, 59, 59, 999).getTime(),
      dueAllDay: true,
      startAtMs: undefined,
      durationMin: 0,
      remindAtMs: undefined,
      recurrenceRule: "",
    });
    const view = render(<ScheduleRecurrenceSection detail={plain} onUpdateTask={onUpdate} />);

    // Unset secondary fields stay collapsed behind compact triggers above the fold.
    expect(view.queryByLabelText("时间块开始时间")).toBeNull();
    expect(view.queryByLabelText("本地提醒时间")).toBeNull();
    expect(view.queryByLabelText("重复规则")).toBeNull();

    // Expanding reminder reveals quick preset "当天 09:00" and immediately commits on click.
    fireEvent.click(view.getByRole("button", { name: "+ 提醒" }));
    expect(view.getByLabelText("本地提醒时间")).toBeTruthy();
    fireEvent.click(view.getByRole("button", { name: "当天 09:00" }));
    expect(onUpdate).toHaveBeenCalledWith("task-1", {
      remindAtMs: new Date(2026, 11, 28, 9, 0, 0, 0).getTime(),
    });

    // Same-day reminder shifts automatically with toast notice when due date moves forward 2 days.
    onUpdate.mockClear();
    const taskA = makeDetail({
      startAtMs: new Date(2026, 11, 28, 10, 0, 0, 0).getTime(),
      durationMin: 60,
      dueAtMs: new Date(2026, 11, 28, 11, 0, 0, 0).getTime(),
      dueAllDay: false,
      remindAtMs: new Date(2026, 11, 28, 9, 45, 0, 0).getTime(),
    });
    view.rerender(<ScheduleRecurrenceSection detail={taskA} onUpdateTask={onUpdate} />);
    fireEvent.change(view.getByLabelText("截止日期"), { target: { value: "2026-12-30" } });
    expect(onUpdate).toHaveBeenCalledTimes(1);
    const movedCall = onUpdate.mock.calls[0];
    expect(movedCall[0]).toBe("task-1");
    expect(movedCall[1]).toEqual({
      startAtMs: new Date(2026, 11, 30, 10, 0, 0, 0).getTime(),
      durationMin: 60,
      dueAtMs: new Date(2026, 11, 30, 11, 0, 0, 0).getTime(),
      dueAllDay: false,
      remindAtMs: new Date(2026, 11, 30, 9, 45, 0, 0).getTime(),
    });
    expect(movedCall[2]?.successToast ?? "").toContain("09:45");

    // Cross-day independent reminder is untouched on reschedule and shows out-of-sync warning + one-click sync.
    onUpdate.mockClear();
    const taskB = makeDetail({
      id: "task-b",
      dueAtMs: new Date(2026, 11, 29, 23, 59, 59, 999).getTime(),
      dueAllDay: true,
      remindAtMs: new Date(2026, 11, 28, 9, 0, 0, 0).getTime(),
    });
    view.rerender(<ScheduleRecurrenceSection detail={taskB} onUpdateTask={onUpdate} />);
    fireEvent.change(view.getByLabelText("截止日期"), { target: { value: "2026-12-31" } });
    expect(onUpdate).toHaveBeenCalledWith("task-b", {
      dueAtMs: new Date(2026, 11, 31, 23, 59, 59, 999).getTime(),
      dueAllDay: true,
    });

    const taskBAfter = { ...taskB, dueAtMs: new Date(2026, 11, 31, 23, 59, 59, 999).getTime() };
    view.rerender(<ScheduleRecurrenceSection detail={taskBAfter} onUpdateTask={onUpdate} />);
    expect(view.getByText(/提醒日期与当前排期不一致/)).toBeTruthy();
    onUpdate.mockClear();
    fireEvent.click(view.getByRole("button", { name: /同步至/ }));
    expect(onUpdate).toHaveBeenCalledWith("task-b", {
      remindAtMs: new Date(2026, 11, 31, 9, 0, 0, 0).getTime(),
    });
  });
});
