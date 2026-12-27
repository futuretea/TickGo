import { useState } from "react";
import type { List, Priority, Status as SyncStatus, TaskView } from "../../generated/mygo";
import { MenuIcon } from "../../components/Icons";
import { MobileSyncButton } from "../../components/MobileSyncButton";
import { QuadrantCard, type QuadrantMeta } from "./QuadrantCard";

const QUADRANTS: QuadrantMeta[] = [
  {
    priority: 3,
    badge: "I",
    title: "重要且紧急",
    subtitle: "高优先级 · 立即处理",
    headerBg: "bg-rose-50 dark:bg-rose-950/40",
    headerText: "text-rose-800 dark:text-rose-300",
    subText: "text-rose-700 dark:text-rose-300",
    border: "border-rose-200 dark:border-rose-900/60",
    ring: "ring-rose-500/60",
  },
  {
    priority: 2,
    badge: "II",
    title: "重要不紧急",
    subtitle: "中优先级 · 计划推进",
    headerBg: "bg-amber-50 dark:bg-amber-950/40",
    headerText: "text-amber-900 dark:text-amber-300",
    subText: "text-amber-800 dark:text-amber-300",
    border: "border-amber-200 dark:border-amber-900/60",
    ring: "ring-amber-500/60",
  },
  {
    priority: 1,
    badge: "III",
    title: "不重要但紧急",
    subtitle: "低优先级 · 尽快收口",
    headerBg: "bg-sky-50 dark:bg-sky-950/40",
    headerText: "text-sky-900 dark:text-sky-300",
    subText: "text-sky-800 dark:text-sky-300",
    border: "border-sky-200 dark:border-sky-900/60",
    ring: "ring-sky-500/60",
  },
  {
    priority: 0,
    badge: "IV",
    title: "不重要不紧急",
    subtitle: "无优先级 · 有空再看",
    headerBg: "bg-slate-100 dark:bg-slate-800/80",
    headerText: "text-slate-800 dark:text-slate-200",
    subText: "text-slate-600 dark:text-slate-300",
    border: "border-slate-200 dark:border-slate-800",
    ring: "ring-slate-500/50",
  },
];

interface QuadrantViewProps {
  tasks: TaskView[];
  lists: List[];
  selectedTaskId: string | null;
  syncStatus: SyncStatus | null;
  onSelectTask: (id: string) => void;
  onToggleComplete: (id: string) => Promise<void>;
  onMovePriority: (taskId: string, priority: Priority) => Promise<boolean>;
  onQuickAddToQuadrant: (priority: Priority, rawText: string, listId?: string) => Promise<boolean>;
  onOpenMobileDrawer: () => void;
  onOpenSync: () => void;
}

function filterTasksByList(tasks: TaskView[], filter: string): TaskView[] {
  return tasks.filter((t) => {
    if (t.status !== "todo") return false;
    if (filter === "all") return true;
    if (filter === "inbox") return !t.listId;
    return t.listId === filter;
  });
}

function QuadrantHeader({
  lists,
  listFilter,
  syncStatus,
  onFilterChange,
  onOpenMobileDrawer,
  onOpenSync,
}: {
  lists: List[];
  listFilter: string;
  syncStatus: SyncStatus | null;
  onFilterChange: (v: string) => void;
  onOpenMobileDrawer: () => void;
  onOpenSync: () => void;
}) {
  return (
    <header className="flex items-center justify-between gap-2 border-b border-slate-200 bg-white px-3 py-2.5 md:px-5 md:py-3.5 dark:border-slate-800 dark:bg-slate-950">
      <div className="flex min-w-0 items-center gap-2">
        <button type="button" onClick={onOpenMobileDrawer} aria-label="打开侧边栏" className="flex h-10 w-10 shrink-0 items-center justify-center rounded-lg text-slate-700 transition-colors hover:bg-slate-100 active:bg-slate-200 md:hidden dark:text-slate-200 dark:hover:bg-slate-800">
          <MenuIcon className="h-5 w-5" />
        </button>
        <div className="min-w-0">
          <h1 className="truncate text-lg font-semibold tracking-tight text-slate-900 text-balance dark:text-slate-100">四象限</h1>
          <p className="truncate text-xs text-slate-600 dark:text-slate-400">
            <span className="hidden md:inline">拖拽任务卡片或使用象限菜单调整优先级</span>
            <span className="md:hidden">点击任务右侧象限菜单即可调整优先级</span>
          </p>
        </div>
      </div>

      <div className="flex shrink-0 items-center gap-1.5">
        <select aria-label="按清单筛选四象限" name="quadrantListFilter" value={listFilter} onChange={(e) => onFilterChange(e.target.value)} className="min-h-10 max-w-[140px] rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 text-xs font-medium text-slate-800 focus-visible:ring-2 focus-visible:ring-indigo-500 sm:max-w-[180px] dark:border-slate-700 dark:bg-slate-900 dark:text-slate-100">
          <option value="all">全部清单</option>
          <option value="inbox">收集箱</option>
          {lists.map((l) => (
            <option key={l.id} value={l.id}>{l.name}</option>
          ))}
        </select>
        <MobileSyncButton syncStatus={syncStatus} onClick={onOpenSync} />
      </div>
    </header>
  );
}

export function QuadrantView(props: QuadrantViewProps) {
  const [listFilter, setListFilter] = useState<string>("all");
  const [draggingId, setDraggingId] = useState<string | null>(null);
  const [dragOverPriority, setDragOverPriority] = useState<Priority | null>(null);

  const isKnownFilter = listFilter === "all" || listFilter === "inbox" || props.lists.some((l) => l.id === listFilter);
  const effectiveFilter = isKnownFilter ? listFilter : "all";
  const listMap = new Map(props.lists.map((l) => [l.id, l]));
  const activeTasks = filterTasksByList(props.tasks, effectiveFilter);
  const targetListId = effectiveFilter !== "all" && effectiveFilter !== "inbox" ? effectiveFilter : undefined;

  return (
    <section className="flex h-full min-w-0 flex-1 flex-col bg-slate-50/70 dark:bg-slate-950">
      <QuadrantHeader lists={props.lists} listFilter={effectiveFilter} syncStatus={props.syncStatus} onFilterChange={setListFilter} onOpenMobileDrawer={props.onOpenMobileDrawer} onOpenSync={props.onOpenSync} />

      <div className="@container flex-1 overflow-y-auto p-3 pb-6 md:p-4">
        <div className="grid grid-cols-1 gap-3 @[640px]:grid-cols-2">
          {QUADRANTS.map((q) => (
            <QuadrantCard
              key={q.priority}
              quadrant={q}
              items={activeTasks.filter((t) => t.priority === q.priority)}
              listMap={listMap}
              selectedTaskId={props.selectedTaskId}
              isDragOver={dragOverPriority === q.priority}
              isDraggingAny={draggingId !== null}
              onDragOver={() => setDragOverPriority(q.priority)}
              onDragLeave={() => setDragOverPriority((cur) => (cur === q.priority ? null : cur))}
              onDrop={async (taskId, targetPriority) => {
                const task = props.tasks.find((t) => t.id === taskId);
                if (task && task.priority !== targetPriority) await props.onMovePriority(taskId, targetPriority);
              }}
              onDragStartTask={setDraggingId}
              onDragEndTask={() => {
                setDraggingId(null);
                setDragOverPriority(null);
              }}
              onSelectTask={props.onSelectTask}
              onToggleComplete={props.onToggleComplete}
              onMovePriority={props.onMovePriority}
              onQuickAdd={(priority, rawText) => props.onQuickAddToQuadrant(priority, rawText, targetListId)}
            />
          ))}
        </div>
      </div>
    </section>
  );
}
