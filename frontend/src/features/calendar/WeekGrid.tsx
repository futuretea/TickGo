import type { List, TaskView } from "../../generated/mygo";
import { TaskCheckButton } from "../../components/TaskCheckButton";
import { priorityMeta } from "../../lib/taskMeta";
import { WEEKDAY_HEADERS, type CalendarCell } from "./calendarModel";
import {
  DEFAULT_TIME_BLOCK_MINUTES,
  formatTimeRange,
  hasTimeBlock,
  splitDayTasks,
  type SelectedTimeSlot,
} from "./timeBlockModel";
import { WeekTimeGrid } from "./WeekTimeGrid";

interface WeekGridProps {
  cells: CalendarCell[];
  byDate: Map<string, TaskView[]>;
  listMap: Map<string, List>;
  selectedDateKey: string;
  selectedDateLabel: string;
  selectedSlot: SelectedTimeSlot | null;
  selectedTaskId: string | null;
  completingIds?: ReadonlySet<string>;
  todayKey: string;
  dragOverDateKey: string | null;
  draggingId?: string | null;
  isDraggingAny: boolean;
  onSelectDate: (dateKey: string) => void;
  onSelectSlot: (slot: SelectedTimeSlot) => void;
  onSelectTask: (id: string) => void;
  onToggleComplete: (id: string) => Promise<void>;
  onDragStartTask: (taskId: string) => void;
  onDragEndTask: () => void;
  onDragOverDate: (dateKey: string) => void;
  onDragLeaveDate: (dateKey: string) => void;
  onDropOnDate: (taskId: string, dateKey: string) => void;
  onDropOnTimeSlot: (taskId: string, dateKey: string, hour: number, minute: number) => void;
}

function CompactWeekStrip({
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
    <div className="grid grid-cols-7 gap-1 rounded-2xl border border-[var(--border-default)] bg-[var(--bg-surface)] p-1.5 shadow-[var(--shadow-card)]">
      {cells.map((cell, idx) => {
        const count = (byDate.get(cell.dateKey) ?? []).length;
        const selected = cell.dateKey === selectedDateKey;
        const tone = selected
          ? "bg-[var(--accent)] text-white"
          : cell.isToday
            ? "bg-[var(--accent-soft)] text-[var(--accent-text)]"
            : "text-[var(--text-primary)] hover:bg-[var(--bg-hover)]";
        return (
          <button
            key={cell.dateKey}
            type="button"
            onClick={() => onSelectDate(cell.dateKey)}
            aria-label={`选择 ${cell.dateKey}，${count} 条任务`}
            aria-pressed={selected}
            className={`tg-pressable flex min-h-12 flex-col items-center justify-center gap-0.5 rounded-xl py-1 ${tone}`}
          >
            <span className={`text-[11px] ${selected ? "text-white" : "text-[var(--text-tertiary)]"}`}>{WEEKDAY_HEADERS[idx]}</span>
            <span className="text-xs font-semibold tabular-nums">{cell.dayNumber}</span>
            {count > 0 && <span className={`text-[11px] leading-none tabular-nums ${selected ? "text-white" : "text-[var(--accent-text)]"}`}>{count}</span>}
          </button>
        );
      })}
    </div>
  );
}

function getCompactRowMeta(task: TaskView, optimisticDone: boolean, overdue: boolean) {
  const done = task.status === "done" || optimisticDone;
  const wontDo = !done && task.status === "wont_do";
  const muted = done || wontDo;
  const timeRange = hasTimeBlock(task) && task.startAtMs
    ? formatTimeRange(task.startAtMs, task.durationMin ?? DEFAULT_TIME_BLOCK_MINUTES)
    : null;
  return {
    done,
    wontDo,
    muted,
    showOverdue: overdue && !muted,
    timeRange,
    pMeta: priorityMeta(task.priority),
  };
}

function CompactWeekRow({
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
  const m = getCompactRowMeta(task, optimisticDone, overdue);
  const frame = selected
    ? "border-[var(--accent-border)] bg-[var(--accent-soft)]"
    : "border-[var(--border-subtle)] bg-[var(--bg-surface)] hover:border-[var(--border-default)]";
  const titleCls = m.muted ? "text-[var(--text-tertiary)] line-through" : "font-medium text-[var(--text-primary)]";

  return (
    <div className={`flex items-center gap-1 rounded-xl border px-1.5 py-1 transition-colors duration-[var(--duration-fast)] ${frame}`}>
      <TaskCheckButton
        itemId={task.id}
        done={m.done}
        size="sm"
        ariaLabel={m.done ? `标记「${task.title}」为未完成` : `完成任务「${task.title}」`}
        borderClass={m.pMeta.border}
        onToggle={onToggleComplete}
      />
      <button type="button" onClick={onSelect} aria-current={selected ? "true" : undefined} className="min-h-10 min-w-0 flex-1 py-1 text-left">
        <div className="flex min-w-0 items-center gap-1.5">
          {m.timeRange && (
            <span className="shrink-0 rounded bg-[var(--accent-soft)] px-1.5 py-0.5 font-mono text-[11px] font-medium tabular-nums text-[var(--accent-text)]">
              {m.timeRange}
            </span>
          )}
          <span className={`min-w-0 truncate text-sm ${titleCls}`}>{task.title}</span>
          {m.wontDo && (
            <span className="shrink-0 rounded bg-[var(--bg-surface-muted)] px-1.5 py-0.5 text-[11px] font-medium text-[var(--text-secondary)]">
              不做了
            </span>
          )}
        </div>
        {(list || m.showOverdue) && (
          <div className="mt-0.5 flex min-w-0 items-center gap-2 text-[11px]">
            {m.showOverdue && <span className="shrink-0 font-medium text-[var(--status-danger-text)]">已过期</span>}
            {list && <span className="truncate text-[var(--text-secondary)]">{list.name}</span>}
          </div>
        )}
      </button>
    </div>
  );
}

function CompactWeekList({
  label,
  items,
  listMap,
  selectedTaskId,
  completingIds,
  overdue,
  onSelectTask,
  onToggleComplete,
}: {
  label: string;
  items: TaskView[];
  listMap: Map<string, List>;
  selectedTaskId: string | null;
  completingIds?: ReadonlySet<string>;
  overdue: boolean;
  onSelectTask: (id: string) => void;
  onToggleComplete: (id: string) => void;
}) {
  const { timed, allDay } = splitDayTasks(items);
  return (
    <div className="space-y-3 rounded-2xl border border-[var(--border-subtle)] bg-[var(--bg-surface)] p-3">
      <div className="flex items-center justify-between">
        <h2 className="text-xs font-semibold text-[var(--text-primary)]">{label}</h2>
        <span className="text-xs tabular-nums text-[var(--text-tertiary)]">{items.length} 条任务</span>
      </div>
      {items.length === 0 ? (
        <p className="py-6 text-center text-xs text-[var(--text-tertiary)]">当天暂无已排期任务，可在上方直接快速新建</p>
      ) : (
        <div className="space-y-3">
          {timed.length > 0 && (
            <div className="space-y-1.5">
              <div className="text-[11px] font-medium text-[var(--accent-text)]">时间块日程 ({timed.length})</div>
              {timed.map((task) => (
                <CompactWeekRow
                  key={task.id}
                  task={task}
                  list={task.listId ? listMap.get(task.listId) : undefined}
                  selected={task.id === selectedTaskId}
                  optimisticDone={Boolean(completingIds?.has(task.id))}
                  overdue={overdue}
                  onSelect={() => onSelectTask(task.id)}
                  onToggleComplete={() => onToggleComplete(task.id)}
                />
              ))}
            </div>
          )}
          {allDay.length > 0 && (
            <div className="space-y-1.5">
              {timed.length > 0 && <div className="text-[11px] font-medium text-[var(--text-tertiary)]">全天任务 ({allDay.length})</div>}
              {allDay.map((task) => (
                <CompactWeekRow
                  key={task.id}
                  task={task}
                  list={task.listId ? listMap.get(task.listId) : undefined}
                  selected={task.id === selectedTaskId}
                  optimisticDone={Boolean(completingIds?.has(task.id))}
                  overdue={overdue}
                  onSelect={() => onSelectTask(task.id)}
                  onToggleComplete={() => onToggleComplete(task.id)}
                />
              ))}
            </div>
          )}
        </div>
      )}
    </div>
  );
}

export function WeekGrid(props: WeekGridProps) {
  const selectedTasks = props.byDate.get(props.selectedDateKey) ?? [];
  const selectedOverdue = props.selectedDateKey < props.todayKey;

  return (
    <div className={`@container flex min-h-0 flex-1 flex-col overflow-hidden ${props.isDraggingAny ? "select-none" : ""}`}>
      <div className="flex min-h-0 flex-1 flex-col overflow-hidden p-2.5 pb-20 md:p-4 md:pb-4">
        <WeekTimeGrid
        cells={props.cells}
        byDate={props.byDate}
        listMap={props.listMap}
        selectedDateKey={props.selectedDateKey}
        selectedSlot={props.selectedSlot}
        selectedTaskId={props.selectedTaskId}
        completingIds={props.completingIds}
        todayKey={props.todayKey}
        dragOverDateKey={props.dragOverDateKey}
        draggingId={props.draggingId}
        onSelectDate={props.onSelectDate}
        onSelectSlot={props.onSelectSlot}
        onSelectTask={props.onSelectTask}
        onToggleComplete={(id) => void props.onToggleComplete(id)}
        onDragStartTask={props.onDragStartTask}
        onDragEndTask={props.onDragEndTask}
        onDragOverDate={props.onDragOverDate}
        onDragLeaveDate={props.onDragLeaveDate}
        onDropOnDate={props.onDropOnDate}
        onDropOnTimeSlot={props.onDropOnTimeSlot}
      />

      <div className="flex-1 space-y-3 overflow-y-auto @[580px]:hidden">
        <CompactWeekStrip cells={props.cells} byDate={props.byDate} selectedDateKey={props.selectedDateKey} onSelectDate={props.onSelectDate} />
        <CompactWeekList
          label={props.selectedDateLabel}
          items={selectedTasks}
          listMap={props.listMap}
          selectedTaskId={props.selectedTaskId}
          completingIds={props.completingIds}
          overdue={selectedOverdue}
          onSelectTask={props.onSelectTask}
          onToggleComplete={(id) => void props.onToggleComplete(id)}
        />
      </div>
      </div>
    </div>
  );
}
