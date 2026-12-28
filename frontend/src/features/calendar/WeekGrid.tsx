import type { List, TaskView } from "../../generated/mygo";
import { TaskCheckButton } from "../../components/TaskCheckButton";
import { WEEKDAY_HEADERS, type CalendarCell } from "./calendarModel";
import { priorityMeta } from "../../lib/taskMeta";

interface WeekGridProps {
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
  onSelectDate: (dateKey: string) => void;
  onSelectTask: (id: string) => void;
  onToggleComplete: (id: string) => Promise<void>;
  onDragStartTask: (taskId: string) => void;
  onDragEndTask: () => void;
  onDragOverDate: (dateKey: string) => void;
  onDragLeaveDate: (dateKey: string) => void;
  onDropOnDate: (taskId: string, dateKey: string) => void;
}

function WeekTaskCard({
  task,
  list,
  selected,
  optimisticDone,
  dragging,
  overdue,
  onSelect,
  onToggleComplete,
  onDragStart,
  onDragEnd,
}: {
  task: TaskView;
  list?: List;
  selected: boolean;
  optimisticDone: boolean;
  dragging: boolean;
  overdue: boolean;
  onSelect: () => void;
  onToggleComplete: () => void;
  onDragStart: () => void;
  onDragEnd: () => void;
}) {
  const done = task.status === "done" || optimisticDone;
  const wontDo = !done && task.status === "wont_do";
  const pMeta = priorityMeta(task.priority);
  const titleClass =
    done || wontDo
      ? "text-[var(--text-tertiary)] line-through"
      : overdue
        ? "font-medium text-[var(--status-danger-text)]"
        : "font-medium text-[var(--text-primary)]";
  return (
    <div
      draggable
      onDragStart={(e) => {
        e.dataTransfer.setData("text/plain", task.id);
        e.dataTransfer.effectAllowed = "move";
        onDragStart();
      }}
      onDragEnd={onDragEnd}
      className={`flex items-start gap-1 rounded-xl border p-1 transition-[background-color,border-color,opacity,scale] duration-[var(--duration-fast)] ease-[var(--ease-standard)] ${
        dragging ? "scale-[0.98] opacity-45" : ""
      } ${
        selected
          ? "border-[var(--accent-border)] bg-[var(--accent-soft)]"
          : "border-[var(--border-subtle)] bg-[var(--bg-canvas)]/70 hover:border-[var(--border-default)]"
      }`}
    >
      <TaskCheckButton
        itemId={task.id}
        done={done}
        size="sm"
        ariaLabel={done ? `标记「${task.title}」为未完成` : `完成任务「${task.title}」`}
        borderClass={pMeta.border}
        buttonClassName="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg hover:bg-[var(--bg-hover)]"
        onToggle={onToggleComplete}
      />
      <button type="button" onClick={onSelect} aria-current={selected ? "true" : undefined} className="min-h-8 min-w-0 flex-1 py-1 text-left">
        <div className={`text-xs leading-snug break-words ${titleClass}`}>{task.title}</div>
        {wontDo && (
          <span className="mt-0.5 inline-block rounded bg-[var(--bg-surface-muted)] px-1 py-0.5 text-[10px] font-medium text-[var(--text-secondary)]">
            不做了
          </span>
        )}
        {list && (
          <div className="mt-1 flex items-center gap-1 text-[10px] text-[var(--text-tertiary)]">
            <span aria-hidden="true" className="h-1.5 w-1.5 shrink-0 rounded-full" style={{ backgroundColor: list.color || "#1f5fe0" }} />
            <span className="truncate">{list.name}</span>
          </div>
        )}
      </button>
    </div>
  );
}

interface WideWeekColumnProps {
  cell: CalendarCell;
  weekdayLabel: string;
  items: TaskView[];
  listMap: Map<string, List>;
  selected: boolean;
  selectedTaskId: string | null;
  completingIds?: ReadonlySet<string>;
  draggingId?: string | null;
  isDragOver: boolean;
  overdue: boolean;
  onSelectDate: () => void;
  onSelectTask: (id: string) => void;
  onToggleComplete: (id: string) => void;
  onDragStartTask: (id: string) => void;
  onDragEndTask: () => void;
  onDragOverDate: () => void;
  onDragLeaveDate: () => void;
  onDropOnDate: (taskId: string) => void;
}

function WideWeekColumn(p: WideWeekColumnProps) {
  const frameClass = p.isDragOver
    ? "border-[var(--accent-focus)] bg-[var(--accent-soft)] ring-2 ring-[var(--accent-focus)]"
    : p.selected
      ? "border-[var(--accent-border)]"
      : "border-[var(--border-default)]";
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
      className={`flex min-h-[360px] min-w-0 cursor-pointer flex-col rounded-2xl border bg-[var(--bg-surface)] shadow-[var(--shadow-card)] transition-[border-color,background-color,box-shadow] duration-[var(--duration-fast)] ${frameClass}`}
    >
      <button
        type="button"
        onClick={p.onSelectDate}
        aria-label={`选择 ${p.cell.dateKey}`}
        aria-pressed={p.selected}
        className={`flex items-center justify-between rounded-t-[15px] border-b border-[var(--border-subtle)] px-2.5 py-2 text-left transition-colors ${p.selected ? "bg-[var(--accent-soft)]/50" : "hover:bg-[var(--bg-hover)]"}`}
      >
        <span className="flex items-center gap-1.5">
          <span className="text-[11px] font-medium text-[var(--text-tertiary)]">周{p.weekdayLabel}</span>
          <span className={`flex h-6 min-w-6 items-center justify-center rounded-full px-1 text-xs font-semibold tabular-nums ${p.cell.isToday ? "bg-[var(--accent)] text-white" : "text-[var(--text-primary)]"}`}>
            {p.cell.dayNumber}
          </span>
        </span>
        {p.items.length > 0 && <span className="text-[11px] tabular-nums text-[var(--text-tertiary)]">{p.items.length}</span>}
      </button>
      <div className="flex-1 space-y-1.5 p-2">
        {p.items.length === 0 ? (
          <p className="py-6 text-center text-[11px] text-[var(--text-tertiary)]">空</p>
        ) : (
          p.items.map((task) => (
            <WeekTaskCard
              key={task.id}
              task={task}
              list={task.listId ? p.listMap.get(task.listId) : undefined}
              selected={task.id === p.selectedTaskId}
              optimisticDone={Boolean(p.completingIds?.has(task.id))}
              dragging={task.id === p.draggingId}
              overdue={p.overdue}
              onSelect={() => p.onSelectTask(task.id)}
              onToggleComplete={() => p.onToggleComplete(task.id)}
              onDragStart={() => p.onDragStartTask(task.id)}
              onDragEnd={p.onDragEndTask}
            />
          ))
        )}
      </div>
    </div>
  );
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
            <span className={`text-[10px] ${selected ? "text-white" : "text-[var(--text-tertiary)]"}`}>{WEEKDAY_HEADERS[idx]}</span>
            <span className="text-xs font-semibold tabular-nums">{cell.dayNumber}</span>
            {count > 0 && <span className={`text-[10px] leading-none tabular-nums ${selected ? "text-white" : "text-[var(--accent-text)]"}`}>{count}</span>}
          </button>
        );
      })}
    </div>
  );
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
  const done = task.status === "done" || optimisticDone;
  const wontDo = !done && task.status === "wont_do";
  const muted = done || wontDo;
  const showOverdue = overdue && !muted;
  const pMeta = priorityMeta(task.priority);
  return (
    <div className={`flex items-center gap-1 rounded-xl border px-1.5 py-1 transition-colors duration-[var(--duration-fast)] ${selected ? "border-[var(--accent-border)] bg-[var(--accent-soft)]" : "border-[var(--border-subtle)] bg-[var(--bg-surface)] hover:border-[var(--border-default)]"}`}>
      <TaskCheckButton
        itemId={task.id}
        done={done}
        size="sm"
        ariaLabel={done ? `标记「${task.title}」为未完成` : `完成任务「${task.title}」`}
        borderClass={pMeta.border}
        onToggle={onToggleComplete}
      />
      <button type="button" onClick={onSelect} aria-current={selected ? "true" : undefined} className="min-h-10 min-w-0 flex-1 py-1 text-left">
        <div className="flex min-w-0 items-center gap-1.5">
          <span className={`min-w-0 truncate text-sm ${muted ? "text-[var(--text-tertiary)] line-through" : "font-medium text-[var(--text-primary)]"}`}>{task.title}</span>
          {wontDo && (
            <span className="shrink-0 rounded bg-[var(--bg-surface-muted)] px-1.5 py-0.5 text-[10px] font-medium text-[var(--text-secondary)]">
              不做了
            </span>
          )}
        </div>
        {(list || showOverdue) && (
          <div className="mt-0.5 flex min-w-0 items-center gap-2 text-[11px]">
            {showOverdue && <span className="shrink-0 font-medium text-[var(--status-danger-text)]">已过期</span>}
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
  return (
    <div className="space-y-2 rounded-2xl border border-[var(--border-subtle)] bg-[var(--bg-surface)] p-3">
      <div className="flex items-center justify-between">
        <h2 className="text-xs font-semibold text-[var(--text-primary)]">{label}</h2>
        <span className="text-xs tabular-nums text-[var(--text-tertiary)]">{items.length} 条任务</span>
      </div>
      {items.length === 0 ? (
        <p className="py-6 text-center text-xs text-[var(--text-tertiary)]">当天暂无已排期任务，可在上方直接快速新建</p>
      ) : (
        <div className="space-y-1.5">
          {items.map((task) => (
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
  );
}

export function WeekGrid(props: WeekGridProps) {
  const selectedTasks = props.byDate.get(props.selectedDateKey) ?? [];
  const selectedOverdue = props.selectedDateKey < props.todayKey;

  return (
    <div className={`@container flex-1 overflow-y-auto p-2.5 pb-20 md:p-4 md:pb-6 ${props.isDraggingAny ? "select-none" : ""}`}>
      <div className="hidden grid-cols-7 gap-2 @[720px]:grid">
        {props.cells.map((cell, idx) => (
          <WideWeekColumn
            key={cell.dateKey}
            cell={cell}
            weekdayLabel={WEEKDAY_HEADERS[idx]}
            items={props.byDate.get(cell.dateKey) ?? []}
            listMap={props.listMap}
            selected={cell.dateKey === props.selectedDateKey}
            selectedTaskId={props.selectedTaskId}
            completingIds={props.completingIds}
            draggingId={props.draggingId}
            isDragOver={props.dragOverDateKey === cell.dateKey}
            overdue={cell.dateKey < props.todayKey}
            onSelectDate={() => props.onSelectDate(cell.dateKey)}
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

      <div className="space-y-3 @[720px]:hidden">
        <CompactWeekStrip cells={props.cells} byDate={props.byDate} selectedDateKey={props.selectedDateKey} onSelectDate={props.onSelectDate} />
        <CompactWeekList label={props.selectedDateLabel} items={selectedTasks} listMap={props.listMap} selectedTaskId={props.selectedTaskId} completingIds={props.completingIds} overdue={selectedOverdue} onSelectTask={props.onSelectTask} onToggleComplete={(id) => void props.onToggleComplete(id)} />
      </div>
    </div>
  );
}
