import { useState } from "react";
import type { List, Priority, Status as SyncStatus, TaskView } from "../../generated/mygo";
import { MobileSyncButton } from "../../components/MobileSyncButton";
import { SidebarToggleButton } from "../../components/SidebarToggleButton";
import { QuadrantCard, type QuadrantMeta } from "./QuadrantCard";

const QUADRANTS: QuadrantMeta[] = [
  {
    priority: 3,
    badge: "I",
    title: "重要且紧急",
    subtitle: "高优先级 · 立即处理",
    badgeTone: "bg-rose-500/12 text-rose-700 dark:bg-rose-500/18 dark:text-rose-300",
    titleTone: "text-[var(--text-primary)]",
    ring: "ring-rose-500/50 border-rose-400/70 dark:border-rose-500/60",
  },
  {
    priority: 2,
    badge: "II",
    title: "重要不紧急",
    subtitle: "中优先级 · 计划推进",
    badgeTone: "bg-amber-500/14 text-amber-800 dark:bg-amber-500/18 dark:text-amber-300",
    titleTone: "text-[var(--text-primary)]",
    ring: "ring-amber-500/50 border-amber-400/70 dark:border-amber-500/60",
  },
  {
    priority: 1,
    badge: "III",
    title: "不重要但紧急",
    subtitle: "低优先级 · 尽快收口",
    badgeTone: "bg-sky-500/12 text-sky-700 dark:bg-sky-500/18 dark:text-sky-300",
    titleTone: "text-[var(--text-primary)]",
    ring: "ring-sky-500/50 border-sky-400/70 dark:border-sky-500/60",
  },
  {
    priority: 0,
    badge: "IV",
    title: "不重要不紧急",
    subtitle: "无优先级 · 有空再看",
    badgeTone: "bg-[var(--bg-surface-muted)] text-[var(--text-secondary)]",
    titleTone: "text-[var(--text-primary)]",
    ring: "ring-slate-400/50 border-[var(--border-strong)]",
  },
];

interface QuadrantViewProps {
  tasks: TaskView[];
  lists: List[];
  selectedTaskId: string | null;
  completingIds?: ReadonlySet<string>;
  syncStatus: SyncStatus | null;
  onSelectTask: (id: string) => void;
  onToggleComplete: (id: string) => Promise<void>;
  onMovePriority: (taskId: string, priority: Priority) => Promise<boolean>;
  onQuickAddToQuadrant: (priority: Priority, rawText: string, listId?: string) => Promise<boolean>;
  onOpenMobileDrawer: () => void;
  desktopSidebarCollapsed?: boolean;
  onExpandDesktopSidebar?: () => void;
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
  desktopSidebarCollapsed,
  onExpandDesktopSidebar,
  onOpenSync,
}: {
  lists: List[];
  listFilter: string;
  syncStatus: SyncStatus | null;
  onFilterChange: (v: string) => void;
  onOpenMobileDrawer: () => void;
  desktopSidebarCollapsed?: boolean;
  onExpandDesktopSidebar?: () => void;
  onOpenSync: () => void;
}) {
  return (
    <header className="flex items-center justify-between gap-2 border-b border-[var(--border-subtle)] bg-[var(--bg-surface)] px-3 py-2.5 md:min-h-[70px] md:px-6 md:py-3">
      <div className="flex min-w-0 items-center gap-2">
        <SidebarToggleButton
          onOpenMobileDrawer={onOpenMobileDrawer}
          desktopSidebarCollapsed={desktopSidebarCollapsed}
          onExpandDesktopSidebar={onExpandDesktopSidebar}
        />
        <div className="min-w-0">
          <h1 className="truncate text-[17px] font-semibold tracking-tight text-[var(--text-primary)] text-balance">四象限</h1>
          <p className="truncate text-xs text-[var(--text-secondary)]">
            <span className="hidden md:inline">拖拽任务卡片或使用右侧象限菜单调整优先级</span>
            <span className="md:hidden">点击任务右侧象限菜单即可调整优先级</span>
          </p>
        </div>
      </div>

      <div className="flex shrink-0 items-center gap-1.5">
        <select
          aria-label="按清单筛选四象限"
          name="quadrantListFilter"
          value={listFilter}
          onChange={(e) => onFilterChange(e.target.value)}
          className="tg-input min-h-10 max-w-[140px] rounded-lg px-2.5 py-1.5 text-xs font-medium sm:max-w-[180px]"
        >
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

  const clearDrag = () => {
    setDraggingId(null);
    setDragOverPriority(null);
  };

  return (
    <section className="flex h-full min-w-0 flex-1 flex-col bg-[var(--bg-canvas)]">
      <QuadrantHeader
        lists={props.lists}
        listFilter={effectiveFilter}
        syncStatus={props.syncStatus}
        onFilterChange={setListFilter}
        onOpenMobileDrawer={props.onOpenMobileDrawer}
        desktopSidebarCollapsed={props.desktopSidebarCollapsed}
        onExpandDesktopSidebar={props.onExpandDesktopSidebar}
        onOpenSync={props.onOpenSync}
      />

      <div className="@container flex-1 overflow-y-auto p-3 pb-6 md:p-5">
        <div className="grid grid-cols-1 gap-3.5 @[640px]:grid-cols-2">
          {QUADRANTS.map((q) => (
            <QuadrantCard
              key={q.priority}
              quadrant={q}
              items={activeTasks.filter((t) => t.priority === q.priority)}
              listMap={listMap}
              selectedTaskId={props.selectedTaskId}
              completingIds={props.completingIds}
              draggingId={draggingId}
              isDragOver={dragOverPriority === q.priority}
              isDraggingAny={draggingId !== null}
              onDragOver={() => setDragOverPriority(q.priority)}
              onDragLeave={() => setDragOverPriority((cur) => (cur === q.priority ? null : cur))}
              onDrop={async (taskId, targetPriority) => {
                clearDrag();
                const task = props.tasks.find((t) => t.id === taskId);
                if (task && task.priority !== targetPriority) await props.onMovePriority(taskId, targetPriority);
              }}
              onDragStartTask={setDraggingId}
              onDragEndTask={clearDrag}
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
