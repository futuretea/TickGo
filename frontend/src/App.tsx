import { useEffect, useState } from "react";
import { PomodoroService, type List, type Tag } from "./generated/mygo";
import { ConfirmDialog } from "./components/ConfirmDialog";
import { PlusIcon } from "./components/Icons";
import { MobileNav } from "./components/MobileNav";
import { ToastBanner } from "./components/ToastBanner";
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
import type { ConfirmRequest, NavMode } from "./lib/types";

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

function useCompactViewport(): boolean {
  const [compact, setCompact] = useState(() =>
    typeof window !== "undefined" && typeof window.matchMedia === "function"
      ? window.matchMedia("(max-width: 1023px)").matches
      : false
  );
  useEffect(() => {
    if (typeof window === "undefined" || typeof window.matchMedia !== "function") return;
    const mql = window.matchMedia("(max-width: 1023px)");
    const update = () => setCompact(mql.matches);
    update();
    mql.addEventListener("change", update);
    return () => mql.removeEventListener("change", update);
  }, []);
  return compact;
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

function WorkspaceMainContent({ ws, mut, viewHeader, onOpenDrawer, onOpenSync }: MainContentProps) {
  const isSearching = ws.searchQuery.trim().length > 0;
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
  const taskView = !isSearching && ws.navMode.kind === "tasks" ? ws.navMode.view : null;
  return (
    <TaskListPane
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
      showCompletedToggle={taskView !== null && taskView !== "completed"}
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
      className="fixed inset-0 z-40 flex bg-black/45 md:hidden"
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
        className="safe-top safe-bottom h-full w-72 max-w-[85vw] bg-slate-100 shadow-2xl dark:bg-slate-900"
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
      className="safe-top safe-bottom fixed inset-0 z-30 flex bg-white dark:bg-slate-950"
    >
      {children}
    </div>
  );
}

function MainWorkspace() {
  const ws = useWorkspace();
  const isCompact = useCompactViewport();
  const [drawerOpen, setDrawerOpen] = useState(false);
  const [quickAddOpen, setQuickAddOpen] = useState(false);
  const [syncOpen, setSyncOpen] = useState(false);
  const [confirmReq, setConfirmReq] = useState<ConfirmRequest | null>(null);
  const [confirmBusy, setConfirmBusy] = useState(false);

  const mut = useWorkspaceMutations(ws, setConfirmReq);
  const viewHeader = computeViewHeader(ws.navMode, ws.searchQuery, ws.lists, ws.tags);
  const isSearching = ws.searchQuery.trim().length > 0;
  const showDetailPane =
    isSearching || ws.navMode.kind === "tasks" || (ws.navMode.kind === "quadrant" && Boolean(ws.detail));
  const canQuickAddInView = !isSearching && ws.navMode.kind === "tasks" && ws.navMode.view !== "completed";
  const showFab = canQuickAddInView && !(isCompact && Boolean(ws.detail));

  useEffect(() => {
    if (!canQuickAddInView) setQuickAddOpen(false);
  }, [canQuickAddInView]);

  const sidebarEl = (onCloseMobile?: () => void) => (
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
      onOpenSync={() => setSyncOpen(true)}
      onCreateList={mut.createList}
      onUpdateList={mut.updateList}
      onRequestDeleteList={mut.deleteListConfirmed}
      onCreateTag={mut.createTag}
      onUpdateTag={mut.updateTag}
      onRequestDeleteTag={mut.deleteTagConfirmed}
      onCloseMobile={onCloseMobile}
    />
  );

  return (
    <div className="safe-top flex h-screen w-screen flex-col overflow-hidden bg-slate-50 text-slate-900 dark:bg-slate-950 dark:text-slate-100">
      <a href="#main-content" className="sr-only focus:not-sr-only focus:fixed focus:top-2 focus:left-2 focus:z-50 focus:rounded-lg focus:bg-indigo-600 focus:px-3 focus:py-2 focus:text-xs focus:font-medium focus:text-white">
        跳到主内容
      </a>
      <div className="flex min-h-0 flex-1 overflow-hidden">
        <div className="hidden h-full md:flex">{sidebarEl()}</div>
        <MobileDrawerDialog open={drawerOpen} onClose={() => setDrawerOpen(false)}>
          {sidebarEl(() => setDrawerOpen(false))}
        </MobileDrawerDialog>
        <main id="main-content" className="flex min-w-0 flex-1 overflow-hidden">
          <WorkspaceMainContent ws={ws} mut={mut} viewHeader={viewHeader} onOpenDrawer={() => setDrawerOpen(true)} onOpenSync={() => setSyncOpen(true)} />
        </main>
        <DetailPaneHost showDetailPane={showDetailPane} isCompact={isCompact} hasDetail={Boolean(ws.detail)} onClose={() => ws.selectTask(null)}>
          <TaskDetailPane detail={ws.detail} lists={ws.lists} tags={ws.tags} onClose={() => ws.selectTask(null)} onUpdateTask={mut.updateTask} onToggleComplete={mut.toggleComplete} onRequestDeleteTask={mut.deleteTaskConfirmed} onSetTags={mut.setTaskTags} onCreateTag={mut.createTag} onCreateSubtask={mut.createSubtask} onToggleSubtask={mut.toggleSubtask} onUpdateSubtaskTitle={mut.updateSubtaskTitle} onRequestDeleteSubtask={mut.deleteSubtaskConfirmed} onStartFocus={(id) => mut.startFocusForTask(id)} />
        </DetailPaneHost>
      </div>
      {showFab && (
        <button type="button" onClick={() => setQuickAddOpen(true)} aria-label="快速添加任务" className="fab-safe-bottom fixed right-4 z-20 flex h-14 w-14 items-center justify-center rounded-full bg-indigo-600 text-white shadow-lg shadow-indigo-600/30 transition-transform hover:bg-indigo-700 active:scale-95 md:hidden">
          <PlusIcon className="h-6 w-6" />
        </button>
      )}
      <MobileNav navMode={ws.navMode} mobileDrawerOpen={drawerOpen} pomodoro={ws.pomodoro} onSelectToday={() => { setDrawerOpen(false); ws.setNavMode({ kind: "tasks", view: "today" }); }} onOpenDrawer={() => setDrawerOpen(true)} onSelectQuadrant={() => { setDrawerOpen(false); ws.setNavMode({ kind: "quadrant" }); }} onSelectPomodoro={() => { setDrawerOpen(false); ws.setNavMode({ kind: "pomodoro" }); }} />
      <MobileQuickAddSheet open={quickAddOpen} contextLabel={viewHeader.title || "收集箱"} onClose={() => setQuickAddOpen(false)} onQuickAdd={(raw) => mut.quickAddTask(raw)} />
      <SyncModal open={syncOpen} status={ws.syncStatus} onClose={() => setSyncOpen(false)} onLogin={mut.syncLogin} onRegister={mut.syncRegister} onSyncNow={mut.syncNow} onLogout={mut.syncLogout} />
      <ConfirmDialog request={confirmReq} busy={confirmBusy} onCancel={() => { if (!confirmBusy) setConfirmReq(null); }} onConfirm={async () => { if (!confirmReq || confirmBusy) return; setConfirmBusy(true); try { await confirmReq.onConfirm(); setConfirmReq(null); } finally { setConfirmBusy(false); } }} />
      <ToastBanner error={ws.error} toast={ws.toast} onDismissError={() => ws.setError(null)} onRetry={() => void ws.refreshNow()} onDismissToast={ws.dismissToast} />
    </div>
  );
}
