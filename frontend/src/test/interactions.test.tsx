import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { describe, expect, mock, test } from "bun:test";
import { act, fireEvent, render, waitFor } from "@testing-library/react";
import {
  AppService,
  ListService,
  PomodoroService,
  SyncService,
  TagService,
  TaskService,
  events,
  type List,
  type Priority,
  type Snapshot,
  type Status as SyncStatus,
  type Subtask,
  type Tag,
  type TaskDetail,
  type TaskFilter,
  type TaskUpdateInput,
  type TaskView,
} from "../generated/mygo";
import { MobileNav } from "../components/MobileNav";
import { MobileSyncButton } from "../components/MobileSyncButton";
import { TaskCheckButton } from "../components/TaskCheckButton";
import { ToastBanner } from "../components/ToastBanner";
import { PomodoroView } from "../features/pomodoro/PomodoroView";
import { QuadrantView } from "../features/quadrant/QuadrantView";
import { QuickAddPanel } from "../features/quickadd/QuickAddPanel";
import { Sidebar } from "../features/sidebar/Sidebar";
import { SyncModal, SyncSettingsContent } from "../features/sync/SyncModal";
import { SubtaskSection } from "../features/tasks/SubtaskSection";
import { TagPickerSection } from "../features/tasks/TagPickerSection";
import { TaskDetailPane } from "../features/tasks/TaskDetailPane";
import { TaskListPane } from "../features/tasks/TaskListPane";
import { useDialogA11y } from "../hooks/useDialogA11y";
import { buildTaskFilter, useWorkspace, type WorkspaceState } from "../hooks/useWorkspace";
import { getActiveQuickAddDefaults, useWorkspaceMutations } from "../hooks/useWorkspaceMutations";
import { endOfDayMs } from "../lib/date";
import type { ToastMessage } from "../lib/types";

const listA: List = {
  id: "list-1",
  name: "工作",
  color: "#1f5fe0",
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

const taskA: TaskView = {
  id: "task-1",
  listId: "list-1",
  title: "完成架构设计",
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

const subA: Subtask = {
  id: "sub-1",
  taskId: "task-1",
  title: "梳理接口契约",
  done: false,
  sortOrder: 1,
  updatedAtMs: 1,
  updatedByDevice: "dev-1",
  serverSeq: 0,
};

const detailA: TaskDetail = {
  ...taskA,
  notes: "",
  recurrenceRule: "",
  subtasks: [subA],
};

function makeDragDataTransfer(taskId: string) {
  const store: Record<string, string> = { "text/plain": taskId };
  return {
    effectAllowed: "move",
    setData: (k: string, v: string) => {
      store[k] = v;
    },
    getData: (k: string) => store[k] ?? "",
  };
}

function hexToRgb(hex: string): [number, number, number] {
  const h = hex.replace("#", "");
  return [parseInt(h.slice(0, 2), 16), parseInt(h.slice(2, 4), 16), parseInt(h.slice(4, 6), 16)];
}

function contrastRatio(fg: [number, number, number], bg: [number, number, number]): number {
  const lum = (rgb: [number, number, number]) => {
    const [r, g, b] = rgb.map((c) => {
      const s = c / 255;
      return s <= 0.03928 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4;
    });
    return 0.2126 * r + 0.7152 * g + 0.0722 * b;
  };
  const [l1, l2] = [lum(fg), lum(bg)].sort((a, b) => b - a);
  return (l1 + 0.05) / (l2 + 0.05);
}

describe("Core interactive flows & UX regressions", () => {
  test("QuadrantView reprioritizes via select & drag-drop, clears drag state onDrop without dragend, and reflects completingIds/aria-current", async () => {
    const onMovePriority = mock(async (_id: string, _p: Priority) => true);
    const onQuickAdd = mock(async () => true);

    const view = render(
      <QuadrantView
        tasks={[taskA]}
        lists={[listA]}
        selectedTaskId="task-1"
        completingIds={new Set(["task-1"])}
        syncStatus={null}
        onSelectTask={() => {}}
        onToggleComplete={async () => {}}
        onMovePriority={onMovePriority}
        onQuickAddToQuadrant={onQuickAdd}
        onOpenMobileDrawer={() => {}}
        onOpenSync={() => {}}
      />
    );

    // Selected row exposes aria-current and completingIds renders optimistic done state
    const taskBtn = view.getByRole("button", { name: /^完成架构设计/ });
    expect(taskBtn.getAttribute("aria-current")).toBe("true");
    expect(view.getByRole("button", { name: "标记「完成架构设计」为未完成" }).getAttribute("aria-pressed")).toBe("true");

    // Quick-add container uses high-contrast focus-within:ring-[var(--accent-focus)]
    const quadInput = view.getByLabelText("添加任务到重要且紧急");
    expect(quadInput.closest("form")!.className).toContain("focus-within:ring-[var(--accent-focus)]");

    // Select dropdown moves priority 3 -> 1
    fireEvent.change(view.getByLabelText("调整「完成架构设计」的象限"), { target: { value: "1" } });
    expect(onMovePriority).toHaveBeenCalledWith("task-1", 1);

    // Start dragging task-1 -> card shows opacity-45 and board applies select-none
    const draggableRow = taskBtn.closest('[draggable="true"]')!;
    const dt = makeDragDataTransfer("task-1");
    fireEvent.dragStart(draggableRow, { dataTransfer: dt });
    expect(draggableRow.className).toContain("opacity-45");
    expect(view.container.querySelector(".select-none")).not.toBeNull();

    // Same-quadrant drop (priority 3) is a no-op AND immediately clears drag state even without dragEnd
    const q1Card = view.getByText("重要且紧急").closest("div.rounded-2xl")!;
    fireEvent.drop(q1Card, { dataTransfer: dt });
    expect(onMovePriority).toHaveBeenCalledTimes(1);
    expect(draggableRow.className).not.toContain("opacity-45");
    expect(view.container.querySelector(".select-none")).toBeNull();

    // Cross-quadrant drop (priority 2) invokes onMovePriority and clears drag state without dragEnd
    fireEvent.dragStart(draggableRow, { dataTransfer: dt });
    expect(draggableRow.className).toContain("opacity-45");
    const q2Card = view.getByText("重要不紧急").closest("div.rounded-2xl")!;
    fireEvent.drop(q2Card, { dataTransfer: dt });
    expect(onMovePriority).toHaveBeenCalledWith("task-1", 2);
    expect(draggableRow.className).not.toContain("opacity-45");
    expect(view.container.querySelector(".select-none")).toBeNull();

    // Quadrant quick-add happy path clears draft on success
    fireEvent.change(quadInput, { target: { value: "修复线上告警" } });
    fireEvent.submit(quadInput.closest("form")!);
    await waitFor(() => {
      expect(onQuickAdd).toHaveBeenCalledWith(3, "修复线上告警", undefined);
      expect((quadInput as HTMLInputElement).value).toBe("");
    });
  });

  test("Sidebar exposes named aside landmark and covers List/Tag creation with color swatches, editing, and delete routing", async () => {
    const onCreateList = mock(async () => true);
    const onUpdateList = mock(async () => true);
    const onCreateTag = mock(async (name: string) => ({ ...tagA, id: "tag-2", name }));
    const onRequestDeleteTag = mock(() => {});

    const view = render(
      <Sidebar
        navMode={{ kind: "tasks", view: "today" }}
        onSelectNav={() => {}}
        searchQuery=""
        onSearchChange={() => {}}
        counts={{ inbox: 0, today: 1, next7Days: 1, all: 1, completed: 0, byList: { "list-1": 1 }, byTag: { "tag-1": 3 } }}
        lists={[listA]}
        tags={[tagA]}
        pomodoro={null}
        syncStatus={null}
        onOpenSync={() => {}}
        onCreateList={onCreateList}
        onUpdateList={onUpdateList}
        onRequestDeleteList={() => {}}
        onCreateTag={onCreateTag}
        onUpdateTag={async () => true}
        onRequestDeleteTag={onRequestDeleteTag}
      />
    );

    expect(view.getByRole("complementary", { name: "侧边导航栏" })).toBeTruthy();

    // Create custom list with pine-green swatch selected
    fireEvent.click(view.getByLabelText("新建清单"));
    const newListInput = view.getByLabelText("新清单名称");
    fireEvent.change(newListInput, { target: { value: "学习计划" } });
    const greenSwatch = view.getByLabelText("颜色：松绿");
    expect(greenSwatch.tagName).toBe("BUTTON");
    fireEvent.click(greenSwatch);
    expect(greenSwatch.getAttribute("aria-pressed")).toBe("true");
    fireEvent.submit(newListInput.closest("form")!);
    await waitFor(() => {
      expect(onCreateList).toHaveBeenCalledWith("学习计划", "#0f8a5f");
      expect(view.queryByLabelText("新清单名称") === null).toBe(true);
    });

    // Edit existing list name & color
    fireEvent.click(view.getByLabelText("编辑清单 工作"));
    const editListInput = view.getByLabelText("编辑清单名称");
    fireEvent.change(editListInput, { target: { value: "产品研发" } });
    fireEvent.click(view.getByLabelText("颜色：琥珀"));
    fireEvent.submit(editListInput.closest("form")!);
    await waitFor(() => {
      expect(onUpdateList).toHaveBeenCalledWith("list-1", "产品研发", "#d97706");
      expect(view.queryByLabelText("编辑清单名称") === null).toBe(true);
    });

    // Create tag & delete tag confirmation routing
    fireEvent.click(view.getByLabelText("新建标签"));
    const newTagInput = view.getByLabelText("新标签名称");
    fireEvent.change(newTagInput, { target: { value: "季度目标" } });
    fireEvent.submit(newTagInput.closest("form")!);
    await waitFor(() => {
      expect(onCreateTag).toHaveBeenCalledWith("季度目标");
      expect(view.queryByLabelText("新标签名称") === null).toBe(true);
    });

    fireEvent.click(view.getByLabelText("删除标签 重要"));
    expect(onRequestDeleteTag).toHaveBeenCalledWith("tag-1", "重要", 3);
  });

  test("SubtaskSection covers add, double-submit guard, failure draft retention, toggle, inline rename with Escape focus restore, and delete routing", async () => {
    let resolveAdd!: (ok: boolean) => void;
    const onCreateSubtask = mock(
      () =>
        new Promise<boolean>((resolve) => {
          resolveAdd = resolve;
        })
    );
    const onToggleSubtask = mock(async () => {});
    const onUpdateSubtaskTitle = mock(async (_tid: string, _sid: string, title: string) => title !== "冲突标题");
    const onRequestDeleteSubtask = mock(() => {});
    const onOuterDialogClose = mock(() => {});

    function DialogWrappedSubtasks() {
      const ref = useDialogA11y(true, onOuterDialogClose);
      return (
        <div ref={ref} role="dialog" aria-modal="true" tabIndex={-1}>
          <SubtaskSection
            taskId="task-1"
            subtasks={[subA]}
            doneCount={0}
            onCreateSubtask={onCreateSubtask}
            onToggleSubtask={onToggleSubtask}
            onUpdateSubtaskTitle={onUpdateSubtaskTitle}
            onRequestDeleteSubtask={onRequestDeleteSubtask}
          />
        </div>
      );
    }

    const view = render(<DialogWrappedSubtasks />);

    // 1) Toggle subtask checkbox
    fireEvent.click(view.getByRole("checkbox", { name: "完成子任务「梳理接口契约」" }));
    expect(onToggleSubtask).toHaveBeenCalledWith("task-1", "sub-1");

    // 2) Add subtask: double submit blocked while in-flight, failure preserves draft, retry success clears
    const addInput = view.getByLabelText("添加子任务") as HTMLInputElement;
    fireEvent.change(addInput, { target: { value: "补充单元测试" } });
    fireEvent.submit(addInput.closest("form")!);
    fireEvent.submit(addInput.closest("form")!);
    expect(onCreateSubtask).toHaveBeenCalledTimes(1);
    expect(onCreateSubtask).toHaveBeenCalledWith("task-1", "补充单元测试");

    resolveAdd(false);
    await waitFor(() => expect(addInput.value).toBe("补充单元测试"));

    fireEvent.submit(addInput.closest("form")!);
    resolveAdd(true);
    await waitFor(() => expect(addInput.value).toBe(""));

    // 3) Inline edit Escape cancels WITHOUT closing parent dialog AND restores focus to subtask row button
    fireEvent.click(view.getByRole("button", { name: "编辑子任务：梳理接口契约" }));
    const editInput = view.getByLabelText("编辑子任务标题") as HTMLInputElement;
    fireEvent.change(editInput, { target: { value: "临时取消的文案" } });
    fireEvent.keyDown(editInput, { key: "Escape" });
    await waitFor(() => {
      expect(view.queryByLabelText("编辑子任务标题") === null).toBe(true);
      expect(document.activeElement === view.getByRole("button", { name: "编辑子任务：梳理接口契约" })).toBe(true);
    });
    expect(onOuterDialogClose).toHaveBeenCalledTimes(0);

    // 4) Inline edit IME Enter is ignored; failed commit keeps input & draft; successful commit closes edit mode
    fireEvent.click(view.getByRole("button", { name: "编辑子任务：梳理接口契约" }));
    const editInput2 = view.getByLabelText("编辑子任务标题") as HTMLInputElement;
    fireEvent.change(editInput2, { target: { value: "冲突标题" } });
    fireEvent.keyDown(editInput2, { key: "Enter", keyCode: 229 });
    expect(onUpdateSubtaskTitle).toHaveBeenCalledTimes(0);

    fireEvent.blur(editInput2);
    await waitFor(() => {
      expect(onUpdateSubtaskTitle).toHaveBeenCalledWith("task-1", "sub-1", "冲突标题");
      expect((view.getByLabelText("编辑子任务标题") as HTMLInputElement).value).toBe("冲突标题");
    });

    fireEvent.change(editInput2, { target: { value: "确定后的子任务" } });
    fireEvent.keyDown(editInput2, { key: "Enter" });
    fireEvent.blur(editInput2);
    await waitFor(() => {
      expect(onUpdateSubtaskTitle).toHaveBeenCalledWith("task-1", "sub-1", "确定后的子任务");
      expect(view.queryByLabelText("编辑子任务标题") === null).toBe(true);
    });

    // 5) Delete routes to confirmation callback
    fireEvent.click(view.getByRole("button", { name: "删除子任务 梳理接口契约" }));
    expect(onRequestDeleteSubtask).toHaveBeenCalledWith("task-1", "sub-1", "梳理接口契约");
  });

  test("SyncModal covers login/register flows, busy lock on inputs & dismissal, localized sync errors, SyncStatusPanel actions, and MobileSyncButton indicators", async () => {
    let resolveLogin!: () => void;
    let rejectRegister!: (err: Error) => void;
    const onClose = mock(() => {});
    const onLogin = mock(
      () =>
        new Promise<void>((resolve) => {
          resolveLogin = resolve;
        })
    );
    const onRegister = mock(
      () =>
        new Promise<void>((_resolve, reject) => {
          rejectRegister = reject;
        })
    );
    const onSyncNow = mock(async () => {
      throw new Error("dial tcp 127.0.0.1:8080: connect: connection refused");
    });
    const onLogout = mock(async () => {});

    const view = render(
      <SyncModal
        open={true}
        status={null}
        onClose={onClose}
        onLogin={onLogin}
        onRegister={onRegister}
        onSyncNow={onSyncNow}
        onLogout={onLogout}
      />
    );

    expect(view.getByRole("group", { name: "账号认证方式" })).toBeTruthy();
    expect((view.getByLabelText("自建后端地址") as HTMLInputElement).value).toBe("");
    expect(view.getByText(/云同步完全可选/)).toBeTruthy();

    // Switch to register mode -> failure displays localized Chinese error (never Ollama) and releases busy lock
    fireEvent.click(view.getByRole("button", { name: "注册新账号" }));
    expect(view.getByRole("button", { name: "注册新账号" }).getAttribute("aria-pressed")).toBe("true");
    fireEvent.change(view.getByLabelText("自建后端地址"), { target: { value: "  https://sync.example.com  " } });
    fireEvent.change(view.getByLabelText("邮箱"), { target: { value: "  bob@example.com " } });
    fireEvent.change(view.getByLabelText("密码（至少 8 位）"), { target: { value: "password123" } });
    fireEvent.submit(view.getByLabelText("邮箱").closest("form")!);

    // While busy: inputs, mode tabs, Escape, and backdrop click are locked
    expect((view.getByLabelText("邮箱") as HTMLInputElement).disabled).toBe(true);
    expect((view.getByRole("button", { name: "登录已有账号" }) as HTMLButtonElement).disabled).toBe(true);
    fireEvent.keyDown(window, { key: "Escape" });
    fireEvent.click(view.getByRole("dialog").parentElement!);
    expect(onClose).toHaveBeenCalledTimes(0);

    rejectRegister(new Error("email already exists"));
    await waitFor(() => {
      expect(view.getByRole("alert").textContent).toContain("邮箱已注册");
      expect((view.getByLabelText("邮箱") as HTMLInputElement).disabled).toBe(false);
    });
    expect(onRegister).toHaveBeenCalledWith("https://sync.example.com", "bob@example.com", "password123");

    // Switch back to login -> trimmed args submitted and password cleared on success
    fireEvent.click(view.getByRole("button", { name: "登录已有账号" }));
    fireEvent.submit(view.getByLabelText("邮箱").closest("form")!);
    expect(onLogin).toHaveBeenCalledWith("https://sync.example.com", "bob@example.com", "password123");
    resolveLogin();
    await waitFor(() => {
      expect((view.getByLabelText("密码（至少 8 位）") as HTMLInputElement).value).toBe("");
    });

    // Logged-in SyncStatusPanel: localizes status.lastError & sync failure without Ollama, and supports logout
    const loggedInStatus: SyncStatus = {
      loggedIn: true,
      serverUrl: "https://sync.example.com",
      userEmail: "bob@example.com",
      state: "offline",
      pendingCount: 2,
      lastSyncAtMs: 0,
      lastError: "dial tcp 127.0.0.1:8080: connect: connection refused",
      insecureHttpWarning: false,
    };
    view.rerender(
      <SyncModal
        open={true}
        status={loggedInStatus}
        onClose={onClose}
        onLogin={onLogin}
        onRegister={onRegister}
        onSyncNow={onSyncNow}
        onLogout={onLogout}
      />
    );
    expect(view.getByText(/无法连接到同步服务器/)).toBeTruthy();
    expect(view.container.textContent).not.toContain("Ollama");

    fireEvent.click(view.getByRole("button", { name: "立即同步" }));
    await waitFor(() => {
      expect(onSyncNow).toHaveBeenCalledTimes(1);
      expect(view.getByRole("alert").textContent).toContain("无法连接到同步服务器");
      expect(view.getByRole("alert").textContent).not.toContain("Ollama");
    });

    fireEvent.click(view.getByRole("button", { name: "退出登录" }));
    await waitFor(() => expect(onLogout).toHaveBeenCalledTimes(1));
    view.unmount();

    // MobileSyncButton: default label stays exact "打开同步设置", offline/error expose accessible suffix
    const mb = render(<MobileSyncButton syncStatus={null} onClick={() => {}} />);
    expect(mb.getByRole("button", { name: "打开同步设置" })).toBeTruthy();
    mb.rerender(<MobileSyncButton syncStatus={loggedInStatus} onClick={() => {}} />);
    expect(mb.getByRole("button", { name: "打开同步设置（离线）" })).toBeTruthy();
    mb.unmount();

    // SyncSettingsContent wires "测试连接" to checkServerHealth, locks form while checking, and suppresses stale results
    let resolveHealth!: (res: { status: string; db: string; version: string; timeMs: number }) => void;
    const checkHealth = mock(
      (_url: string) =>
        new Promise<{ status: string; db: string; version: string; timeMs: number }>((resolve) => {
          resolveHealth = resolve;
        })
    );
    const syncContent = render(
      <SyncSettingsContent
        active={true}
        status={null}
        checkServerHealth={checkHealth}
        onLogin={onLogin}
        onRegister={onRegister}
        onSyncNow={onSyncNow}
        onLogout={onLogout}
      />
    );
    const testBtn = syncContent.getByRole("button", { name: "测试连接" }) as HTMLButtonElement;
    expect(testBtn.disabled).toBe(true);
    fireEvent.change(syncContent.getByLabelText("自建后端地址"), { target: { value: "https://sync.example.com" } });
    expect(testBtn.disabled).toBe(false);
    fireEvent.click(testBtn);
    fireEvent.click(testBtn);
    expect(checkHealth).toHaveBeenCalledTimes(1);
    expect((syncContent.getByLabelText("自建后端地址") as HTMLInputElement).disabled).toBe(true);
    expect((syncContent.getByRole("button", { name: "登录已有账号" }) as HTMLButtonElement).disabled).toBe(true);
    await act(async () => {
      resolveHealth({ status: "ok", db: "sqlite", version: "1.2.3", timeMs: 123 });
    });
    await waitFor(() => {
      expect(checkHealth).toHaveBeenCalledWith("https://sync.example.com");
      expect(syncContent.getByRole("status").textContent).toContain("自建后端连接正常");
      expect((syncContent.getByLabelText("自建后端地址") as HTMLInputElement).disabled).toBe(false);
    });
    syncContent.unmount();
  });

  test("PomodoroView covers start/break/pause/resume/stop controls, busy guard, stale-task fallback, and break-skip task+duration continuity", async () => {
    let resolveAction!: () => void;
    const onStartFocus = mock(
      (_taskId: string, _min: number) =>
        new Promise<void>((resolve) => {
          resolveAction = resolve;
        })
    );
    const onStartBreak = mock(async () => {});
    const onPause = mock(async () => {});
    const onResume = mock(async () => {});
    const onStop = mock(async () => {});

    const idleSnap: Snapshot = {
      phase: "focus",
      state: "idle",
      plannedSec: 1500,
      remainingSec: 1500,
      completedCycles: 0,
      trayText: "",
    };

    const view = render(
      <PomodoroView
        snapshot={idleSnap}
        stats={null}
        tasks={[taskA]}
        syncStatus={null}
        onStartFocus={onStartFocus}
        onStartBreak={onStartBreak}
        onPause={onPause}
        onResume={onResume}
        onStop={onStop}
        onOpenMobileDrawer={() => {}}
        onOpenSync={() => {}}
      />
    );

    // Select 45 min + taskA -> double click startFocus only fires once while busy
    fireEvent.click(view.getByRole("button", { name: "45 分钟" }));
    fireEvent.click(view.getByRole("button", { name: /关联专注任务/ }));
    fireEvent.click(view.getByRole("option", { name: /完成架构设计/ }));
    const startBtn = view.getByRole("button", { name: "开始专注" }) as HTMLButtonElement;
    fireEvent.click(startBtn);
    fireEvent.click(startBtn);
    expect(onStartFocus).toHaveBeenCalledTimes(1);
    expect(onStartFocus).toHaveBeenCalledWith("task-1", 45);
    expect(startBtn.disabled).toBe(true);
    await act(async () => {
      resolveAction();
    });
    await waitFor(() => expect(startBtn.disabled).toBe(false));

    // Short/long break buttons from idle focus
    fireEvent.click(view.getByRole("button", { name: "立即短休 5 分钟" }));
    await waitFor(() => expect(onStartBreak).toHaveBeenCalledWith(false));
    fireEvent.click(view.getByRole("button", { name: "立即长休 15 分钟" }));
    await waitFor(() => expect(onStartBreak).toHaveBeenCalledWith(true));

    // Running focus < 60s elapsed -> shows "关联任务：完成架构设计", Pause, and "结束计时"
    view.rerender(
      <PomodoroView
        snapshot={{
          phase: "focus",
          state: "running",
          taskId: "task-1",
          taskTitle: "完成架构设计",
          plannedSec: 2700,
          remainingSec: 2670,
          completedCycles: 0,
          trayText: "44:30",
        }}
        stats={null}
        tasks={[taskA]}
        syncStatus={null}
        onStartFocus={onStartFocus}
        onStartBreak={onStartBreak}
        onPause={onPause}
        onResume={onResume}
        onStop={onStop}
        onOpenMobileDrawer={() => {}}
        onOpenSync={() => {}}
      />
    );
    expect(view.getByText("关联任务：完成架构设计")).toBeTruthy();
    expect(view.getByRole("button", { name: "结束计时" })).toBeTruthy();
    fireEvent.click(view.getByRole("button", { name: "暂停" }));
    await waitFor(() => expect(onPause).toHaveBeenCalledTimes(1));

    // Paused focus >= 60s elapsed -> shows Resume and "结束并记录"
    view.rerender(
      <PomodoroView
        snapshot={{
          phase: "focus",
          state: "paused",
          taskId: "task-1",
          taskTitle: "完成架构设计",
          plannedSec: 2700,
          remainingSec: 2500,
          completedCycles: 0,
          trayText: "41:40",
        }}
        stats={null}
        tasks={[taskA]}
        syncStatus={null}
        onStartFocus={onStartFocus}
        onStartBreak={onStartBreak}
        onPause={onPause}
        onResume={onResume}
        onStop={onStop}
        onOpenMobileDrawer={() => {}}
        onOpenSync={() => {}}
      />
    );
    fireEvent.click(view.getByRole("button", { name: "继续" }));
    await waitFor(() => expect(onResume).toHaveBeenCalledTimes(1));
    fireEvent.click(view.getByRole("button", { name: "结束并记录" }));
    await waitFor(() => expect(onStop).toHaveBeenCalledTimes(1));

    // Break-idle after focus completion: preserves taskId & last focus duration (45 min) on skip-break
    view.rerender(
      <PomodoroView
        snapshot={{
          phase: "short_break",
          state: "idle",
          taskId: "task-1",
          taskTitle: "完成架构设计",
          plannedSec: 300,
          remainingSec: 300,
          completedCycles: 1,
          trayText: "",
        }}
        stats={null}
        tasks={[taskA]}
        syncStatus={null}
        onStartFocus={onStartFocus}
        onStartBreak={onStartBreak}
        onPause={onPause}
        onResume={onResume}
        onStop={onStop}
        onOpenMobileDrawer={() => {}}
        onOpenSync={() => {}}
      />
    );
    expect(view.getByText("继续关联任务：完成架构设计")).toBeTruthy();
    fireEvent.click(view.getByRole("button", { name: "跳过休息，开始专注" }));
    expect(onStartFocus.mock.calls[onStartFocus.mock.calls.length - 1]).toEqual(["task-1", 45]);
    await act(async () => {
      resolveAction();
    });
    await waitFor(() => expect((view.getByRole("button", { name: "跳过休息，开始专注" }) as HTMLButtonElement).disabled).toBe(false));

    // Running break hides focus task badge and labels stop button "结束休息"
    view.rerender(
      <PomodoroView
        snapshot={{
          phase: "short_break",
          state: "running",
          taskId: "task-1",
          taskTitle: "完成架构设计",
          plannedSec: 300,
          remainingSec: 250,
          completedCycles: 1,
          trayText: "04:10",
        }}
        stats={null}
        tasks={[taskA]}
        syncStatus={null}
        onStartFocus={onStartFocus}
        onStartBreak={onStartBreak}
        onPause={onPause}
        onResume={onResume}
        onStop={onStop}
        onOpenMobileDrawer={() => {}}
        onOpenSync={() => {}}
      />
    );
    expect(view.queryByText(/关联任务/)).toBeNull();
    expect(view.getByRole("button", { name: "结束休息" })).toBeTruthy();

    // If linked task is removed/completed, skip-break falls back to free focus ("")
    view.rerender(
      <PomodoroView
        snapshot={{
          phase: "short_break",
          state: "idle",
          taskId: "task-1",
          taskTitle: "完成架构设计",
          plannedSec: 300,
          remainingSec: 300,
          completedCycles: 1,
          trayText: "",
        }}
        stats={null}
        tasks={[{ ...taskA, status: "done" }]}
        syncStatus={null}
        onStartFocus={onStartFocus}
        onStartBreak={onStartBreak}
        onPause={onPause}
        onResume={onResume}
        onStop={onStop}
        onOpenMobileDrawer={() => {}}
        onOpenSync={() => {}}
      />
    );
    expect(view.queryByText(/继续关联任务/)).toBeNull();
    fireEvent.click(view.getByRole("button", { name: "跳过休息，开始专注" }));
    expect(onStartFocus.mock.calls[onStartFocus.mock.calls.length - 1]).toEqual(["", 45]);
    await act(async () => {
      resolveAction();
    });
  });

  test("QuickAddPanel saves valid input, hides window, retains draft on failure, guards IME Escape/Enter, and renders live preview chips", async () => {
    const mutableTask = TaskService as unknown as {
      quickAdd: (rawText: string, tz: string) => Promise<unknown>;
      hideQuickAdd: () => Promise<void>;
    };
    const origQuickAdd = mutableTask.quickAdd;
    const origHide = mutableTask.hideQuickAdd;

    let shouldFail = false;
    const quickAddSpy = mock(async (raw: string, _tz: string) => {
      if (shouldFail) throw new Error("task title cannot be empty");
      return { id: "t-new", title: raw };
    });
    const hideSpy = mock(async () => {});
    mutableTask.quickAdd = quickAddSpy;
    mutableTask.hideQuickAdd = hideSpy;

    try {
      const view = render(<QuickAddPanel />);
      const input = view.getByLabelText("快速记录任务") as HTMLInputElement;

      // Live preview chips appear for quick-add tokens
      fireEvent.change(input, { target: { value: "整理复盘 !高 #工作 明天" } });
      expect(view.getByText("高优先级")).toBeTruthy();
      expect(view.getByText("明天")).toBeTruthy();
      expect(view.getByText("#工作")).toBeTruthy();

      // IME Escape does NOT hide window; normal Escape hides window
      fireEvent.keyDown(window, { key: "Escape", keyCode: 229 });
      expect(hideSpy).toHaveBeenCalledTimes(0);
      fireEvent.keyDown(window, { key: "Escape" });
      expect(hideSpy).toHaveBeenCalledTimes(1);

      // Write failure retains draft & shows localized error alert
      shouldFail = true;
      fireEvent.submit(input.closest("form")!);
      await waitFor(() => {
        expect(view.getByRole("alert").textContent).toContain("任务标题不能为空");
        expect(input.value).toBe("整理复盘 !高 #工作 明天");
      });
      expect(hideSpy).toHaveBeenCalledTimes(1);

      // Valid submit saves, clears draft, and hides window
      shouldFail = false;
      fireEvent.submit(input.closest("form")!);
      await waitFor(() => {
        expect(quickAddSpy).toHaveBeenCalledTimes(2);
        expect(input.value).toBe("");
        expect(hideSpy).toHaveBeenCalledTimes(2);
      });
      view.unmount();
    } finally {
      mutableTask.quickAdd = origQuickAdd;
      mutableTask.hideQuickAdd = origHide;
    }
  });

  test("Workspace search isolation, Pomodoro/completed filters, next7 defaults, Undo completion Toast, and wont_do/ARIA/CSS invariants", async () => {
    // 1) buildTaskFilter & getActiveQuickAddDefaults
    expect(buildTaskFilter({ kind: "pomodoro" }, "", false, 1000, "UTC").includeCompleted).toBe(true);
    expect(buildTaskFilter({ kind: "tasks", view: "completed" }, "周报", false, 1000, "UTC").includeCompleted).toBe(true);
    const next7Defaults = getActiveQuickAddDefaults({ kind: "tasks", view: "next7" });
    expect(next7Defaults.defaultDueAllDay).toBe(true);
    expect(next7Defaults.defaultDueAtMs).toBe(endOfDayMs(0));

    // 2) Live search isolation in useWorkspace (never flashes prior tasks or premature empty state)
    const origServices = {
      listLists: ListService.list,
      listTags: TagService.list,
      counts: TaskService.sidebarCounts,
      query: TaskService.query,
      pomoState: PomodoroService.state,
      pomoStats: PomodoroService.stats,
      syncStatus: SyncService.status,
      appInfo: AppService.info,
      onData: events.dataChanged.on,
      onPomo: events.pomodoroTick.on,
      onSync: events.syncStatus.on,
    };

    let resolveSearch!: (rows: TaskView[]) => void;
    let rejectSearch!: (err: Error) => void;
    const searchedTask: TaskView = { ...taskA, id: "task-hit", title: "命中搜索的任务" };

    (ListService as unknown as { list: () => Promise<List[]> }).list = async () => [listA];
    (TagService as unknown as { list: () => Promise<Tag[]> }).list = async () => [tagA];
    (TaskService as unknown as { sidebarCounts: () => Promise<null> }).sidebarCounts = async () => null;
    (TaskService as unknown as { query: (f: TaskFilter) => Promise<TaskView[]> }).query = (f) => {
      if (f.searchQuery) {
        return new Promise<TaskView[]>((resolve, reject) => {
          resolveSearch = resolve;
          rejectSearch = reject;
        });
      }
      return Promise.resolve([taskA]);
    };
    (PomodoroService as unknown as { state: () => Promise<null> }).state = async () => null;
    (PomodoroService as unknown as { stats: () => Promise<null> }).stats = async () => null;
    (SyncService as unknown as { status: () => Promise<null> }).status = async () => null;
    (AppService as unknown as { info: () => Promise<null> }).info = async () => null;
    (events.dataChanged as unknown as { on: () => () => void }).on = () => () => {};
    (events.pomodoroTick as unknown as { on: () => () => void }).on = () => () => {};
    (events.syncStatus as unknown as { on: () => () => void }).on = () => () => {};

    try {
      function SearchHarness() {
        const ws = useWorkspace();
        return (
          <div>
            <input aria-label="harness-search" value={ws.searchQuery} onChange={(e) => ws.setSearchQuery(e.target.value)} />
            <TaskListPane
              title={ws.isSearching ? `搜索 “${ws.searchQuery}”` : "今天"}
              isTodayView={!ws.isSearching}
              isCompletedView={false}
              searchQuery={ws.searchQuery}
              onClearSearch={() => ws.setSearchQuery("")}
              tasks={ws.isSearching ? ws.searchTasks : ws.tasks}
              lists={ws.lists}
              tags={ws.tags}
              selectedTaskId={null}
              includeCompleted={ws.effectiveIncludeCompleted}
              showCompletedToggle={true}
              loading={ws.isSearching ? ws.searchLoading : ws.loading}
              syncStatus={null}
              onToggleIncludeCompleted={() => ws.setIncludeCompleted(!ws.effectiveIncludeCompleted)}
              onSelectTask={() => {}}
              onToggleComplete={async () => {}}
              onQuickAddTask={async () => true}
              onOpenMobileDrawer={() => {}}
              onOpenSync={() => {}}
            />
            <MobileNav
              navMode={ws.navMode}
              mobileDrawerOpen={false}
              isSearching={ws.isSearching}
              pomodoro={null}
              onSelectToday={() => {}}
              onSelectCalendar={() => {}}
              onOpenDrawer={() => {}}
              onSelectQuadrant={() => {}}
              onSelectPomodoro={() => {}}
            />
            {ws.error && <output data-testid="ws-err">{ws.error}</output>}
          </div>
        );
      }

      const wsView = render(<SearchHarness />);
      await waitFor(() => expect(wsView.getByText("完成架构设计")).toBeTruthy());
      expect(wsView.getByRole("button", { name: "今天" }).getAttribute("aria-current")).toBe("page");

      // Typing a query immediately switches to "正在搜索…", hides prior task & MobileNav aria-current
      fireEvent.change(wsView.getByLabelText("harness-search"), { target: { value: "命中" } });
      expect(wsView.getByText("正在搜索…")).toBeTruthy();
      expect(wsView.queryByText("完成架构设计")).toBeNull();
      expect(wsView.queryByText(/没有找到匹配/)).toBeNull();
      expect(wsView.getByRole("button", { name: "今天" }).getAttribute("aria-current")).toBeNull();

      // Wait for debounce (180ms) so search query fires, then resolve with result
      await waitFor(() => expect(typeof resolveSearch).toBe("function"), { timeout: 1000 });
      act(() => resolveSearch([searchedTask]));
      await waitFor(() => expect(wsView.getByText("命中搜索的任务")).toBeTruthy());

      // Search failure clears stale results and reports error
      resolveSearch = undefined as unknown as (rows: TaskView[]) => void;
      rejectSearch = undefined as unknown as (err: Error) => void;
      fireEvent.change(wsView.getByLabelText("harness-search"), { target: { value: "不存在关键词" } });
      expect(wsView.getByText("正在搜索…")).toBeTruthy();
      await waitFor(() => expect(typeof rejectSearch).toBe("function"), { timeout: 1000 });
      act(() => rejectSearch(new Error("search db error")));
      await waitFor(() => {
        expect(wsView.getByTestId("ws-err").textContent).toContain("搜索任务失败");
        expect(wsView.queryByText("命中搜索的任务") === null).toBe(true);
        expect(wsView.getByRole("button", { name: "包含已完成任务" })).toBeTruthy();
      });

      // Clearing search restores prior view immediately
      fireEvent.change(wsView.getByLabelText("harness-search"), { target: { value: "" } });
      await waitFor(() => expect(wsView.getByText("完成架构设计")).toBeTruthy());
      wsView.unmount();
    } finally {
      (ListService as unknown as { list: typeof ListService.list }).list = origServices.listLists;
      (TagService as unknown as { list: typeof TagService.list }).list = origServices.listTags;
      (TaskService as unknown as { sidebarCounts: typeof TaskService.sidebarCounts }).sidebarCounts = origServices.counts;
      (TaskService as unknown as { query: typeof TaskService.query }).query = origServices.query;
      (PomodoroService as unknown as { state: typeof PomodoroService.state }).state = origServices.pomoState;
      (PomodoroService as unknown as { stats: typeof PomodoroService.stats }).stats = origServices.pomoStats;
      (SyncService as unknown as { status: typeof SyncService.status }).status = origServices.syncStatus;
      (AppService as unknown as { info: typeof AppService.info }).info = origServices.appInfo;
      (events.dataChanged as unknown as { on: typeof events.dataChanged.on }).on = origServices.onData;
      (events.pomodoroTick as unknown as { on: typeof events.pomodoroTick.on }).on = origServices.onPomo;
      (events.syncStatus as unknown as { on: typeof events.syncStatus.on }).on = origServices.onSync;
    }

    // 3) Idempotent Undo completion toast, recurring atomic Undo, manual uncomplete toast dismissal, and wont_do restore
    const mutableTaskSvc = TaskService as unknown as {
      toggleComplete: (id: string, tz: string) => Promise<{ task: TaskView; spawnedTask?: TaskView }>;
      undoComplete: (
        id: string,
        spawnedId: string,
        expectedSpawnedUpdatedAtMs: number,
        priorStatus: TaskView["status"]
      ) => Promise<{ task: TaskView; spawnedDeleted: boolean; spawnedRetained: boolean }>;
      update: (id: string, patch: TaskUpdateInput) => Promise<TaskView>;
    };
    const origToggle = mutableTaskSvc.toggleComplete;
    const origUndoComplete = mutableTaskSvc.undoComplete;
    const origUpdate = mutableTaskSvc.update;
    let currentStatus: TaskView["status"] = "todo";
    let nextSpawned: TaskView | undefined;
    let undoSpawnedMode: "deleted" | "retained" | "absent" = "deleted";
    const toggleSpy = mock(async (_id: string, _tz: string) => {
      currentStatus = currentStatus === "done" ? "todo" : "done";
      return { task: { ...taskA, status: currentStatus }, spawnedTask: currentStatus === "done" ? nextSpawned : undefined };
    });
    const undoCompleteSpy = mock(
      async (id: string, _spawnedId: string, _expectedMs: number, priorStatus: TaskView["status"]) => {
        currentStatus = priorStatus;
        return {
          task: { ...taskA, id, status: priorStatus },
          spawnedDeleted: undoSpawnedMode === "deleted",
          spawnedRetained: undoSpawnedMode === "retained",
        };
      }
    );
    const updateSpy = mock(async (_id: string, patch: TaskUpdateInput) => {
      if (patch.status) currentStatus = patch.status;
      return { ...taskA, status: currentStatus };
    });
    mutableTaskSvc.toggleComplete = toggleSpy;
    mutableTaskSvc.undoComplete = undoCompleteSpy;
    mutableTaskSvc.update = updateSpy;
    const markCompleting = mock(() => {});
    const scheduleRefresh = mock(() => {});
    const wsDismissToast = mock(() => {
      lastToast = null;
    });
    let lastToast: ToastMessage | null = null;
    let harnessTasks: TaskView[] = [taskA];
    try {
      function UndoHarness() {
        const ws = {
          navMode: { kind: "tasks", view: "today" },
          searchQuery: "",
          tasks: harnessTasks,
          allActiveTasks: harnessTasks,
          searchTasks: [],
          detail: null,
          pomodoro: null,
          markCompleting,
          setError: () => {},
          showToast: (m: string | ToastMessage) => {
            lastToast = typeof m === "string" ? { message: m } : m;
          },
          dismissToast: wsDismissToast,
          scheduleRefresh,
          refreshDetailIfSelected: async () => {},
        } as unknown as WorkspaceState;
        const mut = useWorkspaceMutations(ws, () => {});
        return (
          <div>
            <button type="button" onClick={() => void mut.toggleComplete("task-1")}>完成</button>
            <button type="button" onClick={() => void mut.updateTask("task-1", { status: "wont_do" })}>不做了</button>
            <button type="button" onClick={() => void mut.updateTask("task-1", { status: "todo" })}>恢复待办</button>
          </div>
        );
      }
      const undoView = render(<UndoHarness />);
      fireEvent.click(undoView.getByRole("button", { name: "完成" }));
      await waitFor(() => expect(lastToast?.actionLabel).toBe("撤销"));
      expect(markCompleting).toHaveBeenCalledWith("task-1", true);
      const capturedUndoToast = lastToast;

      // Render ToastBanner with Undo toast and click "撤销" -> calls idempotent TaskService.update({ status: "todo" })
      const dismissSpy = mock(() => {});
      const banner = render(
        <ToastBanner error={null} toast={capturedUndoToast} onDismissError={() => {}} onDismissToast={dismissSpy} />
      );
      fireEvent.click(banner.getByRole("button", { name: "撤销" }));
      expect(dismissSpy).toHaveBeenCalledTimes(1);
      await waitFor(() => {
        expect(updateSpy).toHaveBeenCalledWith("task-1", { status: "todo" });
        expect(toggleSpy).toHaveBeenCalledTimes(1);
        expect(currentStatus).toBe("todo");
        expect(lastToast?.message).toBe("已撤销完成");
      });
      banner.unmount();

      // Complete again, then manually uncomplete -> dismisses active undo toast; even a stale onAction call stays idempotent
      fireEvent.click(undoView.getByRole("button", { name: "完成" }));
      await waitFor(() => expect(lastToast?.actionLabel).toBe("撤销"));
      const staleUndoAction = lastToast!.onAction!;
      fireEvent.click(undoView.getByRole("button", { name: "完成" }));
      await waitFor(() => {
        expect(wsDismissToast).toHaveBeenCalledTimes(1);
        expect(lastToast).toBeNull();
        expect(currentStatus).toBe("todo");
      });
      staleUndoAction();
      await waitFor(() => {
        expect(updateSpy).toHaveBeenCalledTimes(2);
        expect(currentStatus).toBe("todo");
      });

      // Marking todo as wont_do shows reversible Undo toast; clicking Undo restores todo
      currentStatus = "todo";
      harnessTasks = [{ ...taskA, status: "todo" }];
      lastToast = null;
      undoView.rerender(<UndoHarness />);
      fireEvent.click(undoView.getByRole("button", { name: "不做了" }));
      await waitFor(() => {
        expect(currentStatus).toBe("wont_do");
        expect(lastToast?.actionLabel).toBe("撤销");
        expect(lastToast?.message).toContain("已标为不做了");
      });
      lastToast!.onAction!();
      await waitFor(() => {
        expect(updateSpy.mock.calls[updateSpy.mock.calls.length - 1]).toEqual(["task-1", { status: "todo" }]);
        expect(currentStatus).toBe("todo");
        expect(lastToast?.message).toBe("已恢复为待办");
      });

      // Manual restore to todo dismisses an active wont_do Undo toast; duplicate wont_do does not re-emit toast
      lastToast = null;
      harnessTasks = [{ ...taskA, status: "todo" }];
      undoView.rerender(<UndoHarness />);
      fireEvent.click(undoView.getByRole("button", { name: "不做了" }));
      await waitFor(() => expect(lastToast?.actionLabel).toBe("撤销"));
      const dismissBeforeRestore = wsDismissToast.mock.calls.length;
      harnessTasks = [{ ...taskA, status: "wont_do" }];
      undoView.rerender(<UndoHarness />);
      fireEvent.click(undoView.getByRole("button", { name: "恢复待办" }));
      await waitFor(() => {
        expect(wsDismissToast.mock.calls.length).toBe(dismissBeforeRestore + 1);
        expect(lastToast).toBeNull();
        expect(currentStatus).toBe("todo");
      });
      currentStatus = "wont_do";
      harnessTasks = [{ ...taskA, status: "wont_do" }];
      undoView.rerender(<UndoHarness />);
      fireEvent.click(undoView.getByRole("button", { name: "不做了" }));
      await waitFor(() => expect(lastToast).toBeNull());

      // Completing a wont_do task and clicking Undo restores wont_do instead of flipping to todo
      currentStatus = "wont_do";
      harnessTasks = [{ ...taskA, status: "wont_do" }];
      undoView.rerender(<UndoHarness />);
      fireEvent.click(undoView.getByRole("button", { name: "完成" }));
      await waitFor(() => expect(lastToast?.actionLabel).toBe("撤销"));
      lastToast!.onAction!();
      await waitFor(() => {
        expect(updateSpy.mock.calls[updateSpy.mock.calls.length - 1]).toEqual(["task-1", { status: "wont_do" }]);
        expect(currentStatus).toBe("wont_do");
      });

      // Completing a recurring task offers Undo toast calling TaskService.undoComplete
      currentStatus = "todo";
      nextSpawned = { ...taskA, id: "task-spawned-1", updatedAtMs: 777000 };
      undoSpawnedMode = "deleted";
      harnessTasks = [{ ...taskA, status: "todo" }];
      undoView.rerender(<UndoHarness />);
      fireEvent.click(undoView.getByRole("button", { name: "完成" }));
      await waitFor(() => {
        expect(lastToast?.actionLabel).toBe("撤销");
        expect(lastToast?.message).toContain("已自动创建下一次");
      });
      lastToast!.onAction!();
      await waitFor(() => {
        expect(undoCompleteSpy).toHaveBeenCalledWith("task-1", "task-spawned-1", 777000, "todo");
        expect(lastToast?.message).toBe("已撤销完成并移除新生成的重复任务");
      });

      // When spawned occurrence was edited, Undo reports that it was retained safely
      undoSpawnedMode = "retained";
      fireEvent.click(undoView.getByRole("button", { name: "完成" }));
      await waitFor(() => expect(lastToast?.actionLabel).toBe("撤销"));
      lastToast!.onAction!();
      await waitFor(() => {
        expect(lastToast?.message).toBe("已撤销完成（新周期任务已被编辑，已保留）");
      });

      // When spawned occurrence was already absent, Undo reports plain "已撤销完成"
      undoSpawnedMode = "absent";
      fireEvent.click(undoView.getByRole("button", { name: "完成" }));
      await waitFor(() => expect(lastToast?.actionLabel).toBe("撤销"));
      lastToast!.onAction!();
      await waitFor(() => {
        expect(lastToast?.message).toBe("已撤销完成");
      });
      nextSpawned = undefined;
      undoView.unmount();
    } finally {
      mutableTaskSvc.toggleComplete = origToggle;
      mutableTaskSvc.undoComplete = origUndoComplete;
      mutableTaskSvc.update = origUpdate;
    }

    // 4) wont_do visual & ARIA invariants across TaskDetailPane & TaskListPane
    const onUpdateTask = mock(async (_id: string, _patch: TaskUpdateInput) => true);
    const wontDoDetail: TaskDetail = { ...detailA, status: "wont_do" };
    const detailView = render(
      <TaskDetailPane
        detail={wontDoDetail}
        lists={[listA]}
        tags={[tagA]}
        aiEnabled={true}
        onBreakdownTask={() => {}}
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
    expect(detailView.getByRole("complementary", { name: "任务详情面板" })).toBeTruthy();
    expect(detailView.queryByRole("button", { name: "专注" })).toBeNull();
    expect(detailView.queryByRole("button", { name: "AI 拆解" })).toBeNull();
    expect(detailView.queryByRole("button", { name: "不做了" })).toBeNull();
    expect(detailView.getByRole("group", { name: "快捷截止日期" })).toBeTruthy();
    expect(detailView.getByRole("button", { name: "+ 新建标签" }).getAttribute("aria-expanded")).toBe("false");
    fireEvent.click(detailView.getByRole("button", { name: "不做了（恢复待办）" }));
    expect(onUpdateTask).toHaveBeenCalledWith("task-1", { status: "todo" });

    // Todo detail shows active quadrant label and reversible archive hint above footer actions
    detailView.rerender(
      <TaskDetailPane
        detail={{ ...detailA, status: "todo", priority: 3 }}
        lists={[listA]}
        tags={[tagA]}
        aiEnabled={false}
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
    expect(detailView.getByText("I 重要且紧急")).toBeTruthy();
    expect(detailView.getByText(/「不做了」将归档到「已完成」且可恢复/)).toBeTruthy();
    detailView.unmount();

    const listWontDo = render(
      <TaskListPane
        title="全部任务"
        isTodayView={false}
        isCompletedView={false}
        searchQuery=""
        onClearSearch={() => {}}
        tasks={[{ ...taskA, status: "wont_do" }]}
        lists={[listA]}
        tags={[tagA]}
        selectedTaskId="task-1"
        includeCompleted={true}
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
    expect(listWontDo.getByText("不做了")).toBeTruthy();
    expect(listWontDo.getByRole("button", { name: /^完成架构设计/ }).getAttribute("aria-current")).toBe("true");
    listWontDo.unmount();

    // 5) CSS contract: Light/Dark WCAG AA text (>=4.5:1) & SC 1.4.11 UI control contrast (>=3:1), safe-area calc, reduced-motion block
    const css = readFileSync(fileURLToPath(new URL("../index.css", import.meta.url)), "utf8");
    const lightTertiary = css.match(/:root\s*\{[\s\S]*?--text-tertiary:\s*(#[0-9a-fA-F]{6})/)?.[1];
    const darkTertiary = css.match(/@media\s*\(prefers-color-scheme:\s*dark\)\s*\{[\s\S]*?--text-tertiary:\s*(#[0-9a-fA-F]{6})/)?.[1];
    const lightBorderControl = css.match(/:root\s*\{[\s\S]*?--border-control:\s*(#[0-9a-fA-F]{6})/)?.[1];
    const darkBorderControl = css.match(/@media\s*\(prefers-color-scheme:\s*dark\)\s*\{[\s\S]*?--border-control:\s*(#[0-9a-fA-F]{6})/)?.[1];
    const lightSuccess = css.match(/:root\s*\{[\s\S]*?--status-success:\s*(#[0-9a-fA-F]{6})/)?.[1];
    const lightSuccessFg = css.match(/:root\s*\{[\s\S]*?--status-success-fg:\s*(#[0-9a-fA-F]{6})/)?.[1];
    const darkSuccess = css.match(/@media\s*\(prefers-color-scheme:\s*dark\)\s*\{[\s\S]*?--status-success:\s*(#[0-9a-fA-F]{6})/)?.[1];
    const darkSuccessFg = css.match(/@media\s*\(prefers-color-scheme:\s*dark\)\s*\{[\s\S]*?--status-success-fg:\s*(#[0-9a-fA-F]{6})/)?.[1];
    expect(lightTertiary).toBeDefined();
    expect(darkTertiary).toBeDefined();
    expect(lightBorderControl).toBeDefined();
    expect(darkBorderControl).toBeDefined();
    expect(lightSuccessFg).toBeDefined();
    expect(darkSuccessFg).toBeDefined();
    expect(contrastRatio(hexToRgb(lightTertiary!), hexToRgb("#f1f3f6")) >= 4.5).toBe(true);
    expect(contrastRatio(hexToRgb(darkTertiary!), hexToRgb("#1b222e")) >= 4.5).toBe(true);
    expect(contrastRatio(hexToRgb(lightBorderControl!), hexToRgb("#fcfdff")) >= 3.0).toBe(true);
    expect(contrastRatio(hexToRgb(darkBorderControl!), hexToRgb("#151a23")) >= 3.0).toBe(true);
    expect(contrastRatio(hexToRgb(lightSuccessFg!), hexToRgb(lightSuccess!)) >= 3.0).toBe(true);
    expect(contrastRatio(hexToRgb(darkSuccessFg!), hexToRgb(darkSuccess!)) >= 3.0).toBe(true);

    const uncheckedCheck = render(<TaskCheckButton itemId="chk-1" done={false} ariaLabel="勾选任务" onToggle={() => {}} />);
    expect(uncheckedCheck.container.innerHTML).toContain("border-[var(--border-control)]");
    uncheckedCheck.rerender(<TaskCheckButton itemId="chk-1" done={true} ariaLabel="取消勾选" onToggle={() => {}} />);
    expect(uncheckedCheck.container.innerHTML).toContain("text-[var(--status-success-fg)]");
    uncheckedCheck.unmount();

    expect(css).toContain(".safe-pt-2_5");
    expect(css).toContain("calc(0.625rem + env(safe-area-inset-top))");
    expect(css).toContain(".safe-p-modal");
    const reducedBlock = css.match(/@media\s*\(prefers-reduced-motion:\s*reduce\)\s*\{[\s\S]*\}\s*$/)?.[0] ?? "";
    expect(reducedBlock).toContain("animation-duration: 0.01ms !important;");
    expect(reducedBlock).toContain("transition-delay: 0ms !important;");
  });

  test("SubtaskSection preserves edit focus across A->B switches, concurrent adds, resumed edits, double-blur, and row height parity", async () => {
    const sub1: Subtask = { ...subA, id: "sub-1", title: "子任务A" };
    const sub2: Subtask = { ...subA, id: "sub-2", title: "子任务B", sortOrder: 2 };

    const pendingRenames = new Map<string, Array<(ok: boolean) => void>>();
    const onUpdateSubtaskTitle = mock((_tid: string, sid: string, _title: string) => {
      return new Promise<boolean>((resolve) => {
        const list = pendingRenames.get(sid) ?? [];
        list.push(resolve);
        pendingRenames.set(sid, list);
      });
    });
    const onCreateSubtask = mock(async () => true);

    const view = render(
      <SubtaskSection
        taskId="task-1"
        subtasks={[sub1, sub2]}
        doneCount={0}
        onCreateSubtask={onCreateSubtask}
        onToggleSubtask={async () => {}}
        onUpdateSubtaskTitle={onUpdateSubtaskTitle}
        onRequestDeleteSubtask={() => {}}
      />
    );

    // 1) Row height parity: edit input matches button height without vertical margins that cause 4px blur shift
    fireEvent.click(view.getByRole("button", { name: "编辑子任务：子任务A" }));
    const editA = view.getByLabelText("编辑子任务标题") as HTMLInputElement;
    expect(editA.className).toContain("min-h-10");
    expect(editA.className).toContain("lg:min-h-9");
    expect(editA.className).not.toContain("my-0.5");
    expect(editA.className).not.toContain("lg:my-1");

    // 2) Same-tick double-blur on A sends only ONE rename RPC while in-flight
    fireEvent.change(editA, { target: { value: "子任务A-改1" } });
    fireEvent.blur(editA);
    fireEvent.blur(editA);
    expect(onUpdateSubtaskTitle).toHaveBeenCalledTimes(1);
    expect(onUpdateSubtaskTitle).toHaveBeenCalledWith("task-1", "sub-1", "子任务A-改1");

    // 3) Concurrent add while A's rename is in-flight is NOT dropped
    const addInput = view.getByLabelText("添加子任务") as HTMLInputElement;
    fireEvent.change(addInput, { target: { value: "并发新增C" } });
    fireEvent.submit(addInput.closest("form")!);
    await waitFor(() => {
      expect(onCreateSubtask).toHaveBeenCalledWith("task-1", "并发新增C");
      expect(addInput.value).toBe("");
    });

    // 4) Clicking B while A's save is in-flight opens B; resolving A MUST NOT close B
    fireEvent.click(view.getByRole("button", { name: "编辑子任务：子任务B" }));
    const editB = view.getByLabelText("编辑子任务标题") as HTMLInputElement;
    fireEvent.change(editB, { target: { value: "子任务B-正在输入" } });

    await act(async () => {
      pendingRenames.get("sub-1")?.shift()?.(true);
    });

    const editBAfterA = view.getByLabelText("编辑子任务标题") as HTMLInputElement;
    expect(editBAfterA.value).toBe("子任务B-正在输入");

    // Blurring B submits B's rename cleanly and closes B on success
    fireEvent.blur(editBAfterA);
    expect(onUpdateSubtaskTitle).toHaveBeenCalledWith("task-1", "sub-2", "子任务B-正在输入");
    await act(async () => {
      pendingRenames.get("sub-2")?.shift()?.(true);
    });
    await waitFor(() => {
      expect(view.queryByLabelText("编辑子任务标题") === null).toBe(true);
    });

    // 5) Resumed typing in A before A's earlier blur save resolves MUST NOT close A
    fireEvent.click(view.getByRole("button", { name: "编辑子任务：子任务A" }));
    const editA2 = view.getByLabelText("编辑子任务标题") as HTMLInputElement;
    fireEvent.change(editA2, { target: { value: "子任务A-草稿1" } });
    fireEvent.blur(editA2);
    expect(onUpdateSubtaskTitle).toHaveBeenCalledWith("task-1", "sub-1", "子任务A-草稿1");
    const resolveA2 = pendingRenames.get("sub-1")?.shift();
    expect(resolveA2).toBeDefined();
    fireEvent.change(editA2, { target: { value: "子任务A-继续编辑2" } });
    await act(async () => {
      resolveA2!(true);
    });
    expect((view.getByLabelText("编辑子任务标题") as HTMLInputElement).value).toBe("子任务A-继续编辑2");

    // 6) Unchanged or blank title blur exits edit mode cleanly without firing an extra RPC
    const callsBeforeNoopBlur = onUpdateSubtaskTitle.mock.calls.length;
    fireEvent.change(editA2, { target: { value: "   " } });
    fireEvent.blur(editA2);
    expect(view.queryByLabelText("编辑子任务标题")).toBeNull();
    expect(onUpdateSubtaskTitle).toHaveBeenCalledTimes(callsBeforeNoopBlur);

    fireEvent.click(view.getByRole("button", { name: "编辑子任务：子任务B" }));
    fireEvent.blur(view.getByLabelText("编辑子任务标题"));
    expect(view.queryByLabelText("编辑子任务标题")).toBeNull();
    expect(onUpdateSubtaskTitle).toHaveBeenCalledTimes(callsBeforeNoopBlur);
  });

  function setupTagPickerHarness(initialAssigned: string[] = ["tag-1"]) {
    const tag2: Tag = { ...tagA, id: "tag-2", name: "设计" };
    const tag3: Tag = { ...tagA, id: "tag-3", name: "后端" };
    const tag4: Tag = { ...tagA, id: "tag-4", name: "测试" };
    const allTags = [tagA, tag2, tag3, tag4];
    const createdTags: Record<string, Tag> = {
      紧急: { ...tagA, id: "tag-new", name: "紧急" },
      补救: { ...tagA, id: "tag-new2", name: "补救" },
    };
    const calls: Array<{ taskId: string; tagIds: string[]; resolve: (ok: boolean) => void; reject: (err: Error) => void }> = [];
    const onSetTags = mock((taskId: string, tagIds: string[]) => {
      return new Promise<boolean>((resolve, reject) => {
        calls.push({ taskId, tagIds: [...tagIds], resolve, reject });
      });
    });
    const onCreateTag = mock(async (name: string) => createdTags[name]);

    const view = render(
      <TagPickerSection
        taskId="task-1"
        tags={allTags}
        assignedTagIds={initialAssigned}
        onSetTags={onSetTags}
        onCreateTag={onCreateTag}
      />
    );
    const rerenderAssigned = (assignedTagIds: string[]) =>
      view.rerender(
        <TagPickerSection
          taskId="task-1"
          tags={allTags}
          assignedTagIds={assignedTagIds}
          onSetTags={onSetTags}
          onCreateTag={onCreateTag}
        />
      );
    // Query each persistent chip once via getByRole (verifying accessible role & name) to avoid repeated happy-dom tree scans.
    const chips = {
      important: view.getByRole("button", { name: "#重要" }),
      design: view.getByRole("button", { name: "#设计" }),
      backend: view.getByRole("button", { name: "#后端" }),
      qa: view.getByRole("button", { name: "#测试" }),
      openInline: view.getByRole("button", { name: "+ 新建标签" }),
    };
    return { view, tag2, createdTags, calls, onSetTags, onCreateTag, rerenderAssigned, chips };
  }

  test("TagPickerSection serializes rapid toggles and preserves confirmed state across mid-flight echoes and rollbacks", async () => {
    const { calls, rerenderAssigned, chips } = setupTagPickerHarness(["tag-1"]);

    // Rapid clicks on #设计 and #后端 coalesce single-flight; mid-flight RPC #1 prop echo MUST NOT flicker or clobber RPC #2
    fireEvent.click(chips.design);
    expect(chips.design.getAttribute("aria-pressed")).toBe("true");
    expect(calls.length).toBe(1);
    expect(calls[0].tagIds).toEqual(["tag-1", "tag-2"]);

    fireEvent.click(chips.backend);
    expect(chips.backend.getAttribute("aria-pressed")).toBe("true");
    expect(calls.length).toBe(1); // Strictly single-flight: no concurrent 2nd RPC yet

    await act(async () => {
      calls[0].resolve(true);
    });
    await waitFor(() => expect(calls.length).toBe(2));
    expect(calls[1].tagIds).toEqual(["tag-1", "tag-2", "tag-3"]);

    // Parent commits RPC #1's echo ["tag-1", "tag-2"] while RPC #2 is still in-flight
    rerenderAssigned(["tag-1", "tag-2"]);
    // Mid-flight: #后端 stays pressed (kills deleting `if (q.inFlight) return;`)
    expect(chips.backend.getAttribute("aria-pressed")).toBe("true");

    // Immediately after RPC #2 resolves true (before parent commits d2), #后端 MUST stay pressed (no flicker/rollback)
    await act(async () => {
      calls[1].resolve(true);
    });
    expect(chips.backend.getAttribute("aria-pressed")).toBe("true");

    // Follow-up click on #测试 before d2 commits MUST preserve "tag-3", and if RPC #3 fails, rollback keeps confirmed d2 (not stale d1)
    fireEvent.click(chips.qa);
    expect(calls.length).toBe(3);
    expect(calls[2].tagIds).toEqual(["tag-1", "tag-2", "tag-3", "tag-4"]);
    await act(async () => {
      calls[2].resolve(false);
    });
    await waitFor(() => {
      expect(chips.backend.getAttribute("aria-pressed")).toBe("true");
      expect(chips.qa.getAttribute("aria-pressed")).toBe("false");
    });

    // Simulate parent updating prop to d2, then external sync reverting to ["tag-1"]
    rerenderAssigned(["tag-1", "tag-2", "tag-3"]);
    rerenderAssigned(["tag-1"]);
    expect(chips.backend.getAttribute("aria-pressed")).toBe("false");
  });

  test("TagPickerSection handles ON->OFF reverts across in-flight success, failure, and external sync", async () => {
    const { calls, rerenderAssigned, chips } = setupTagPickerHarness(["tag-1"]);

    // ON -> OFF while RPC #1 in-flight: when RPC #1 succeeds, RPC #2 reverts server cleanly
    fireEvent.click(chips.design); // ON -> calls[0]
    fireEvent.click(chips.design); // OFF while calls[0] in-flight
    expect(calls.length).toBe(1);
    expect(calls[0].tagIds).toEqual(["tag-1", "tag-2"]);
    await act(async () => {
      calls[0].resolve(true);
    });
    await waitFor(() => expect(calls.length).toBe(2));
    expect(calls[1].tagIds).toEqual(["tag-1"]);
    await act(async () => {
      calls[1].resolve(true);
    });

    // ON -> OFF while RPC fails (no external change): skips redundant RPC because server is already at ["tag-1"]
    fireEvent.click(chips.design); // ON -> calls[2]
    fireEvent.click(chips.design); // OFF
    await act(async () => {
      calls[2].resolve(false);
    });
    expect(calls.length).toBe(3);

    // External sync ["tag-1", "tag-3"] arriving during failed ON -> OFF no-op exit is reconciled instead of dropped
    fireEvent.click(chips.design); // ON -> calls[3]
    rerenderAssigned(["tag-1", "tag-3"]);
    fireEvent.click(chips.design); // OFF
    await act(async () => {
      calls[3].resolve(false);
    });
    await waitFor(() => {
      expect(chips.backend.getAttribute("aria-pressed")).toBe("true");
      expect(chips.design.getAttribute("aria-pressed")).toBe("false");
    });
  });

  test("TagPickerSection isolates inline-create outcomes across overlapping toggles and already-assigned tags", async () => {
    const { view, tag2, createdTags, calls, onCreateTag, rerenderAssigned, chips } = setupTagPickerHarness(["tag-1"]);

    // 4a) handleCreateInline overlapping prior FAILED toggle: succeeds on its own RPC #2 and clears form
    fireEvent.click(chips.design); // calls[0]
    fireEvent.click(chips.openInline);
    const inlineInput = view.getByLabelText("新建并关联标签") as HTMLInputElement;
    fireEvent.change(inlineInput, { target: { value: "紧急" } });
    fireEvent.submit(inlineInput.closest("form")!);
    await waitFor(() => expect(onCreateTag).toHaveBeenCalledWith("紧急"));
    await act(async () => {
      calls[0].resolve(false);
    });
    await waitFor(() => expect(calls.length).toBe(2));
    expect(calls[1].tagIds).toEqual(["tag-1", "tag-2", "tag-new"]);
    await act(async () => {
      calls[1].resolve(true);
    });
    await waitFor(() => expect(view.queryByLabelText("新建并关联标签") === null).toBe(true));

    // 4b) handleCreateInline overlapping prior SUCCEEDED toggle where RPC #2 FAILS: retains draft & keeps confirmed #设计
    rerenderAssigned(["tag-1", "tag-2", "tag-new"]);
    rerenderAssigned(["tag-1"]);
    fireEvent.click(chips.design); // calls[2]
    fireEvent.click(chips.openInline);
    const inlineInput2 = view.getByLabelText("新建并关联标签") as HTMLInputElement;
    fireEvent.change(inlineInput2, { target: { value: "补救" } });
    fireEvent.submit(inlineInput2.closest("form")!);
    await waitFor(() => expect(onCreateTag).toHaveBeenCalledWith("补救"));
    await act(async () => {
      calls[2].resolve(true);
    });
    await waitFor(() => expect(calls.length).toBe(4));
    expect(calls[3].tagIds).toEqual(["tag-1", "tag-2", "tag-new2"]);
    await act(async () => {
      calls[3].resolve(false);
    });
    await waitFor(() => {
      expect((view.getByLabelText("新建并关联标签") as HTMLInputElement).value).toBe("补救");
      expect(chips.design.getAttribute("aria-pressed")).toBe("true");
    });

    // 4c) Re-creating an already-assigned canonical tag while idle closes inline form without redundant RPC
    fireEvent.change(view.getByLabelText("新建并关联标签"), { target: { value: "设计" } });
    createdTags["设计"] = tag2;
    fireEvent.submit(view.getByLabelText("新建并关联标签").closest("form")!);
    await waitFor(() => expect(view.queryByLabelText("新建并关联标签") === null).toBe(true));
    expect(calls.length).toBe(4);

    // 4d) Re-creating a tag whose ID is optimistically toggled IN-FLIGHT awaits that RPC (failure retains draft, success closes)
    rerenderAssigned(["tag-1", "tag-2"]);
    rerenderAssigned(["tag-1"]);
    fireEvent.click(chips.design); // calls[4] in-flight
    fireEvent.click(chips.openInline);
    fireEvent.change(view.getByLabelText("新建并关联标签"), { target: { value: "设计" } });
    fireEvent.submit(view.getByLabelText("新建并关联标签").closest("form")!);
    await waitFor(() => expect(onCreateTag).toHaveBeenCalledWith("设计"));
    await act(async () => {
      calls[4].resolve(false);
    });
    await waitFor(() => {
      expect((view.getByLabelText("新建并关联标签") as HTMLInputElement).value).toBe("设计");
    });
    fireEvent.click(chips.design); // calls[5] in-flight
    fireEvent.submit(view.getByLabelText("新建并关联标签").closest("form")!);
    await act(async () => {
      calls[5].resolve(true);
    });
    await waitFor(() => expect(view.queryByLabelText("新建并关联标签") === null).toBe(true));
  });

  test("TagPickerSection preserves idle state across fresh empty props, recovers from rejections, and flushes on unmount", async () => {
    const { view, calls, rerenderAssigned, chips } = setupTagPickerHarness([]);

    // Fresh empty [] prop reference MUST NOT clobber confirmed idle state (kills [assignedKey, q] -> [assignedTagIds, q]) AND rejection recovers without deadlock
    fireEvent.click(chips.important); // calls[0]
    await act(async () => {
      calls[0].resolve(true);
    });
    // Now IDLE (inFlight === false): rerender with a brand-new [] literal (like TaskDetailPane `detail.tagIds ?? []`)
    rerenderAssigned([]);
    expect(chips.important.getAttribute("aria-pressed")).toBe("true");
    fireEvent.click(chips.design); // calls[1]
    expect(calls[1].tagIds).toEqual(["tag-1", "tag-2"]);
    await act(async () => {
      calls[1].reject(new Error("boom"));
    });
    await waitFor(() => {
      expect(chips.important.getAttribute("aria-pressed")).toBe("true");
      expect(chips.design.getAttribute("aria-pressed")).toBe("false");
    });

    // Unmount while queued still flushes latest desired tag set for task-1 without deadlock
    fireEvent.click(chips.design); // calls[2]
    fireEvent.click(chips.backend);
    view.unmount();
    await act(async () => {
      calls[2].resolve(true);
    });
    await waitFor(() => expect(calls.length).toBe(4));
    expect(calls[3].taskId).toBe("task-1");
    expect(calls[3].tagIds).toEqual(["tag-1", "tag-2", "tag-3"]);
    await act(async () => {
      calls[3].resolve(true);
    });
  });

  test("useWorkspaceMutations.setTaskTags returns true on success and false on error", async () => {
    const mutableTaskSvc = TaskService as unknown as {
      setTags: (taskId: string, tagIds: string[]) => Promise<void>;
    };
    const origSetTags = mutableTaskSvc.setTags;
    const setError = mock((_msg: string | null, _retryable?: boolean) => {});
    const scheduleRefresh = mock(() => {});
    const refreshDetailIfSelected = mock(async () => {});
    let mutations!: ReturnType<typeof useWorkspaceMutations>;

    function Harness() {
      mutations = useWorkspaceMutations(
        {
          navMode: { kind: "tasks", view: "today" },
          searchQuery: "",
          tasks: [],
          allActiveTasks: [],
          searchTasks: [],
          detail: null,
          pomodoro: null,
          selectedTaskIdRef: { current: "task-1" },
          setError,
          showToast: () => {},
          dismissToast: () => {},
          scheduleRefresh,
          refreshDetailIfSelected,
          selectTask: () => {},
          setNavMode: () => {},
          setPomodoro: () => {},
          setSyncStatus: () => {},
        } as unknown as WorkspaceState,
        () => {}
      );
      return null;
    }

    const view = render(<Harness />);
    try {
      const setTagsMock = mock(async (_tid: string, _ids: string[]) => {});
      mutableTaskSvc.setTags = setTagsMock;
      const ok = await mutations.setTaskTags("task-1", ["tag-1"]);
      expect(ok).toBe(true);
      expect(setTagsMock).toHaveBeenCalledWith("task-1", ["tag-1"]);
      expect(refreshDetailIfSelected).toHaveBeenCalledTimes(1);
      expect(refreshDetailIfSelected).toHaveBeenCalledWith("task-1");

      mutableTaskSvc.setTags = async () => {
        throw new Error("db locked");
      };
      const fail = await mutations.setTaskTags("task-1", ["tag-1", "tag-2"]);
      expect(fail).toBe(false);
      expect(refreshDetailIfSelected).toHaveBeenCalledTimes(1);
      const lastErrCall = setError.mock.calls[setError.mock.calls.length - 1];
      expect(String(lastErrCall?.[0])).toContain("更新标签失败");
      expect(lastErrCall?.[1]).toBe(false);
    } finally {
      mutableTaskSvc.setTags = origSetTags;
      view.unmount();
    }
  });

  test("useWorkspace clears Pomodoro search selection synchronously, cancels in-flight getDetail, flushes dirty detail without refetch, and preserves non-Pomodoro selection", async () => {
    const origServices = {
      listLists: ListService.list,
      listTags: TagService.list,
      counts: TaskService.sidebarCounts,
      query: TaskService.query,
      getDetail: TaskService.getDetail,
      update: TaskService.update,
      pomoState: PomodoroService.state,
      pomoStats: PomodoroService.stats,
      syncStatus: SyncService.status,
      appInfo: AppService.info,
      onData: events.dataChanged.on,
      onPomo: events.pomodoroTick.on,
      onSync: events.syncStatus.on,
    };

    let dataChangedCb: (() => void) | undefined;
    let deferNextDetail = false;
    let resolveInFlight: ((d: TaskDetail) => void) | null = null;
    const getDetailSpy = mock((id: string) => {
      if (deferNextDetail) {
        deferNextDetail = false;
        return new Promise<TaskDetail>((resolve) => {
          resolveInFlight = resolve;
        });
      }
      return Promise.resolve({ ...detailA, id });
    });
    const updateSpy = mock(async (id: string, patch: TaskUpdateInput) => ({
      ...taskA,
      id,
      title: patch.title ?? taskA.title,
    }));

    (ListService as unknown as { list: () => Promise<List[]> }).list = async () => [listA];
    (TagService as unknown as { list: () => Promise<Tag[]> }).list = async () => [tagA];
    (TaskService as unknown as { sidebarCounts: () => Promise<null> }).sidebarCounts = async () => null;
    (TaskService as unknown as { query: (f: TaskFilter) => Promise<TaskView[]> }).query = async () => [taskA];
    (TaskService as unknown as { getDetail: (id: string) => Promise<TaskDetail> }).getDetail = getDetailSpy;
    (TaskService as unknown as { update: (id: string, patch: TaskUpdateInput) => Promise<TaskView> }).update = updateSpy;
    (PomodoroService as unknown as { state: () => Promise<null> }).state = async () => null;
    (PomodoroService as unknown as { stats: () => Promise<null> }).stats = async () => null;
    (SyncService as unknown as { status: () => Promise<null> }).status = async () => null;
    (AppService as unknown as { info: () => Promise<null> }).info = async () => null;
    (events.dataChanged as unknown as { on: (cb: () => void) => () => void }).on = (cb) => {
      dataChangedCb = cb;
      return () => {};
    };
    (events.pomodoroTick as unknown as { on: () => () => void }).on = () => () => {};
    (events.syncStatus as unknown as { on: () => () => void }).on = () => () => {};

    let latestWs!: WorkspaceState;
    function PomodoroSearchHarness() {
      const ws = useWorkspace();
      const mut = useWorkspaceMutations(ws, () => {});
      latestWs = ws;
      const showDetailPane = Boolean(ws.detail) && (ws.isSearching || ws.navMode.kind !== "pomodoro");
      return (
        <div>
          <input aria-label="pomo-search" value={ws.searchQuery} onChange={(e) => ws.setSearchQuery(e.target.value)} />
          <output data-testid="selected-id">{ws.selectedTaskId ?? "none"}</output>
          {showDetailPane && ws.detail && (
            <TaskDetailPane
              detail={ws.detail}
              lists={ws.lists}
              tags={ws.tags}
              onClose={() => ws.selectTask(null)}
              onUpdateTask={mut.updateTask}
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
          )}
        </div>
      );
    }

    const view = render(<PomodoroSearchHarness />);
    try {
      await waitFor(() => expect(latestWs.loading).toBe(false));
      const searchInput = view.getByLabelText("pomo-search") as HTMLInputElement;

      // 1) Pomodoro -> search -> select task -> clear "" synchronously clears selection, stops background getDetail, and prevents ghost reopen
      act(() => latestWs.setNavMode({ kind: "pomodoro" }));
      fireEvent.change(searchInput, { target: { value: "设计" } });
      act(() => latestWs.selectTask("task-1"));
      await waitFor(() => expect(view.getByLabelText("任务标题")).toBeTruthy());
      expect(latestWs.selectedTaskIdRef.current).toBe("task-1");

      const callsAfterSelect = getDetailSpy.mock.calls.length;
      fireEvent.change(searchInput, { target: { value: "" } });
      expect(latestWs.selectedTaskIdRef.current).toBeNull();
      expect(view.getByTestId("selected-id").textContent).toBe("none");
      expect(latestWs.detail).toBeNull();
      expect(view.queryByLabelText("任务标题")).toBeNull();

      // Background refresh / dataChanged must NOT fetch stale detail
      act(() => {
        dataChangedCb?.();
        latestWs.scheduleRefresh(10);
      });
      await act(async () => {
        await new Promise((r) => setTimeout(r, 70));
      });
      expect(getDetailSpy.mock.calls.length).toBe(callsAfterSelect);

      // Starting a new search must NOT resurrect old TaskDetailPane
      fireEvent.change(searchInput, { target: { value: "新" } });
      expect(latestWs.selectedTaskId).toBeNull();
      expect(latestWs.detail).toBeNull();
      expect(view.queryByLabelText("任务标题")).toBeNull();

      // 2) Editing non-empty -> non-empty query in Pomodoro preserves selection; whitespace-only clear clears it
      act(() => latestWs.selectTask("task-1"));
      await waitFor(() => expect(view.getByLabelText("任务标题")).toBeTruthy());
      fireEvent.change(searchInput, { target: { value: "架构" } });
      expect(latestWs.selectedTaskId).toBe("task-1");
      expect(view.getByLabelText("任务标题")).toBeTruthy();

      fireEvent.change(searchInput, { target: { value: "   " } });
      expect(latestWs.selectedTaskIdRef.current).toBeNull();
      expect(latestWs.selectedTaskId).toBeNull();
      expect(latestWs.detail).toBeNull();
      expect(view.queryByLabelText("任务标题")).toBeNull();

      // 3) Clearing search while getDetail is in-flight cancels stale response
      deferNextDetail = true;
      resolveInFlight = null;
      fireEvent.change(searchInput, { target: { value: "挂起" } });
      act(() => latestWs.selectTask("task-1"));
      expect(latestWs.selectedTaskId).toBe("task-1");
      expect(typeof resolveInFlight).toBe("function");

      fireEvent.change(searchInput, { target: { value: "" } });
      expect(latestWs.selectedTaskIdRef.current).toBeNull();
      expect(latestWs.selectedTaskId).toBeNull();
      await act(async () => {
        resolveInFlight?.({ ...detailA, id: "task-1" });
      });
      expect(latestWs.selectedTaskId).toBeNull();
      expect(latestWs.detail).toBeNull();
      fireEvent.change(searchInput, { target: { value: "再搜" } });
      expect(view.queryByLabelText("任务标题")).toBeNull();

      // 4) Clearing search in Pomodoro while TaskDetailPane has dirty draft flushes TaskService.update without follow-up getDetail
      act(() => latestWs.selectTask("task-1"));
      await waitFor(() => expect(view.getByLabelText("任务标题")).toBeTruthy());
      fireEvent.change(view.getByLabelText("任务标题"), { target: { value: "番茄搜索中修改的标题" } });
      const detailCallsBeforeDirtyClear = getDetailSpy.mock.calls.length;
      fireEvent.change(searchInput, { target: { value: "" } });
      expect(latestWs.selectedTaskIdRef.current).toBeNull();
      await waitFor(() => expect(updateSpy).toHaveBeenCalledTimes(1));
      expect(updateSpy).toHaveBeenCalledWith("task-1", { title: "番茄搜索中修改的标题" });
      await act(async () => {
        await new Promise((r) => setTimeout(r, 70));
      });
      expect(getDetailSpy.mock.calls.length).toBe(detailCallsBeforeDirtyClear);

      // 5) Non-Pomodoro views (today & calendar) preserve selectedTaskId & detail on search clear
      act(() => latestWs.setNavMode({ kind: "tasks", view: "today" }));
      fireEvent.change(searchInput, { target: { value: "设计" } });
      act(() => latestWs.selectTask("task-1"));
      await waitFor(() => expect(view.getByLabelText("任务标题")).toBeTruthy());
      fireEvent.change(searchInput, { target: { value: "" } });
      expect(latestWs.selectedTaskIdRef.current).toBe("task-1");
      expect(latestWs.selectedTaskId).toBe("task-1");
      expect(latestWs.detail?.id).toBe("task-1");
      expect(view.getByLabelText("任务标题")).toBeTruthy();

      act(() => latestWs.setNavMode({ kind: "calendar" }));
      fireEvent.change(searchInput, { target: { value: "设计" } });
      act(() => latestWs.selectTask("task-1"));
      await waitFor(() => expect(view.getByLabelText("任务标题")).toBeTruthy());
      fireEvent.change(searchInput, { target: { value: "" } });
      expect(latestWs.selectedTaskIdRef.current).toBe("task-1");
      expect(latestWs.selectedTaskId).toBe("task-1");
      expect(latestWs.detail?.id).toBe("task-1");
      expect(view.getByLabelText("任务标题")).toBeTruthy();
    } finally {
      view.unmount();
      (ListService as unknown as { list: typeof ListService.list }).list = origServices.listLists;
      (TagService as unknown as { list: typeof TagService.list }).list = origServices.listTags;
      (TaskService as unknown as { sidebarCounts: typeof TaskService.sidebarCounts }).sidebarCounts = origServices.counts;
      (TaskService as unknown as { query: typeof TaskService.query }).query = origServices.query;
      (TaskService as unknown as { getDetail: typeof TaskService.getDetail }).getDetail = origServices.getDetail;
      (TaskService as unknown as { update: typeof TaskService.update }).update = origServices.update;
      (PomodoroService as unknown as { state: typeof PomodoroService.state }).state = origServices.pomoState;
      (PomodoroService as unknown as { stats: typeof PomodoroService.stats }).stats = origServices.pomoStats;
      (SyncService as unknown as { status: typeof SyncService.status }).status = origServices.syncStatus;
      (AppService as unknown as { info: typeof AppService.info }).info = origServices.appInfo;
      (events.dataChanged as unknown as { on: typeof events.dataChanged.on }).on = origServices.onData;
      (events.pomodoroTick as unknown as { on: typeof events.pomodoroTick.on }).on = origServices.onPomo;
      (events.syncStatus as unknown as { on: typeof events.syncStatus.on }).on = origServices.onSync;
    }
  });
});
