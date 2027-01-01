import { useCallback, useEffect, useState } from "react";
import { PomodoroService, type List, type Tag } from "./generated/mygo";
import { ConfirmDialog } from "./components/ConfirmDialog";
import { PlusIcon } from "./components/Icons";
import { MobileNav } from "./components/MobileNav";
import { ToastBanner } from "./components/ToastBanner";
import { AICopilotModal } from "./features/ai/AICopilotModal";
import { CalendarView } from "./features/calendar/CalendarView";
import { PomodoroView } from "./features/pomodoro/PomodoroView";
import { QuadrantView } from "./features/quadrant/QuadrantView";
import { MobileQuickAddSheet } from "./features/quickadd/MobileQuickAddSheet";
import { QuickAddPanel } from "./features/quickadd/QuickAddPanel";
import { Sidebar } from "./features/sidebar/Sidebar";
import { TaskDetailPane } from "./features/tasks/TaskDetailPane";
import { TaskListPane } from "./features/tasks/TaskListPane";
import { useAIModalState } from "./hooks/useAIConfig";
import { useDesktopSidebar } from "./hooks/useDesktopSidebar";
import { useDialogA11y } from "./hooks/useDialogA11y";
import { useAnimateOnKeyChange } from "./hooks/useSlidingIndicator";
import { useWorkspace, type WorkspaceState } from "./hooks/useWorkspace";
import { useWorkspaceMutations } from "./hooks/useWorkspaceMutations";
import type { ConfirmRequest, NavMode } from "./lib/types";
import { SettingsModal, type SettingsTab } from "./SettingsModal";

const VIEW_HEADERS: Record<string, { title: string; subtitle: string }> = {
  today: { title: "今天", subtitle: "今日到期与已过期任务" },
  next7: { title: "最近 7 天", subtitle: "未来 7 天日程安排" },
  inbox: { title: "收集箱", subtitle: "尚未归类清单的快速收集任务" },
  all: { title: "全部任务", subtitle: "所有清单与收集箱中的未完成任务" },
  completed: { title: "已完成", subtitle: "已完成与不做的归档记录" },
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
  aiEnabled: boolean;
  aiOpen: boolean;
  desktopSidebarCollapsed: boolean;
  onExpandDesktopSidebar: () => void;
  onSelectTask: (id: string | null) => void;
  onOpenDrawer: () => void;
  onOpenSync: () => void;
  onOpenAISchedule: (listId?: string) => void;
  onOpenAIReview: () => void;
}

function renderCalendarView(props: MainContentProps) {
  const { ws, mut } = props;
  return (
    <CalendarView
      tasks={ws.tasks}
      lists={ws.lists}
      selectedTaskId={ws.selectedTaskId}
      completingIds={ws.completingIds}
      includeCompleted={ws.includeCompleted}
      syncStatus={ws.syncStatus}
      onSelectTask={props.onSelectTask}
      onToggleComplete={mut.toggleComplete}
      onToggleIncludeCompleted={() => ws.setIncludeCompleted(!ws.includeCompleted)}
      onRescheduleTask={mut.updateTask}
      onQuickAddToDate={(rawText, dueAtMs, listId, timeBlock) =>
        mut.quickAddTask(rawText, {
          defaultDueAtMs: dueAtMs,
          defaultDueAllDay: !timeBlock,
          defaultStartAtMs: timeBlock?.startAtMs,
          defaultDurationMin: timeBlock?.durationMin,
          defaultListId: listId,
        })
      }
      onOpenMobileDrawer={props.onOpenDrawer}
      desktopSidebarCollapsed={props.desktopSidebarCollapsed}
      onExpandDesktopSidebar={props.onExpandDesktopSidebar}
      aiOpen={props.aiOpen}
      onOpenSync={props.onOpenSync}
      aiEnabled={props.aiEnabled}
      onOpenAISchedule={props.onOpenAISchedule}
    />
  );
}

function resolveTaskListViewKey(navMode: NavMode, isSearching: boolean): string {
  if (isSearching) return "search";
  if (navMode.kind !== "tasks") return navMode.kind;
  return `${navMode.view}:${navMode.listId ?? ""}:${navMode.tagId ?? ""}`;
}

function renderTaskListView(props: MainContentProps, isSearching: boolean) {
  const { ws, mut, viewHeader } = props;
  const taskView = !isSearching && ws.navMode.kind === "tasks" ? ws.navMode.view : null;
  const activeIncludeCompleted = isSearching ? ws.effectiveIncludeCompleted : ws.includeCompleted;
  return (
    <TaskListPane
      viewKey={resolveTaskListViewKey(ws.navMode, isSearching)}
      title={viewHeader.title}
      subtitle={viewHeader.subtitle}
      groupView={taskView === "today" || taskView === "next7" ? taskView : null}
      isTodayView={taskView === "today" || taskView === "next7"}
      isCompletedView={taskView === "completed"}
      searchQuery={ws.searchQuery}
      onClearSearch={() => ws.setSearchQuery("")}
      tasks={isSearching ? ws.searchTasks : ws.tasks}
      lists={ws.lists}
      tags={ws.tags}
      selectedTaskId={ws.selectedTaskId}
      completingIds={ws.completingIds}
      includeCompleted={activeIncludeCompleted}
      showCompletedToggle={isSearching || (taskView !== null && taskView !== "completed")}
      showInlineQuickAdd={!isSearching && taskView !== null && taskView !== "completed"}
      loading={isSearching ? ws.searchLoading : ws.loading}
      syncStatus={ws.syncStatus}
      onToggleIncludeCompleted={() => ws.setIncludeCompleted(!activeIncludeCompleted)}
      onSelectTask={props.onSelectTask}
      onToggleComplete={mut.toggleComplete}
      onQuickAddTask={mut.quickAddTask}
      onPostponeOverdue={mut.postponeOverdueTasks}
      onOpenMobileDrawer={props.onOpenDrawer}
      desktopSidebarCollapsed={props.desktopSidebarCollapsed}
      onExpandDesktopSidebar={props.onExpandDesktopSidebar}
      onOpenSync={props.onOpenSync}
    />
  );
}

function WorkspaceMainContent(props: MainContentProps) {
  const { ws, mut } = props;
  const isSearching = ws.isSearching;
  const sectionKey = isSearching ? "tasks" : ws.navMode.kind;
  const shouldAnimate = useAnimateOnKeyChange(sectionKey);

  let content: React.ReactNode;
  if (!isSearching && ws.navMode.kind === "calendar") {
    content = renderCalendarView(props);
  } else if (!isSearching && ws.navMode.kind === "quadrant") {
    content = (
      <QuadrantView
        tasks={ws.allActiveTasks}
        lists={ws.lists}
        selectedTaskId={ws.selectedTaskId}
        completingIds={ws.completingIds}
        syncStatus={ws.syncStatus}
        onSelectTask={props.onSelectTask}
        onToggleComplete={mut.toggleComplete}
        onMovePriority={(id, priority) => mut.updateTask(id, { priority })}
        onQuickAddToQuadrant={(priority, rawText, listId) =>
          mut.quickAddTask(rawText, { defaultPriority: priority, defaultListId: listId })
        }
        onOpenMobileDrawer={props.onOpenDrawer}
        desktopSidebarCollapsed={props.desktopSidebarCollapsed}
        onExpandDesktopSidebar={props.onExpandDesktopSidebar}
        onOpenSync={props.onOpenSync}
      />
    );
  } else if (!isSearching && ws.navMode.kind === "pomodoro") {
    content = (
      <PomodoroView
        snapshot={ws.pomodoro}
        stats={ws.focusStats}
        tasks={ws.allActiveTasks}
        knownTasks={ws.tasks}
        linkedDetail={ws.pomodoroTaskDetail}
        syncStatus={ws.syncStatus}
        onStartFocus={(id, min) => mut.runPomodoroAction("启动番茄专注失败", () => PomodoroService.startFocus(id, min))}
        onStartBreak={(long) => mut.runPomodoroAction("开始休息失败", () => PomodoroService.startBreak(long))}
        onPause={() => mut.runPomodoroAction("暂停计时失败", () => PomodoroService.pause())}
        onResume={() => mut.runPomodoroAction("继续计时失败", () => PomodoroService.resume())}
        onStop={() => mut.runPomodoroAction("结束计时失败", () => PomodoroService.stop())}
        onToggleComplete={mut.toggleComplete}
        onToggleSubtask={mut.toggleSubtask}
        onOpenMobileDrawer={props.onOpenDrawer}
        desktopSidebarCollapsed={props.desktopSidebarCollapsed}
        onExpandDesktopSidebar={props.onExpandDesktopSidebar}
        onOpenSync={props.onOpenSync}
        aiEnabled={props.aiEnabled}
        onOpenAIReview={props.onOpenAIReview}
      />
    );
  } else {
    content = renderTaskListView(props, isSearching);
  }

  return (
    <div key={sectionKey} className={`flex h-full min-w-0 flex-1 overflow-hidden ${shouldAnimate ? "tg-view-enter" : ""}`}>
      {content}
    </div>
  );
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
      className="tg-scrim-enter fixed inset-0 z-[var(--z-drawer)] flex bg-[var(--bg-scrim)] backdrop-blur-[1px] md:hidden"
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
        className="tg-drawer-left-enter safe-top safe-bottom h-full w-72 max-w-[85vw] bg-[var(--bg-sidebar)] shadow-[var(--shadow-floating)]"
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
  if (!isCompact) return <div className="tg-panel-right-enter flex h-full">{children}</div>;
  if (!mobileOpen) return null;
  return (
    <div
      ref={mobileRef}
      role="dialog"
      aria-modal="true"
      aria-label="任务详情"
      tabIndex={-1}
      className="tg-sheet-enter safe-top safe-bottom fixed inset-0 z-[var(--z-detail-overlay)] flex bg-[var(--bg-surface)]"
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
  settingsTab: SettingsTab | null;
  confirmReq: ConfirmRequest | null;
  confirmBusy: boolean;
  onOpenDrawer: () => void;
  onCloseDrawer: () => void;
  onOpenQuickAdd: () => void;
  onCloseQuickAdd: () => void;
  onCloseSettings: () => void;
  onCancelConfirm: () => void;
  onConfirmAction: () => void;
}

function WorkspaceOverlays(props: WorkspaceOverlaysProps) {
  const { ws, mut, ai } = props;
  const goNav = (mode: NavMode) => {
    props.onCloseDrawer();
    ws.setNavMode(mode);
  };
  return (
    <>
      {props.showFab && (
        <button type="button" onClick={props.onOpenQuickAdd} aria-label="快速添加任务" className="tg-fab fab-safe-bottom fixed right-4 z-[var(--z-fab)] flex h-14 w-14 items-center justify-center rounded-full shadow-[var(--shadow-floating)] md:hidden">
          <PlusIcon className="h-6 w-6" />
        </button>
      )}
      <MobileNav navMode={ws.navMode} mobileDrawerOpen={props.drawerOpen} isSearching={ws.isSearching} pomodoro={ws.pomodoro} onSelectToday={() => goNav({ kind: "tasks", view: "today" })} onSelectCalendar={() => goNav({ kind: "calendar" })} onOpenDrawer={props.onOpenDrawer} onSelectQuadrant={() => goNav({ kind: "quadrant" })} onSelectPomodoro={() => goNav({ kind: "pomodoro" })} />
      <MobileQuickAddSheet
        open={props.quickAddOpen}
        contextLabel={
          ws.navMode.kind === "tasks" && ws.navMode.view === "all"
            ? "收集箱"
            : props.viewTitle || "收集箱"
        }
        lists={ws.lists}
        defaultListId={ws.navMode.kind === "tasks" && ws.navMode.view === "list" ? ws.navMode.listId : undefined}
        isTodayView={ws.navMode.kind === "tasks" && (ws.navMode.view === "today" || ws.navMode.view === "next7")}
        onClose={props.onCloseQuickAdd}
        onQuickAdd={(raw, overrides) => mut.quickAddTask(raw, overrides)}
      />
      <SettingsModal
        open={props.settingsTab !== null}
        initialTab={props.settingsTab ?? "sync"}
        appInfo={ws.appInfo}
        syncStatus={ws.syncStatus}
        aiConfig={ai.config}
        onClose={props.onCloseSettings}
        onSyncLogin={mut.syncLogin}
        onSyncRegister={mut.syncRegister}
        onSyncNow={mut.syncNow}
        onSyncLogout={mut.syncLogout}
        onAIConfigChange={ai.setConfig}
        onOpenAI={() => {
          props.onCloseSettings();
          if (!ai.open) ai.openDefault();
        }}
        onBackupImported={(summary) => {
          ws.showToast(summary);
          ws.scheduleRefresh();
          if (ws.selectedTaskIdRef.current) void ws.refreshDetailIfSelected(ws.selectedTaskIdRef.current);
        }}
      />
      <ConfirmDialog request={props.confirmReq} busy={props.confirmBusy} onCancel={props.onCancelConfirm} onConfirm={props.onConfirmAction} />
      <ToastBanner error={ws.error} toast={ws.toast} onDismissError={() => ws.setError(null)} onRetry={ws.errorRetryable ? () => void ws.refreshNow() : undefined} onDismissToast={ws.dismissToast} />
    </>
  );
}

function WorkspaceSidebar({
  ws,
  mut,
  aiEnabled,
  aiOpen,
  aiHasPending,
  onOpenAI,
  onOpenSync,
  onOpenBackup,
  onOpenSettings,
  onCollapseDesktop,
  onCloseMobile,
}: {
  ws: WorkspaceState;
  mut: ReturnType<typeof useWorkspaceMutations>;
  aiEnabled: boolean;
  aiOpen: boolean;
  aiHasPending?: boolean;
  onOpenAI: () => void;
  onOpenSync: () => void;
  onOpenBackup: () => void;
  onOpenSettings: () => void;
  onCollapseDesktop?: () => void;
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
      onOpenBackup={onOpenBackup}
      onOpenSettings={onOpenSettings}
      aiEnabled={aiEnabled}
      aiOpen={aiOpen}
      aiHasPending={aiHasPending}
      onOpenAI={onOpenAI}
      onCreateList={mut.createList}
      onUpdateList={mut.updateList}
      onRequestDeleteList={mut.deleteListConfirmed}
      onCreateTag={mut.createTag}
      onUpdateTag={mut.updateTag}
      onRequestDeleteTag={mut.deleteTagConfirmed}
      onCollapseDesktop={onCollapseDesktop}
      onCloseMobile={onCloseMobile}
    />
  );
}

function useConfirmAction() {
  const [req, setReq] = useState<ConfirmRequest | null>(null);
  const [busy, setBusy] = useState(false);
  const cancel = () => { if (!busy) setReq(null); };
  const confirm = async () => {
    if (!req || busy) return;
    setBusy(true);
    try {
      await req.onConfirm();
      setReq(null);
    } finally {
      setBusy(false);
    }
  };
  return { req, setReq, busy, cancel, confirm };
}

function computeWorkspaceVisibility(ws: WorkspaceState, isCompact: boolean, aiOpen: boolean) {
  const isSearching = ws.searchQuery.trim().length > 0;
  const hasDetail = Boolean(ws.detail);
  const allowDetailInView = isSearching || ws.navMode.kind !== "pomodoro";
  const showDetailPane = hasDetail && allowDetailInView && (isCompact || !aiOpen);
  const canQuickAddInView = !isSearching && ws.navMode.kind === "tasks" && ws.navMode.view !== "completed";
  const showFab = canQuickAddInView && !(isCompact && hasDetail);
  return { hasDetail, showDetailPane, canQuickAddInView, showFab };
}

export function resolveDesktopTaskSelect(
  id: string | null,
  isCompact: boolean,
  aiOpen: boolean,
  aiBusy: boolean
): "block_busy" | "close_ai_and_select" | "select" {
  if (!id || isCompact || !aiOpen) return "select";
  return aiBusy ? "block_busy" : "close_ai_and_select";
}

function MainWorkspace() {
  const ws = useWorkspace();
  const isCompact = useMediaQuery("(max-width: 1023px)");
  const isDesktopSidebar = useMediaQuery("(min-width: 768px)");
  const [drawerOpen, setDrawerOpen] = useState(false);
  const [quickAddOpen, setQuickAddOpen] = useState(false);
  const [settingsTab, setSettingsTab] = useState<SettingsTab | null>(null);
  const confirm = useConfirmAction();

  const closeDrawer = useCallback(() => setDrawerOpen(false), []);
  const modalBlocked = settingsTab !== null || quickAddOpen || confirm.req !== null;
  const ai = useAIModalState(modalBlocked, closeDrawer);
  const vis = computeWorkspaceVisibility(ws, isCompact, ai.open);
  const desktopSidebar = useDesktopSidebar(
    isDesktopSidebar,
    modalBlocked || (isCompact && (ai.open || vis.showDetailPane))
  );
  const mut = useWorkspaceMutations(ws, confirm.setReq);
  const viewHeader = computeViewHeader(ws.navMode, ws.searchQuery, ws.lists, ws.tags);
  const isDesktopOS = !ws.appInfo || (ws.appInfo.os !== "ios" && ws.appInfo.os !== "android");

  useEffect(() => { if (!vis.canQuickAddInView) setQuickAddOpen(false); }, [vis.canQuickAddInView]);
  useEffect(() => { if (isDesktopSidebar) { setDrawerOpen(false); setQuickAddOpen(false); } }, [isDesktopSidebar]);

  const openSync = () => setSettingsTab("sync");
  const openBackup = () => setSettingsTab("backup");
  const handleSelectTask = (id: string | null) => {
    const action = resolveDesktopTaskSelect(id, isCompact, ai.open, ai.busy);
    if (action === "block_busy") {
      ws.showToast("AI 正在生成或应用中，请等待完成后查看详情或先取消生成");
      return;
    }
    if (action === "close_ai_and_select") ai.close();
    ws.selectTask(id);
  };
  const handleAIApplied = (message: string) => {
    ws.showToast(message);
    ws.scheduleRefresh();
    if (ws.selectedTaskIdRef.current) void ws.refreshDetailIfSelected(ws.selectedTaskIdRef.current);
  };

  return (
    <div className="safe-top flex h-screen w-screen flex-col overflow-hidden bg-[var(--bg-canvas)] text-[var(--text-primary)]">
      <a href="#main-content" className="sr-only focus:not-sr-only focus:fixed focus:top-2 focus:left-2 focus:z-[var(--z-toast)] focus:rounded-lg focus:bg-[var(--accent)] focus:px-3 focus:py-2 focus:text-xs focus:font-medium focus:text-white">
        跳到主内容
      </a>
      <div className="flex min-h-0 flex-1 overflow-hidden">
        {!desktopSidebar.collapsed && (
          <div className="hidden h-full md:flex">
            <WorkspaceSidebar ws={ws} mut={mut} aiEnabled={ai.config.enabled} aiOpen={ai.open} aiHasPending={ai.hasPending} onOpenAI={ai.toggle} onOpenSync={openSync} onOpenBackup={openBackup} onOpenSettings={openSync} onCollapseDesktop={desktopSidebar.collapse} />
          </div>
        )}
        <MobileDrawerDialog open={drawerOpen} onClose={closeDrawer}>
          <WorkspaceSidebar ws={ws} mut={mut} aiEnabled={ai.config.enabled} aiOpen={ai.open} aiHasPending={ai.hasPending} onOpenAI={ai.toggle} onOpenSync={openSync} onOpenBackup={openBackup} onOpenSettings={openSync} onCloseMobile={closeDrawer} />
        </MobileDrawerDialog>
        <main id="main-content" className="flex min-w-0 flex-1 overflow-hidden">
          <WorkspaceMainContent ws={ws} mut={mut} viewHeader={viewHeader} aiEnabled={ai.config.enabled} aiOpen={ai.open} desktopSidebarCollapsed={desktopSidebar.collapsed} onExpandDesktopSidebar={desktopSidebar.expand} onSelectTask={handleSelectTask} onOpenDrawer={() => setDrawerOpen(true)} onOpenSync={openSync} onOpenAISchedule={ai.openSchedule} onOpenAIReview={ai.openReview} />
        </main>
        <DetailPaneHost showDetailPane={vis.showDetailPane} isCompact={isCompact} hasDetail={vis.hasDetail} onClose={() => ws.selectTask(null)}>
          <TaskDetailPane detail={ws.detail} lists={ws.lists} tags={ws.tags} aiEnabled={ai.config.enabled} onBreakdownTask={ai.openBreakdown} onClose={() => ws.selectTask(null)} onUpdateTask={mut.updateTask} onToggleComplete={mut.toggleComplete} onRequestDeleteTask={mut.deleteTaskConfirmed} onSetTags={mut.setTaskTags} onCreateTag={mut.createTag} onCreateSubtask={mut.createSubtask} onToggleSubtask={mut.toggleSubtask} onUpdateSubtaskTitle={mut.updateSubtaskTitle} onRequestDeleteSubtask={mut.deleteSubtaskConfirmed} onStartFocus={(id) => mut.startFocusForTask(id)} />
        </DetailPaneHost>
        <AICopilotModal open={ai.open} layout={isCompact ? "overlay" : "docked"} config={ai.config} lists={ws.lists} tasks={ws.allActiveTasks} initialTab={ai.initialTab} initialScheduleListId={ai.scheduleListId} initialBreakdownTask={ai.breakdownTask} activationKey={ai.activationKey} allowExternalAgents={isDesktopOS} onClose={ai.close} onOpenSettings={setSettingsTab} onApplied={handleAIApplied} onStartFocus={(taskId, minutes) => mut.startFocusForTask(taskId, minutes, ai.close)} onBusyChange={ai.setBusy} onPendingChange={ai.setHasPending} />
      </div>
      <WorkspaceOverlays ws={ws} mut={mut} ai={ai} viewTitle={viewHeader.title} showFab={vis.showFab} drawerOpen={drawerOpen} quickAddOpen={quickAddOpen} settingsTab={settingsTab} confirmReq={confirm.req} confirmBusy={confirm.busy} onOpenDrawer={() => setDrawerOpen(true)} onCloseDrawer={closeDrawer} onOpenQuickAdd={() => setQuickAddOpen(true)} onCloseQuickAdd={() => setQuickAddOpen(false)} onCloseSettings={() => setSettingsTab(null)} onCancelConfirm={confirm.cancel} onConfirmAction={() => void confirm.confirm()} />
    </div>
  );
}
