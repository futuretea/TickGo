import { describe, expect, it } from "bun:test";
import {
  applySameDayReminderShift,
  buildOverdueRestorePatch,
  buildReminderQuickPresets,
  buildRescheduleWithReminder,
  buildSlotRescheduleWithReminder,
  computeReminderSyncState,
  formatReminderShiftToast,
  type ScheduleTaskLike,
} from "./schedulePatch";

function localMs(year: number, month: number, day: number, hour = 0, minute = 0): number {
  return new Date(year, month - 1, day, hour, minute, 0, 0).getTime();
}

describe("schedulePatch", () => {
  it("shifts same-day time-block reminder by original relative offset when rescheduled to a new date or slot", () => {
    const task: ScheduleTaskLike = {
      status: "todo",
      dueAtMs: localMs(2026, 6, 16, 11, 0),
      dueAllDay: false,
      startAtMs: localMs(2026, 6, 16, 10, 0),
      durationMin: 60,
      remindAtMs: localMs(2026, 6, 16, 9, 45), // 15 min before start
    };

    const movedDate = buildRescheduleWithReminder(task, "2026-06-18");
    expect(movedDate).not.toBeNull();
    expect(movedDate!.patch.startAtMs).toBe(localMs(2026, 6, 18, 10, 0));
    expect(movedDate!.patch.remindAtMs).toBe(localMs(2026, 6, 18, 9, 45));
    expect(movedDate!.reminderShiftedToMs).toBe(localMs(2026, 6, 18, 9, 45));

    const movedSlot = buildSlotRescheduleWithReminder(task, "2026-06-18", 14, 30);
    expect(movedSlot).not.toBeNull();
    expect(movedSlot!.patch.startAtMs).toBe(localMs(2026, 6, 18, 14, 30));
    expect(movedSlot!.patch.remindAtMs).toBe(localMs(2026, 6, 18, 14, 15));
    expect(movedSlot!.reminderShiftedToMs).toBe(localMs(2026, 6, 18, 14, 15));
  });

  it("reconstructs local HH:mm on target day for all-day task same-day reminder (DST-safe)", () => {
    const task: ScheduleTaskLike = {
      status: "todo",
      dueAtMs: new Date(2026, 2, 7, 23, 59, 59, 999).getTime(),
      dueAllDay: true,
      remindAtMs: localMs(2026, 3, 7, 9, 0),
    };

    const moved = buildRescheduleWithReminder(task, "2026-03-10");
    expect(moved).not.toBeNull();
    expect(moved!.patch.dueAllDay).toBe(true);
    expect(moved!.patch.remindAtMs).toBe(localMs(2026, 3, 10, 9, 0));
    expect(moved!.reminderShiftedToMs).toBe(localMs(2026, 3, 10, 9, 0));
  });

  it("keeps cross-day independent reminder untouched and reports out_of_sync with suggested sync time", () => {
    const task: ScheduleTaskLike = {
      status: "todo",
      dueAtMs: new Date(2026, 5, 17, 23, 59, 59, 999).getTime(),
      dueAllDay: true,
      remindAtMs: localMs(2026, 6, 16, 9, 0), // intentionally 1 day earlier
    };

    const moved = buildRescheduleWithReminder(task, "2026-06-19");
    expect(moved).not.toBeNull();
    expect(moved!.patch.remindAtMs).toBeUndefined();
    expect(moved!.reminderShiftedToMs).toBeUndefined();

    const afterTask: ScheduleTaskLike = {
      ...task,
      dueAtMs: moved!.patch.dueAtMs,
    };
    const syncState = computeReminderSyncState(afterTask, localMs(2026, 6, 15, 10, 0));
    expect(syncState.status).toBe("out_of_sync");
    expect(syncState.isExpired).toBe(false);
    expect(syncState.suggestedMs).toBe(localMs(2026, 6, 19, 9, 0));

    const elapsedSyncState = computeReminderSyncState(afterTask, localMs(2026, 6, 17, 10, 0));
    expect(elapsedSyncState.status).toBe("out_of_sync");
    expect(elapsedSyncState.isExpired).toBe(true);
  });

  it("does not alter reminder when clearing due date, and returns status=none for non-todo tasks", () => {
    const task: ScheduleTaskLike = {
      status: "todo",
      dueAtMs: new Date(2026, 5, 16, 23, 59, 59, 999).getTime(),
      dueAllDay: true,
      remindAtMs: localMs(2026, 6, 16, 9, 0),
    };
    const cleared = applySameDayReminderShift(task, { clearDue: true });
    expect(cleared.patch.remindAtMs).toBeUndefined();
    expect(cleared.patch.clearRemind).toBeUndefined();
    expect(cleared.reminderShiftedToMs).toBeUndefined();

    const doneTask: ScheduleTaskLike = {
      ...task,
      status: "done",
      dueAtMs: new Date(2026, 5, 20, 23, 59, 59, 999).getTime(),
    };
    expect(computeReminderSyncState(doneTask, localMs(2026, 6, 15, 10, 0)).status).toBe("none");
  });

  it("builds quick reminder presets with same-day 09:00 and pre-start presets for time-blocked tasks", () => {
    const plain: ScheduleTaskLike = {
      status: "todo",
      dueAtMs: new Date(2026, 5, 16, 23, 59, 59, 999).getTime(),
      dueAllDay: true,
    };
    const plainPresets = buildReminderQuickPresets(plain, new Date(2026, 5, 15, 10, 0));
    expect(plainPresets.some((p) => p.label === "当天 09:00" && p.remindAtMs === localMs(2026, 6, 16, 9, 0))).toBe(true);

    const timed: ScheduleTaskLike = {
      status: "todo",
      dueAtMs: localMs(2026, 6, 16, 11, 0),
      dueAllDay: false,
      startAtMs: localMs(2026, 6, 16, 10, 0),
      durationMin: 60,
    };
    const timedPresets = buildReminderQuickPresets(timed, new Date(2026, 5, 15, 10, 0));
    expect(timedPresets.some((p) => p.label === "开始前 15 分钟" && p.remindAtMs === localMs(2026, 6, 16, 9, 45))).toBe(true);
  });

  it("builds restore patch preserving original schedule and reminder fields", () => {
    const task: ScheduleTaskLike = {
      status: "todo",
      dueAtMs: new Date(2026, 5, 14, 23, 59, 59, 999).getTime(),
      dueAllDay: true,
      remindAtMs: localMs(2026, 6, 14, 9, 0),
    };
    const restore = buildOverdueRestorePatch(task);
    expect(restore.dueAtMs).toBe(task.dueAtMs);
    expect(restore.dueAllDay).toBe(true);
    expect(restore.clearTimeBlock).toBe(true);
    expect(restore.remindAtMs).toBe(task.remindAtMs);
    expect(formatReminderShiftToast(localMs(2026, 6, 18, 9, 45), new Date(2026, 5, 15, 10, 0))).toContain("09:45");
  });
});
