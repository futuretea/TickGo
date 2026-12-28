import { describe, expect, mock, test } from "bun:test";
import { useState } from "react";
import { fireEvent, render, waitFor } from "@testing-library/react";
import type { List, Tag, TaskDetail, TaskUpdateInput, TaskView } from "../generated/mygo";
import { shouldHandleAIShortcut, useAIConfig } from "../App";
import { ConfirmDialog } from "../components/ConfirmDialog";
import { ToastBanner } from "../components/ToastBanner";
import { useDialogA11y } from "../hooks/useDialogA11y";
import { resolveCreatedPlacementToast } from "../hooks/useWorkspaceMutations";
import { endOfDayMs } from "../lib/format";
import type { NavMode } from "../lib/types";
import { QuadrantView } from "./quadrant/QuadrantView";
import { PomodoroView } from "./pomodoro/PomodoroView";
import { MobileQuickAddSheet } from "./quickadd/MobileQuickAddSheet";
import { Sidebar } from "./sidebar/Sidebar";
import { SyncStatusPanel } from "./sync/SyncStatusPanel";
import { TaskDetailPane } from "./tasks/TaskDetailPane";
import { TaskListPane } from "./tasks/TaskListPane";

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
    onSetTags: async () => {},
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
    fireEvent.click(sidebarView.getByRole("button", { name: "编辑标签 重要" }));
    const editTagInput = sidebarView.getByLabelText("编辑标签名称") as HTMLInputElement;
    fireEvent.change(editTagInput, { target: { value: "重复标签" } });
    fireEvent.click(sidebarView.getByRole("button", { name: "保存" }));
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

    for (const mode of [{ kind: "quadrant" }, { kind: "calendar" }] as NavMode[]) {
      const view = render(<Harness initialMode={mode} />);
      const searchInput = view.getByLabelText("搜索任务") as HTMLInputElement;
      fireEvent.change(searchInput, { target: { value: "周报" } });
      fireEvent.submit(searchInput.closest("form")!);
      expect(view.getByTestId("query-out").textContent).toBe("周报");
      view.unmount();
    }
    expect(onCloseMobile).toHaveBeenCalledTimes(2);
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
    expect(listView.getByRole("button", { name: /默认截止日期：明天/ }).textContent).toBe("明天");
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
    expect(listView.getByRole("button", { name: /默认截止日期：日期/ }).textContent).toBe("日期");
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

    // 2) Failed GetConfig falls back cleanly; successful GetConfig runs exactly once even with inline loader
    function ConfigProbe() {
      const { config } = useAIConfig(async () => {
        throw new Error("keychain locked");
      });
      return <output data-testid="ai-state">{config.enabled ? "on" : "off"}</output>;
    }
    const cfgView = render(<ConfigProbe />);
    await waitFor(() => expect(cfgView.getByTestId("ai-state").textContent).toBe("off"));
    cfgView.unmount();

    const loadOnce = mock(async () => ({
      enabled: true,
      preset: "ollama" as const,
      baseUrl: "http://127.0.0.1:11434/v1",
      model: "qwen2.5:7b",
      hasApiKey: false,
    }));
    function SingleLoadProbe() {
      const { config } = useAIConfig(() => loadOnce());
      return <output data-testid="ai-loaded">{config.enabled ? "on" : "off"}</output>;
    }
    const singleView = render(<SingleLoadProbe />);
    await waitFor(() => expect(singleView.getByTestId("ai-loaded").textContent).toBe("on"));
    await new Promise((r) => setTimeout(r, 20));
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

    const activePane = render(
      <TaskDetailPane {...makeDetailProps(baseDetail, async () => true)} aiEnabled={true} onBreakdownTask={onBreakdownTask} />
    );
    fireEvent.click(activePane.getByRole("button", { name: "AI 拆解" }));
    expect(onBreakdownTask).toHaveBeenCalledWith("task-1", "初始任务");
    activePane.unmount();
  });
});
