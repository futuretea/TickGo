import { useEffect, useRef } from "react";
import type { List, TaskView } from "../../generated/mygo";
import { CloseIcon } from "../../components/Icons";
import { TaskCheckButton } from "../../components/TaskCheckButton";
import { WEEKDAY_HEADERS, type CalendarCell } from "./calendarModel";
import { DEFAULT_TIME_BLOCK_MINUTES, formatClockHM, formatTimeRange, hasTimeBlock } from "./timeBlockModel";
import { priorityMeta } from "../../lib/taskMeta";

interface MonthGridProps {
  cells: CalendarCell[];
  byDate: Map<string, TaskView[]>;
  listMap: Map<string, List>;
  selectedDateKey: string;
  selectedDateLabel: string;
  selectedTaskId: string | null;
  completingIds?: ReadonlySet<string>;
  todayKey: string;
  dragOverDateKey: string | null;
  draggingId?: string | null;
  isDraggingAny: boolean;
  expandedDayOpen: boolean;
  onSelectDate: (dateKey: string) => void;
  onExpandDay: (dateKey: string) => void;
  onCloseExpandedDay?: () => void;
  onSelectTask: (id: string) => void;
  onToggleComplete: (id: string) => Promise<void>;
  onDragStartTask: (taskId: string) => void;
  onDragEndTask: () => void;
  onDragOverDate: (dateKey: string) => void;
  onDragLeaveDate: (dateKey: string) => void;
  onDropOnDate: (taskId: string, dateKey: string) => void;
}

const MAX_CHIPS_PER_CELL = 3;

function priorityDotColor(priority: TaskView["priority"]): string {
  if (priority === 3) return "bg-rose-500";
  if (priority === 2) return "bg-amber-500";
  if (priority === 1) return "bg-sky-500";
  return "bg-slate-400";
}

function DayTaskRowMeta({ list, showOverdue }: { list?: List; showOverdue: boolean }) {
  if (!list && !showOverdue) return null;
  return (
    <div className="mt-0.5 flex min-w-0 items-center gap-2 text-[11px]">
      {showOverdue && <span className="shrink-0 font-medium text-[var(--status-danger-text)]">已过期</span>}
      {list && (
        <span className="inline-flex min-w-0 max-w-[140px] items-center gap-1 text-[var(--text-secondary)]">
          <span aria-hidden="true" className="h-2 w-2 shrink-0 rounded-full" style={{ backgroundColor: list.color || "#1f5fe0" }} />
          <span className="truncate">{list.name}</span>
        </span>
      )}
    </div>
  );
}

function resolveMonthTaskTime(task: TaskView): { startClock: string | null; timeRange: string | null } {
  if (!hasTimeBlock(task) || !task.startAtMs) return { startClock: null, timeRange: null };
  const d = new Date(task.startAtMs);
  return {
    startClock: formatClockHM(d.getHours(), d.getMinutes()),
    timeRange: formatTimeRange(task.startAtMs, task.durationMin ?? DEFAULT_TIME_BLOCK_MINUTES),
  };
}

function resolveChipTextClass(muted: boolean, isOverdueDay: boolean): string {
  if (muted) return "text-[var(--text-tertiary)] line-through";
  return isOverdueDay ? "font-medium text-[var(--status-danger-text)]" : "font-medium text-[var(--text-primary)]";
}

function DayTaskListRow({
  task,
  list,
  selected,
  optimisticDone,
  overdue,
  onSelect,
  onToggleComplete,
}: {
  task: TaskView;
  list?: List;
  selected: boolean;
  optimisticDone: boolean;
  overdue: boolean;
  onSelect: () => void;
  onToggleComplete: () => void;
}) {
  const done = task.status === "done" || optimisticDone;
  const wontDo = !done && task.status === "wont_do";
  const muted = done || wontDo;
  const pMeta = priorityMeta(task.priority);
  const { timeRange } = resolveMonthTaskTime(task);
  return (
    <li
      className={`flex items-center gap-1 rounded-xl border px-1.5 py-1 transition-colors ${
        selected
          ? "border-[var(--accent-border)] bg-[var(--accent-soft)]"
          : "border-[var(--border-subtle)] bg-[var(--bg-surface)] hover:border-[var(--border-default)]"
      }`}
    >
      <TaskCheckButton
        itemId={task.id}
        done={done}
        size="sm"
        ariaLabel={done ? `标记「${task.title}」为未完成` : `完成任务「${task.title}」`}
        borderClass={pMeta.border}
        onToggle={onToggleComplete}
      />
      <button type="button" onClick={onSelect} aria-current={selected ? "true" : undefined} className="min-h-10 min-w-0 flex-1 rounded-lg px-1 py-1 text-left">
        <div className="flex min-w-0 items-center gap-1.5">
          {timeRange && (
            <span className="shrink-0 rounded bg-[var(--accent-soft)] px-1.5 py-0.5 font-mono text-[11px] font-medium tabular-nums text-[var(--accent-text)]">
              {timeRange}
            </span>
          )}
          <span className={`min-w-0 truncate text-sm ${muted ? "text-[var(--text-tertiary)] line-through" : "font-medium text-[var(--text-primary)]"}`}>
            {task.title}
          </span>
          {wontDo && (
            <span className="shrink-0 rounded bg-[var(--bg-surface-muted)] px-1.5 py-0.5 text-[11px] font-medium text-[var(--text-secondary)]">
              不做了
            </span>
          )}
        </div>
        <DayTaskRowMeta list={list} showOverdue={overdue && !muted} />
      </button>
    </li>
  );
}

function MonthTaskChip({
  task,
  active,
  optimisticDone,
  dragging,
  isOverdueDay,
  onSelect,
  onToggleComplete,
  onDragStart,
  onDragEnd,
}: {
  task: TaskView;
  active: boolean;
  optimisticDone: boolean;
  dragging: boolean;
  isOverdueDay: boolean;
  onSelect: () => void;
  onToggleComplete: () => void;
  onDragStart: () => void;
  onDragEnd: () => void;
}) {
  const done = task.status === "done" || optimisticDone;
  const muted = done || task.status === "wont_do";
  const { startClock, timeRange } = resolveMonthTaskTime(task);
  const frame = active
    ? "border-[var(--accent-border)] bg-[var(--accent-soft)]"
    : "border-[var(--border-subtle)] bg-[var(--bg-canvas)]/80 hover:border-[var(--border-default)]";
  return (
    <div
      draggable
      onDragStart={(e) => {
        e.dataTransfer.setData("text/plain", task.id);
        e.dataTransfer.effectAllowed = "move";
        onDragStart();
      }}
      onDragEnd={onDragEnd}
      className={`flex items-center gap-1 rounded-md border px-1 py-0.5 text-[11px] transition-[background-color,border-color,opacity,scale] duration-[var(--duration-fast)] ease-[var(--ease-standard)] ${dragging ? "scale-[0.98] opacity-45" : ""} ${frame}`}
    >
      <TaskCheckButton
        itemId={task.id}
        done={done}
        size="xs"
        ariaLabel={done ? `标记「${task.title}」为未完成` : `完成任务「${task.title}」`}
        borderClass={priorityMeta(task.priority).border}
        buttonClassName="flex h-4 w-4 shrink-0 items-center justify-center rounded-full"
        onToggle={onToggleComplete}
      />
      <button
        type="button"
        title={timeRange ? `${timeRange} ${task.title}` : task.title}
        onClick={onSelect}
        aria-current={active ? "true" : undefined}
        className={`flex min-w-0 flex-1 items-center gap-1 truncate text-left ${resolveChipTextClass(muted, isOverdueDay)}`}
      >
        {startClock && (
          <span className="shrink-0 font-mono text-[10px] font-medium tabular-nums text-[var(--accent-text)]">
            {startClock}
          </span>
        )}
        <span className="min-w-0 truncate">{task.title}</span>
      </button>
    </div>
  );
}

interface DesktopMonthCellProps {
  cell: CalendarCell;
  items: TaskView[];
  selectedDate: boolean;
  selectedTaskId: string | null;
  completingIds?: ReadonlySet<string>;
  draggingId?: string | null;
  isDragOver: boolean;
  isOverdueDay: boolean;
  onSelectDate: () => void;
  onExpandDay: () => void;
  onSelectTask: (id: string) => void;
  onToggleComplete: (id: string) => void;
  onDragStartTask: (id: string) => void;
  onDragEndTask: () => void;
  onDragOverDate: () => void;
  onDragLeaveDate: () => void;
  onDropOnDate: (taskId: string) => void;
}

function monthCellClasses(cell: CalendarCell, selectedDate: boolean, isDragOver: boolean) {
  const surface = isDragOver
    ? "bg-[var(--accent-soft)] ring-2 ring-inset ring-[var(--accent-focus)]"
    : selectedDate
      ? "bg-[var(--accent-soft)]/45"
      : cell.inCurrentMonth
        ? "bg-[var(--bg-surface)]"
        : "bg-[var(--bg-canvas)]/70";
  const dayNum = cell.isToday
    ? "bg-[var(--accent)] font-semibold text-white"
    : cell.inCurrentMonth
      ? "text-[var(--text-primary)] hover:bg-[var(--bg-hover)]"
      : "text-[var(--text-tertiary)] hover:bg-[var(--bg-hover)]";
  return { surface, dayNum };
}

function DesktopMonthCell(p: DesktopMonthCellProps) {
  const visible = p.items.slice(0, MAX_CHIPS_PER_CELL);
  const overflow = p.items.length - visible.length;
  const cls = monthCellClasses(p.cell, p.selectedDate, p.isDragOver);

  return (
    <div
      data-date-key={p.cell.dateKey}
      onClick={(e) => {
        if (!(e.target as HTMLElement).closest("button, a, input, select")) {
          p.onSelectDate();
        }
      }}
      onDragOver={(e) => { e.preventDefault(); p.onDragOverDate(); }}
      onDragLeave={(e) => { if (!e.currentTarget.contains(e.relatedTarget as Node | null)) p.onDragLeaveDate(); }}
      onDrop={(e) => {
        e.preventDefault();
        p.onDragLeaveDate();
        const taskId = e.dataTransfer.getData("text/plain");
        if (taskId) p.onDropOnDate(taskId);
      }}
      className={`flex min-h-[100px] min-w-0 cursor-pointer flex-col border-r border-b border-[var(--border-subtle)] p-1.5 transition-[background-color,box-shadow] duration-[var(--duration-fast)] ${cls.surface}`}
    >
      <div className="mb-1 flex items-center justify-between">
        <button type="button" onClick={p.onSelectDate} aria-label={`选择 ${p.cell.dateKey}`} aria-pressed={p.selectedDate} className={`tg-pressable flex h-6 min-w-6 items-center justify-center rounded-full px-1.5 text-xs font-medium tabular-nums ${cls.dayNum}`}>
          {p.cell.dayNumber}
        </button>
        {p.items.length > 0 && <span className="text-[11px] tabular-nums text-[var(--text-tertiary)]">{p.items.length}</span>}
      </div>

      <div className="flex flex-1 flex-col gap-1">
        {visible.map((task) => (
          <MonthTaskChip
            key={task.id}
            task={task}
            active={task.id === p.selectedTaskId}
            optimisticDone={Boolean(p.completingIds?.has(task.id))}
            dragging={task.id === p.draggingId}
            isOverdueDay={p.isOverdueDay}
            onSelect={() => p.onSelectTask(task.id)}
            onToggleComplete={() => p.onToggleComplete(task.id)}
            onDragStart={() => p.onDragStartTask(task.id)}
            onDragEnd={p.onDragEndTask}
          />
        ))}
        {overflow > 0 && (
          <button type="button" onClick={p.onExpandDay} className="mt-auto rounded-md px-1 py-0.5 text-left text-[11px] font-medium text-[var(--accent-text)] hover:bg-[var(--accent-soft)]">
            +{overflow} 更多
          </button>
        )}
      </div>
    </div>
  );
}

function SelectedDayAgenda({
  label,
  items,
  listMap,
  selectedTaskId,
  completingIds,
  overdue,
  onSelectTask,
  onToggleComplete,
  onClose,
}: {
  label: string;
  items: TaskView[];
  listMap: Map<string, List>;
  selectedTaskId: string | null;
  completingIds?: ReadonlySet<string>;
  overdue: boolean;
  onSelectTask: (id: string) => void;
  onToggleComplete: (id: string) => Promise<void>;
  onClose?: () => void;
}) {
  return (
    <div className="space-y-2 rounded-2xl border border-[var(--border-subtle)] bg-[var(--bg-surface)] p-3">
      <div className="flex items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          <h2 className="text-xs font-semibold text-[var(--text-primary)]">{label}</h2>
          <span className="text-xs tabular-nums text-[var(--text-tertiary)]">{items.length} 条任务</span>
        </div>
        {onClose && (
          <button type="button" onClick={onClose} aria-label="收起当天任务列表" className="tg-btn-ghost flex h-10 w-10 items-center justify-center rounded-lg md:h-8 md:w-8">
            <CloseIcon className="h-3.5 w-3.5" />
          </button>
        )}
      </div>
      {items.length === 0 ? (
        <p className="py-5 text-center text-xs text-[var(--text-tertiary)]">当天暂无已排期任务，可在上方直接快速新建</p>
      ) : (
        <ul className="space-y-1.5">
          {items.map((task) => (
            <DayTaskListRow
              key={task.id}
              task={task}
              list={task.listId ? listMap.get(task.listId) : undefined}
              selected={task.id === selectedTaskId}
              optimisticDone={Boolean(completingIds?.has(task.id))}
              overdue={overdue}
              onSelect={() => onSelectTask(task.id)}
              onToggleComplete={() => void onToggleComplete(task.id)}
            />
          ))}
        </ul>
      )}
    </div>
  );
}

function CompactMonthCalendar({
  cells,
  byDate,
  selectedDateKey,
  onSelectDate,
}: {
  cells: CalendarCell[];
  byDate: Map<string, TaskView[]>;
  selectedDateKey: string;
  onSelectDate: (dateKey: string) => void;
}) {
  return (
    <div className="rounded-2xl border border-[var(--border-default)] bg-[var(--bg-surface)] p-2 shadow-[var(--shadow-card)]">
      <div className="mb-1 grid grid-cols-7">
        {WEEKDAY_HEADERS.map((wd) => (
          <div key={wd} className="py-1 text-center text-[11px] font-medium text-[var(--text-tertiary)]">{wd}</div>
        ))}
      </div>
      <div className="grid grid-cols-7 gap-y-0.5">
        {cells.map((cell) => {
          const items = byDate.get(cell.dateKey) ?? [];
          const selected = cell.dateKey === selectedDateKey;
          const tone = selected
            ? "bg-[var(--accent)] text-white"
            : cell.isToday
              ? "bg-[var(--accent-soft)] font-semibold text-[var(--accent-text)]"
              : cell.inCurrentMonth
                ? "text-[var(--text-primary)] hover:bg-[var(--bg-hover)]"
                : "text-[var(--text-tertiary)] hover:bg-[var(--bg-hover)]";
          return (
            <button
              key={cell.dateKey}
              type="button"
              onClick={() => onSelectDate(cell.dateKey)}
              aria-label={`选择 ${cell.dateKey}，${items.length} 条任务`}
              aria-pressed={selected}
              className={`tg-pressable flex min-h-10 w-full flex-col items-center justify-center rounded-xl ${tone}`}
            >
              <span className="text-xs leading-none tabular-nums">{cell.dayNumber}</span>
              <span className="mt-1 flex h-1.5 items-center gap-0.5" aria-hidden="true">
                {items.slice(0, 3).map((t) => (
                  <span key={t.id} className={`h-1 w-1 rounded-full ${selected ? "bg-white/90" : priorityDotColor(t.priority)}`} />
                ))}
              </span>
            </button>
          );
        })}
      </div>
    </div>
  );
}

export function MonthGrid(props: MonthGridProps) {
  const selectedTasks = props.byDate.get(props.selectedDateKey) ?? [];
  const selectedOverdue = props.selectedDateKey < props.todayKey;
  const expandedRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (props.expandedDayOpen && expandedRef.current && typeof expandedRef.current.scrollIntoView === "function") {
      expandedRef.current.scrollIntoView({ block: "nearest" });
    }
  }, [props.expandedDayOpen, props.selectedDateKey]);

  return (
    <div className={`@container flex min-h-0 flex-1 overflow-hidden ${props.isDraggingAny ? "select-none" : ""}`}>
      <div className="flex-1 overflow-y-auto p-2.5 pb-20 md:p-3.5 md:pb-5">
        <div className="hidden @[580px]:block">
        <div className="overflow-hidden rounded-2xl border border-[var(--border-default)] bg-[var(--bg-surface)] shadow-[var(--shadow-card)]">
          <div className="grid grid-cols-7 border-b border-[var(--border-subtle)] bg-[var(--bg-canvas)]">
            {WEEKDAY_HEADERS.map((wd) => (
              <div key={wd} className="py-2 text-center text-[11px] font-semibold text-[var(--text-tertiary)]">周{wd}</div>
            ))}
          </div>
          <div className="grid grid-cols-7">
            {props.cells.map((cell) => (
              <DesktopMonthCell
                key={cell.dateKey}
                cell={cell}
                items={props.byDate.get(cell.dateKey) ?? []}
                selectedDate={cell.dateKey === props.selectedDateKey}
                selectedTaskId={props.selectedTaskId}
                completingIds={props.completingIds}
                draggingId={props.draggingId}
                isDragOver={props.dragOverDateKey === cell.dateKey}
                isOverdueDay={cell.dateKey < props.todayKey}
                onSelectDate={() => props.onSelectDate(cell.dateKey)}
                onExpandDay={() => props.onExpandDay(cell.dateKey)}
                onSelectTask={props.onSelectTask}
                onToggleComplete={(id) => void props.onToggleComplete(id)}
                onDragStartTask={props.onDragStartTask}
                onDragEndTask={props.onDragEndTask}
                onDragOverDate={() => props.onDragOverDate(cell.dateKey)}
                onDragLeaveDate={() => props.onDragLeaveDate(cell.dateKey)}
                onDropOnDate={(taskId) => props.onDropOnDate(taskId, cell.dateKey)}
              />
            ))}
          </div>
        </div>
        {props.expandedDayOpen && (
          <div ref={expandedRef} className="tg-panel-enter mt-3">
            <SelectedDayAgenda label={props.selectedDateLabel} items={selectedTasks} listMap={props.listMap} selectedTaskId={props.selectedTaskId} completingIds={props.completingIds} overdue={selectedOverdue} onSelectTask={props.onSelectTask} onToggleComplete={props.onToggleComplete} onClose={props.onCloseExpandedDay} />
          </div>
        )}
      </div>

      <div className="space-y-3 @[580px]:hidden">
        <CompactMonthCalendar cells={props.cells} byDate={props.byDate} selectedDateKey={props.selectedDateKey} onSelectDate={props.onSelectDate} />
        <SelectedDayAgenda label={props.selectedDateLabel} items={selectedTasks} listMap={props.listMap} selectedTaskId={props.selectedTaskId} completingIds={props.completingIds} overdue={selectedOverdue} onSelectTask={props.onSelectTask} onToggleComplete={props.onToggleComplete} />
      </div>
      </div>
    </div>
  );
}
