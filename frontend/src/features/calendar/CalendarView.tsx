import { useEffect, useMemo, useState, type FormEvent } from "react";
import type { List, Status as SyncStatus, TaskUpdateInput, TaskView } from "../../generated/mygo";
import { ChevronLeftIcon, ChevronRightIcon, CloseIcon, PlusIcon, SparklesIcon } from "../../components/Icons";
import { MobileSyncButton } from "../../components/MobileSyncButton";
import { QuickAddPreviewStrip } from "../../components/QuickAddPreviewStrip";
import { SidebarToggleButton } from "../../components/SidebarToggleButton";
import { SlidingPill } from "../../components/SlidingIndicator";
import { useAnimateOnKeyChange, useSlidingIndicator } from "../../hooks/useSlidingIndicator";
import { dateInputToMs } from "../../lib/date";
import { preventIMEFormSubmit } from "../../lib/keyboard";
import {
  buildRescheduleWithReminder,
  buildSlotRescheduleWithReminder,
  formatReminderShiftToast,
  type RescheduleResult,
} from "../../lib/schedulePatch";
import {
  bucketTasksByDate,
  buildMonthCells,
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
import {
  buildTimeBlockPatch,
  DEFAULT_TIME_BLOCK_MINUTES,
  formatClockHM,
  getTaskScheduleDateKey,
  hasTimeBlock,
  type SelectedTimeSlot,
} from "./timeBlockModel";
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
  onRescheduleTask: (id: string, patch: TaskUpdateInput, opts?: { successToast?: string }) => Promise<boolean>;
  onQuickAddToDate: (
    rawText: string,
    dueAtMs: number,
    listId?: string,
    timeBlock?: { startAtMs: number; durationMin: number }
  ) => Promise<boolean>;
  onOpenMobileDrawer: () => void;
  desktopSidebarCollapsed?: boolean;
  onExpandDesktopSidebar?: () => void;
  aiOpen?: boolean;
  onOpenSync: () => void;
  aiEnabled?: boolean;
  onOpenAISchedule?: (listId?: string) => void;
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
  overdueCount,
  drawerOpen,
  aiEnabled,
  onFilterChange,
  onToggleCompleted,
  onToggleDrawer,
  onOpenAISchedule,
}: {
  lists: List[];
  listFilter: string;
  includeCompleted: boolean;
  pendingCount: number;
  overdueCount: number;
  drawerOpen: boolean;
  aiEnabled?: boolean;
  onFilterChange: (v: string) => void;
  onToggleCompleted: () => void;
  onToggleDrawer: () => void;
  onOpenAISchedule?: () => void;
}) {
  const activeToggle = "border-[var(--accent-border)] bg-[var(--accent-soft)] text-[var(--accent-text)]";
  const drawerBtnLabel = overdueCount > 0 ? `待排期与已过期 (${pendingCount})` : `待排期 (${pendingCount})`;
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
        {drawerBtnLabel}
      </button>
      {aiEnabled && onOpenAISchedule && (
        <button
          type="button"
          onClick={onOpenAISchedule}
          className="tg-btn-secondary inline-flex min-h-10 items-center gap-1 rounded-lg px-2.5 py-1.5 text-xs font-medium text-[var(--accent-text)]"
        >
          <SparklesIcon className="h-3.5 w-3.5 shrink-0 text-[var(--accent)]" />
          <span>AI 排期</span>
        </button>
      )}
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
  overdueCount,
  drawerOpen,
  syncStatus,
  aiEnabled,
  onPrev,
  onNext,
  onGoToday,
  onScaleChange,
  onFilterChange,
  onToggleCompleted,
  onToggleDrawer,
  onOpenAISchedule,
  onOpenMobileDrawer,
  desktopSidebarCollapsed,
  onExpandDesktopSidebar,
  onOpenSync,
}: {
  heading: string;
  scale: CalendarScale;
  lists: List[];
  listFilter: string;
  includeCompleted: boolean;
  pendingCount: number;
  overdueCount: number;
  drawerOpen: boolean;
  syncStatus: SyncStatus | null;
  aiEnabled?: boolean;
  onPrev: () => void;
  onNext: () => void;
  onGoToday: () => void;
  onScaleChange: (s: CalendarScale) => void;
  onFilterChange: (v: string) => void;
  onToggleCompleted: () => void;
  onToggleDrawer: () => void;
  onOpenAISchedule?: () => void;
  onOpenMobileDrawer: () => void;
  desktopSidebarCollapsed?: boolean;
  onExpandDesktopSidebar?: () => void;
  onOpenSync: () => void;
}) {
  return (
    <header className="space-y-1.5 border-b border-[var(--border-subtle)] bg-[var(--bg-surface)] px-3 py-2 md:space-y-2 md:px-6 md:py-3">
      <div className="flex items-center justify-between gap-2">
        <div className="flex min-w-0 flex-1 items-center gap-2">
          <SidebarToggleButton
            onOpenMobileDrawer={onOpenMobileDrawer}
            desktopSidebarCollapsed={desktopSidebarCollapsed}
            onExpandDesktopSidebar={onExpandDesktopSidebar}
          />
          <h1 className="truncate text-[17px] font-semibold tracking-tight tabular-nums text-[var(--text-primary)] text-balance">{heading}</h1>
        </div>
        <MobileSyncButton syncStatus={syncStatus} onClick={onOpenSync} />
      </div>
      <div className="flex flex-wrap items-center justify-between gap-1.5 md:gap-2">
        <CalendarNavControls scale={scale} onPrev={onPrev} onNext={onNext} onGoToday={onGoToday} onScaleChange={onScaleChange} />
        <CalendarFilterControls lists={lists} listFilter={listFilter} includeCompleted={includeCompleted} pendingCount={pendingCount} overdueCount={overdueCount} drawerOpen={drawerOpen} aiEnabled={aiEnabled} onFilterChange={onFilterChange} onToggleCompleted={onToggleCompleted} onToggleDrawer={onToggleDrawer} onOpenAISchedule={onOpenAISchedule} />
      </div>
    </header>
  );
}

function resolveQuickAddSlotTarget(
  selectedDateKey: string,
  selectedDateLabel: string,
  selectedSlot: SelectedTimeSlot | null
) {
  const activeSlot = selectedSlot && selectedSlot.dateKey === selectedDateKey ? selectedSlot : null;
  const targetLabel = activeSlot
    ? `${selectedDateLabel} ${formatClockHM(activeSlot.hour, activeSlot.minute)} (1小时)`
    : selectedDateLabel;
  const slotPatch = activeSlot
    ? buildTimeBlockPatch(activeSlot.dateKey, activeSlot.hour, activeSlot.minute, DEFAULT_TIME_BLOCK_MINUTES)
    : null;
  const timeBlock =
    slotPatch?.startAtMs && slotPatch.durationMin
      ? { startAtMs: slotPatch.startAtMs, durationMin: slotPatch.durationMin }
      : undefined;
  return { activeSlot, targetLabel, slotDueMs: slotPatch?.dueAtMs, timeBlock };
}

function SelectedDateQuickAddBar({
  selectedDateKey,
  selectedDateLabel,
  selectedSlot,
  targetListId,
  onClearSlot,
  onQuickAddToDate,
}: {
  selectedDateKey: string;
  selectedDateLabel: string;
  selectedSlot: SelectedTimeSlot | null;
  targetListId?: string;
  onClearSlot: () => void;
  onQuickAddToDate: CalendarViewProps["onQuickAddToDate"];
}) {
  const [draft, setDraft] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const target = resolveQuickAddSlotTarget(selectedDateKey, selectedDateLabel, selectedSlot);

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    const trimmed = draft.trim();
    const dueMs = dateInputToMs(selectedDateKey);
    if (!trimmed || !dueMs || submitting) return;
    setSubmitting(true);
    try {
      const ok = target.timeBlock
        ? await onQuickAddToDate(trimmed, target.slotDueMs ?? dueMs, targetListId, target.timeBlock)
        : await onQuickAddToDate(trimmed, dueMs, targetListId);
      if (ok) setDraft("");
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <form onSubmit={handleSubmit} className="border-b border-[var(--border-subtle)] bg-[var(--bg-surface)] px-3 py-2 md:px-6">
      <div className="flex items-center gap-2 rounded-xl border border-[var(--border-default)] bg-[var(--bg-canvas)] px-2.5 py-1 transition-[border-color,background-color,box-shadow] focus-within:border-[var(--accent-focus)] focus-within:bg-[var(--bg-surface)] focus-within:ring-2 focus-within:ring-[var(--accent-soft-hover)]">
        <PlusIcon className="h-4 w-4 shrink-0 text-[var(--text-tertiary)]" />
        <span className="inline-flex max-w-[164px] shrink-0 items-center gap-1 rounded-md bg-[var(--accent-soft)] px-2 py-0.5 text-[11px] font-medium text-[var(--accent-text)] sm:max-w-none">
          <span className="truncate">{target.targetLabel}</span>
          {target.activeSlot && (
            <button type="button" onClick={onClearSlot} aria-label="取消选中时段" className="flex min-h-10 min-w-10 items-center justify-center rounded hover:bg-[var(--accent-soft-hover)] sm:min-h-6 sm:min-w-6">
              <CloseIcon className="h-3.5 w-3.5" />
            </button>
          )}
        </span>
        <input
          type="text"
          name="calendarQuickAdd"
          autoComplete="off"
          aria-label={`添加任务到${target.targetLabel}`}
          value={draft}
          onChange={(e) => setDraft(e.target.value)}
          onKeyDown={preventIMEFormSubmit}
          placeholder="添加任务，支持 !高 #标签…"
          className="min-h-10 min-w-0 flex-1 bg-transparent text-sm text-[var(--text-primary)] placeholder:text-[var(--text-tertiary)] focus:outline-none"
        />
        {draft.trim().length > 0 && (
          <button type="submit" disabled={submitting} className="tg-btn-primary tg-chip-enter min-h-10 min-w-10 shrink-0 rounded-lg px-3.5 text-xs font-medium disabled:opacity-50">
            {submitting ? "添加中…" : "添加"}
          </button>
        )}
      </div>
      <QuickAddPreviewStrip raw={draft} />
    </form>
  );
}

function resolveListFilter(listFilter: string, lists: List[]): { effectiveFilter: string; targetListId?: string } {
  const known = listFilter === "all" || listFilter === "inbox" || lists.some((l) => l.id === listFilter);
  const effectiveFilter = known ? listFilter : "all";
  const targetListId = effectiveFilter !== "all" && effectiveFilter !== "inbox" ? effectiveFilter : undefined;
  return { effectiveFilter, targetListId };
}

function resolveDateDropResult(
  tasks: TaskView[],
  taskId: string,
  targetDateKey: string,
  demoteTimeBlock = false
): RescheduleResult | null {
  const task = tasks.find((t) => t.id === taskId);
  if (!task) return null;
  if (!demoteTimeBlock || !hasTimeBlock(task)) {
    const currentKey = getTaskScheduleDateKey(task);
    if (currentKey && currentKey === targetDateKey) return null;
  }
  return buildRescheduleWithReminder(task, targetDateKey, { demoteTimeBlock });
}

function resolveSlotDropResult(
  tasks: TaskView[],
  taskId: string,
  targetDateKey: string,
  hour: number,
  minute: number
): RescheduleResult | null {
  const task = tasks.find((t) => t.id === taskId);
  if (!task) return null;
  const dur = hasTimeBlock(task) ? task.durationMin : DEFAULT_TIME_BLOCK_MINUTES;
  const res = buildSlotRescheduleWithReminder(task, targetDateKey, hour, minute, dur);
  if (!res) return null;
  if (hasTimeBlock(task) && task.startAtMs === res.patch.startAtMs && task.durationMin === res.patch.durationMin) {
    return null;
  }
  return res;
}

function useCalendarController(props: CalendarViewProps) {
  const todayKey = useMemo(() => props.initialDateKey ?? toDateKey(new Date()), [props.initialDateKey]);
  const [scale, setScale] = useState<CalendarScale>("month");
  const [selectedDateKey, setSelectedDateKey] = useState(todayKey);
  const [selectedSlot, setSelectedSlot] = useState<SelectedTimeSlot | null>(null);
  const [listFilter, setListFilter] = useState("all");
  const [drawerOpen, setDrawerOpen] = useState(false);
  const [expandedDayOpen, setExpandedDayOpen] = useState(false);
  const [draggingId, setDraggingId] = useState<string | null>(null);
  const [dragOverDateKey, setDragOverDateKey] = useState<string | null>(null);
  const [unscheduleDragOver, setUnscheduleDragOver] = useState(false);

  const { effectiveFilter, targetListId } = resolveListFilter(listFilter, props.lists);

  useEffect(() => {
    const rightRailOpen = Boolean(props.selectedTaskId || props.aiOpen);
    if (!rightRailOpen || typeof window === "undefined") return;
    const minFourPaneWidth = props.desktopSidebarCollapsed ? 1248 : 1504;
    if (window.innerWidth < minFourPaneWidth) setDrawerOpen(false);
  }, [props.selectedTaskId, props.aiOpen, props.desktopSidebarCollapsed]);

  const listMap = useMemo(() => new Map(props.lists.map((l) => [l.id, l])), [props.lists]);
  const filtered = useMemo(() => filterTasksByList(props.tasks, effectiveFilter), [props.tasks, effectiveFilter]);
  const buckets = useMemo(() => bucketTasksByDate(filtered, todayKey), [filtered, todayKey]);
  const monthCells = useMemo(() => buildMonthCells(selectedDateKey, todayKey), [selectedDateKey, todayKey]);
  const weekCells = useMemo(() => buildWeekCells(selectedDateKey, todayKey), [selectedDateKey, todayKey]);

  const commitReschedule = (taskId: string, res: RescheduleResult | null) => {
    if (!res) return;
    if (res.reminderShiftedToMs) {
      void props.onRescheduleTask(taskId, res.patch, {
        successToast: formatReminderShiftToast(res.reminderShiftedToMs),
      });
    } else {
      void props.onRescheduleTask(taskId, res.patch);
    }
  };

  const rescheduleToDate = (taskId: string, targetDateKey: string, demoteTimeBlock = false) => {
    commitReschedule(taskId, resolveDateDropResult(props.tasks, taskId, targetDateKey, demoteTimeBlock));
  };

  const rescheduleToSlot = (taskId: string, targetDateKey: string, hour: number, minute: number) => {
    commitReschedule(taskId, resolveSlotDropResult(props.tasks, taskId, targetDateKey, hour, minute));
  };

  const clearTaskDue = (taskId: string) => {
    const task = props.tasks.find((t) => t.id === taskId);
    if (task?.dueAtMs || hasTimeBlock(task ?? {})) void props.onRescheduleTask(taskId, { clearDue: true });
  };

  return {
    todayKey, scale, setScale, selectedDateKey, setSelectedDateKey, selectedSlot, setSelectedSlot,
    effectiveFilter, setListFilter, targetListId, drawerOpen, setDrawerOpen,
    expandedDayOpen, setExpandedDayOpen, draggingId, setDraggingId,
    dragOverDateKey, setDragOverDateKey, unscheduleDragOver, setUnscheduleDragOver,
    listMap, buckets, monthCells, weekCells, rescheduleToDate, rescheduleToSlot, clearTaskDue,
  };
}

function buildCalendarGridShared(
  c: ReturnType<typeof useCalendarController>,
  props: CalendarViewProps,
  selectedDateLabel: string,
  clearDrag: () => void
) {
  return {
    byDate: c.buckets.byDate, listMap: c.listMap, selectedDateKey: c.selectedDateKey, selectedDateLabel,
    selectedTaskId: props.selectedTaskId, completingIds: props.completingIds, todayKey: c.todayKey, dragOverDateKey: c.dragOverDateKey,
    draggingId: c.draggingId,
    isDraggingAny: c.draggingId !== null,
    onSelectDate: (key: string) => { c.setSelectedDateKey(key); c.setSelectedSlot(null); c.setExpandedDayOpen(false); },
    onSelectTask: props.onSelectTask, onToggleComplete: props.onToggleComplete,
    onDragStartTask: c.setDraggingId, onDragEndTask: clearDrag,
    onDragOverDate: c.setDragOverDateKey,
    onDragLeaveDate: (key: string) => c.setDragOverDateKey((cur) => (cur === key ? null : cur)),
    onDropOnDate: (taskId: string, key: string) => { clearDrag(); c.rescheduleToDate(taskId, key, c.scale === "week"); },
  };
}

export function CalendarView(props: CalendarViewProps) {
  const c = useCalendarController(props);
  const heading = c.scale === "month" ? formatMonthHeading(c.selectedDateKey) : formatWeekHeading(c.weekCells);
  const selectedDateLabel = formatSelectedDateLabel(c.selectedDateKey, c.todayKey);
  const clearDrag = () => { c.setDraggingId(null); c.setDragOverDateKey(null); c.setUnscheduleDragOver(false); };
  const shiftPeriod = (delta: number) => {
    c.setExpandedDayOpen(false);
    c.setSelectedSlot(null);
    c.setSelectedDateKey((cur) => (c.scale === "month" ? shiftMonthAnchor(cur, delta, c.todayKey) : shiftDateKey(cur, delta * 7)));
  };

  const scaleAnimated = useAnimateOnKeyChange(c.scale);
  const gridShared = buildCalendarGridShared(c, props, selectedDateLabel, clearDrag);
  const todayDate = parseDateKey(c.todayKey) ?? undefined;
  const activeSlot = c.selectedSlot && c.selectedSlot.dateKey === c.selectedDateKey ? c.selectedSlot : null;
  const drawerTargetLabel = activeSlot
    ? `${selectedDateLabel} ${formatClockHM(activeSlot.hour, activeSlot.minute)}`
    : selectedDateLabel;

  return (
    <section className="flex h-full min-w-0 flex-1 flex-col bg-[var(--bg-canvas)]">
      <CalendarHeader
        heading={heading} scale={c.scale} lists={props.lists} listFilter={c.effectiveFilter}
        includeCompleted={props.includeCompleted} pendingCount={c.buckets.overdue.length + c.buckets.unscheduled.length}
        overdueCount={c.buckets.overdue.length}
        drawerOpen={c.drawerOpen} syncStatus={props.syncStatus} aiEnabled={props.aiEnabled}
        onPrev={() => shiftPeriod(-1)} onNext={() => shiftPeriod(1)}
        onGoToday={() => { c.setSelectedDateKey(c.todayKey); c.setSelectedSlot(null); c.setExpandedDayOpen(false); }}
        onScaleChange={(next) => { c.setScale(next); if (next === "month") c.setSelectedSlot(null); }}
        onFilterChange={c.setListFilter}
        onToggleCompleted={props.onToggleIncludeCompleted} onToggleDrawer={() => c.setDrawerOpen((v) => !v)}
        onOpenAISchedule={props.onOpenAISchedule ? () => props.onOpenAISchedule?.(c.targetListId) : undefined}
        onOpenMobileDrawer={props.onOpenMobileDrawer}
        desktopSidebarCollapsed={props.desktopSidebarCollapsed}
        onExpandDesktopSidebar={props.onExpandDesktopSidebar}
        onOpenSync={props.onOpenSync}
      />
      <SelectedDateQuickAddBar
        selectedDateKey={c.selectedDateKey} selectedDateLabel={selectedDateLabel} selectedSlot={c.selectedSlot}
        targetListId={c.targetListId} onClearSlot={() => c.setSelectedSlot(null)} onQuickAddToDate={props.onQuickAddToDate}
      />
      <div className="flex min-h-0 flex-1 flex-col overflow-hidden min-[1160px]:flex-row">
        <div key={c.scale} className={`flex min-h-0 min-w-0 flex-1 overflow-hidden ${scaleAnimated ? "tg-view-enter" : ""}`}>
          {c.scale === "month" ? (
            <MonthGrid {...gridShared} cells={c.monthCells} expandedDayOpen={c.expandedDayOpen} onExpandDay={(key) => { c.setSelectedDateKey(key); c.setExpandedDayOpen(true); }} onCloseExpandedDay={() => c.setExpandedDayOpen(false)} />
          ) : (
            <WeekGrid
              {...gridShared} cells={c.weekCells} selectedSlot={c.selectedSlot}
              onSelectSlot={(slot) => { c.setSelectedDateKey(slot.dateKey); c.setSelectedSlot(slot); }}
              onDropOnTimeSlot={(taskId, key, hour, minute) => { clearDrag(); c.rescheduleToSlot(taskId, key, hour, minute); }}
            />
          )}
        </div>
        <UnscheduledDrawer
          open={c.drawerOpen} overdue={c.buckets.overdue} unscheduled={c.buckets.unscheduled}
          listMap={c.listMap} selectedTaskId={props.selectedTaskId} selectedDateLabel={drawerTargetLabel}
          todayDate={todayDate} draggingId={c.draggingId} isUnscheduleDragOver={c.unscheduleDragOver}
          onDragStartTask={c.setDraggingId} onDragEndTask={clearDrag}
          onUnscheduleDragOver={() => c.setUnscheduleDragOver(true)} onUnscheduleDragLeave={() => c.setUnscheduleDragOver(false)}
          onDropToUnschedule={(taskId) => { clearDrag(); c.clearTaskDue(taskId); }} onSelectTask={props.onSelectTask}
          onScheduleToSelected={(task) => {
            if (activeSlot) c.rescheduleToSlot(task.id, activeSlot.dateKey, activeSlot.hour, activeSlot.minute);
            else c.rescheduleToDate(task.id, c.selectedDateKey);
          }}
          onClose={() => c.setDrawerOpen(false)}
        />
      </div>
    </section>
  );
}
