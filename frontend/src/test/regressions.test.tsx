import { describe, expect, mock, test } from "bun:test";
import { useState } from "react";
import { act, fireEvent, render, waitFor } from "@testing-library/react";
import { PomodoroService, type List, type Snapshot, type Tag, type TaskDetail, type TaskUpdateInput, type TaskView } from "../generated/mygo";
import { shouldHandleAIShortcut, useAIConfig } from "../hooks/useAIConfig";
import { ConfirmDialog } from "../components/ConfirmDialog";
import { ToastBanner } from "../components/ToastBanner";
import { useDialogA11y } from "../hooks/useDialogA11y";
import { resolveCreatedPlacementToast, useWorkspaceMutations } from "../hooks/useWorkspaceMutations";
import type { WorkspaceState } from "../hooks/useWorkspace";
import { endOfDayMs } from "../lib/date";
import type { ConfirmRequest, NavMode } from "../lib/types";
import { QuadrantView } from "../features/quadrant/QuadrantView";
import { PomodoroView } from "../features/pomodoro/PomodoroView";
import { MobileQuickAddSheet } from "../features/quickadd/MobileQuickAddSheet";
import { resolveDesktopTaskSelect } from "../App";
import { Sidebar } from "../features/sidebar/Sidebar";
import { SyncStatusPanel } from "../features/sync/SyncStatusPanel";
import { TaskDetailPane } from "../features/tasks/TaskDetailPane";
import { TaskListPane } from "../features/tasks/TaskListPane";

const listA: List = {
  id: "list-1",
  name: "工作",
  color: "#6366f1",
  sortOrder: 1,
  archived: false,
  updatedAtMs: 1,
  updatedByDevice: "dev-1",
  serverSeq: 0,
};

const tagA: Tag = {
  id: "tag-1",
  name: "重要",
  updatedAtMs: 1,
  updatedByDevice: "dev-1",
  serverSeq: 0,
};

const baseTask: TaskView = {
  id: "task-1",
  listId: "list-1",
  title: "初始任务",
  status: "todo",
  priority: 3,
  dueAllDay: true,
  sortOrder: 1,
  createdAtMs: 1,
  updatedAtMs: 1,
  updatedByDevice: "dev-1",
  serverSeq: 0,
  tagIds: ["tag-1"],
  subtaskCount: 0,
  subtaskDoneCount: 0,
};

const baseDetail: TaskDetail = {
  ...baseTask,
  notes: "",
  recurrenceRule: "",
  subtasks: [],
};

function makeDetailProps(
  detail: TaskDetail,
  onUpdateTask: (id: string, patch: TaskUpdateInput) => Promise<boolean>
) {
  return {
    detail,
    lists: [listA],
    tags: [tagA],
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
}

describe("Cross-component & state-ownership regressions", () => {
  test("TaskDetailPane preserves concurrent typing during in-flight save, shows saved badge on success, and retries after failure", async () => {
    let resolveSave!: (ok: boolean) => void;
    const onUpdateTask = mock(
      (_id: string, _patch: TaskUpdateInput) =>
        new Promise<boolean>((resolve) => {
          resolveSave = resolve;
        })
    );

    const view = render(<TaskDetailPane {...makeDetailProps(baseDetail, onUpdateTask)} />);
    const notesEl = view.getByLabelText("备注") as HTMLTextAreaElement;

    // 1) User types "First part" and blurs -> save in-flight
    fireEvent.change(notesEl, { target: { value: "First part" } });
    fireEvent.blur(notesEl);
    expect(onUpdateTask).toHaveBeenCalledWith("task-1", { notes: "First part" });

    // 2) Before save finishes, user continues typing "First part + Second part"
    fireEvent.change(notesEl, { target: { value: "First part + Second part" } });

    // 3) Server refresh echoes "First part" while first save resolves true -> user's suffix MUST survive
    view.rerender(<TaskDetailPane {...makeDetailProps({ ...baseDetail, notes: "First part" }, onUpdateTask)} />);
    resolveSave(true);
    await waitFor(() => {
      expect((view.getByLabelText("备注") as HTMLTextAreaElement).value).toBe("First part + Second part");
    });

    // 4) Blurring again flushes the newer suffix and shows "已保存" even when prop echoes the saved value
    fireEvent.blur(notesEl);
    expect(onUpdateTask).toHaveBeenCalledWith("task-1", { notes: "First part + Second part" });
    view.rerender(
      <TaskDetailPane {...makeDetailProps({ ...baseDetail, notes: "First part + Second part" }, onUpdateTask)} />
    );
    resolveSave(true);
    await waitFor(() => {
      expect(view.getByText("已保存")).toBeTruthy();
    });

    // 5) Failed save does NOT flash "已保存" and remains retryable on next blur
    const titleEl = view.getByLabelText("任务标题") as HTMLInputElement;
    const failingUpdate = mock(async () => false);
    view.rerender(
      <TaskDetailPane
        {...makeDetailProps({ ...baseDetail, title: "原标题", notes: "First part + Second part" }, failingUpdate)}
      />
    );
    fireEvent.change(titleEl, { target: { value: "改后标题" } });
    fireEvent.blur(titleEl);
    await waitFor(() => expect(failingUpdate).toHaveBeenCalledTimes(1));

    // Retry on second blur must fire again because serverTitle was not optimistically advanced
    fireEvent.blur(titleEl);
    await waitFor(() => expect(failingUpdate).toHaveBeenCalledTimes(2));

    // 6) Clearing title and blurring reverts to last saved title rather than staying visually blank
    fireEvent.change(titleEl, { target: { value: "   " } });
    fireEvent.blur(titleEl);
    expect(titleEl.value).toBe("原标题");
  });

  test("Failed write mutations preserve drafts across MobileQuickAddSheet, InlineQuickAddBar, QuadrantCard, and Sidebar Tag/List forms", async () => {
    const onClose = mock(() => {});
    const sheetView = render(
      <MobileQuickAddSheet
        open={true}
        contextLabel="今天"
        onClose={onClose}
        onQuickAdd={async () => false}
      />
    );
    const sheetInput = sheetView.getByLabelText("快速添加任务内容") as HTMLInputElement;
    fireEvent.change(sheetInput, { target: { value: "不能丢失的任务" } });
    fireEvent.click(sheetView.getByRole("button", { name: "保存任务" }));
    await waitFor(() => {
      expect(sheetView.getByRole("alert")).toBeTruthy();
      expect(sheetInput.value).toBe("不能丢失的任务");
      expect(onClose).toHaveBeenCalledTimes(0);
    });
    sheetView.unmount();

    const listView = render(
      <TaskListPane
        title="今天"
        isTodayView={true}
        isCompletedView={false}
        searchQuery=""
        onClearSearch={() => {}}
        tasks={[]}
        lists={[listA]}
        tags={[tagA]}
        selectedTaskId={null}
        includeCompleted={false}
        showCompletedToggle={true}
        loading={false}
        syncStatus={null}
        onToggleIncludeCompleted={() => {}}
        onSelectTask={() => {}}
        onToggleComplete={async () => {}}
        onQuickAddTask={async () => false}
        onOpenMobileDrawer={() => {}}
        onOpenSync={() => {}}
      />
    );
    const inlineInput = listView.getByLabelText("添加任务到今天") as HTMLInputElement;
    fireEvent.change(inlineInput, { target: { value: "保留草稿" } });
    fireEvent.click(listView.getByRole("button", { name: "添加" }));
    await waitFor(() => expect(inlineInput.value).toBe("保留草稿"));
    listView.unmount();

    // QuadrantCard quick-add preserves draft on failed write & blocks double submit
    let resolveQuadAdd!: (ok: boolean) => void;
    const onQuickAddToQuadrant = mock(
      () =>
        new Promise<boolean>((resolve) => {
          resolveQuadAdd = resolve;
        })
    );
    const quadView = render(
      <QuadrantView
        tasks={[]}
        lists={[listA]}
        selectedTaskId={null}
        syncStatus={null}
        onSelectTask={() => {}}
        onToggleComplete={async () => {}}
        onMovePriority={async () => true}
        onQuickAddToQuadrant={onQuickAddToQuadrant}
        onOpenMobileDrawer={() => {}}
        onOpenSync={() => {}}
      />
    );
    const quadInput = quadView.getByLabelText("添加任务到重要且紧急") as HTMLInputElement;
    fireEvent.change(quadInput, { target: { value: "紧急草稿" } });
    fireEvent.submit(quadInput.closest("form")!);
    fireEvent.submit(quadInput.closest("form")!);
    expect(onQuickAddToQuadrant).toHaveBeenCalledTimes(1);
    resolveQuadAdd(false);
    await waitFor(() => expect(quadInput.value).toBe("紧急草稿"));
    quadView.unmount();

    const sidebarView = render(
      <Sidebar
        navMode={{ kind: "tasks", view: "today" }}
        onSelectNav={() => {}}
        searchQuery=""
        onSearchChange={() => {}}
        counts={null}
        lists={[listA]}
        tags={[tagA]}
        pomodoro={null}
        syncStatus={null}
        onOpenSync={() => {}}
        onCreateList={async () => false}
        onUpdateList={async () => false}
        onRequestDeleteList={() => {}}
        onCreateTag={async () => undefined}
        onUpdateTag={async () => false}
        onRequestDeleteTag={() => {}}
      />
    );
    // Sidebar List create & edit failure preserve drafts
    fireEvent.click(sidebarView.getByRole("button", { name: "新建清单" }));
    const newListInput = sidebarView.getByLabelText("新清单名称") as HTMLInputElement;
    fireEvent.change(newListInput, { target: { value: "保留新清单" } });
    fireEvent.submit(newListInput.closest("form")!);
    await waitFor(() => expect((sidebarView.getByLabelText("新清单名称") as HTMLInputElement).value).toBe("保留新清单"));

    fireEvent.click(sidebarView.getByRole("button", { name: "编辑清单 工作" }));
    const editListInput = sidebarView.getByLabelText("编辑清单名称") as HTMLInputElement;
    fireEvent.change(editListInput, { target: { value: "保留改清单" } });
    fireEvent.submit(editListInput.closest("form")!);
    await waitFor(() => expect((sidebarView.getByLabelText("编辑清单名称") as HTMLInputElement).value).toBe("保留改清单"));

    // Sidebar Tag create & edit failure preserve drafts
    fireEvent.click(sidebarView.getByRole("button", { name: "新建标签" }));
    const newTagInput = sidebarView.getByLabelText("新标签名称") as HTMLInputElement;
    fireEvent.change(newTagInput, { target: { value: "保留新标签" } });
    fireEvent.submit(newTagInput.closest("form")!);
    await waitFor(() => expect((sidebarView.getByLabelText("新标签名称") as HTMLInputElement).value).toBe("保留新标签"));

    fireEvent.click(sidebarView.getByRole("button", { name: "编辑标签 重要" }));
    const editTagInput = sidebarView.getByLabelText("编辑标签名称") as HTMLInputElement;
    fireEvent.change(editTagInput, { target: { value: "重复标签" } });
    fireEvent.submit(editTagInput.closest("form")!);
    await waitFor(() => {
      expect((sidebarView.getByLabelText("编辑标签名称") as HTMLInputElement).value).toBe("重复标签");
    });
  });

  test("Sidebar search submitted from Quadrant, Calendar, or Pomodoro preserves searchQuery instead of clearing it via setNavMode", () => {
    const onCloseMobile = mock(() => {});

    function Harness({ initialMode }: { initialMode: NavMode }) {
      const [navMode, setNavModeState] = useState<NavMode>(initialMode);
      const [searchQuery, setSearchQuery] = useState("");
      const setNavMode = (mode: NavMode) => {
        setNavModeState(mode);
        setSearchQuery("");
      };
      return (
        <div>
          <Sidebar
            navMode={navMode}
            onSelectNav={setNavMode}
            searchQuery={searchQuery}
            onSearchChange={setSearchQuery}
            counts={null}
            lists={[listA]}
            tags={[tagA]}
            pomodoro={null}
            syncStatus={null}
            onOpenSync={() => {}}
            onCreateList={async () => true}
            onUpdateList={async () => true}
            onRequestDeleteList={() => {}}
            onCreateTag={async () => tagA}
            onUpdateTag={async () => true}
            onRequestDeleteTag={() => {}}
            onCloseMobile={onCloseMobile}
          />
          <output data-testid="query-out">{searchQuery}</output>
        </div>
      );
    }

    for (const mode of [{ kind: "quadrant" }, { kind: "calendar" }, { kind: "pomodoro" }] as NavMode[]) {
      const view = render(<Harness initialMode={mode} />);
      const searchInput = view.getByLabelText("搜索任务") as HTMLInputElement;
      fireEvent.change(searchInput, { target: { value: "周报" } });
      fireEvent.submit(searchInput.closest("form")!);
      expect(view.getByTestId("query-out").textContent).toBe("周报");
      view.unmount();
    }
    expect(onCloseMobile).toHaveBeenCalledTimes(3);
  });

  test("useDialogA11y coordinates topmost Escape stack, respects busy lock, and wraps Tab focus inside modal", () => {
    const outerClosed = mock(() => {});
    const innerClosed = mock(() => {});

    function StackedHarness({ innerBusy }: { innerBusy: boolean }) {
      const [innerOpen, setInnerOpen] = useState(true);
      const outerRef = useDialogA11y(true, outerClosed);
      return (
        <div ref={outerRef} role="dialog" aria-modal="true" tabIndex={-1}>
          <button type="button">底层按钮</button>
          <ConfirmDialog
            request={
              innerOpen
                ? {
                    title: "删除任务",
                    description: "确认删除？",
                    confirmLabel: "删除",
                    tone: "danger",
                    onConfirm: () => {},
                  }
                : null
            }
            busy={innerBusy}
            onCancel={() => {
              innerClosed();
              setInnerOpen(false);
            }}
            onConfirm={() => {}}
          />
        </div>
      );
    }

    const view = render(<StackedHarness innerBusy={true} />);
    // Busy ConfirmDialog ignores Escape and does NOT leak Escape to outer dialog
    fireEvent.keyDown(window, { key: "Escape" });
    expect(innerClosed).toHaveBeenCalledTimes(0);
    expect(outerClosed).toHaveBeenCalledTimes(0);

    // Unlock busy -> test Tab wrap inside ConfirmDialog
    view.rerender(<StackedHarness innerBusy={false} />);
    const cancelBtn = view.getByRole("button", { name: "取消" });
    const confirmBtn = view.getByRole("button", { name: "删除" });
    confirmBtn.focus();
    fireEvent.keyDown(window, { key: "Tab" });
    expect(document.activeElement).toBe(cancelBtn);
    fireEvent.keyDown(window, { key: "Tab", shiftKey: true });
    expect(document.activeElement).toBe(confirmBtn);

    // First Escape closes ONLY topmost ConfirmDialog; outer remains open
    fireEvent.keyDown(window, { key: "Escape" });
    expect(innerClosed).toHaveBeenCalledTimes(1);
    expect(outerClosed).toHaveBeenCalledTimes(0);

    // Second Escape closes the now-topmost outer dialog
    fireEvent.keyDown(window, { key: "Escape" });
    expect(outerClosed).toHaveBeenCalledTimes(1);
  });

  test("ToastBanner elevates error and toast above compact overlays and QuadrantView uses compact options & container grid", () => {
    const toastView = render(
      <ToastBanner
        error="保存失败"
        toast="已添加到收集箱"
        onDismissError={() => {}}
        onDismissToast={() => {}}
      />
    );
    const alertWrapper = toastView.getByRole("alert").parentElement!;
    expect(alertWrapper.className).toContain("fixed");
    expect(alertWrapper.className).toContain("z-[70]");
    const statusEl = toastView.getByRole("status");
    expect(statusEl.className).toContain("z-[70]");
    expect(statusEl.className).toContain("env(safe-area-inset-bottom)");
    toastView.unmount();

    const quadView = render(
      <QuadrantView
        tasks={[baseTask]}
        lists={[listA]}
        selectedTaskId={null}
        syncStatus={null}
        onSelectTask={() => {}}
        onToggleComplete={async () => {}}
        onMovePriority={async () => true}
        onQuickAddToQuadrant={async () => true}
        onOpenMobileDrawer={() => {}}
        onOpenSync={() => {}}
      />
    );
    const select = quadView.getByLabelText("调整「初始任务」的象限") as HTMLSelectElement;
    expect(Array.from(select.options).map((o) => o.text)).toEqual(["I 象限", "II 象限", "III 象限", "IV 象限"]);
    expect(quadView.container.querySelector(".\\@container")).toBeTruthy();
  });

  test("resolveCreatedPlacementToast covers completed, active search, today without due date, and beyond-7-days placement", () => {
    expect(resolveCreatedPlacementToast({ kind: "tasks", view: "completed" }, "", {})).toBe("已添加到收集箱");
    expect(resolveCreatedPlacementToast({ kind: "tasks", view: "today" }, "关键词", {})).toBe("已添加到收集箱");
    expect(resolveCreatedPlacementToast({ kind: "tasks", view: "today" }, "", {})).toBe("已添加到收集箱（未设截止日期）");
    expect(resolveCreatedPlacementToast({ kind: "tasks", view: "today" }, "", { dueAtMs: endOfDayMs(0) })).toBeNull();
    expect(resolveCreatedPlacementToast({ kind: "tasks", view: "today" }, "", { dueAtMs: endOfDayMs(1) })).toBe("已添加到「明天」");
    expect(resolveCreatedPlacementToast({ kind: "tasks", view: "next7" }, "", {})).toBe("已添加到收集箱（未设截止日期）");
    expect(resolveCreatedPlacementToast({ kind: "tasks", view: "next7" }, "", { dueAtMs: endOfDayMs(10) })).toContain("已添加到");
    // Calendar quick-add placement feedback when inline date shifts date or drops selected time-block slot.
    const todayDue = endOfDayMs(0);
    const tomorrowDue = endOfDayMs(1);
    const todaySlotStart = new Date(todayDue).setHours(14, 0, 0, 0);
    expect(
      resolveCreatedPlacementToast(
        { kind: "calendar" },
        "",
        { dueAtMs: tomorrowDue },
        { defaultDueAtMs: todayDue, defaultDueAllDay: true }
      )
    ).toBe("已添加到「明天」");
    expect(
      resolveCreatedPlacementToast(
        { kind: "calendar" },
        "",
        { dueAtMs: tomorrowDue },
        { defaultDueAtMs: todaySlotStart + 60 * 60_000, defaultStartAtMs: todaySlotStart, defaultDurationMin: 60 }
      )
    ).toBe("已添加到「明天」（全天，未沿用所选时段）");
    expect(
      resolveCreatedPlacementToast(
        { kind: "calendar" },
        "",
        { dueAtMs: todaySlotStart + 60 * 60_000, startAtMs: todaySlotStart, durationMin: 60 },
        { defaultDueAtMs: todaySlotStart + 60 * 60_000, defaultStartAtMs: todaySlotStart, defaultDurationMin: 60 }
      )
    ).toBeNull();
  });

  test("Redesigned UX behaviors: dynamic empty detail, done-task focus hide, retryable toast, preview chips, viewKey reset, idle pomodoro, and user-facing sync copy", () => {
    const emptyDetail = render(<TaskDetailPane {...makeDetailProps(baseDetail, async () => true)} detail={null} />);
    expect(emptyDetail.container.innerHTML).toBe("");
    emptyDetail.unmount();

    const doneDetail = render(
      <TaskDetailPane {...makeDetailProps({ ...baseDetail, status: "done" }, async () => true)} />
    );
    expect(doneDetail.queryByRole("button", { name: "专注" })).toBeNull();
    doneDetail.unmount();

    const nonRetryToast = render(
      <ToastBanner error="校验失败" toast={null} onDismissError={() => {}} onDismissToast={() => {}} />
    );
    expect(nonRetryToast.queryByRole("button", { name: "重试" })).toBeNull();
    nonRetryToast.unmount();

    const retryToast = render(
      <ToastBanner error="加载失败" toast={null} onDismissError={() => {}} onRetry={() => {}} onDismissToast={() => {}} />
    );
    expect(retryToast.getByRole("button", { name: "重试" })).toBeTruthy();
    retryToast.unmount();

    const listView = render(
      <TaskListPane
        viewKey="today"
        title="今天"
        isTodayView={true}
        isCompletedView={false}
        searchQuery=""
        onClearSearch={() => {}}
        tasks={[]}
        lists={[listA]}
        tags={[tagA]}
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
    fireEvent.click(listView.getByRole("button", { name: /默认截止日期：今天/ }));
    fireEvent.click(listView.getByRole("menuitemradio", { name: "明天" }));
    expect(listView.getByRole("button", { name: /默认截止日期：明天/ }).textContent).toContain("明天");
    fireEvent.change(listView.getByLabelText("添加任务到今天"), { target: { value: "整理方案 !高 #评审 下周" } });
    expect(listView.getByText("高优先级")).toBeTruthy();
    expect(listView.getByText("#评审")).toBeTruthy();
    expect(listView.getByText("下周")).toBeTruthy();

    listView.rerender(
      <TaskListPane
        viewKey="inbox"
        title="收集箱"
        isTodayView={false}
        isCompletedView={false}
        searchQuery=""
        onClearSearch={() => {}}
        tasks={[]}
        lists={[listA]}
        tags={[tagA]}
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
    expect(listView.getByRole("button", { name: /默认截止日期：日期/ }).textContent).toContain("日期");
    listView.unmount();

    const pomoView = render(
      <PomodoroView
        snapshot={{
          phase: "focus",
          state: "idle",
          taskTitle: "上次已完成任务",
          plannedSec: 1500,
          remainingSec: 1500,
          completedCycles: 1,
          trayText: "",
        }}
        stats={{
          todaySec: 1500,
          todayCount: 1,
          weekSec: 1500,
          weekCount: 1,
          totalSec: 1500,
          totalCount: 1,
          recentSessions: [
            {
              id: "sess-1",
              taskId: "done-1",
              mode: "pomodoro",
              plannedSec: 1500,
              actualSec: 1500,
              status: "completed",
              startedAtMs: 1_700_000_000_000,
              endedAtMs: 1_700_001_500_000,
              updatedAtMs: 1_700_001_500_000,
              updatedByDevice: "dev-1",
              serverSeq: 0,
            },
          ],
        }}
        tasks={[]}
        knownTasks={[{ ...baseTask, id: "done-1", title: "历史已完成任务", status: "done" }]}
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
    expect(pomoView.queryByText(/关联任务：上次已完成任务/)).toBeNull();
    expect(pomoView.getByText(/历史已完成任务/)).toBeTruthy();
    pomoView.unmount();

    const syncPanel = render(
      <SyncStatusPanel
        status={{
          loggedIn: true,
          serverUrl: "https://sync.example.com",
          userEmail: "user@example.com",
          state: "idle",
          pendingCount: 0,
          lastSyncAtMs: 0,
          insecureHttpWarning: false,
        }}
        busy={false}
        err={null}
        onSyncNow={async () => {}}
        onLogout={async () => {}}
      />
    );
    expect(syncPanel.container.textContent).not.toContain("SQLite");
    expect(syncPanel.getByText("https://sync.example.com")).toBeTruthy();
    syncPanel.unmount();
  });

  test("AI shell wiring: shortcut conflict guards, resilient useAIConfig fallback, Sidebar AI entry, and conditional DetailHeader breakdown button", async () => {
    // 1) ⌘J / Ctrl+J shortcut guards against shift/alt/IME/blocked modal states
    expect(
      shouldHandleAIShortcut({ metaKey: true, ctrlKey: false, shiftKey: false, altKey: false, key: "j", isComposing: false, keyCode: 74 }, false)
    ).toBe(true);
    expect(
      shouldHandleAIShortcut({ metaKey: false, ctrlKey: true, shiftKey: false, altKey: false, key: "J", isComposing: false, keyCode: 74 }, false)
    ).toBe(true);
    expect(
      shouldHandleAIShortcut({ metaKey: true, ctrlKey: false, shiftKey: true, altKey: false, key: "j", isComposing: false, keyCode: 74 }, false)
    ).toBe(false);
    expect(
      shouldHandleAIShortcut({ metaKey: true, ctrlKey: false, shiftKey: false, altKey: true, key: "j", isComposing: false, keyCode: 74 }, false)
    ).toBe(false);
    expect(
      shouldHandleAIShortcut({ metaKey: true, ctrlKey: false, shiftKey: false, altKey: false, key: "j", isComposing: true, keyCode: 229 }, false)
    ).toBe(false);
    expect(
      shouldHandleAIShortcut({ metaKey: true, ctrlKey: false, shiftKey: false, altKey: false, key: "j", isComposing: false, keyCode: 74 }, true)
    ).toBe(false);

    // 2) Failed GetConfig falls back cleanly after rejection settles; inline loader runs once across rerenders
    let rejectCfg!: (err: Error) => void;
    const origDebug = console.debug;
    console.debug = () => {};
    try {
      function ConfigProbe() {
        const { config } = useAIConfig(
          () =>
            new Promise((_, reject) => {
              rejectCfg = reject;
            })
        );
        return <output data-testid="ai-state">{config.enabled ? "on" : "off"}</output>;
      }
      const cfgView = render(<ConfigProbe />);
      rejectCfg(new Error("keychain locked"));
      await Promise.resolve();
      await waitFor(() => expect(cfgView.getByTestId("ai-state").textContent).toBe("off"));
      cfgView.unmount();
    } finally {
      console.debug = origDebug;
    }

    const loadOnce = mock(async () => ({
      enabled: true,
      preset: "ollama" as const,
      baseUrl: "http://127.0.0.1:11434/v1",
      model: "qwen3:8b",
      hasApiKey: false,
    }));
    function SingleLoadProbe({ tick }: { tick: number }) {
      const { config } = useAIConfig(() => loadOnce());
      return <output data-testid="ai-loaded">{config.enabled ? `on-${tick}` : `off-${tick}`}</output>;
    }
    const singleView = render(<SingleLoadProbe tick={1} />);
    await waitFor(() => expect(singleView.getByTestId("ai-loaded").textContent).toBe("on-1"));
    singleView.rerender(<SingleLoadProbe tick={2} />);
    await waitFor(() => expect(singleView.getByTestId("ai-loaded").textContent).toBe("on-2"));
    expect(loadOnce).toHaveBeenCalledTimes(1);
    singleView.unmount();

    // 3) Sidebar optional AI entry invokes callback and closes mobile drawer
    const onOpenAI = mock(() => {});
    const onCloseMobile = mock(() => {});
    const sb = render(
      <Sidebar
        navMode={{ kind: "tasks", view: "today" }}
        onSelectNav={() => {}}
        searchQuery=""
        onSearchChange={() => {}}
        counts={null}
        lists={[listA]}
        tags={[tagA]}
        pomodoro={null}
        syncStatus={null}
        onOpenSync={() => {}}
        aiEnabled={false}
        onOpenAI={onOpenAI}
        onCreateList={async () => true}
        onUpdateList={async () => true}
        onRequestDeleteList={() => {}}
        onCreateTag={async () => tagA}
        onUpdateTag={async () => true}
        onRequestDeleteTag={() => {}}
        onCloseMobile={onCloseMobile}
      />
    );
    fireEvent.click(sb.getByRole("button", { name: /AI 助手/ }));
    expect(onOpenAI).toHaveBeenCalledTimes(1);
    expect(onCloseMobile).toHaveBeenCalledTimes(1);
    sb.unmount();

    // 4) TaskDetailPane renders "AI 拆解" ONLY when aiEnabled && task not done
    const onBreakdownTask = mock(() => {});
    const disabledPane = render(
      <TaskDetailPane {...makeDetailProps(baseDetail, async () => true)} aiEnabled={false} onBreakdownTask={onBreakdownTask} />
    );
    expect(disabledPane.queryByRole("button", { name: "AI 拆解" })).toBeNull();
    disabledPane.unmount();

    const donePane = render(
      <TaskDetailPane {...makeDetailProps({ ...baseDetail, status: "done" }, async () => true)} aiEnabled={true} onBreakdownTask={onBreakdownTask} />
    );
    expect(donePane.queryByRole("button", { name: "AI 拆解" })).toBeNull();
    donePane.unmount();

    const wontDoPane = render(
      <TaskDetailPane {...makeDetailProps({ ...baseDetail, status: "wont_do" }, async () => true)} aiEnabled={true} onBreakdownTask={onBreakdownTask} />
    );
    expect(wontDoPane.queryByRole("button", { name: "AI 拆解" })).toBeNull();
    wontDoPane.unmount();

    const activePane = render(
      <TaskDetailPane {...makeDetailProps(baseDetail, async () => true)} aiEnabled={true} onBreakdownTask={onBreakdownTask} />
    );
    fireEvent.click(activePane.getByRole("button", { name: "AI 拆解" }));
    expect(onBreakdownTask).toHaveBeenCalledWith("task-1", "初始任务");
    activePane.unmount();

    // 5) useDialogA11y excludes trailing controls inside closed <details> (and [hidden]),
    //    wrapping to <summary> when closed and reaching the trailing button once opened
    function SummaryDialogHarness() {
      const ref = useDialogA11y(true, () => {});
      return (
        <div ref={ref} role="dialog" aria-modal="true" tabIndex={-1}>
          <button type="button">关闭</button>
          <details data-testid="history-details">
            <summary>更早的变更记录</summary>
            <button type="button">撤销</button>
          </details>
          <button type="button" hidden>
            隐藏按钮
          </button>
        </div>
      );
    }
    const sumView = render(<SummaryDialogHarness />);
    const closeBtn = sumView.getByRole("button", { name: "关闭" });
    const summaryEl = sumView.getByText("更早的变更记录");
    const detailsEl = sumView.getByTestId("history-details") as HTMLDetailsElement;
    const undoInsideDetails = detailsEl.querySelector("button") as HTMLButtonElement;

    // Closed <details>: Shift+Tab from first wraps to <summary>, Tab from <summary> wraps to first
    closeBtn.focus();
    fireEvent.keyDown(window, { key: "Tab", shiftKey: true });
    expect(document.activeElement).toBe(summaryEl);
    fireEvent.keyDown(window, { key: "Tab" });
    expect(document.activeElement).toBe(closeBtn);

    // Opened <details>: Shift+Tab from first reaches the now-visible Undo button inside <details>
    detailsEl.open = true;
    closeBtn.focus();
    fireEvent.keyDown(window, { key: "Tab", shiftKey: true });
    expect(document.activeElement).toBe(undoInsideDetails);
    fireEvent.keyDown(window, { key: "Tab" });
    expect(document.activeElement).toBe(closeBtn);
    sumView.unmount();
  });

  test("useWorkspaceMutations.startFocusForTask guards active Pomodoro via ConfirmDialog, forwards custom duration, and preserves caller on failure", async () => {
    const runningSnap: Snapshot = {
      phase: "focus",
      state: "running",
      taskId: "other-task",
      taskTitle: "进行中的任务",
      plannedSec: 1500,
      remainingSec: 1200,
      completedCycles: 0,
      trayText: "20:00",
    };
    const nextSnap: Snapshot = { ...runningSnap, taskId: "task-1", taskTitle: "初始任务", plannedSec: 2100, remainingSec: 2100, trayText: "35:00" };
    const idleSnap: Snapshot = { ...runningSnap, state: "idle", taskId: "", taskTitle: "", trayText: "" };

    const mutablePomo = PomodoroService as unknown as {
      stop: () => Promise<Snapshot>;
      startFocus: (taskID: string, durationMin: number) => Promise<Snapshot>;
    };
    const origStop = mutablePomo.stop;
    const origStartFocus = mutablePomo.startFocus;
    let shouldFailStart = false;
    const stopSpy = mock(async () => idleSnap);
    const startSpy = mock(async (_taskId: string, _minutes: number) => {
      if (shouldFailStart) throw new Error("timer busy");
      return nextSnap;
    });
    mutablePomo.stop = stopSpy;
    mutablePomo.startFocus = startSpy;
    const setPomodoro = mock(() => {});
    const setNavMode = mock(() => {});
    const setError = mock((_msg: string | null, _retryable?: boolean) => {});
    const scheduleRefresh = mock(() => {});
    const onStarted = mock(() => {});
    let capturedConfirm: ConfirmRequest | null = null;

    const makeWs = (pomodoro: Snapshot | null) =>
      ({
        pomodoro,
        navMode: { kind: "tasks", view: "today" },
        searchQuery: "",
        selectedTaskId: null,
        setPomodoro,
        setNavMode,
        setError,
        showToast: () => {},
        scheduleRefresh,
        loadDetail: async () => {},
      }) as unknown as WorkspaceState;

    function FocusHarness({ pomodoro }: { pomodoro: Snapshot | null }) {
      const mut = useWorkspaceMutations(makeWs(pomodoro), (req) => {
        capturedConfirm = req;
      });
      return (
        <button type="button" onClick={() => mut.startFocusForTask("task-1", 35, onStarted)}>
          开始推荐专注
        </button>
      );
    }

    try {
      // 1) Active Pomodoro -> prompts ConfirmDialog, stops old timer before starting with custom 35 min
      const activeView = render(<FocusHarness pomodoro={runningSnap} />);
      fireEvent.click(activeView.getByRole("button", { name: "开始推荐专注" }));
      expect(capturedConfirm).not.toBeNull();
      expect(capturedConfirm!.title).toBe("切换番茄专注任务");
      expect(startSpy).toHaveBeenCalledTimes(0);

      await capturedConfirm!.onConfirm();
      expect(stopSpy).toHaveBeenCalledTimes(1);
      expect(startSpy).toHaveBeenCalledWith("task-1", 35);
      expect(setPomodoro).toHaveBeenCalledWith(nextSnap);
      expect(scheduleRefresh).toHaveBeenCalledTimes(1);
      expect(onStarted).toHaveBeenCalledTimes(1);
      expect(setNavMode).toHaveBeenCalledWith({ kind: "pomodoro" });
      activeView.unmount();

      // 2) Failed startFocus -> reports error and does NOT invoke onStarted or switch view
      shouldFailStart = true;
      const idleView = render(<FocusHarness pomodoro={idleSnap} />);
      fireEvent.click(idleView.getByRole("button", { name: "开始推荐专注" }));
      await waitFor(() => {
        const lastCall = setError.mock.calls[setError.mock.calls.length - 1];
        expect(String(lastCall?.[0] ?? "")).toContain("启动番茄专注失败");
        expect(lastCall?.[1]).toBe(false);
      });
      expect(onStarted).toHaveBeenCalledTimes(1);
      expect(setNavMode).toHaveBeenCalledTimes(1);
      idleView.unmount();
    } finally {
      mutablePomo.stop = origStop;
      mutablePomo.startFocus = origStartFocus;
    }
  });

  function createDeferredDraftHarness() {
    const calls: Array<{
      id: string;
      patch: TaskUpdateInput;
      resolve: (ok: boolean) => void;
      reject: (err: Error) => void;
    }> = [];
    const onUpdateTask = mock(
      (id: string, patch: TaskUpdateInput) =>
        new Promise<boolean>((resolve, reject) => {
          calls.push({ id, patch, resolve, reject });
        })
    );
    return { calls, onUpdateTask };
  }

  async function withOneShotFakeTimers(
    run: (ctx: { timers: Map<number, () => void>; flushTimers: () => Promise<void> }) => Promise<void>
  ) {
    const origSetTimeout = window.setTimeout;
    const origClearTimeout = window.clearTimeout;
    const timers = new Map<number, () => void>();
    let nextTimerId = 1;
    window.setTimeout = ((fn: TimerHandler) => {
      const id = nextTimerId++;
      if (typeof fn === "function") timers.set(id, fn as () => void);
      return id;
    }) as unknown as typeof window.setTimeout;
    window.clearTimeout = ((id: number) => {
      timers.delete(id);
    }) as unknown as typeof window.clearTimeout;
    const flushTimers = async () => {
      const snapshot = [...timers.entries()];
      for (const [id] of snapshot) timers.delete(id);
      await act(async () => {
        for (const [, fn] of snapshot) fn();
      });
    };
    try {
      await run({ timers, flushTimers });
    } finally {
      window.setTimeout = origSetTimeout;
      window.clearTimeout = origClearTimeout;
    }
  }

  test("TaskDetailPane serializes in-flight draft saves, preserves reverts & empty-notes restores, and shows saved notice when reverting to in-flight value", async () => {
    const { calls, onUpdateTask } = createDeferredDraftHarness();
    const detailA: TaskDetail = { ...baseDetail, id: "task-a", title: "任务A", notes: "原文A" };
    const view = render(<TaskDetailPane {...makeDetailProps(detailA, onUpdateTask)} />);
    const notesEl = view.getByLabelText("备注") as HTMLTextAreaElement;

    // 1) Revert "B" -> "A" while Save #1 ("B") is in-flight: Save #1 echo MUST NOT clobber "A", and Save #2 ("A") serializes
    fireEvent.change(notesEl, { target: { value: "修改B" } });
    fireEvent.blur(notesEl);
    expect(calls.length).toBe(1);
    expect(calls[0].patch).toEqual({ notes: "修改B" });

    fireEvent.change(notesEl, { target: { value: "原文A" } });
    fireEvent.blur(notesEl);
    expect(calls.length).toBe(1);
    view.rerender(<TaskDetailPane {...makeDetailProps({ ...detailA, notes: "修改B" }, onUpdateTask)} />);
    expect((view.getByLabelText("备注") as HTMLTextAreaElement).value).toBe("原文A");

    await act(async () => calls[0].resolve(true));
    await waitFor(() => expect(calls.length).toBe(2));
    expect(calls[1].id).toBe("task-a");
    expect(calls[1].patch).toEqual({ notes: "原文A" });
    await act(async () => calls[1].resolve(true));
    await waitFor(() => expect(view.getByText("已保存")).toBeTruthy());

    // 2) Clearing notes (sentNotes === "") while in-flight then restoring original text serializes Save #2
    view.rerender(<TaskDetailPane {...makeDetailProps(detailA, onUpdateTask)} />);
    fireEvent.change(notesEl, { target: { value: "" } });
    fireEvent.blur(notesEl);
    expect(calls.length).toBe(3);
    expect(calls[2].patch).toEqual({ notes: "" });

    fireEvent.change(notesEl, { target: { value: "原文A" } });
    fireEvent.blur(notesEl);
    expect(calls.length).toBe(3);
    view.rerender(<TaskDetailPane {...makeDetailProps({ ...detailA, notes: "" }, onUpdateTask)} />);
    expect((view.getByLabelText("备注") as HTMLTextAreaElement).value).toBe("原文A");
    await act(async () => calls[2].resolve(true));
    await waitFor(() => expect(calls.length).toBe(4));
    expect(calls[3].patch).toEqual({ notes: "原文A" });
    await act(async () => calls[3].resolve(true));

    // 3) Concurrent "C" -> back to "B" while Save #1 ("B") is in-flight displays "已保存" with zero redundant Save #2
    fireEvent.change(notesEl, { target: { value: "版本B" } });
    fireEvent.blur(notesEl); // calls[4]
    fireEvent.change(notesEl, { target: { value: "临时C" } });
    fireEvent.blur(notesEl);
    fireEvent.change(notesEl, { target: { value: "版本B" } });
    await act(async () => calls[4].resolve(true));
    expect(calls.length).toBe(5);
    await waitFor(() => expect(view.getByText("已保存")).toBeTruthy());
    view.unmount();
  });

  test("TaskDetailPane preserves A->B->A single-flight isolation without premature half-typed flush, handles onClose+unmount idempotency, and resets on detail=null", async () => {
    const { calls, onUpdateTask } = createDeferredDraftHarness();
    const detailA: TaskDetail = { ...baseDetail, id: "task-a", title: "任务A", notes: "原文A" };
    const detailB: TaskDetail = { ...baseDetail, id: "task-b", title: "任务B", notes: "原文B" };
    const view = render(<TaskDetailPane {...makeDetailProps(detailA, onUpdateTask)} />);

    // 1) Clean A->B->A switch while Save #1 is in-flight MUST NOT prematurely flush an unblurred half-typed title
    fireEvent.change(view.getByLabelText("备注"), { target: { value: "A-仅备注" } });
    fireEvent.blur(view.getByLabelText("备注")); // calls[0]
    expect(calls.length).toBe(1);
    view.rerender(<TaskDetailPane {...makeDetailProps(detailB, onUpdateTask)} />);
    view.rerender(<TaskDetailPane {...makeDetailProps(detailA, onUpdateTask)} />);
    fireEvent.change(view.getByLabelText("任务标题"), { target: { value: "半截标题" } });
    await act(async () => calls[0].resolve(true));
    expect(calls.length).toBe(1); // Half-typed title stays local until explicit blur!
    expect(view.queryByText("已保存")).toBeNull();
    fireEvent.change(view.getByLabelText("任务标题"), { target: { value: "任务A" } });

    // 2) Dirty A->B->A switch while Save #1 is in-flight preserves draft, avoids stale flicker, and drains via onClose+unmount idempotently
    fireEvent.change(view.getByLabelText("备注"), { target: { value: "A-第一版" } });
    fireEvent.blur(view.getByLabelText("备注")); // calls[1]
    fireEvent.change(view.getByLabelText("备注"), { target: { value: "A-第二版" } });
    view.rerender(<TaskDetailPane {...makeDetailProps(detailB, onUpdateTask)} />);
    expect(calls.length).toBe(2);
    expect((view.getByLabelText("备注") as HTMLTextAreaElement).value).toBe("原文B");

    view.rerender(<TaskDetailPane {...makeDetailProps(detailA, onUpdateTask)} />);
    expect((view.getByLabelText("备注") as HTMLTextAreaElement).value).toBe("A-第二版");
    fireEvent.change(view.getByLabelText("备注"), { target: { value: "A-最终版" } });
    fireEvent.blur(view.getByLabelText("备注"));
    expect(calls.length).toBe(2);

    const onClose = mock(() => view.unmount());
    view.rerender(<TaskDetailPane {...makeDetailProps(detailA, onUpdateTask)} onClose={onClose} />);
    fireEvent.click(view.getByRole("button", { name: "关闭详情" }));
    expect(calls.length).toBe(2);
    await act(async () => calls[1].resolve(true));
    await waitFor(() => expect(calls.length).toBe(3));
    expect(calls[2].id).toBe("task-a");
    expect(calls[2].patch).toEqual({ notes: "A-最终版" });
    await act(async () => calls[2].resolve(true));

    // 3) Clearing detail to null flushes dirty draft cleanly and resets active state
    const view2 = render(<TaskDetailPane {...makeDetailProps(detailB, onUpdateTask)} />);
    fireEvent.change(view2.getByLabelText("备注"), { target: { value: "空前草稿" } });
    view2.rerender(<TaskDetailPane {...makeDetailProps(detailB, onUpdateTask)} detail={null} />);
    expect(calls.length).toBe(4);
    expect(calls[3].id).toBe("task-b");
    expect(calls[3].patch).toEqual({ notes: "空前草稿" });
    await act(async () => calls[3].resolve(true));
    view2.unmount();
  });

  test("TaskDetailPane reconciles idle external sync, blank-title in-flight restore, cross-field refreshes, and delayed React 19 echoes for both title and notes", async () => {
    const { calls, onUpdateTask } = createDeferredDraftHarness();
    const initial: TaskDetail = { ...baseDetail, id: "task-sync", title: "原标题", notes: "原备注" };
    const view = render(<TaskDetailPane {...makeDetailProps(initial, onUpdateTask)} />);
    const titleEl = view.getByLabelText("任务标题") as HTMLTextAreaElement;
    const notesEl = view.getByLabelText("备注") as HTMLTextAreaElement;

    // 1) Idle revert & blank-title blur keep external sync open
    fireEvent.change(notesEl, { target: { value: "临时改动" } });
    fireEvent.change(notesEl, { target: { value: "原备注" } });
    fireEvent.change(titleEl, { target: { value: "   " } });
    fireEvent.blur(titleEl);
    expect(titleEl.value).toBe("原标题");
    view.rerender(<TaskDetailPane {...makeDetailProps({ ...initial, title: "外部同步标题", notes: "外部同步备注" }, onUpdateTask)} />);
    expect(titleEl.value).toBe("外部同步标题");
    expect(notesEl.value).toBe("外部同步备注");

    // 2) Single-field external sync during title save, blank-title restore to effectiveTitle, and savedNotice gating
    fireEvent.change(titleEl, { target: { value: "在飞新标题" } });
    fireEvent.blur(titleEl); // calls[0]
    view.rerender(<TaskDetailPane {...makeDetailProps({ ...initial, title: "外部旧标题", notes: "并行外部备注" }, onUpdateTask)} />);
    expect(titleEl.value).toBe("在飞新标题");
    expect(notesEl.value).toBe("并行外部备注");

    fireEvent.change(titleEl, { target: { value: "   " } });
    fireEvent.blur(titleEl);
    expect(titleEl.value).toBe("在飞新标题");
    await act(async () => calls[0].resolve(true));
    await waitFor(() => expect(view.getByText("已保存")).toBeTruthy());

    // Saving notes while title is blank clears stale "已保存" and MUST NOT display "已保存"
    fireEvent.change(titleEl, { target: { value: "   " } });
    expect(view.queryByText("已保存")).toBeNull();
    fireEvent.change(notesEl, { target: { value: "仅改备注" } });
    fireEvent.blur(notesEl); // calls[1]
    await act(async () => calls[1].resolve(true));
    expect(view.queryByText("已保存")).toBeNull();
    fireEvent.change(titleEl, { target: { value: "在飞新标题" } });

    // 3) Cross-field prop refreshes protect BOTH confirmed title (when notes changes) and confirmed notes (when title changes)
    view.rerender(<TaskDetailPane {...makeDetailProps({ ...initial, title: "外部旧标题", notes: "跨字段外部备注" }, onUpdateTask)} />);
    expect(titleEl.value).toBe("在飞新标题");
    expect(notesEl.value).toBe("跨字段外部备注");
    fireEvent.change(notesEl, { target: { value: "已确认新备注" } });
    fireEvent.blur(notesEl); // calls[2]
    await act(async () => calls[2].resolve(true));
    view.rerender(<TaskDetailPane {...makeDetailProps({ ...initial, title: "跨字段外部标题", notes: "跨字段外部备注" }, onUpdateTask)} />);
    expect(titleEl.value).toBe("跨字段外部标题");
    expect(notesEl.value).toBe("已确认新备注");

    // 4) Delayed React 19 Save #1 prop echoes after chained Save #2 are suppressed for BOTH title and notes, then external sync resumes
    fireEvent.change(titleEl, { target: { value: "标题B" } });
    fireEvent.blur(titleEl); // calls[3]
    fireEvent.change(titleEl, { target: { value: "标题C" } });
    fireEvent.blur(titleEl);
    await act(async () => calls[3].resolve(true));
    await waitFor(() => expect(calls.length).toBe(5));
    await act(async () => calls[4].resolve(true));
    view.rerender(<TaskDetailPane {...makeDetailProps({ ...initial, title: "标题B", notes: "跨字段外部备注" }, onUpdateTask)} />);
    expect(titleEl.value).toBe("标题C");
    view.rerender(<TaskDetailPane {...makeDetailProps({ ...initial, title: "标题C", notes: "已确认新备注" }, onUpdateTask)} />);
    view.rerender(<TaskDetailPane {...makeDetailProps({ ...initial, title: "标题B", notes: "已确认新备注" }, onUpdateTask)} />);
    expect(titleEl.value).toBe("标题B");

    fireEvent.change(notesEl, { target: { value: "备注B" } });
    fireEvent.blur(notesEl); // calls[5]
    fireEvent.change(notesEl, { target: { value: "备注C" } });
    fireEvent.blur(notesEl);
    await act(async () => calls[5].resolve(true));
    await waitFor(() => expect(calls.length).toBe(7));
    await act(async () => calls[6].resolve(true));
    view.rerender(<TaskDetailPane {...makeDetailProps({ ...initial, title: "标题B", notes: "备注B" }, onUpdateTask)} />);
    expect(notesEl.value).toBe("备注C");
    view.rerender(<TaskDetailPane {...makeDetailProps({ ...initial, title: "标题B", notes: "备注C" }, onUpdateTask)} />);
    view.rerender(<TaskDetailPane {...makeDetailProps({ ...initial, title: "标题B", notes: "备注B" }, onUpdateTask)} />);
    expect(notesEl.value).toBe("备注B");
    view.unmount();
  });

  test("TaskDetailPane clears stale echo sets after React 19 batched A->''->A reverts and prop-before-resolve A->B->C chains so later external sync applies", async () => {
    const { calls, onUpdateTask } = createDeferredDraftHarness();
    const initial: TaskDetail = { ...baseDetail, id: "task-stale", title: "A", notes: "Original" };
    const view = render(<TaskDetailPane {...makeDetailProps(initial, onUpdateTask)} />);
    const titleEl = view.getByLabelText("任务标题") as HTMLTextAreaElement;
    const notesEl = view.getByLabelText("备注") as HTMLTextAreaElement;

    // 1) F-1 Path A (T2 post-resolve batch): Original -> "" -> Original where React 19 batches setDetail("") + setDetail("Original")
    fireEvent.change(notesEl, { target: { value: "" } });
    fireEvent.blur(notesEl); // calls[0]
    fireEvent.change(notesEl, { target: { value: "Original" } });
    fireEvent.blur(notesEl);
    await act(async () => calls[0].resolve(true));
    await waitFor(() => expect(calls.length).toBe(2));
    await act(async () => calls[1].resolve(true));
    // Batched fresh detail object commits with notes still "Original" -> MUST clear stale ""
    view.rerender(<TaskDetailPane {...makeDetailProps({ ...initial, notes: "Original" }, onUpdateTask)} />);
    // Subsequent genuine external sync / CLI / AI clear to "" MUST apply!
    view.rerender(<TaskDetailPane {...makeDetailProps({ ...initial, notes: "" }, onUpdateTask)} />);
    expect(notesEl.value).toBe("");

    // 2) F-1 Path A (T2 in-flight commit variant): "" -> "Temp" -> "" where fresh detail("") commits BEFORE Save #2 resolves
    fireEvent.change(notesEl, { target: { value: "Temp" } });
    fireEvent.blur(notesEl); // calls[2]
    fireEvent.change(notesEl, { target: { value: "" } });
    fireEvent.blur(notesEl);
    await act(async () => calls[2].resolve(true));
    await waitFor(() => expect(calls.length).toBe(4));
    view.rerender(<TaskDetailPane {...makeDetailProps({ ...initial, notes: "" }, onUpdateTask)} />);
    await act(async () => calls[3].resolve(true));
    view.rerender(<TaskDetailPane {...makeDetailProps({ ...initial, notes: "Temp" }, onUpdateTask)} />);
    expect(notesEl.value).toBe("Temp");

    // 3) F-1 Path B (T3): A -> B -> C where prop "B" commits before Save #1 resolves, and prop "C" commits before Save #2 resolves
    fireEvent.change(titleEl, { target: { value: "B" } });
    fireEvent.blur(titleEl); // calls[4]
    fireEvent.change(titleEl, { target: { value: "C" } });
    fireEvent.blur(titleEl);
    view.rerender(<TaskDetailPane {...makeDetailProps({ ...initial, title: "B", notes: "Temp" }, onUpdateTask)} />);
    await act(async () => calls[4].resolve(true));
    await waitFor(() => expect(calls.length).toBe(6));
    view.rerender(<TaskDetailPane {...makeDetailProps({ ...initial, title: "C", notes: "Temp" }, onUpdateTask)} />);
    await act(async () => calls[5].resolve(true));
    // Later external sync / AI undo back to "B" MUST apply!
    view.rerender(<TaskDetailPane {...makeDetailProps({ ...initial, title: "B", notes: "Temp" }, onUpdateTask)} />);
    expect(titleEl.value).toBe("B");

    // 4) F-1 Path B variant where Save #1 echo "B" did NOT commit before Save #1 resolved, then prop "C" commits before Save #2 resolves
    fireEvent.change(titleEl, { target: { value: "D" } });
    fireEvent.blur(titleEl); // calls[6]
    fireEvent.change(titleEl, { target: { value: "E" } });
    fireEvent.blur(titleEl);
    await act(async () => calls[6].resolve(true));
    await waitFor(() => expect(calls.length).toBe(8));
    view.rerender(<TaskDetailPane {...makeDetailProps({ ...initial, title: "E", notes: "Temp" }, onUpdateTask)} />);
    await act(async () => calls[7].resolve(true));
    view.rerender(<TaskDetailPane {...makeDetailProps({ ...initial, title: "D", notes: "Temp" }, onUpdateTask)} />);
    expect(titleEl.value).toBe("D");
    view.unmount();
  });

  test("TaskDetailPane recovers from rejections, cancels debounce on failed blur, debounces empty-notes restores, and prevents duplicate failure loops", async () => {
    await withOneShotFakeTimers(async ({ timers, flushTimers }) => {
      const { calls, onUpdateTask } = createDeferredDraftHarness();
      const initial: TaskDetail = { ...baseDetail, id: "task-err", title: "原标题", notes: "初始备注" };
      const view = render(<TaskDetailPane {...makeDetailProps(initial, onUpdateTask)} />);
      const notesEl = view.getByLabelText("备注") as HTMLTextAreaElement;

      // 1) Rejected save cancels debounce (zero ghost retry) and does not deadlock queue
      fireEvent.change(notesEl, { target: { value: "将失败的备注" } });
      expect(timers.size).toBe(1);
      fireEvent.blur(notesEl); // calls[0]
      expect(timers.size).toBe(0);
      await act(async () => calls[0].reject(new Error("sqlite busy")));
      await flushTimers();
      expect(calls.length).toBe(1);

      fireEvent.blur(notesEl); // calls[1] explicit retry succeeds + savedNotice auto-hides via timer
      expect(calls.length).toBe(2);
      await act(async () => calls[1].resolve(true));
      await waitFor(() => expect(view.getByText("已保存")).toBeTruthy());
      expect(timers.size).toBe(1);
      await flushTimers();
      expect(view.queryByText("已保存")).toBeNull();

      // 2) Debounce-without-blur restore after clearing notes to "" verifies effectiveNotes ?? (not ||)
      fireEvent.change(notesEl, { target: { value: "" } });
      fireEvent.blur(notesEl); // calls[2] (sentNotes === "")
      expect(calls[2].patch).toEqual({ notes: "" });
      fireEvent.change(notesEl, { target: { value: "将失败的备注" } }); // Revert without blur!
      expect(timers.size).toBe(1);
      await act(async () => calls[2].resolve(true));
      await flushTimers();
      expect(calls.length).toBe(4);
      expect(calls[3].patch).toEqual({ notes: "将失败的备注" });
      await act(async () => calls[3].resolve(true));
      await flushTimers();

      // 3) In-flight failure with repeated blur of same patch (both unchanged & reverted-to-same) MUST NOT auto-retry
      fireEvent.change(notesEl, { target: { value: "失败版本1" } });
      fireEvent.blur(notesEl); // calls[4]
      fireEvent.blur(notesEl); // Duplicate blur with identical patch
      fireEvent.change(notesEl, { target: { value: "临时不同" } });
      fireEvent.blur(notesEl); // Marks pendingFlush = true
      fireEvent.change(notesEl, { target: { value: "失败版本1" } }); // Reverted back to exact failed patch -> isSamePatch blocks auto-retry!
      await act(async () => calls[4].resolve(false));
      expect(calls.length).toBe(5);

      // 4) In-flight failure with a DIFFERENT newer patch blurred tries newer patch once with no infinite loop
      fireEvent.blur(notesEl); // calls[5] ("失败版本1")
      fireEvent.change(notesEl, { target: { value: "更新版本2" } });
      fireEvent.blur(notesEl);
      await act(async () => calls[5].resolve(false));
      await waitFor(() => expect(calls.length).toBe(7));
      expect(calls[6].patch).toEqual({ notes: "更新版本2" });
      await act(async () => calls[6].resolve(false));
      expect(calls.length).toBe(7);
      view.unmount();
    });
  });

  test("Sidebar search input prevents IME composition Enter submission while preserving normal Enter submit", () => {
    const onCloseMobile = mock(() => {});
    const onSearchChange = mock((_q: string) => {});
    const view = render(
      <Sidebar
        navMode={{ kind: "tasks", view: "today" }}
        onSelectNav={() => {}}
        searchQuery="测试"
        onSearchChange={onSearchChange}
        counts={null}
        lists={[listA]}
        tags={[tagA]}
        pomodoro={null}
        syncStatus={null}
        onOpenSync={() => {}}
        onCreateList={async () => true}
        onUpdateList={async () => true}
        onRequestDeleteList={() => {}}
        onCreateTag={async () => undefined}
        onUpdateTag={async () => true}
        onRequestDeleteTag={() => {}}
        onCloseMobile={onCloseMobile}
      />
    );
    try {
      const input = view.getByLabelText("搜索任务") as HTMLInputElement;
      const form = input.closest("form")!;

      // Active IME Enter (standard isComposing + keyCode 229) must call preventDefault() -> returns false
      expect(fireEvent.keyDown(input, { key: "Enter", isComposing: true, keyCode: 229 })).toBe(false);
      // WebKit/Safari fallback (keyCode 229 without isComposing) must also call preventDefault() -> returns false
      expect(fireEvent.keyDown(input, { key: "Enter", keyCode: 229 })).toBe(false);
      // Normal Enter outside IME composition must NOT be prevented -> returns true
      expect(fireEvent.keyDown(input, { key: "Enter", isComposing: false, keyCode: 13 })).toBe(true);
      // Non-Enter key during IME composition must NOT be prevented -> returns true
      expect(fireEvent.keyDown(input, { key: "a", isComposing: true, keyCode: 229 })).toBe(true);

      // Normal form submit still closes mobile drawer
      fireEvent.submit(form);
      expect(onCloseMobile).toHaveBeenCalledTimes(1);
    } finally {
      view.unmount();
    }
  });

  test("Sidebar shows pending AI badge when proposal is unapplied and desktop task selection blocks silently switching during AI busy", () => {
    expect(resolveDesktopTaskSelect("t1", false, true, true)).toBe("block_busy");
    expect(resolveDesktopTaskSelect("t1", false, true, false)).toBe("close_ai_and_select");
    expect(resolveDesktopTaskSelect("t1", true, true, true)).toBe("select");
    expect(resolveDesktopTaskSelect(null, false, true, true)).toBe("select");

    const view = render(
      <Sidebar
        navMode={{ kind: "tasks", view: "today" }}
        onSelectNav={() => {}}
        searchQuery=""
        onSearchChange={() => {}}
        counts={null}
        lists={[listA]}
        tags={[tagA]}
        pomodoro={null}
        syncStatus={null}
        aiEnabled={true}
        aiOpen={false}
        aiHasPending={true}
        onOpenAI={() => {}}
        onOpenSync={() => {}}
        onCreateList={async () => true}
        onUpdateList={async () => true}
        onRequestDeleteList={() => {}}
        onCreateTag={async () => undefined}
        onUpdateTag={async () => true}
        onRequestDeleteTag={() => {}}
      />
    );
    expect(view.getByText("待确认")).toBeTruthy();
    view.unmount();
  });
});
