import { useEffect, useMemo, useState, type FormEvent } from "react";
import type { List, Status as SyncStatus, TaskUpdateInput, TaskView } from "../../generated/mygo";
import { ChevronLeftIcon, ChevronRightIcon, MenuIcon, PlusIcon } from "../../components/Icons";
import { MobileSyncButton } from "../../components/MobileSyncButton";
import { SlidingPill } from "../../components/SlidingIndicator";
import { useAnimateOnKeyChange, useSlidingIndicator } from "../../hooks/useSlidingIndicator";
import { dateInputToMs, msToDateInput } from "../../lib/date";
import { preventIMEFormSubmit } from "../../lib/keyboard";
import { parseQuickAddPreview } from "../../lib/quickaddPreview";
import {
  bucketTasksByDate,
  buildMonthCells,
  buildReschedulePatch,
  buildWeekCells,
  formatMonthHeading,
  formatSelectedDateLabel,
  formatWeekHeading,
  parseDateKey,
  shiftDateKey,
  shiftMonthAnchor,
  toDateKey,
} from "./calendarModel";
import { MonthGrid } from "./MonthGrid";
import { UnscheduledDrawer } from "./UnscheduledDrawer";
import { WeekGrid } from "./WeekGrid";

export type CalendarScale = "month" | "week";

interface CalendarViewProps {
  tasks: TaskView[];
  lists: List[];
  selectedTaskId: string | null;
  completingIds?: ReadonlySet<string>;
  includeCompleted: boolean;
  syncStatus: SyncStatus | null;
  initialDateKey?: string;
  onSelectTask: (id: string) => void;
  onToggleComplete: (id: string) => Promise<void>;
  onToggleIncludeCompleted: () => void;
  onRescheduleTask: (id: string, patch: TaskUpdateInput) => Promise<boolean>;
  onQuickAddToDate: (rawText: string, dueAtMs: number, listId?: string) => Promise<boolean>;
  onOpenMobileDrawer: () => void;
  onOpenSync: () => void;
}

function filterTasksByList(tasks: TaskView[], listFilter: string): TaskView[] {
  if (listFilter === "all") return tasks;
  if (listFilter === "inbox") return tasks.filter((t) => !t.listId);
  return tasks.filter((t) => t.listId === listFilter);
}

function CalendarNavControls({
  scale,
  onPrev,
  onNext,
  onGoToday,
  onScaleChange,
}: {
  scale: CalendarScale;
  onPrev: () => void;
  onNext: () => void;
  onGoToday: () => void;
  onScaleChange: (s: CalendarScale) => void;
}) {
  const slider = useSlidingIndicator(scale);
  return (
    <div className="flex flex-wrap items-center gap-1.5">
      <button type="button" onClick={onGoToday} aria-label="回到今天" className="tg-btn-secondary min-h-10 rounded-lg px-3 text-xs font-medium">
        今天
      </button>
      <div className="inline-flex items-center rounded-lg border border-[var(--border-default)] bg-[var(--bg-surface)]">
        <button type="button" onClick={onPrev} aria-label={scale === "month" ? "上一月" : "上一周"} className="tg-btn-ghost flex h-10 w-10 items-center justify-center rounded-l-lg">
          <ChevronLeftIcon className="h-4 w-4" />
        </button>
        <button type="button" onClick={onNext} aria-label={scale === "month" ? "下一月" : "下一周"} className="tg-btn-ghost flex h-10 w-10 items-center justify-center rounded-r-lg border-l border-[var(--border-subtle)]">
          <ChevronRightIcon className="h-4 w-4" />
        </button>
      </div>
      <div ref={slider.containerRef} className="relative inline-flex rounded-lg bg-[var(--bg-surface-muted)] p-0.5" role="group" aria-label="切换日历视图">
        <SlidingPill ready={slider.ready} style={slider.style} className="rounded-md" />
        {(["month", "week"] as const).map((mode) => (
          <button
            key={mode}
            type="button"
            data-segment-key={mode}
            aria-pressed={scale === mode}
            onClick={() => onScaleChange(mode)}
            className={`relative z-10 min-h-10 min-w-10 rounded-md px-3 text-xs font-medium transition-colors duration-[var(--duration-fast)] ${
              scale === mode
                ? `text-[var(--accent-text)] ${slider.ready ? "" : "bg-[var(--bg-surface)] shadow-[var(--shadow-control)]"}`
                : "text-[var(--text-secondary)] hover:text-[var(--text-primary)]"
            }`}
          >
            {mode === "month" ? "月" : "周"}
          </button>
        ))}
      </div>
    </div>
  );
}

function CalendarFilterControls({
  lists,
  listFilter,
  includeCompleted,
  pendingCount,
  drawerOpen,
  onFilterChange,
  onToggleCompleted,
  onToggleDrawer,
}: {
  lists: List[];
  listFilter: string;
  includeCompleted: boolean;
  pendingCount: number;
  drawerOpen: boolean;
  onFilterChange: (v: string) => void;
  onToggleCompleted: () => void;
  onToggleDrawer: () => void;
}) {
  const activeToggle = "border-[var(--accent-border)] bg-[var(--accent-soft)] text-[var(--accent-text)]";
  return (
    <div className="flex flex-wrap items-center gap-1.5">
      <select aria-label="按清单筛选日历" name="calendarListFilter" value={listFilter} onChange={(e) => onFilterChange(e.target.value)} className="tg-input min-h-10 max-w-[132px] rounded-lg px-2.5 py-1.5 text-xs font-medium sm:max-w-[160px]">
        <option value="all">全部清单</option>
        <option value="inbox">收集箱</option>
        {lists.map((l) => (
          <option key={l.id} value={l.id}>{l.name}</option>
        ))}
      </select>
      <button type="button" onClick={onToggleCompleted} aria-pressed={includeCompleted} className={`min-h-10 rounded-lg border px-2.5 py-1.5 text-xs font-medium transition-colors ${includeCompleted ? activeToggle : "tg-btn-secondary"}`}>
        {includeCompleted ? "隐藏已完成" : "显示已完成"}
      </button>
      <button type="button" onClick={onToggleDrawer} aria-pressed={drawerOpen} className={`min-h-10 rounded-lg border px-2.5 py-1.5 text-xs font-medium tabular-nums transition-colors ${drawerOpen ? activeToggle : "tg-btn-secondary"}`}>
        待排期 ({pendingCount})
      </button>
    </div>
  );
}

function CalendarHeader({
  heading,
  scale,
  lists,
  listFilter,
  includeCompleted,
  pendingCount,
  drawerOpen,
  syncStatus,
  onPrev,
  onNext,
  onGoToday,
  onScaleChange,
  onFilterChange,
  onToggleCompleted,
  onToggleDrawer,
  onOpenMobileDrawer,
  onOpenSync,
}: {
  heading: string;
  scale: CalendarScale;
  lists: List[];
  listFilter: string;
  includeCompleted: boolean;
  pendingCount: number;
  drawerOpen: boolean;
  syncStatus: SyncStatus | null;
  onPrev: () => void;
  onNext: () => void;
  onGoToday: () => void;
  onScaleChange: (s: CalendarScale) => void;
  onFilterChange: (v: string) => void;
  onToggleCompleted: () => void;
  onToggleDrawer: () => void;
  onOpenMobileDrawer: () => void;
  onOpenSync: () => void;
}) {
  return (
    <header className="space-y-2 border-b border-[var(--border-subtle)] bg-[var(--bg-surface)] px-3 py-2.5 md:px-6 md:py-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex min-w-0 items-center gap-2">
          <button type="button" onClick={onOpenMobileDrawer} aria-label="打开侧边栏" className="tg-btn-ghost flex h-10 w-10 shrink-0 items-center justify-center rounded-lg md:hidden">
            <MenuIcon className="h-5 w-5" />
          </button>
          <h1 className="truncate text-[17px] font-semibold tracking-tight tabular-nums text-[var(--text-primary)]">{heading}</h1>
        </div>
        <MobileSyncButton syncStatus={syncStatus} onClick={onOpenSync} />
      </div>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <CalendarNavControls scale={scale} onPrev={onPrev} onNext={onNext} onGoToday={onGoToday} onScaleChange={onScaleChange} />
        <CalendarFilterControls lists={lists} listFilter={listFilter} includeCompleted={includeCompleted} pendingCount={pendingCount} drawerOpen={drawerOpen} onFilterChange={onFilterChange} onToggleCompleted={onToggleCompleted} onToggleDrawer={onToggleDrawer} />
      </div>
    </header>
  );
}

function SelectedDateQuickAddBar({
  selectedDateKey,
  selectedDateLabel,
  targetListId,
  onQuickAddToDate,
}: {
  selectedDateKey: string;
  selectedDateLabel: string;
  targetListId?: string;
  onQuickAddToDate: (rawText: string, dueAtMs: number, listId?: string) => Promise<boolean>;
}) {
  const [draft, setDraft] = useState("");
  const [submitting, setSubmitting] = useState(false);

  const parsed = parseQuickAddPreview(draft);
  const hasPreview = Boolean(parsed.priorityLabel || parsed.dueLabel || parsed.tags.length > 0);

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    const trimmed = draft.trim();
    const dueMs = dateInputToMs(selectedDateKey);
    if (!trimmed || !dueMs || submitting) return;
    setSubmitting(true);
    try {
      if (await onQuickAddToDate(trimmed, dueMs, targetListId)) setDraft("");
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <form onSubmit={handleSubmit} className="border-b border-[var(--border-subtle)] bg-[var(--bg-surface)] px-3 py-2 md:px-6">
      <div className="flex items-center gap-2 rounded-xl border border-[var(--border-default)] bg-[var(--bg-canvas)] px-2.5 py-1 transition-[border-color,background-color,box-shadow] focus-within:border-[var(--accent-focus)] focus-within:bg-[var(--bg-surface)] focus-within:ring-2 focus-within:ring-[var(--accent-soft-hover)]">
        <PlusIcon className="h-4 w-4 shrink-0 text-[var(--text-tertiary)]" />
        <span className="hidden shrink-0 rounded-md bg-[var(--accent-soft)] px-2 py-0.5 text-[11px] font-medium text-[var(--accent-text)] sm:inline">{selectedDateLabel}</span>
        <input
          type="text"
          name="calendarQuickAdd"
          autoComplete="off"
          aria-label={`添加任务到${selectedDateLabel}`}
          value={draft}
          onChange={(e) => setDraft(e.target.value)}
          onKeyDown={preventIMEFormSubmit}
          placeholder={`添加到 ${selectedDateLabel}（支持 !高 #标签）…`}
          className="min-h-10 min-w-0 flex-1 bg-transparent text-sm text-[var(--text-primary)] placeholder:text-[var(--text-tertiary)] focus:outline-none"
        />
        {draft.trim().length > 0 && (
          <button type="submit" disabled={submitting} className="tg-btn-primary tg-chip-enter min-h-10 min-w-10 shrink-0 rounded-lg px-3.5 text-xs font-medium disabled:opacity-50">
            {submitting ? "添加中…" : "添加"}
          </button>
        )}
      </div>
      {hasPreview && (
        <div className="mt-1.5 flex flex-wrap items-center gap-1.5 px-1 text-[11px] text-[var(--text-secondary)]">
          <span className="text-[var(--text-tertiary)]">识别：</span>
          {parsed.priorityLabel && <span className="tg-chip-enter rounded-md bg-[var(--bg-surface-muted)] px-1.5 py-0.5 font-medium text-[var(--text-primary)]">{parsed.priorityLabel}</span>}
          {parsed.dueLabel && <span className="tg-chip-enter rounded-md bg-[var(--accent-soft)] px-1.5 py-0.5 font-medium text-[var(--accent-text)]">{parsed.dueLabel}</span>}
          {parsed.tags.map((t, idx) => (
            <span key={idx} className="tg-chip-enter rounded-md bg-[var(--bg-surface-muted)] px-1.5 py-0.5 font-medium text-[var(--text-secondary)]">#{t}</span>
          ))}
        </div>
      )}
    </form>
  );
}

function resolveListFilter(listFilter: string, lists: List[]): { effectiveFilter: string; targetListId?: string } {
  const known = listFilter === "all" || listFilter === "inbox" || lists.some((l) => l.id === listFilter);
  const effectiveFilter = known ? listFilter : "all";
  const targetListId = effectiveFilter !== "all" && effectiveFilter !== "inbox" ? effectiveFilter : undefined;
  return { effectiveFilter, targetListId };
}

function resolveDateDropPatch(tasks: TaskView[], taskId: string, targetDateKey: string): TaskUpdateInput | null {
  const task = tasks.find((t) => t.id === taskId);
  if (!task) return null;
  if (task.dueAtMs && msToDateInput(task.dueAtMs) === targetDateKey) return null;
  return buildReschedulePatch(task, targetDateKey);
}

function useCalendarController(props: CalendarViewProps) {
  const todayKey = useMemo(() => props.initialDateKey ?? toDateKey(new Date()), [props.initialDateKey]);
  const [scale, setScale] = useState<CalendarScale>("month");
  const [selectedDateKey, setSelectedDateKey] = useState(todayKey);
  const [listFilter, setListFilter] = useState("all");
  const [drawerOpen, setDrawerOpen] = useState(false);
  const [expandedDayOpen, setExpandedDayOpen] = useState(false);
  const [draggingId, setDraggingId] = useState<string | null>(null);
  const [dragOverDateKey, setDragOverDateKey] = useState<string | null>(null);
  const [unscheduleDragOver, setUnscheduleDragOver] = useState(false);

  const { effectiveFilter, targetListId } = resolveListFilter(listFilter, props.lists);

  useEffect(() => {
    if (props.selectedTaskId && typeof window !== "undefined" && window.innerWidth < 1280) setDrawerOpen(false);
  }, [props.selectedTaskId]);

  const listMap = useMemo(() => new Map(props.lists.map((l) => [l.id, l])), [props.lists]);
  const filtered = useMemo(() => filterTasksByList(props.tasks, effectiveFilter), [props.tasks, effectiveFilter]);
  const buckets = useMemo(() => bucketTasksByDate(filtered, todayKey), [filtered, todayKey]);
  const monthCells = useMemo(() => buildMonthCells(selectedDateKey, todayKey), [selectedDateKey, todayKey]);
  const weekCells = useMemo(() => buildWeekCells(selectedDateKey, todayKey), [selectedDateKey, todayKey]);

  const rescheduleToDate = (taskId: string, targetDateKey: string) => {
    const patch = resolveDateDropPatch(props.tasks, taskId, targetDateKey);
    if (patch) void props.onRescheduleTask(taskId, patch);
  };

  const clearTaskDue = (taskId: string) => {
    const task = props.tasks.find((t) => t.id === taskId);
    if (task?.dueAtMs) void props.onRescheduleTask(taskId, { clearDue: true });
  };

  return {
    todayKey, scale, setScale, selectedDateKey, setSelectedDateKey,
    effectiveFilter, setListFilter, targetListId, drawerOpen, setDrawerOpen,
    expandedDayOpen, setExpandedDayOpen, draggingId, setDraggingId,
    dragOverDateKey, setDragOverDateKey, unscheduleDragOver, setUnscheduleDragOver,
    listMap, buckets, monthCells, weekCells, rescheduleToDate, clearTaskDue,
  };
}

export function CalendarView(props: CalendarViewProps) {
  const c = useCalendarController(props);
  const heading = c.scale === "month" ? formatMonthHeading(c.selectedDateKey) : formatWeekHeading(c.weekCells);
  const selectedDateLabel = formatSelectedDateLabel(c.selectedDateKey, c.todayKey);
  const clearDrag = () => { c.setDraggingId(null); c.setDragOverDateKey(null); c.setUnscheduleDragOver(false); };
  const shiftPeriod = (delta: number) => {
    c.setExpandedDayOpen(false);
    c.setSelectedDateKey((cur) => (c.scale === "month" ? shiftMonthAnchor(cur, delta, c.todayKey) : shiftDateKey(cur, delta * 7)));
  };

  const scaleAnimated = useAnimateOnKeyChange(c.scale);
  const gridShared = {
    byDate: c.buckets.byDate, listMap: c.listMap, selectedDateKey: c.selectedDateKey, selectedDateLabel,
    selectedTaskId: props.selectedTaskId, completingIds: props.completingIds, todayKey: c.todayKey, dragOverDateKey: c.dragOverDateKey,
    draggingId: c.draggingId,
    isDraggingAny: c.draggingId !== null,
    onSelectDate: (key: string) => { c.setSelectedDateKey(key); c.setExpandedDayOpen(false); },
    onSelectTask: props.onSelectTask, onToggleComplete: props.onToggleComplete,
    onDragStartTask: c.setDraggingId, onDragEndTask: clearDrag,
    onDragOverDate: c.setDragOverDateKey,
    onDragLeaveDate: (key: string) => c.setDragOverDateKey((cur) => (cur === key ? null : cur)),
    onDropOnDate: (taskId: string, key: string) => { clearDrag(); c.rescheduleToDate(taskId, key); },
  };
  const todayDate = parseDateKey(c.todayKey) ?? undefined;

  return (
    <section className="flex h-full min-w-0 flex-1 flex-col bg-[var(--bg-canvas)]">
      <CalendarHeader
        heading={heading} scale={c.scale} lists={props.lists} listFilter={c.effectiveFilter}
        includeCompleted={props.includeCompleted} pendingCount={c.buckets.overdue.length + c.buckets.unscheduled.length}
        drawerOpen={c.drawerOpen} syncStatus={props.syncStatus}
        onPrev={() => shiftPeriod(-1)} onNext={() => shiftPeriod(1)}
        onGoToday={() => { c.setSelectedDateKey(c.todayKey); c.setExpandedDayOpen(false); }}
        onScaleChange={c.setScale} onFilterChange={c.setListFilter}
        onToggleCompleted={props.onToggleIncludeCompleted} onToggleDrawer={() => c.setDrawerOpen((v) => !v)}
        onOpenMobileDrawer={props.onOpenMobileDrawer} onOpenSync={props.onOpenSync}
      />
      <SelectedDateQuickAddBar selectedDateKey={c.selectedDateKey} selectedDateLabel={selectedDateLabel} targetListId={c.targetListId} onQuickAddToDate={props.onQuickAddToDate} />
      <div className="flex min-h-0 flex-1 flex-col overflow-hidden xl:flex-row">
        <div key={c.scale} className={`flex min-h-0 min-w-0 flex-1 overflow-hidden ${scaleAnimated ? "tg-view-enter" : ""}`}>
          {c.scale === "month" ? (
            <MonthGrid {...gridShared} cells={c.monthCells} expandedDayOpen={c.expandedDayOpen} onExpandDay={(key) => { c.setSelectedDateKey(key); c.setExpandedDayOpen(true); }} onCloseExpandedDay={() => c.setExpandedDayOpen(false)} />
          ) : (
            <WeekGrid {...gridShared} cells={c.weekCells} />
          )}
        </div>
        <UnscheduledDrawer
          open={c.drawerOpen} overdue={c.buckets.overdue} unscheduled={c.buckets.unscheduled}
          listMap={c.listMap} selectedTaskId={props.selectedTaskId} selectedDateLabel={selectedDateLabel}
          todayDate={todayDate} draggingId={c.draggingId} isUnscheduleDragOver={c.unscheduleDragOver}
          onDragStartTask={c.setDraggingId} onDragEndTask={clearDrag}
          onUnscheduleDragOver={() => c.setUnscheduleDragOver(true)} onUnscheduleDragLeave={() => c.setUnscheduleDragOver(false)}
          onDropToUnschedule={(taskId) => { clearDrag(); c.clearTaskDue(taskId); }} onSelectTask={props.onSelectTask}
          onScheduleToSelected={(task) => c.rescheduleToDate(task.id, c.selectedDateKey)}
          onClose={() => c.setDrawerOpen(false)}
        />
      </div>
    </section>
  );
}
