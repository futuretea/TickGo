import { useCallback, useEffect, useRef, useState } from "react";
import { AIService, PomodoroService, type ConfigView, type List, type Tag } from "./generated/mygo";
import { ConfirmDialog } from "./components/ConfirmDialog";
import { PlusIcon } from "./components/Icons";
import { MobileNav } from "./components/MobileNav";
import { ToastBanner } from "./components/ToastBanner";
import { AICopilotModal, type AITab } from "./features/ai/AICopilotModal";
import { CalendarView } from "./features/calendar/CalendarView";
import { PomodoroView } from "./features/pomodoro/PomodoroView";
import { QuadrantView } from "./features/quadrant/QuadrantView";
import { MobileQuickAddSheet } from "./features/quickadd/MobileQuickAddSheet";
import { QuickAddPanel } from "./features/quickadd/QuickAddPanel";
import { Sidebar } from "./features/sidebar/Sidebar";
import { SyncModal } from "./features/sync/SyncModal";
import { TaskDetailPane } from "./features/tasks/TaskDetailPane";
import { TaskListPane } from "./features/tasks/TaskListPane";
import { useDialogA11y } from "./hooks/useDialogA11y";
import { useWorkspace, type WorkspaceState } from "./hooks/useWorkspace";
import { useWorkspaceMutations } from "./hooks/useWorkspaceMutations";
import { isIMEComposing } from "./lib/format";
import type { ConfirmRequest, NavMode } from "./lib/types";

const DEFAULT_AI_CONFIG: ConfigView = {
  enabled: false,
  preset: "ollama",
  baseUrl: "http://127.0.0.1:11434/v1",
  model: "qwen2.5:7b",
  hasApiKey: false,
};

export function shouldHandleAIShortcut(
  e: Pick<KeyboardEvent, "metaKey" | "ctrlKey" | "shiftKey" | "altKey" | "key" | "isComposing" | "keyCode">,
  blocked: boolean
): boolean {
  if (blocked || isIMEComposing(e)) return false;
  if (!(e.metaKey || e.ctrlKey) || e.shiftKey || e.altKey) return false;
  return e.key.toLowerCase() === "j";
}

const defaultLoadAIConfig = () => AIService.getConfig();

export function useAIConfig(loader: () => Promise<ConfigView> = defaultLoadAIConfig) {
  const [config, setConfig] = useState<ConfigView>(DEFAULT_AI_CONFIG);
  const loaderRef = useRef(loader);
  loaderRef.current = loader;
  useEffect(() => {
    let alive = true;
    void loaderRef
      .current()
      .then((cfg) => {
        if (alive && cfg) setConfig(cfg);
      })
      .catch((err) => {
        console.debug("AI config unavailable, keeping default-off state:", err);
      });
    return () => {
      alive = false;
    };
  }, []);
  return { config, setConfig };
}

function useAIModalState(blocked: boolean, onCloseDrawer: () => void) {
  const { config, setConfig } = useAIConfig();
  const [open, setOpen] = useState(false);
  const [busy, setBusy] = useState(false);
  const [initialTab, setInitialTab] = useState<AITab | undefined>(undefined);
  const [breakdownTask, setBreakdownTask] = useState<{ id: string; title: string } | null>(null);

  const openDefault = useCallback(() => {
    setBreakdownTask(null);
    setInitialTab(undefined);
    setOpen(true);
  }, []);

  const openBreakdown = useCallback((id: string, title: string) => {
    setBreakdownTask({ id, title });
    setInitialTab("breakdown");
    setOpen(true);
  }, []);

  const close = useCallback(() => setOpen(false), []);

  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (!shouldHandleAIShortcut(e, blocked || busy)) return;
      e.preventDefault();
      if (open) {
        setOpen(false);
      } else {
        onCloseDrawer();
        openDefault();
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [blocked, busy, open, onCloseDrawer, openDefault]);

  return {
    config,
    setConfig,
    open,
    initialTab,
    breakdownTask,
    setBusy,
    openDefault,
    openBreakdown,
    close,
  };
}

const VIEW_HEADERS: Record<string, { title: string; subtitle: string }> = {
  today: { title: "今天", subtitle: "今日到期与已过期任务" },
  next7: { title: "最近 7 天", subtitle: "未来 7 天日程安排" },
  inbox: { title: "收集箱", subtitle: "尚未归类清单的快速收集任务" },
  all: { title: "全部任务", subtitle: "所有活跃清单与收集箱任务" },
  completed: { title: "已完成", subtitle: "已归档完成的任务记录" },
};

function computeViewHeader(
  navMode: NavMode,
  searchQuery: string,
  lists: List[],
  tags: Tag[]
): { title: string; subtitle?: string } {
  if (searchQuery.trim()) {
    return { title: `搜索 “${searchQuery.trim()}”`, subtitle: "跨清单本地实时全文检索" };
  }
  if (navMode.kind !== "tasks") return { title: "" };
  if (navMode.view === "list") {
    return { title: lists.find((l) => l.id === navMode.listId)?.name ?? "清单", subtitle: "自定义清单" };
  }
  if (navMode.view === "tag") {
    const tag = tags.find((t) => t.id === navMode.tagId);
    return { title: tag ? `#${tag.name}` : "标签", subtitle: "标签筛选" };
  }
  return VIEW_HEADERS[navMode.view] ?? { title: "" };
}

function useMediaQuery(query: string): boolean {
  const [matches, setMatches] = useState(() =>
    typeof window !== "undefined" && typeof window.matchMedia === "function"
      ? window.matchMedia(query).matches
      : false
  );
  useEffect(() => {
    if (typeof window === "undefined" || typeof window.matchMedia !== "function") return;
    const mql = window.matchMedia(query);
    const update = () => setMatches(mql.matches);
    update();
    mql.addEventListener("change", update);
    return () => mql.removeEventListener("change", update);
  }, [query]);
  return matches;
}

export function App() {
  const [isQuickAdd, setIsQuickAdd] = useState(
    () => typeof window !== "undefined" && window.location.hash === "#quickadd"
  );
  useEffect(() => {
    const onHashChange = () => setIsQuickAdd(window.location.hash === "#quickadd");
    window.addEventListener("hashchange", onHashChange);
    return () => window.removeEventListener("hashchange", onHashChange);
  }, []);
  return isQuickAdd ? <QuickAddPanel /> : <MainWorkspace />;
}

interface MainContentProps {
  ws: WorkspaceState;
  mut: ReturnType<typeof useWorkspaceMutations>;
  viewHeader: { title: string; subtitle?: string };
  onOpenDrawer: () => void;
  onOpenSync: () => void;
}

function renderCalendarView(ws: WorkspaceState, mut: ReturnType<typeof useWorkspaceMutations>, onOpenDrawer: () => void, onOpenSync: () => void) {
  return (
    <CalendarView
      tasks={ws.tasks}
      lists={ws.lists}
      selectedTaskId={ws.selectedTaskId}
      includeCompleted={ws.includeCompleted}
      syncStatus={ws.syncStatus}
      onSelectTask={ws.selectTask}
      onToggleComplete={mut.toggleComplete}
      onToggleIncludeCompleted={() => ws.setIncludeCompleted(!ws.includeCompleted)}
      onRescheduleTask={(id, patch) => mut.updateTask(id, patch)}
      onQuickAddToDate={(rawText, dueAtMs, listId) =>
        mut.quickAddTask(rawText, { defaultDueAtMs: dueAtMs, defaultDueAllDay: true, defaultListId: listId })
      }
      onOpenMobileDrawer={onOpenDrawer}
      onOpenSync={onOpenSync}
    />
  );
}

function renderTaskListView(
  ws: WorkspaceState,
  mut: ReturnType<typeof useWorkspaceMutations>,
  viewHeader: { title: string; subtitle?: string },
  isSearching: boolean,
  onOpenDrawer: () => void,
  onOpenSync: () => void
) {
  const taskView = !isSearching && ws.navMode.kind === "tasks" ? ws.navMode.view : null;
  const viewKey = isSearching
    ? "search"
    : ws.navMode.kind === "tasks"
      ? `${ws.navMode.view}:${ws.navMode.listId ?? ""}:${ws.navMode.tagId ?? ""}`
      : ws.navMode.kind;
  return (
    <TaskListPane
      viewKey={viewKey}
      title={viewHeader.title}
      subtitle={viewHeader.subtitle}
      isTodayView={taskView === "today"}
      isCompletedView={taskView === "completed"}
      searchQuery={ws.searchQuery}
      onClearSearch={() => ws.setSearchQuery("")}
      tasks={ws.tasks}
      lists={ws.lists}
      tags={ws.tags}
      selectedTaskId={ws.selectedTaskId}
      includeCompleted={ws.includeCompleted}
      showCompletedToggle={isSearching || (taskView !== null && taskView !== "completed")}
      showInlineQuickAdd={!isSearching && taskView !== null && taskView !== "completed"}
      loading={ws.loading}
      syncStatus={ws.syncStatus}
      onToggleIncludeCompleted={() => ws.setIncludeCompleted(!ws.includeCompleted)}
      onSelectTask={ws.selectTask}
      onToggleComplete={mut.toggleComplete}
      onQuickAddTask={mut.quickAddTask}
      onOpenMobileDrawer={onOpenDrawer}
      onOpenSync={onOpenSync}
    />
  );
}

function WorkspaceMainContent({ ws, mut, viewHeader, onOpenDrawer, onOpenSync }: MainContentProps) {
  const isSearching = ws.searchQuery.trim().length > 0;
  if (!isSearching && ws.navMode.kind === "calendar") {
    return renderCalendarView(ws, mut, onOpenDrawer, onOpenSync);
  }
  if (!isSearching && ws.navMode.kind === "quadrant") {
    return (
      <QuadrantView
        tasks={ws.allActiveTasks}
        lists={ws.lists}
        selectedTaskId={ws.selectedTaskId}
        syncStatus={ws.syncStatus}
        onSelectTask={ws.selectTask}
        onToggleComplete={mut.toggleComplete}
        onMovePriority={(id, priority) => mut.updateTask(id, { priority })}
        onQuickAddToQuadrant={(priority, rawText, listId) =>
          mut.quickAddTask(rawText, { defaultPriority: priority, defaultListId: listId })
        }
        onOpenMobileDrawer={onOpenDrawer}
        onOpenSync={onOpenSync}
      />
    );
  }
  if (!isSearching && ws.navMode.kind === "pomodoro") {
    return (
      <PomodoroView
        snapshot={ws.pomodoro}
        stats={ws.focusStats}
        tasks={ws.allActiveTasks}
        knownTasks={ws.tasks}
        syncStatus={ws.syncStatus}
        onStartFocus={(id, min) => mut.runPomodoroAction("启动番茄专注失败", () => PomodoroService.startFocus(id, min))}
        onStartBreak={(long) => mut.runPomodoroAction("开始休息失败", () => PomodoroService.startBreak(long))}
        onPause={() => mut.runPomodoroAction("暂停计时失败", () => PomodoroService.pause())}
        onResume={() => mut.runPomodoroAction("继续计时失败", () => PomodoroService.resume())}
        onStop={() => mut.runPomodoroAction("结束计时失败", () => PomodoroService.stop())}
        onOpenMobileDrawer={onOpenDrawer}
        onOpenSync={onOpenSync}
      />
    );
  }
  return renderTaskListView(ws, mut, viewHeader, isSearching, onOpenDrawer, onOpenSync);
}

function MobileDrawerDialog({
  open,
  onClose,
  children,
}: {
  open: boolean;
  onClose: () => void;
  children: React.ReactNode;
}) {
  const ref = useDialogA11y(open, onClose);
  if (!open) return null;
  return (
    <div
      className="fixed inset-0 z-[var(--z-drawer)] flex bg-[var(--bg-scrim)] backdrop-blur-[1px] md:hidden"
      onClick={(e) => {
        if (e.target === e.currentTarget) onClose();
      }}
    >
      <div
        ref={ref}
        role="dialog"
        aria-modal="true"
        aria-label="导航菜单"
        tabIndex={-1}
        className="safe-top safe-bottom h-full w-72 max-w-[85vw] bg-[var(--bg-sidebar)] shadow-[var(--shadow-floating)]"
      >
        {children}
      </div>
    </div>
  );
}

function DetailPaneHost({
  showDetailPane,
  isCompact,
  hasDetail,
  onClose,
  children,
}: {
  showDetailPane: boolean;
  isCompact: boolean;
  hasDetail: boolean;
  onClose: () => void;
  children: React.ReactNode;
}) {
  const mobileOpen = Boolean(showDetailPane && isCompact && hasDetail);
  const mobileRef = useDialogA11y(mobileOpen, onClose);
  if (!showDetailPane) return null;
  if (!isCompact) return <div className="flex h-full">{children}</div>;
  if (!mobileOpen) return null;
  return (
    <div
      ref={mobileRef}
      role="dialog"
      aria-modal="true"
      aria-label="任务详情"
      tabIndex={-1}
      className="safe-top safe-bottom fixed inset-0 z-[var(--z-detail-overlay)] flex bg-[var(--bg-surface)]"
    >
      {children}
    </div>
  );
}

interface WorkspaceOverlaysProps {
  ws: WorkspaceState;
  mut: ReturnType<typeof useWorkspaceMutations>;
  ai: ReturnType<typeof useAIModalState>;
  viewTitle: string;
  showFab: boolean;
  drawerOpen: boolean;
  quickAddOpen: boolean;
  syncOpen: boolean;
  confirmReq: ConfirmRequest | null;
  confirmBusy: boolean;
  onOpenDrawer: () => void;
  onCloseDrawer: () => void;
  onOpenQuickAdd: () => void;
  onCloseQuickAdd: () => void;
  onCloseSync: () => void;
  onCancelConfirm: () => void;
  onConfirmAction: () => void;
}

function WorkspaceOverlays(props: WorkspaceOverlaysProps) {
  const { ws, mut, ai } = props;
  const goNav = (mode: NavMode) => {
    props.onCloseDrawer();
    ws.setNavMode(mode);
  };
  const handleAIApplied = (message: string) => {
    ws.showToast(message);
    ws.scheduleRefresh();
    if (ws.selectedTaskIdRef.current) void ws.refreshDetailIfSelected(ws.selectedTaskIdRef.current);
  };
  const handleAIStartFocus = async (taskId: string, minutes: number) => {
    await mut.runPomodoroAction("启动番茄专注失败", () => PomodoroService.startFocus(taskId, minutes));
    ai.close();
    ws.setNavMode({ kind: "pomodoro" });
  };
  return (
    <>
      {props.showFab && (
        <button type="button" onClick={props.onOpenQuickAdd} aria-label="快速添加任务" className="tg-btn-primary fab-safe-bottom fixed right-4 z-[var(--z-fab)] flex h-14 w-14 items-center justify-center rounded-full shadow-[var(--shadow-floating)] md:hidden">
          <PlusIcon className="h-6 w-6" />
        </button>
      )}
      <MobileNav navMode={ws.navMode} mobileDrawerOpen={props.drawerOpen} pomodoro={ws.pomodoro} onSelectToday={() => goNav({ kind: "tasks", view: "today" })} onSelectCalendar={() => goNav({ kind: "calendar" })} onOpenDrawer={props.onOpenDrawer} onSelectQuadrant={() => goNav({ kind: "quadrant" })} onSelectPomodoro={() => goNav({ kind: "pomodoro" })} />
      <MobileQuickAddSheet open={props.quickAddOpen} contextLabel={props.viewTitle || "收集箱"} onClose={props.onCloseQuickAdd} onQuickAdd={(raw) => mut.quickAddTask(raw)} />
      <SyncModal open={props.syncOpen} status={ws.syncStatus} onClose={props.onCloseSync} onLogin={mut.syncLogin} onRegister={mut.syncRegister} onSyncNow={mut.syncNow} onLogout={mut.syncLogout} />
      <AICopilotModal open={ai.open} config={ai.config} lists={ws.lists} tasks={ws.allActiveTasks} initialTab={ai.initialTab} initialBreakdownTask={ai.breakdownTask} onClose={ai.close} onConfigChange={ai.setConfig} onApplied={handleAIApplied} onStartFocus={handleAIStartFocus} onBusyChange={ai.setBusy} />
      <ConfirmDialog request={props.confirmReq} busy={props.confirmBusy} onCancel={props.onCancelConfirm} onConfirm={props.onConfirmAction} />
      <ToastBanner error={ws.error} toast={ws.toast} onDismissError={() => ws.setError(null)} onRetry={ws.errorRetryable ? () => void ws.refreshNow() : undefined} onDismissToast={ws.dismissToast} />
    </>
  );
}

function WorkspaceSidebar({
  ws,
  mut,
  aiEnabled,
  onOpenAI,
  onOpenSync,
  onCloseMobile,
}: {
  ws: WorkspaceState;
  mut: ReturnType<typeof useWorkspaceMutations>;
  aiEnabled: boolean;
  onOpenAI: () => void;
  onOpenSync: () => void;
  onCloseMobile?: () => void;
}) {
  return (
    <Sidebar
      navMode={ws.navMode}
      onSelectNav={ws.setNavMode}
      searchQuery={ws.searchQuery}
      onSearchChange={ws.setSearchQuery}
      counts={ws.counts}
      lists={ws.lists}
      tags={ws.tags}
      pomodoro={ws.pomodoro}
      syncStatus={ws.syncStatus}
      onOpenSync={onOpenSync}
      aiEnabled={aiEnabled}
      onOpenAI={onOpenAI}
      onCreateList={mut.createList}
      onUpdateList={mut.updateList}
      onRequestDeleteList={mut.deleteListConfirmed}
      onCreateTag={mut.createTag}
      onUpdateTag={mut.updateTag}
      onRequestDeleteTag={mut.deleteTagConfirmed}
      onCloseMobile={onCloseMobile}
    />
  );
}

function MainWorkspace() {
  const ws = useWorkspace();
  const isCompact = useMediaQuery("(max-width: 1023px)");
  const isDesktopSidebar = useMediaQuery("(min-width: 768px)");
  const [drawerOpen, setDrawerOpen] = useState(false);
  const [quickAddOpen, setQuickAddOpen] = useState(false);
  const [syncOpen, setSyncOpen] = useState(false);
  const [confirmReq, setConfirmReq] = useState<ConfirmRequest | null>(null);
  const [confirmBusy, setConfirmBusy] = useState(false);

  const closeDrawer = useCallback(() => setDrawerOpen(false), []);
  const ai = useAIModalState(syncOpen || quickAddOpen || confirmReq !== null, closeDrawer);

  const mut = useWorkspaceMutations(ws, setConfirmReq);
  const viewHeader = computeViewHeader(ws.navMode, ws.searchQuery, ws.lists, ws.tags);
  const isSearching = ws.searchQuery.trim().length > 0;
  const hasDetail = Boolean(ws.detail);
  const showDetailPane = hasDetail && (isSearching || ws.navMode.kind !== "pomodoro");
  const canQuickAddInView = !isSearching && ws.navMode.kind === "tasks" && ws.navMode.view !== "completed";

  useEffect(() => {
    if (!canQuickAddInView) setQuickAddOpen(false);
  }, [canQuickAddInView]);

  useEffect(() => {
    if (isDesktopSidebar) {
      setDrawerOpen(false);
      setQuickAddOpen(false);
    }
  }, [isDesktopSidebar]);

  const runConfirm = async () => {
    if (!confirmReq || confirmBusy) return;
    setConfirmBusy(true);
    try {
      await confirmReq.onConfirm();
      setConfirmReq(null);
    } finally {
      setConfirmBusy(false);
    }
  };

  return (
    <div className="safe-top flex h-screen w-screen flex-col overflow-hidden bg-[var(--bg-canvas)] text-[var(--text-primary)]">
      <a href="#main-content" className="sr-only focus:not-sr-only focus:fixed focus:top-2 focus:left-2 focus:z-50 focus:rounded-lg focus:bg-[var(--accent)] focus:px-3 focus:py-2 focus:text-xs focus:font-medium focus:text-white">
        跳到主内容
      </a>
      <div className="flex min-h-0 flex-1 overflow-hidden">
        <div className="hidden h-full md:flex">
          <WorkspaceSidebar ws={ws} mut={mut} aiEnabled={ai.config.enabled} onOpenAI={ai.openDefault} onOpenSync={() => setSyncOpen(true)} />
        </div>
        <MobileDrawerDialog open={drawerOpen} onClose={closeDrawer}>
          <WorkspaceSidebar ws={ws} mut={mut} aiEnabled={ai.config.enabled} onOpenAI={ai.openDefault} onOpenSync={() => setSyncOpen(true)} onCloseMobile={closeDrawer} />
        </MobileDrawerDialog>
        <main id="main-content" className="flex min-w-0 flex-1 overflow-hidden">
          <WorkspaceMainContent ws={ws} mut={mut} viewHeader={viewHeader} onOpenDrawer={() => setDrawerOpen(true)} onOpenSync={() => setSyncOpen(true)} />
        </main>
        <DetailPaneHost showDetailPane={showDetailPane} isCompact={isCompact} hasDetail={hasDetail} onClose={() => ws.selectTask(null)}>
          <TaskDetailPane detail={ws.detail} lists={ws.lists} tags={ws.tags} aiEnabled={ai.config.enabled} onBreakdownTask={ai.openBreakdown} onClose={() => ws.selectTask(null)} onUpdateTask={mut.updateTask} onToggleComplete={mut.toggleComplete} onRequestDeleteTask={mut.deleteTaskConfirmed} onSetTags={mut.setTaskTags} onCreateTag={mut.createTag} onCreateSubtask={mut.createSubtask} onToggleSubtask={mut.toggleSubtask} onUpdateSubtaskTitle={mut.updateSubtaskTitle} onRequestDeleteSubtask={mut.deleteSubtaskConfirmed} onStartFocus={(id) => mut.startFocusForTask(id)} />
        </DetailPaneHost>
      </div>
      <WorkspaceOverlays
        ws={ws} mut={mut} ai={ai} viewTitle={viewHeader.title} showFab={canQuickAddInView && !(isCompact && hasDetail)}
        drawerOpen={drawerOpen} quickAddOpen={quickAddOpen} syncOpen={syncOpen} confirmReq={confirmReq} confirmBusy={confirmBusy}
        onOpenDrawer={() => setDrawerOpen(true)} onCloseDrawer={closeDrawer}
        onOpenQuickAdd={() => setQuickAddOpen(true)} onCloseQuickAdd={() => setQuickAddOpen(false)}
        onCloseSync={() => setSyncOpen(false)} onCancelConfirm={() => { if (!confirmBusy) setConfirmReq(null); }}
        onConfirmAction={() => void runConfirm()}
      />
    </div>
  );
}
