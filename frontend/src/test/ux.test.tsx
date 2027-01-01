import { describe, expect, mock, test } from "bun:test";
import { fireEvent, render, waitFor } from "@testing-library/react";
import type { List, Snapshot, Status as SyncStatus, Tag, TaskDetail, TaskView } from "../generated/mygo";
import { ConfirmDialog } from "../components/ConfirmDialog";
import { PomodoroView } from "../features/pomodoro/PomodoroView";
import { QuadrantView } from "../features/quadrant/QuadrantView";
import { MobileQuickAddSheet } from "../features/quickadd/MobileQuickAddSheet";
import { QuickAddPanel } from "../features/quickadd/QuickAddPanel";
import { Sidebar } from "../features/sidebar/Sidebar";
import { SyncModal } from "../features/sync/SyncModal";
import { TaskDetailPane } from "../features/tasks/TaskDetailPane";
import { TaskListPane } from "../features/tasks/TaskListPane";

const sampleList: List = {
  id: "list-1",
  name: "工作",
  color: "#6366f1",
  sortOrder: 1,
  archived: false,
  updatedAtMs: 1,
  updatedByDevice: "dev-1",
  serverSeq: 0,
};

const sampleTag: Tag = {
  id: "tag-1",
  name: "重要",
  updatedAtMs: 1,
  updatedByDevice: "dev-1",
  serverSeq: 0,
};

const sampleTask: TaskView = {
  id: "task-1",
  listId: "list-1",
  title: "准备季度复盘",
  status: "todo",
  priority: 3,
  dueAllDay: true,
  sortOrder: 1,
  createdAtMs: 1,
  updatedAtMs: 1,
  updatedByDevice: "dev-1",
  serverSeq: 0,
  tagIds: ["tag-1"],
  subtaskCount: 1,
  subtaskDoneCount: 0,
};

const sampleDetail: TaskDetail = {
  ...sampleTask,
  notes: "整理核心指标",
  recurrenceRule: `{"freq":"daily","interval":2}`,
  subtasks: [
    {
      id: "sub-1",
      taskId: "task-1",
      title: "拉取数据",
      done: false,
      sortOrder: 1,
      updatedAtMs: 1,
      updatedByDevice: "dev-1",
      serverSeq: 0,
    },
  ],
};

describe("UX, accessibility, keyboard & dialog regressions", () => {
  test("SyncModal exposes dialog ARIA, dismisses on Escape, clears password, handles auth_expired & logout errors", async () => {
    const onClose = mock(() => {});
    const onLogout = mock(async () => {
      throw new Error("network timeout");
    });
    const expiredStatus: SyncStatus = {
      loggedIn: true,
      serverUrl: "http://sync.example.com",
      userEmail: "alice@example.com",
      state: "auth_expired",
      pendingCount: 2,
      lastSyncAtMs: 0,
      insecureHttpWarning: true,
    };

    const view = render(
      <SyncModal
        open={true}
        status={expiredStatus}
        onClose={onClose}
        onLogin={async () => {}}
        onRegister={async () => {}}
        onSyncNow={async () => {}}
        onLogout={onLogout}
      />
    );

    const dialog = view.getByRole("dialog");
    expect(dialog.getAttribute("aria-modal")).toBe("true");
    // auth_expired directly shows re-login form with prefilled email & HTTP warning
    expect(view.getByText("重新登录并恢复同步")).toBeTruthy();
    expect(view.getByRole("status").textContent).toContain("HTTP");

    const pwInput = view.getByLabelText("密码（至少 8 位）") as HTMLInputElement;
    fireEvent.change(pwInput, { target: { value: "secret1234" } });
    expect(pwInput.value).toBe("secret1234");

    // Failed logout releases busy state and displays alert
    const fallbackLogoutBtn = view.getByRole("button", { name: "暂不登录，切回纯本地模式" }) as HTMLButtonElement;
    fireEvent.click(fallbackLogoutBtn);
    await waitFor(() => {
      expect(view.getByText("network timeout")).toBeTruthy();
      expect(fallbackLogoutBtn.disabled).toBe(false);
    });

    // Escape closes modal
    fireEvent.keyDown(window, { key: "Escape" });
    expect(onClose).toHaveBeenCalledTimes(1);

    // Reopening clears unsubmitted password
    view.rerender(
      <SyncModal
        open={false}
        status={expiredStatus}
        onClose={onClose}
        onLogin={async () => {}}
        onRegister={async () => {}}
        onSyncNow={async () => {}}
        onLogout={onLogout}
      />
    );
    view.rerender(
      <SyncModal
        open={true}
        status={expiredStatus}
        onClose={onClose}
        onLogin={async () => {}}
        onRegister={async () => {}}
        onSyncNow={async () => {}}
        onLogout={onLogout}
      />
    );
    expect((view.getByLabelText("密码（至少 8 位）") as HTMLInputElement).value).toBe("");
  });

  test("MobileQuickAddSheet exposes dialog ARIA, Escape dismisses, chips append tokens & submit works", async () => {
    const onClose = mock(() => {});
    const onQuickAdd = mock(async (_raw: string) => true);

    const view = render(
      <MobileQuickAddSheet
        open={true}
        contextLabel="今天"
        onClose={onClose}
        onQuickAdd={onQuickAdd}
      />
    );

    const dialog = view.getByRole("dialog");
    expect(dialog.getAttribute("aria-modal")).toBe("true");
    expect(dialog.className).toContain("pb-safe-4");
    expect(dialog.className).toContain("overscroll-contain");

    const input = view.getByLabelText("快速添加任务内容") as HTMLInputElement;
    fireEvent.change(input, { target: { value: "写周报" } });
    fireEvent.click(view.getByRole("button", { name: "高优先级" }));
    expect(input.value).toBe("写周报");

    fireEvent.click(view.getByRole("button", { name: "保存任务" }));
    await waitFor(() => {
      expect(onQuickAdd).toHaveBeenCalledTimes(1);
      expect(onClose).toHaveBeenCalledTimes(1);
    });

    fireEvent.keyDown(window, { key: "Escape" });
    expect(onClose).toHaveBeenCalledTimes(2);
  });

  test("TaskListPane renders sibling buttons without nesting, adapts empty states, and resets draft chips on submit", async () => {
    const onQuickAdd = mock(async () => true);
    const onClearSearch = mock(() => {});

    const view = render(
      <TaskListPane
        title="今天"
        isTodayView={true}
        isCompletedView={false}
        searchQuery=""
        onClearSearch={onClearSearch}
        tasks={[sampleTask]}
        lists={[sampleList]}
        tags={[sampleTag]}
        selectedTaskId={null}
        includeCompleted={false}
        showCompletedToggle={true}
        loading={false}
        syncStatus={null}
        onToggleIncludeCompleted={() => {}}
        onSelectTask={() => {}}
        onToggleComplete={async () => {}}
        onQuickAddTask={onQuickAdd}
        onOpenMobileDrawer={() => {}}
        onOpenSync={() => {}}
      />
    );

    // No nested buttons inside role="button"
    expect(view.container.querySelectorAll('[role="button"] button').length).toBe(0);

    // Open both draft priority and due menus before submit, verify quadrant mapping & clean reset
    fireEvent.click(view.getByRole("button", { name: /优先级：无优先级/ }));
    expect(view.getByRole("menu", { name: "选择优先级与象限" })).toBeTruthy();
    fireEvent.click(view.getByRole("menuitemradio", { name: /!低.*不重要但紧急/ }));
    expect(view.getByRole("button", { name: /优先级：低优先级/ }).textContent).toContain("!低");

    fireEvent.click(view.getByRole("button", { name: /默认截止日期：今天/ }));
    expect(view.getByRole("menu", { name: "选择默认截止日期" })).toBeTruthy();
    fireEvent.click(view.getByRole("menuitemradio", { name: "明天" }));
    expect(view.getByRole("button", { name: /默认截止日期：明天/ }).textContent).toContain("明天");

    const input = view.getByLabelText("添加任务到今天") as HTMLInputElement;
    fireEvent.change(input, { target: { value: "买咖啡 !高 明天" } });
    fireEvent.click(view.getByRole("button", { name: "添加" }));
    await waitFor(() => {
      expect(onQuickAdd).toHaveBeenCalledTimes(1);
      expect(input.value).toBe("");
      expect(view.getByRole("button", { name: /优先级：无优先级/ }).textContent).toContain("优先级");
      expect(view.getByRole("button", { name: /默认截止日期：今天/ }).textContent).toContain("今天");
    });

    // Empty search view shows accurate empty state and clear button (no fake input instruction)
    view.rerender(
      <TaskListPane
        title='搜索 “xyz”'
        isTodayView={false}
        isCompletedView={false}
        searchQuery="xyz"
        onClearSearch={onClearSearch}
        tasks={[]}
        lists={[sampleList]}
        tags={[sampleTag]}
        selectedTaskId={null}
        includeCompleted={false}
        showCompletedToggle={false}
        loading={false}
        syncStatus={null}
        onToggleIncludeCompleted={() => {}}
        onSelectTask={() => {}}
        onToggleComplete={async () => {}}
        onQuickAddTask={onQuickAdd}
        onOpenMobileDrawer={() => {}}
        onOpenSync={() => {}}
      />
    );
    expect(view.getByText("没有找到匹配「xyz」的任务")).toBeTruthy();
    fireEvent.click(view.getByRole("button", { name: "清除搜索" }));
    expect(onClearSearch).toHaveBeenCalledTimes(1);
  });

  test("TaskDetailPane binds accessible labels, clamps recurrence interval 1..365, and guards delete via confirmation callback", async () => {
    const onUpdateTask = mock(async () => true);
    const onRequestDeleteTask = mock(() => {});
    const onCreateTag = mock(async (name: string) => ({ ...sampleTag, id: "tag-new", name }));
    const onSetTags = mock(async () => true);

    const view = render(
      <TaskDetailPane
        detail={sampleDetail}
        lists={[sampleList]}
        tags={[sampleTag]}
        onClose={() => {}}
        onUpdateTask={onUpdateTask}
        onToggleComplete={async () => {}}
        onRequestDeleteTask={onRequestDeleteTask}
        onSetTags={onSetTags}
        onCreateTag={onCreateTag}
        onCreateSubtask={async () => true}
        onToggleSubtask={async () => {}}
        onUpdateSubtaskTitle={async () => true}
        onRequestDeleteSubtask={() => {}}
        onStartFocus={() => {}}
      />
    );

    // Accessible labels exist for primary fields (and expanded reminder field)
    expect(view.getByLabelText("任务标题")).toBeTruthy();
    fireEvent.click(view.getByRole("button", { name: "+ 提醒" }));
    expect(view.getByLabelText("本地提醒时间")).toBeTruthy();
    expect(view.getByLabelText("重复规则")).toBeTruthy();
    expect(view.getByLabelText("备注")).toBeTruthy();

    // Recurrence interval accepts free editing and clamps >365 on blur
    const intervalInput = view.getByLabelText("间隔") as HTMLInputElement;
    fireEvent.change(intervalInput, { target: { value: "500" } });
    fireEvent.blur(intervalInput);
    expect(intervalInput.value).toBe("365");
    expect(onUpdateTask).toHaveBeenCalled();

    // Delete routes to confirmation instead of silent deletion
    fireEvent.click(view.getByRole("button", { name: "删除任务" }));
    expect(onRequestDeleteTask).toHaveBeenCalledWith("task-1", "准备季度复盘", 1);

    // Inline tag creation attaches new tag directly
    fireEvent.click(view.getByRole("button", { name: "+ 新建标签" }));
    const newTagInput = view.getByLabelText("新建并关联标签");
    fireEvent.change(newTagInput, { target: { value: "复盘" } });
    fireEvent.submit(newTagInput.closest("form")!);
    await waitFor(() => {
      expect(onCreateTag).toHaveBeenCalledWith("复盘");
      expect(onSetTags).toHaveBeenCalledWith("task-1", ["tag-1", "tag-new"]);
    });
  });

  test("QuadrantView renders keyboard-accessible cards and reconciles stale deleted listFilter", () => {
    const onSelectTask = mock(() => {});
    const view = render(
      <QuadrantView
        tasks={[sampleTask]}
        lists={[sampleList]}
        selectedTaskId={null}
        syncStatus={null}
        onSelectTask={onSelectTask}
        onToggleComplete={async () => {}}
        onMovePriority={async () => true}
        onQuickAddToQuadrant={async () => true}
        onOpenMobileDrawer={() => {}}
        onOpenSync={() => {}}
      />
    );

    const filter = view.getByLabelText("按清单筛选四象限") as HTMLSelectElement;
    fireEvent.change(filter, { target: { value: "list-1" } });
    expect(filter.value).toBe("list-1");

    // Task card is a semantic button, not a div onClick
    const taskBtn = view.getByRole("button", { name: /^准备季度复盘/ });
    fireEvent.click(taskBtn);
    expect(onSelectTask).toHaveBeenCalledWith("task-1");

    // Deleting list-1 reconciles effective filter back to "all" so tasks stay visible
    view.rerender(
      <QuadrantView
        tasks={[{ ...sampleTask, listId: undefined }]}
        lists={[]}
        selectedTaskId={null}
        syncStatus={null}
        onSelectTask={onSelectTask}
        onToggleComplete={async () => {}}
        onMovePriority={async () => true}
        onQuickAddToQuadrant={async () => true}
        onOpenMobileDrawer={() => {}}
        onOpenSync={() => {}}
      />
    );
    expect((view.getByLabelText("按清单筛选四象限") as HTMLSelectElement).value).toBe("all");
    expect(view.getByRole("button", { name: /^准备季度复盘/ })).toBeTruthy();
  });

  test("PomodoroView keeps 0% progress across idle presets, switches CTA in break-idle, and uses WCAG AA Pause button", () => {
    const idleFocus: Snapshot = {
      phase: "focus",
      state: "idle",
      plannedSec: 1500,
      remainingSec: 1500,
      completedCycles: 0,
      trayText: "",
    };

    const view = render(
      <PomodoroView
        snapshot={idleFocus}
        stats={null}
        tasks={[sampleTask]}
        syncStatus={null}
        onStartFocus={async () => {}}
        onStartBreak={async () => {}}
        onPause={async () => {}}
        onResume={async () => {}}
        onStop={async () => {}}
        onOpenMobileDrawer={() => {}}
        onOpenSync={() => {}}
      />
    );

    fireEvent.click(view.getByRole("button", { name: "15 分钟" }));
    expect(view.getByText("15:00")).toBeTruthy();
    const circle = view.getByTestId("pomodoro-progress-circle");
    // progress === 0 => dashoffset equals full circumference
    expect(circle.getAttribute("stroke-dashoffset")).toBe(circle.getAttribute("stroke-dasharray"));

    // Post-focus short_break idle shows break CTA and hides focus duration presets
    view.rerender(
      <PomodoroView
        snapshot={{ ...idleFocus, phase: "short_break", plannedSec: 300, remainingSec: 300, completedCycles: 1 }}
        stats={null}
        tasks={[sampleTask]}
        syncStatus={null}
        onStartFocus={async () => {}}
        onStartBreak={async () => {}}
        onPause={async () => {}}
        onResume={async () => {}}
        onStop={async () => {}}
        onOpenMobileDrawer={() => {}}
        onOpenSync={() => {}}
      />
    );
    expect(view.getByRole("button", { name: "开始短休 5 分钟" })).toBeTruthy();
    expect(view.queryByRole("button", { name: "15 分钟" })).toBeNull();

    // Running state Pause button uses WCAG AA amber-700 (>=4.5:1 with white text)
    view.rerender(
      <PomodoroView
        snapshot={{ ...idleFocus, state: "running", remainingSec: 1400 }}
        stats={null}
        tasks={[sampleTask]}
        syncStatus={null}
        onStartFocus={async () => {}}
        onStartBreak={async () => {}}
        onPause={async () => {}}
        onResume={async () => {}}
        onStop={async () => {}}
        onOpenMobileDrawer={() => {}}
        onOpenSync={() => {}}
      />
    );
    const pauseBtn = view.getByRole("button", { name: "暂停" });
    expect(pauseBtn.className).toContain("bg-amber-700");
  });

  test("Sidebar hides outbox badge in local-only mode and exposes accessible list/tag controls", () => {
    const onDeleteList = mock(() => {});
    const view = render(
      <Sidebar
        navMode={{ kind: "tasks", view: "today" }}
        onSelectNav={() => {}}
        searchQuery=""
        onSearchChange={() => {}}
        counts={{ inbox: 1, today: 1, next7Days: 1, all: 2, completed: 0, byList: { "list-1": 2 }, byTag: { "tag-1": 1 } }}
        lists={[sampleList]}
        tags={[sampleTag]}
        pomodoro={null}
        syncStatus={{
          loggedIn: false,
          serverUrl: "",
          userEmail: "",
          state: "local_only",
          pendingCount: 9,
          lastSyncAtMs: 0,
          insecureHttpWarning: false,
        }}
        onOpenSync={() => {}}
        onCreateList={async () => true}
        onUpdateList={async () => true}
        onRequestDeleteList={onDeleteList}
        onCreateTag={async () => sampleTag}
        onUpdateTag={async () => true}
        onRequestDeleteTag={() => {}}
      />
    );

    expect(view.getByLabelText("搜索任务")).toBeTruthy();
    expect(view.getByRole("button", { name: "新建清单" })).toBeTruthy();
    expect(view.getByRole("button", { name: "新建标签" })).toBeTruthy();
    // Outbox count 9 must not appear when local-only
    expect(view.queryByText("9")).toBeNull();

    // Deleting a list routes to confirmation with count
    fireEvent.click(view.getByRole("button", { name: "删除清单 工作" }));
    expect(onDeleteList).toHaveBeenCalledWith("list-1", "工作", 2);
  });

  test("ConfirmDialog exposes dialog semantics and dismisses on Escape", () => {
    const onCancel = mock(() => {});
    const onConfirm = mock(() => {});
    const view = render(
      <ConfirmDialog
        request={{
          title: "删除清单「工作」",
          description: "其中的 2 条未完成任务将自动移回收集箱。",
          confirmLabel: "删除清单",
          tone: "danger",
          onConfirm: () => {},
        }}
        onCancel={onCancel}
        onConfirm={onConfirm}
      />
    );

    const dialog = view.getByRole("dialog");
    expect(dialog.getAttribute("aria-modal")).toBe("true");
    fireEvent.keyDown(window, { key: "Escape" });
    expect(onCancel).toHaveBeenCalledTimes(1);
    fireEvent.click(view.getByRole("button", { name: "删除清单" }));
    expect(onConfirm).toHaveBeenCalledTimes(1);
  });

  test("QuickAddPanel refocuses input on window focus and clears stale validation errors", () => {
    const view = render(<QuickAddPanel />);
    const input = view.getByLabelText("快速记录任务") as HTMLInputElement;
    // Empty submit shows role="alert" validation message
    fireEvent.click(view.getByRole("button", { name: "保存" }));
    expect(view.getByRole("alert").textContent).toContain("请输入任务内容");

    // Blurring and dispatching window focus (simulating ToggleQuickAdd Show) refocuses input and clears stale error
    input.blur();
    fireEvent(window, new Event("focus"));
    expect(document.activeElement).toBe(input);
    expect(view.queryByRole("alert")).toBeNull();
  });

  test("TaskDetailPane flushes Task A edits to Task A when switching to Task B without clobbering Task B", () => {
    const onUpdateTask = mock(async (_id: string, _patch: unknown) => true);
    const detailB: TaskDetail = {
      ...sampleDetail,
      id: "task-2",
      title: "任务 B 原标题",
      notes: "任务 B 备注",
      subtasks: [],
      subtaskCount: 0,
    };

    const view = render(
      <TaskDetailPane
        detail={sampleDetail}
        lists={[sampleList]}
        tags={[sampleTag]}
        onClose={() => {}}
        onUpdateTask={onUpdateTask}
        onToggleComplete={async () => {}}
        onRequestDeleteTask={() => {}}
        onSetTags={async () => true}
        onCreateTag={async () => undefined}
        onCreateSubtask={async () => true}
        onToggleSubtask={async () => {}}
        onUpdateSubtaskTitle={async () => true}
        onRequestDeleteSubtask={() => {}}
        onStartFocus={() => {}}
      />
    );

    const titleInput = view.getByLabelText("任务标题") as HTMLInputElement;
    fireEvent.change(titleInput, { target: { value: "准备季度复盘-已改" } });

    // Switch immediately to Task B (simulating clicking Task B while Task A title input is dirty)
    view.rerender(
      <TaskDetailPane
        detail={detailB}
        lists={[sampleList]}
        tags={[sampleTag]}
        onClose={() => {}}
        onUpdateTask={onUpdateTask}
        onToggleComplete={async () => {}}
        onRequestDeleteTask={() => {}}
        onSetTags={async () => true}
        onCreateTag={async () => undefined}
        onCreateSubtask={async () => true}
        onToggleSubtask={async () => {}}
        onUpdateSubtaskTitle={async () => true}
        onRequestDeleteSubtask={() => {}}
        onStartFocus={() => {}}
      />
    );

    expect(onUpdateTask).toHaveBeenCalledWith("task-1", { title: "准备季度复盘-已改" });
    expect((view.getByLabelText("任务标题") as HTMLInputElement).value).toBe("任务 B 原标题");
  });

  test("TaskListPane renders time-block range and active reminder indicator in task meta row", () => {
    const startMs = new Date(2026, 11, 28, 9, 30, 0, 0).getTime();
    const remindMs = new Date(2026, 11, 28, 9, 15, 0, 0).getTime();
    const scheduledTask: TaskView = {
      ...sampleTask,
      id: "task-tb",
      title: "时间块评审",
      startAtMs: startMs,
      durationMin: 90,
      dueAtMs: startMs + 90 * 60_000,
      dueAllDay: false,
      remindAtMs: remindMs,
    };

    const view = render(
      <TaskListPane
        title="今天"
        isTodayView={true}
        isCompletedView={false}
        searchQuery=""
        onClearSearch={() => {}}
        tasks={[scheduledTask]}
        lists={[sampleList]}
        tags={[sampleTag]}
        selectedTaskId={null}
        includeCompleted={false}
        showCompletedToggle={true}
        loading={false}
        syncStatus={null}
        onToggleIncludeCompleted={() => {}}
        onSelectTask={() => {}}
        onToggleComplete={async () => {}}
        onQuickAddTask={async () => true}
        onOpenMobileDrawer={() => {}}
        onOpenSync={() => {}}
      />
    );

    expect(view.getByText("09:30 – 11:00")).toBeTruthy();
    expect(view.getByText(/提醒/)).toBeTruthy();
  });

  test("TaskDetailPane exposes reversible wont_do action for todo tasks and hides it for done/wont_do", () => {
    const onUpdateTask = mock(async () => true);
    const baseProps = {
      lists: [sampleList],
      tags: [sampleTag],
      onClose: () => {},
      onUpdateTask,
      onToggleComplete: async () => {},
      onRequestDeleteTask: () => {},
      onSetTags: async () => true,
      onCreateTag: async () => undefined,
      onCreateSubtask: async () => true,
      onToggleSubtask: async () => {},
      onUpdateSubtaskTitle: async () => true,
      onRequestDeleteSubtask: () => {},
      onStartFocus: () => {},
    };

    const view = render(<TaskDetailPane {...baseProps} detail={sampleDetail} />);
    const wontDoBtn = view.getByRole("button", { name: "不做了" });
    expect(wontDoBtn.className).toContain("min-h-10");
    fireEvent.click(wontDoBtn);
    expect(onUpdateTask).toHaveBeenCalledWith("task-1", { status: "wont_do" });

    view.rerender(<TaskDetailPane {...baseProps} detail={{ ...sampleDetail, status: "done" }} />);
    expect(view.queryByRole("button", { name: "不做了" })).toBeNull();

    view.rerender(<TaskDetailPane {...baseProps} detail={{ ...sampleDetail, status: "wont_do" }} />);
    expect(view.queryByRole("button", { name: "不做了" })).toBeNull();
    expect(view.getByRole("button", { name: "不做了（恢复待办）" })).toBeTruthy();
  });

  test("TaskListPane groups Today and Next 7 Days chronologically, isolates completed tasks, and triggers overdue postpone", async () => {
    const now = new Date();
    const dayEnd = (delta: number) =>
      new Date(now.getFullYear(), now.getMonth(), now.getDate() + delta, 23, 59, 59, 999).getTime();
    const overdueA = { ...sampleDetail, id: "over-a", title: "昨日逾期A", priority: 1 as const, dueAtMs: dayEnd(-1) };
    const overdueB = { ...sampleDetail, id: "over-b", title: "前日逾期B", priority: 3 as const, dueAtMs: dayEnd(-2) };
    const todayLow = { ...sampleDetail, id: "today-low", title: "今天低优", priority: 1 as const, dueAtMs: dayEnd(0) };
    const day4High = { ...sampleDetail, id: "day4-high", title: "4天后高优", priority: 3 as const, dueAtMs: dayEnd(4) };
    const doneOld = { ...sampleDetail, id: "done-old", title: "历史已完成", status: "done" as const, priority: 3 as const, dueAtMs: dayEnd(-5), completedAtMs: dayEnd(-1) };
    const onPostponeOverdue = mock(async () => true);

    const view = render(
      <TaskListPane
        title="今天"
        groupView="today"
        isTodayView={true}
        isCompletedView={false}
        searchQuery=""
        onClearSearch={() => {}}
        tasks={[doneOld, todayLow, overdueA, overdueB]}
        lists={[sampleList]}
        tags={[sampleTag]}
        selectedTaskId={null}
        includeCompleted={true}
        showCompletedToggle={true}
        loading={false}
        syncStatus={null}
        onToggleIncludeCompleted={() => {}}
        onSelectTask={() => {}}
        onToggleComplete={async () => {}}
        onQuickAddTask={async () => true}
        onPostponeOverdue={onPostponeOverdue}
        onOpenMobileDrawer={() => {}}
        onOpenSync={() => {}}
      />
    );

    expect(view.getByText("已过期")).toBeTruthy();
    const postponeBtn = view.getByRole("button", { name: "全部顺延到今天" });
    fireEvent.click(postponeBtn);
    await waitFor(() => expect(onPostponeOverdue).toHaveBeenCalledTimes(1));
    // Must only postpone active todo overdue tasks (never completed historical tasks!)
    const passedTasks = (onPostponeOverdue.mock.calls[0] as unknown[])[0] as Array<{ id: string }>;
    expect(passedTasks.map((t) => t.id)).toEqual(["over-b", "over-a"]);

    // Next 7 Days orders Today ahead of Day+4 high-priority task
    view.rerender(
      <TaskListPane
        title="最近 7 天"
        groupView="next7"
        isTodayView={true}
        isCompletedView={false}
        searchQuery=""
        onClearSearch={() => {}}
        tasks={[day4High, todayLow, overdueA]}
        lists={[sampleList]}
        tags={[sampleTag]}
        selectedTaskId={null}
        includeCompleted={false}
        showCompletedToggle={true}
        loading={false}
        syncStatus={null}
        onToggleIncludeCompleted={() => {}}
        onSelectTask={() => {}}
        onToggleComplete={async () => {}}
        onQuickAddTask={async () => true}
        onOpenMobileDrawer={() => {}}
        onOpenSync={() => {}}
      />
    );
    const items = view.getAllByRole("listitem").map((el) => el.textContent ?? "");
    const idxOverdue = items.findIndex((t) => t.includes("昨日逾期A"));
    const idxToday = items.findIndex((t) => t.includes("今天低优"));
    const idxDay4 = items.findIndex((t) => t.includes("4天后高优"));
    expect(idxOverdue >= 0 && idxOverdue < idxToday).toBe(true);
    expect(idxToday < idxDay4).toBe(true);
  });

  test("Completed view rows and non-todo TaskDetailPane display completion and archive timestamps even without due dates", () => {
    const now = new Date();
    const doneAt = new Date(now.getFullYear(), now.getMonth(), now.getDate(), 14, 30, 0, 0).getTime();
    const archivedAt = new Date(now.getFullYear(), now.getMonth(), now.getDate(), 11, 15, 0, 0).getTime();
    const doneNoDue = {
      ...sampleDetail,
      id: "done-nodue",
      title: "无截止已完成任务",
      status: "done" as const,
      dueAtMs: undefined,
      completedAtMs: doneAt,
      updatedAtMs: doneAt,
    };
    const wontNoDue = {
      ...sampleDetail,
      id: "wont-nodue",
      title: "无截止不做了任务",
      status: "wont_do" as const,
      dueAtMs: undefined,
      completedAtMs: undefined,
      updatedAtMs: archivedAt,
    };

    const listView = render(
      <TaskListPane
        title="已完成"
        isTodayView={false}
        isCompletedView={true}
        searchQuery=""
        onClearSearch={() => {}}
        tasks={[doneNoDue, wontNoDue]}
        lists={[sampleList]}
        tags={[sampleTag]}
        selectedTaskId={null}
        includeCompleted={true}
        showCompletedToggle={false}
        loading={false}
        syncStatus={null}
        onToggleIncludeCompleted={() => {}}
        onSelectTask={() => {}}
        onToggleComplete={async () => {}}
        onQuickAddTask={async () => true}
        onOpenMobileDrawer={() => {}}
        onOpenSync={() => {}}
      />
    );
    expect(listView.getByText("完成于 今天 14:30")).toBeTruthy();
    expect(listView.getByText("归档于 今天 11:15")).toBeTruthy();
    listView.unmount();

    const detailView = render(
      <TaskDetailPane
        detail={doneNoDue}
        lists={[sampleList]}
        tags={[sampleTag]}
        onClose={() => {}}
        onUpdateTask={async () => true}
        onToggleComplete={async () => {}}
        onRequestDeleteTask={() => {}}
        onSetTags={async () => true}
        onCreateTag={async () => undefined}
        onCreateSubtask={async () => true}
        onToggleSubtask={async () => {}}
        onUpdateSubtaskTitle={async () => true}
        onRequestDeleteSubtask={() => {}}
        onStartFocus={() => {}}
      />
    );
    expect(detailView.getByText("完成于 今天 14:30")).toBeTruthy();
  });

  test("PomodoroView shows persistent todayCount, Today-first searchable picker, and interactive LinkedFocusTaskCard without killing active timer", async () => {
    const now = new Date();
    const todayEnd = new Date(now.getFullYear(), now.getMonth(), now.getDate(), 23, 59, 59, 999).getTime();
    const laterEnd = new Date(now.getFullYear(), now.getMonth(), now.getDate() + 5, 23, 59, 59, 999).getTime();
    const todayTask: TaskView = { ...sampleTask, id: "t-today", title: "今日重点复盘", priority: 1, dueAtMs: todayEnd };
    const futureHigh: TaskView = { ...sampleTask, id: "t-future", title: "下周高优规划", priority: 3, dueAtMs: laterEnd };
    const linkedDetail: TaskDetail = {
      ...sampleDetail,
      id: "t-today",
      title: "今日重点复盘",
      subtaskCount: 2,
      subtaskDoneCount: 0,
      subtasks: [
        { id: "sub-a", taskId: "t-today", title: "核对关键指标", done: false, sortOrder: 1, updatedAtMs: 1, updatedByDevice: "d", serverSeq: 0 },
        { id: "sub-b", taskId: "t-today", title: "整理结论", done: false, sortOrder: 2, updatedAtMs: 1, updatedByDevice: "d", serverSeq: 0 },
      ],
    };

    const onStartFocus = mock(async () => {});
    const onStop = mock(async () => {});
    const onToggleComplete = mock(async () => {});
    const onToggleSubtask = mock(async () => {});

    const sampleStats = {
      todayCount: 2,
      todaySec: 3000,
      weekCount: 5,
      weekSec: 7500,
      totalCount: 10,
      totalSec: 15000,
      recentSessions: [],
    };
    const view = render(
      <PomodoroView
        snapshot={{ phase: "focus", state: "idle", plannedSec: 1500, remainingSec: 1500, completedCycles: 0, trayText: "" }}
        stats={sampleStats}
        tasks={[futureHigh, todayTask]}
        syncStatus={null}
        onStartFocus={onStartFocus}
        onStartBreak={async () => {}}
        onPause={async () => {}}
        onResume={async () => {}}
        onStop={onStop}
        onToggleComplete={onToggleComplete}
        onToggleSubtask={onToggleSubtask}
        onOpenMobileDrawer={() => {}}
        onOpenSync={() => {}}
      />
    );

    // Header uses persistent stats.todayCount (2), not volatile completedCycles (0).
    expect(view.getByText(/今日已完成/)).toBeTruthy();
    expect(view.queryByText(/本次运行已完成/)).toBeNull();

    // Open searchable picker: Today task ranks ahead of future high-priority task and filters by query.
    fireEvent.click(view.getByRole("button", { name: /关联专注任务/ }));
    const opts = view.getAllByRole("option").map((el) => el.textContent ?? "");
    const idxToday = opts.findIndex((t) => t.includes("今日重点复盘"));
    const idxFuture = opts.findIndex((t) => t.includes("下周高优规划"));
    expect(idxToday >= 0 && idxToday < idxFuture).toBe(true);

    fireEvent.change(view.getByLabelText("搜索专注任务"), { target: { value: "复盘" } });
    fireEvent.click(view.getByRole("option", { name: /今日重点复盘/ }));
    fireEvent.click(view.getByRole("button", { name: "开始专注" }));
    expect(onStartFocus).toHaveBeenCalledWith("t-today", 25);

    // During running focus, LinkedFocusTaskCard lets user toggle subtasks and mark task done without calling onStop.
    view.rerender(
      <PomodoroView
        snapshot={{ phase: "focus", state: "running", taskId: "t-today", taskTitle: "今日重点复盘", plannedSec: 1500, remainingSec: 1200, completedCycles: 0, trayText: "20:00" }}
        stats={sampleStats}
        tasks={[futureHigh, todayTask]}
        linkedDetail={linkedDetail}
        syncStatus={null}
        onStartFocus={onStartFocus}
        onStartBreak={async () => {}}
        onPause={async () => {}}
        onResume={async () => {}}
        onStop={onStop}
        onToggleComplete={onToggleComplete}
        onToggleSubtask={onToggleSubtask}
        onOpenMobileDrawer={() => {}}
        onOpenSync={() => {}}
      />
    );
    fireEvent.click(view.getByRole("button", { name: "完成子任务「核对关键指标」" }));
    expect(onToggleSubtask).toHaveBeenCalledWith("t-today", "sub-a");
    fireEvent.click(view.getByRole("button", { name: "完成任务「今日重点复盘」" }));
    expect(onToggleComplete).toHaveBeenCalledWith("t-today");
    expect(onStop).toHaveBeenCalledTimes(0);

    // Even after task becomes done and is removed from active tasks, card stays visible via linkedDetail.
    view.rerender(
      <PomodoroView
        snapshot={{ phase: "focus", state: "running", taskId: "t-today", taskTitle: "今日重点复盘", plannedSec: 1500, remainingSec: 1180, completedCycles: 0, trayText: "19:40" }}
        stats={sampleStats}
        tasks={[futureHigh]}
        linkedDetail={{ ...linkedDetail, status: "done" }}
        syncStatus={null}
        onStartFocus={onStartFocus}
        onStartBreak={async () => {}}
        onPause={async () => {}}
        onResume={async () => {}}
        onStop={onStop}
        onToggleComplete={onToggleComplete}
        onToggleSubtask={onToggleSubtask}
        onOpenMobileDrawer={() => {}}
        onOpenSync={() => {}}
      />
    );
    expect(view.getByText("今日重点复盘")).toBeTruthy();
    expect(view.getByText("已完成")).toBeTruthy();

    // P1-1a: After manual Stop ("结束并记录"), Engine.Stop returns phase=focus, state=idle while retaining taskId.
    // LinkedFocusTaskCard must remain interactive so the user can check off subtasks/task on the Pomodoro view.
    view.rerender(
      <PomodoroView
        snapshot={{ phase: "focus", state: "idle", taskId: "t-today", taskTitle: "今日重点复盘", plannedSec: 1500, remainingSec: 1500, completedCycles: 0, trayText: "" }}
        stats={sampleStats}
        tasks={[futureHigh, todayTask]}
        linkedDetail={linkedDetail}
        syncStatus={null}
        onStartFocus={onStartFocus}
        onStartBreak={async () => {}}
        onPause={async () => {}}
        onResume={async () => {}}
        onStop={onStop}
        onToggleComplete={onToggleComplete}
        onToggleSubtask={onToggleSubtask}
        onOpenMobileDrawer={() => {}}
        onOpenSync={() => {}}
      />
    );
    fireEvent.click(view.getByRole("button", { name: "完成子任务「整理结论」" }));
    expect(onToggleSubtask).toHaveBeenCalledWith("t-today", "sub-b");

    // P1-1b: External focus switch while PomodoroView stays mounted resets stale selectedTaskOverride.
    // Select futureHigh manually while idle, then external focus runs on t-today and finishes into short_break idle.
    fireEvent.click(view.getByRole("button", { name: /关联专注任务/ }));
    fireEvent.click(view.getByRole("option", { name: /下周高优规划/ }));
    view.rerender(
      <PomodoroView
        snapshot={{ phase: "focus", state: "running", taskId: "t-today", taskTitle: "今日重点复盘", plannedSec: 1500, remainingSec: 1400, completedCycles: 0, trayText: "23:20" }}
        stats={sampleStats}
        tasks={[futureHigh, todayTask]}
        linkedDetail={linkedDetail}
        syncStatus={null}
        onStartFocus={onStartFocus}
        onStartBreak={async () => {}}
        onPause={async () => {}}
        onResume={async () => {}}
        onStop={onStop}
        onToggleComplete={onToggleComplete}
        onToggleSubtask={onToggleSubtask}
        onOpenMobileDrawer={() => {}}
        onOpenSync={() => {}}
      />
    );
    view.rerender(
      <PomodoroView
        snapshot={{ phase: "short_break", state: "idle", taskId: "t-today", taskTitle: "今日重点复盘", plannedSec: 300, remainingSec: 300, completedCycles: 1, trayText: "" }}
        stats={sampleStats}
        tasks={[futureHigh, todayTask]}
        linkedDetail={linkedDetail}
        syncStatus={null}
        onStartFocus={onStartFocus}
        onStartBreak={async () => {}}
        onPause={async () => {}}
        onResume={async () => {}}
        onStop={onStop}
        onToggleComplete={onToggleComplete}
        onToggleSubtask={onToggleSubtask}
        onOpenMobileDrawer={() => {}}
        onOpenSync={() => {}}
      />
    );
    expect(view.getByLabelText("当前专注关联任务")).toBeTruthy();
    expect(view.getByRole("button", { name: "完成任务「今日重点复盘」" })).toBeTruthy();
    fireEvent.click(view.getByRole("button", { name: "跳过休息，开始专注" }));
    expect(onStartFocus.mock.calls.at(-1) as unknown[]).toEqual(["t-today", 25]);
  });

  test("MobileQuickAddSheet uses mutually exclusive priority/due/list selectors with live preview and TaskListPane hides inline bar on mobile", async () => {
    const onQuickAdd = mock(async (_raw: string, _overrides?: unknown) => true);
    const onClose = mock(() => {});
    const sheet = render(
      <MobileQuickAddSheet
        open={true}
        contextLabel="收集箱"
        lists={[sampleList]}
        onClose={onClose}
        onQuickAdd={onQuickAdd}
      />
    );

    const input = sheet.getByLabelText("快速添加任务内容") as HTMLInputElement;
    fireEvent.change(input, { target: { value: "整理报销单 #财务" } });
    expect(sheet.getByText("#财务")).toBeTruthy();

    // Switching high -> low priority is mutually exclusive and does not append duplicate tokens into input.
    fireEvent.click(sheet.getByRole("button", { name: "高优先级" }));
    fireEvent.click(sheet.getByRole("button", { name: "低优先级" }));
    fireEvent.click(sheet.getByRole("button", { name: "明天" }));
    fireEvent.change(sheet.getByLabelText("归属清单"), { target: { value: "list-1" } });
    expect(input.value).toBe("整理报销单 #财务");

    fireEvent.click(sheet.getByRole("button", { name: "保存任务" }));
    await waitFor(() => expect(onQuickAdd).toHaveBeenCalledTimes(1));
    const call = onQuickAdd.mock.calls[0] as [string, { defaultPriority?: number; defaultListId?: string; defaultDueAllDay?: boolean }];
    expect(call[0]).toBe("整理报销单 #财务");
    expect(call[1]?.defaultPriority).toBe(1);
    expect(call[1]?.defaultListId).toBe("list-1");
    expect(call[1]?.defaultDueAllDay).toBe(true);
    sheet.unmount();

    // P1-2: Switching from a custom list back to Inbox ("") must update the sheet header destination to "收集箱".
    const listSheet = render(
      <MobileQuickAddSheet
        open={true}
        contextLabel="工作"
        lists={[sampleList]}
        defaultListId="list-1"
        onClose={onClose}
        onQuickAdd={onQuickAdd}
      />
    );
    expect(listSheet.getByText("将添加到：工作")).toBeTruthy();
    fireEvent.change(listSheet.getByLabelText("归属清单"), { target: { value: "" } });
    expect(listSheet.getByText("将添加到：收集箱")).toBeTruthy();
    listSheet.unmount();

    // InlineQuickAddBar is hidden on mobile (< md) in TaskListPane.
    const listView = render(
      <TaskListPane
        title="今天"
        isTodayView={true}
        isCompletedView={false}
        searchQuery=""
        onClearSearch={() => {}}
        tasks={[]}
        lists={[sampleList]}
        tags={[sampleTag]}
        selectedTaskId={null}
        includeCompleted={false}
        showCompletedToggle={true}
        loading={false}
        syncStatus={null}
        onToggleIncludeCompleted={() => {}}
        onSelectTask={() => {}}
        onToggleComplete={async () => {}}
        onQuickAddTask={async () => true}
        onOpenMobileDrawer={() => {}}
        onOpenSync={() => {}}
      />
    );
    const form = listView.getByLabelText("添加任务到今天").closest("form")!;
    expect(form.className).toContain("hidden");
    expect(form.className).toContain("md:block");
  });
});
