import { useCallback, useEffect, useMemo, useState } from "react";
import { CalendarIcon, InboxIcon, ListIcon, SunIcon } from "./components/Icons";
import { Sidebar, type NavSelection } from "./features/sidebar/Sidebar";
import { TaskDetailPane } from "./features/tasks/TaskDetailPane";
import { TaskListPane } from "./features/tasks/TaskListPane";
import { endOfDayMs, localTimezone } from "./lib/format";
import {
  AppService,
  events,
  ListService,
  TagService,
  TaskService,
  type List,
  type Priority,
  type SidebarCounts,
  type Tag,
  type TaskDetail,
  type TaskUpdateInput,
  type TaskView,
} from "./mygo";

export function App() {
  const [selection, setSelection] = useState<NavSelection>({ view: "today" });
  const [searchQuery, setSearchQuery] = useState("");
  const [includeCompleted, setIncludeCompleted] = useState(false);

  const [lists, setLists] = useState<List[]>([]);
  const [tags, setTags] = useState<Tag[]>([]);
  const [tasks, setTasks] = useState<TaskView[]>([]);
  const [counts, setCounts] = useState<SidebarCounts | null>(null);
  const [pendingOutbox, setPendingOutbox] = useState(0);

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
      const [nextLists, nextTags, nextCounts, nextTasks, appInfo] = await Promise.all([
        ListService.list(),
        TagService.list(),
        TaskService.sidebarCounts(nowMs, tz),
        TaskService.query({
          view: trimmedSearch ? "all" : selection.view,
          listId: selection.listId,
          tagId: selection.tagId,
          searchQuery: trimmedSearch || undefined,
          includeCompleted: trimmedSearch ? true : includeCompleted,
          nowMs,
          timezone: tz,
        }),
        AppService.info(),
      ]);
      setLists(nextLists);
      setTags(nextTags);
      setCounts(nextCounts);
      setTasks(nextTasks);
      setPendingOutbox(appInfo.stats.pendingOutbox);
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
      const d = await TaskService.getDetail(id);
      setDetail(d);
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
    return events.dataChanged.on(() => {
      void loadWorkspace();
      if (selectedTaskId) {
        void loadDetail(selectedTaskId);
      }
    });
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

  async function handleCreateList(name: string, color: string) {
    const created = await ListService.create({ name, color });
    setSelection({ view: "list", listId: created.id });
    setMobileDrawerOpen(false);
    await loadWorkspace();
  }

  async function handleDeleteList(id: string) {
    await ListService.delete(id);
    if (selection.view === "list" && selection.listId === id) {
      setSelection({ view: "inbox" });
    }
    await loadWorkspace();
  }

  async function handleCreateTag(name: string) {
    const created = await TagService.create({ name });
    setSelection({ view: "tag", tagId: created.id });
    setMobileDrawerOpen(false);
    await loadWorkspace();
  }

  async function handleDeleteTag(id: string) {
    await TagService.delete(id);
    if (selection.view === "tag" && selection.tagId === id) {
      setSelection({ view: "all" });
    }
    await loadWorkspace();
  }

  return (
    <div className="safe-top flex h-full flex-col overflow-hidden bg-slate-50 text-slate-900 dark:bg-slate-950 dark:text-slate-100">
      {error && (
        <div className="bg-rose-600 px-4 py-1.5 text-xs text-white">
          {error}
        </div>
      )}

      <div className="relative flex min-h-0 flex-1 overflow-hidden">
        {/* Desktop left sidebar */}
        <aside className="hidden w-60 shrink-0 border-r border-slate-200 md:block dark:border-slate-800">
          <Sidebar
            selection={selection}
            onSelect={(next) => {
              setSelection(next);
              setSearchQuery("");
            }}
            searchQuery={searchQuery}
            onSearchChange={setSearchQuery}
            lists={lists}
            tags={tags}
            counts={counts}
            pendingOutbox={pendingOutbox}
            onCreateList={handleCreateList}
            onDeleteList={handleDeleteList}
            onCreateTag={handleCreateTag}
            onDeleteTag={handleDeleteTag}
          />
        </aside>

        {/* Mobile slide-over sidebar drawer */}
        {mobileDrawerOpen && (
          <div className="fixed inset-0 z-40 flex md:hidden">
            <div className="w-72 max-w-[82vw] shadow-xl">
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
                onCreateList={handleCreateList}
                onDeleteList={handleDeleteList}
                onCreateTag={handleCreateTag}
                onDeleteTag={handleDeleteTag}
              />
            </div>
            <button
              type="button"
              aria-label="关闭侧边栏"
              onClick={() => setMobileDrawerOpen(false)}
              className="flex-1 bg-slate-950/40"
            />
          </div>
        )}

        {/* Center task list */}
        <main className="min-w-0 flex-1">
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
            onOpenMobileDrawer={() => setMobileDrawerOpen(true)}
          />
        </main>

        {/* Desktop right inspector */}
        <aside className="hidden w-[360px] shrink-0 border-l border-slate-200 lg:block dark:border-slate-800">
          <TaskDetailPane
            detail={detail}
            lists={lists}
            tags={tags}
            onClose={() => setSelectedTaskId(null)}
            onUpdate={handleUpdateTask}
            onToggleComplete={handleToggleComplete}
            onDelete={handleDeleteTask}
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
        </aside>

        {/* Mobile / tablet slide-over detail sheet */}
        {detail && (
          <div className="fixed inset-0 z-30 flex justify-end lg:hidden">
            <button
              type="button"
              aria-label="关闭详情"
              onClick={() => setSelectedTaskId(null)}
              className="hidden flex-1 bg-slate-950/30 sm:block"
            />
            <div className="h-full w-full shadow-xl sm:max-w-md">
              <TaskDetailPane
                detail={detail}
                lists={lists}
                tags={tags}
                onClose={() => setSelectedTaskId(null)}
                onUpdate={handleUpdateTask}
                onToggleComplete={handleToggleComplete}
                onDelete={handleDeleteTask}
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
            </div>
          </div>
        )}
      </div>

      {/* Mobile bottom tab bar */}
      <nav className="safe-bottom grid grid-cols-4 border-t border-slate-200 bg-white md:hidden dark:border-slate-800 dark:bg-slate-950">
        {[
          { view: "today" as const, label: "今天", icon: SunIcon },
          { view: "inbox" as const, label: "收集箱", icon: InboxIcon },
          { view: "next7" as const, label: "7天", icon: CalendarIcon },
        ].map((tab) => {
          const Icon = tab.icon;
          const active = selection.view === tab.view && !mobileDrawerOpen;
          return (
            <button
              key={tab.view}
              type="button"
              onClick={() => {
                setSelection({ view: tab.view });
                setSearchQuery("");
                setMobileDrawerOpen(false);
              }}
              className={`flex flex-col items-center gap-0.5 py-2 text-[11px] ${
                active ? "font-medium text-indigo-600 dark:text-indigo-400" : "text-slate-500"
              }`}
            >
              <Icon className="h-5 w-5" />
              {tab.label}
            </button>
          );
        })}
        <button
          type="button"
          onClick={() => setMobileDrawerOpen(true)}
          className="flex flex-col items-center gap-0.5 py-2 text-[11px] text-slate-500"
        >
          <ListIcon className="h-5 w-5" />
          清单
        </button>
      </nav>
    </div>
  );
}
