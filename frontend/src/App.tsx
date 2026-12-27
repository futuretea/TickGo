import { useCallback, useEffect, useMemo, useState } from "react";
import { GridIcon, ListIcon, PlusIcon, SunIcon, TimerIcon } from "./components/Icons";
import { PomodoroView } from "./features/pomodoro/PomodoroView";
import { QuadrantView } from "./features/quadrant/QuadrantView";
import { MobileQuickAddSheet } from "./features/quickadd/MobileQuickAddSheet";
import { QuickAddPanel } from "./features/quickadd/QuickAddPanel";
import { Sidebar, type NavSelection } from "./features/sidebar/Sidebar";
import { SyncModal } from "./features/sync/SyncModal";
import { TaskDetailPane } from "./features/tasks/TaskDetailPane";
import { TaskListPane } from "./features/tasks/TaskListPane";
import { endOfDayMs, localTimezone } from "./lib/format";
import {
  AppService,
  events,
  ListService,
  PomodoroService,
  SyncService,
  TagService,
  TaskService,
  type FocusStats,
  type List,
  type Priority,
  type SidebarCounts,
  type SmartView,
  type Snapshot,
  type Status as SyncStatus,
  type Tag,
  type TaskDetail,
  type TaskUpdateInput,
  type TaskView,
} from "./mygo";

export function App() {
  if (typeof window !== "undefined" && window.location.hash === "#quickadd") {
    return <QuickAddPanel />;
  }
  return <MainWorkspace />;
}

function MainWorkspace() {
  const [selection, setSelection] = useState<NavSelection>({ view: "today" });
  const [searchQuery, setSearchQuery] = useState("");
  const [includeCompleted, setIncludeCompleted] = useState(false);

  const [lists, setLists] = useState<List[]>([]);
  const [tags, setTags] = useState<Tag[]>([]);
  const [tasks, setTasks] = useState<TaskView[]>([]);
  const [counts, setCounts] = useState<SidebarCounts | null>(null);
  const [pendingOutbox, setPendingOutbox] = useState(0);

  const [pomodoro, setPomodoro] = useState<Snapshot | null>(null);
  const [focusStats, setFocusStats] = useState<FocusStats | null>(null);
  const [syncStatus, setSyncStatus] = useState<SyncStatus | null>(null);
  const [syncModalOpen, setSyncModalOpen] = useState(false);
  const [mobileQuickAddOpen, setMobileQuickAddOpen] = useState(false);

  const [selectedTaskId, setSelectedTaskId] = useState<string | null>(null);
  const [detail, setDetail] = useState<TaskDetail | null>(null);
  const [mobileDrawerOpen, setMobileDrawerOpen] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const tz = useMemo(() => localTimezone(), []);
  const listsById = useMemo(() => new Map(lists.map((l) => [l.id, l])), [lists]);
  const tagsById = useMemo(() => new Map(tags.map((t) => [t.id, t])), [tags]);

  const loadWorkspace = useCallback(async () => {
    try {
      const nowMs = Date.now();
      const trimmedSearch = searchQuery.trim();
      const queryView: SmartView =
        trimmedSearch || selection.view === "quadrant" || selection.view === "pomodoro"
          ? "all"
          : selection.view;

      const [nextLists, nextTags, nextCounts, nextTasks, appInfo, nextPomo, nextFocus, nextSync] =
        await Promise.all([
          ListService.list(),
          TagService.list(),
          TaskService.sidebarCounts(nowMs, tz),
          TaskService.query({
            view: queryView,
            listId: queryView === "list" ? selection.listId : undefined,
            tagId: queryView === "tag" ? selection.tagId : undefined,
            searchQuery: trimmedSearch || undefined,
            includeCompleted: trimmedSearch
              ? true
              : selection.view === "quadrant" || selection.view === "pomodoro"
                ? false
                : includeCompleted,
            nowMs,
            timezone: tz,
          }),
          AppService.info(),
          PomodoroService.state(),
          PomodoroService.stats(nowMs, tz),
          SyncService.status(),
        ]);

      setLists(nextLists);
      setTags(nextTags);
      setCounts(nextCounts);
      setTasks(nextTasks);
      setPendingOutbox(appInfo.stats.pendingOutbox);
      setPomodoro(nextPomo);
      setFocusStats(nextFocus);
      setSyncStatus(nextSync);
      setError(null);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    }
  }, [includeCompleted, searchQuery, selection.listId, selection.tagId, selection.view, tz]);

  const loadDetail = useCallback(async (id: string | null) => {
    if (!id) {
      setDetail(null);
      return;
    }
    try {
      setDetail(await TaskService.getDetail(id));
    } catch {
      setDetail(null);
      setSelectedTaskId(null);
    }
  }, []);

  useEffect(() => {
    void loadWorkspace();
  }, [loadWorkspace]);

  useEffect(() => {
    void loadDetail(selectedTaskId);
  }, [loadDetail, selectedTaskId]);

  useEffect(() => {
    const offData = events.dataChanged.on(() => {
      void loadWorkspace();
      if (selectedTaskId) {
        void loadDetail(selectedTaskId);
      }
    });
    const offPomo = events.pomodoroTick.on((snap) => {
      setPomodoro(snap);
    });
    const offSync = events.syncStatus.on((st) => {
      setSyncStatus(st);
      setPendingOutbox(st.pendingCount);
    });
    return () => {
      offData();
      offPomo();
      offSync();
    };
  }, [loadDetail, loadWorkspace, selectedTaskId]);

  const currentHeading = useMemo(() => {
    if (searchQuery.trim()) {
      return { title: `搜索 “${searchQuery.trim()}”`, subtitle: `共 ${tasks.length} 条结果` };
    }
    switch (selection.view) {
      case "today":
        return { title: "今天", subtitle: "今日到期与已过期任务" };
      case "next7":
        return { title: "最近 7 天", subtitle: "未来一周日程" };
      case "inbox":
        return { title: "收集箱", subtitle: "未归类的快速收集任务" };
      case "all":
        return { title: "全部任务" };
      case "completed":
        return { title: "已完成" };
      case "list": {
        const list = selection.listId ? listsById.get(selection.listId) : undefined;
        return { title: list?.name ?? "清单" };
      }
      case "tag": {
        const tag = selection.tagId ? tagsById.get(selection.tagId) : undefined;
        return { title: tag ? `#${tag.name}` : "标签" };
      }
      default:
        return { title: "TickGo" };
    }
  }, [listsById, searchQuery, selection.listId, selection.tagId, selection.view, tagsById, tasks.length]);

  async function handleQuickCreate(payload: { title: string; priority: Priority; dueAtMs?: number }) {
    const dueAtMs =
      payload.dueAtMs ?? (selection.view === "today" ? endOfDayMs(0) : undefined);
    const created = await TaskService.create({
      title: payload.title,
      priority: payload.priority,
      listId: selection.view === "list" ? selection.listId : undefined,
      tagIds: selection.view === "tag" && selection.tagId ? [selection.tagId] : undefined,
      dueAtMs,
      dueAllDay: Boolean(dueAtMs),
      dueTz: tz,
    });
    setSelectedTaskId(created.id);
    await loadWorkspace();
  }

  async function handleToggleComplete(id: string) {
    await TaskService.toggleComplete(id, tz);
    await loadWorkspace();
    if (selectedTaskId === id) {
      await loadDetail(id);
    }
  }

  async function handleUpdateTask(id: string, patch: TaskUpdateInput) {
    await TaskService.update(id, patch);
    await Promise.all([loadWorkspace(), loadDetail(id)]);
  }

  async function handleDeleteTask(id: string) {
    await TaskService.delete(id);
    if (selectedTaskId === id) {
      setSelectedTaskId(null);
      setDetail(null);
    }
    await loadWorkspace();
  }

  async function handleStartFocusTask(taskId: string) {
    const snap = await PomodoroService.startFocus(taskId, 25);
    setPomodoro(snap);
    setSelection({ view: "pomodoro" });
    setSelectedTaskId(null);
  }

  const showDetailInspector =
    selection.view !== "pomodoro" || Boolean(detail);

  const detailPane = (
    <TaskDetailPane
      detail={detail}
      lists={lists}
      tags={tags}
      onClose={() => setSelectedTaskId(null)}
      onUpdate={handleUpdateTask}
      onToggleComplete={handleToggleComplete}
      onDelete={handleDeleteTask}
      onStartFocusTask={handleStartFocusTask}
      onSetTags={async (tid, tids) => {
        await TaskService.setTags(tid, tids);
        await Promise.all([loadWorkspace(), loadDetail(tid)]);
      }}
      onCreateSubtask={async (tid, title) => {
        await TaskService.createSubtask(tid, title);
        await Promise.all([loadWorkspace(), loadDetail(tid)]);
      }}
      onToggleSubtask={async (sid) => {
        await TaskService.toggleSubtask(sid);
        if (selectedTaskId) {
          await Promise.all([loadWorkspace(), loadDetail(selectedTaskId)]);
        }
      }}
      onDeleteSubtask={async (sid) => {
        await TaskService.deleteSubtask(sid);
        if (selectedTaskId) {
          await Promise.all([loadWorkspace(), loadDetail(selectedTaskId)]);
        }
      }}
    />
  );

  const sidebarNode = (
    <Sidebar
      selection={selection}
      onSelect={(next) => {
        setSelection(next);
        setSearchQuery("");
        setMobileDrawerOpen(false);
      }}
      searchQuery={searchQuery}
      onSearchChange={setSearchQuery}
      lists={lists}
      tags={tags}
      counts={counts}
      pendingOutbox={pendingOutbox}
      pomodoro={pomodoro}
      syncStatus={syncStatus}
      onOpenSync={() => {
        setMobileDrawerOpen(false);
        setSyncModalOpen(true);
      }}
      onCreateList={async (name, color) => {
        const created = await ListService.create({ name, color });
        setSelection({ view: "list", listId: created.id });
        setMobileDrawerOpen(false);
        await loadWorkspace();
      }}
      onDeleteList={async (id) => {
        await ListService.delete(id);
        if (selection.view === "list" && selection.listId === id) {
          setSelection({ view: "inbox" });
        }
        await loadWorkspace();
      }}
      onCreateTag={async (name) => {
        const created = await TagService.create({ name });
        setSelection({ view: "tag", tagId: created.id });
        setMobileDrawerOpen(false);
        await loadWorkspace();
      }}
      onDeleteTag={async (id) => {
        await TagService.delete(id);
        if (selection.view === "tag" && selection.tagId === id) {
          setSelection({ view: "all" });
        }
        await loadWorkspace();
      }}
    />
  );

  return (
    <div className="safe-top flex h-full flex-col overflow-hidden bg-slate-50 text-slate-900 dark:bg-slate-950 dark:text-slate-100">
      {error && <div className="bg-rose-600 px-4 py-1.5 text-xs text-white">{error}</div>}

      <div className="relative flex min-h-0 flex-1 overflow-hidden">
        <aside className="hidden w-60 shrink-0 border-r border-slate-200 md:block dark:border-slate-800">
          {sidebarNode}
        </aside>

        {mobileDrawerOpen && (
          <div className="fixed inset-0 z-40 flex md:hidden">
            <div className="w-72 max-w-[82vw] shadow-xl">{sidebarNode}</div>
            <button
              type="button"
              aria-label="关闭侧边栏"
              onClick={() => setMobileDrawerOpen(false)}
              className="flex-1 bg-slate-950/40"
            />
          </div>
        )}

        <main className="min-w-0 flex-1">
          {selection.view === "quadrant" && !searchQuery.trim() ? (
            <QuadrantView
              tasks={tasks}
              lists={lists}
              selectedTaskId={selectedTaskId}
              onSelectTask={setSelectedTaskId}
              onToggleComplete={handleToggleComplete}
              onMovePriority={async (taskId, priority) => {
                await handleUpdateTask(taskId, { priority });
              }}
              onQuickAddInQuadrant={async (title, priority, listId) => {
                const created = await TaskService.create({
                  title,
                  priority,
                  listId,
                  dueAllDay: false,
                  dueTz: tz,
                });
                setSelectedTaskId(created.id);
                await loadWorkspace();
              }}
              onOpenMobileDrawer={() => setMobileDrawerOpen(true)}
            />
          ) : selection.view === "pomodoro" && !searchQuery.trim() ? (
            <PomodoroView
              snapshot={pomodoro}
              stats={focusStats}
              tasks={tasks}
              onStartFocus={async (taskId, min) => {
                setPomodoro(await PomodoroService.startFocus(taskId, min));
              }}
              onStartBreak={async (longBreak) => {
                setPomodoro(await PomodoroService.startBreak(longBreak));
              }}
              onPause={async () => setPomodoro(await PomodoroService.pause())}
              onResume={async () => setPomodoro(await PomodoroService.resume())}
              onStop={async () => {
                setPomodoro(await PomodoroService.stop());
                await loadWorkspace();
              }}
              onOpenMobileDrawer={() => setMobileDrawerOpen(true)}
            />
          ) : (
            <TaskListPane
              title={currentHeading.title}
              subtitle={currentHeading.subtitle}
              tasks={tasks}
              selectedTaskId={selectedTaskId}
              onSelectTask={setSelectedTaskId}
              onToggleComplete={handleToggleComplete}
              onQuickCreate={handleQuickCreate}
              includeCompleted={includeCompleted}
              onToggleIncludeCompleted={() => setIncludeCompleted((v) => !v)}
              showCompletedToggle={selection.view !== "completed" && !searchQuery.trim()}
              listsById={listsById}
              tagsById={tagsById}
              syncStatus={syncStatus}
              onOpenSync={() => setSyncModalOpen(true)}
              onOpenMobileDrawer={() => setMobileDrawerOpen(true)}
            />
          )}
        </main>

        {showDetailInspector && (
          <aside className="hidden w-[360px] shrink-0 border-l border-slate-200 lg:block dark:border-slate-800">
            {detailPane}
          </aside>
        )}

        {detail && (
          <div className="fixed inset-0 z-30 flex justify-end lg:hidden">
            <button
              type="button"
              aria-label="关闭详情"
              onClick={() => setSelectedTaskId(null)}
              className="hidden flex-1 bg-slate-950/30 sm:block"
            />
            <div className="h-full w-full shadow-xl sm:max-w-md">{detailPane}</div>
          </div>
        )}
      </div>

      {/* Mobile floating quick-add button */}
      {selection.view !== "pomodoro" && !detail && !mobileDrawerOpen && (
        <button
          type="button"
          onClick={() => setMobileQuickAddOpen(true)}
          aria-label="快速添加任务"
          className="fixed right-4 bottom-20 z-20 flex h-13 w-13 items-center justify-center rounded-full bg-indigo-600 text-white shadow-lg shadow-indigo-600/30 active:scale-95 md:hidden"
        >
          <PlusIcon className="h-6 w-6" />
        </button>
      )}

      {/* Mobile bottom tab bar: 今天 / 清单 / 四象限 / 番茄钟 */}
      <nav className="safe-bottom grid grid-cols-4 border-t border-slate-200 bg-white md:hidden dark:border-slate-800 dark:bg-slate-950">
        <button
          type="button"
          onClick={() => {
            setSelection({ view: "today" });
            setSearchQuery("");
            setMobileDrawerOpen(false);
          }}
          className={`flex flex-col items-center gap-0.5 py-2 text-[11px] ${
            selection.view === "today" && !mobileDrawerOpen
              ? "font-medium text-indigo-600 dark:text-indigo-400"
              : "text-slate-500"
          }`}
        >
          <SunIcon className="h-5 w-5" />
          今天
        </button>
        <button
          type="button"
          onClick={() => setMobileDrawerOpen(true)}
          className={`flex flex-col items-center gap-0.5 py-2 text-[11px] ${
            mobileDrawerOpen ? "font-medium text-indigo-600 dark:text-indigo-400" : "text-slate-500"
          }`}
        >
          <ListIcon className="h-5 w-5" />
          清单
        </button>
        <button
          type="button"
          onClick={() => {
            setSelection({ view: "quadrant" });
            setSearchQuery("");
            setMobileDrawerOpen(false);
          }}
          className={`flex flex-col items-center gap-0.5 py-2 text-[11px] ${
            selection.view === "quadrant" && !mobileDrawerOpen
              ? "font-medium text-indigo-600 dark:text-indigo-400"
              : "text-slate-500"
          }`}
        >
          <GridIcon className="h-5 w-5" />
          四象限
        </button>
        <button
          type="button"
          onClick={() => {
            setSelection({ view: "pomodoro" });
            setSearchQuery("");
            setMobileDrawerOpen(false);
          }}
          className={`flex flex-col items-center gap-0.5 py-2 text-[11px] ${
            selection.view === "pomodoro" && !mobileDrawerOpen
              ? "font-medium text-indigo-600 dark:text-indigo-400"
              : "text-slate-500"
          }`}
        >
          <TimerIcon className="h-5 w-5" />
          {pomodoro && pomodoro.state !== "idle" ? pomodoro.trayText : "番茄钟"}
        </button>
      </nav>
      <MobileQuickAddSheet
        open={mobileQuickAddOpen}
        onClose={() => setMobileQuickAddOpen(false)}
        onCreated={async (id) => {
          setSelectedTaskId(id);
          await loadWorkspace();
        }}
      />

      <SyncModal
        open={syncModalOpen}
        status={syncStatus}
        onClose={() => setSyncModalOpen(false)}
        onLogin={async (url, email, password) => {
          setSyncStatus(await SyncService.login(url, email, password));
          await loadWorkspace();
        }}
        onRegister={async (url, email, password) => {
          setSyncStatus(await SyncService.register(url, email, password));
          await loadWorkspace();
        }}
        onSyncNow={async () => {
          setSyncStatus(await SyncService.syncNow());
          await loadWorkspace();
        }}
        onLogout={async () => {
          setSyncStatus(await SyncService.logout());
          await loadWorkspace();
        }}
      />
    </div>
  );
}
