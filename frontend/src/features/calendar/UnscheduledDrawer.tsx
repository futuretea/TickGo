import type { List, Priority, TaskView } from "../../generated/mygo";
import { CloseIcon } from "../../components/Icons";
import { formatDueBadge } from "../../lib/date";

const PRIORITY_DOT_CLASS: Record<Priority, string> = {
  3: "bg-rose-500",
  2: "bg-amber-500",
  1: "bg-sky-500",
  0: "bg-[var(--text-tertiary)]",
};

interface UnscheduledDrawerProps {
  open: boolean;
  overdue: TaskView[];
  unscheduled: TaskView[];
  listMap: Map<string, List>;
  selectedTaskId: string | null;
  selectedDateLabel: string;
  todayDate?: Date;
  draggingId?: string | null;
  isUnscheduleDragOver: boolean;
  onDragStartTask: (taskId: string) => void;
  onDragEndTask: () => void;
  onUnscheduleDragOver: () => void;
  onUnscheduleDragLeave: () => void;
  onDropToUnschedule: (taskId: string) => void;
  onSelectTask: (id: string) => void;
  onScheduleToSelected: (task: TaskView) => void;
  onClose: () => void;
}

function DrawerTaskItem({
  task,
  list,
  selected,
  dragging,
  showDue,
  selectedDateLabel,
  todayDate,
  onDragStart,
  onDragEnd,
  onSelect,
  onSchedule,
}: {
  task: TaskView;
  list?: List;
  selected: boolean;
  dragging: boolean;
  showDue: boolean;
  selectedDateLabel: string;
  todayDate?: Date;
  onDragStart: () => void;
  onDragEnd: () => void;
  onSelect: () => void;
  onSchedule: () => void;
}) {
  const due = showDue ? formatDueBadge(task.dueAtMs, false, todayDate) : null;
  const dotCls = PRIORITY_DOT_CLASS[task.priority] ?? PRIORITY_DOT_CLASS[0];
  return (
    <div
      draggable
      onDragStart={(e) => {
        e.dataTransfer.setData("text/plain", task.id);
        e.dataTransfer.effectAllowed = "move";
        onDragStart();
      }}
      onDragEnd={onDragEnd}
      className={`flex items-center gap-1.5 rounded-xl border px-2 py-1.5 transition-[background-color,border-color,opacity,scale] duration-[var(--duration-fast)] ease-[var(--ease-standard)] ${
        dragging ? "scale-[0.98] opacity-45" : ""
      } ${
        selected
          ? "border-[var(--accent-border)] bg-[var(--accent-soft)]"
          : "border-[var(--border-subtle)] bg-[var(--bg-surface)] hover:border-[var(--border-default)]"
      }`}
    >
      <span aria-hidden="true" className={`h-2 w-2 shrink-0 rounded-full ${dotCls}`} />
      <button type="button" onClick={onSelect} aria-current={selected ? "true" : undefined} className="min-h-10 min-w-0 flex-1 text-left">
        <div className="truncate text-xs font-medium text-[var(--text-primary)]">{task.title}</div>
        {(due || list) && (
          <div className="mt-0.5 flex items-center gap-1.5 text-[11px]">
            {due && <span className="font-medium text-[var(--status-danger-text)]">{due.text}</span>}
            {list && <span className="truncate text-[var(--text-tertiary)]">{list.name}</span>}
          </div>
        )}
      </button>
      <button
        type="button"
        onClick={onSchedule}
        aria-label={`将「${task.title}」排期到${selectedDateLabel}`}
        title={`排期到 ${selectedDateLabel}`}
        className="tg-btn-secondary min-h-10 shrink-0 rounded-lg px-2 py-1 text-[11px] font-medium text-[var(--accent-text)]"
      >
        排入此日
      </button>
    </div>
  );
}

function OverdueSection({
  overdue,
  listMap,
  selectedTaskId,
  selectedDateLabel,
  todayDate,
  draggingId,
  onDragStartTask,
  onDragEndTask,
  onSelectTask,
  onScheduleToSelected,
}: Pick<
  UnscheduledDrawerProps,
  "overdue" | "listMap" | "selectedTaskId" | "selectedDateLabel" | "todayDate" | "draggingId" | "onDragStartTask" | "onDragEndTask" | "onSelectTask" | "onScheduleToSelected"
>) {
  if (overdue.length === 0) return null;
  return (
    <section aria-label="已过期任务" className="space-y-1.5">
      <div className="flex items-center justify-between px-1">
        <span className="text-[11px] font-semibold text-[var(--status-danger-text)]">已过期</span>
        <span className="text-[11px] tabular-nums text-[var(--status-danger-text)]">{overdue.length}</span>
      </div>
      <div className="space-y-1.5">
        {overdue.map((task) => (
          <DrawerTaskItem
            key={task.id}
            task={task}
            list={task.listId ? listMap.get(task.listId) : undefined}
            selected={task.id === selectedTaskId}
            dragging={task.id === draggingId}
            showDue={true}
            selectedDateLabel={selectedDateLabel}
            todayDate={todayDate}
            onDragStart={() => onDragStartTask(task.id)}
            onDragEnd={onDragEndTask}
            onSelect={() => onSelectTask(task.id)}
            onSchedule={() => onScheduleToSelected(task)}
          />
        ))}
      </div>
    </section>
  );
}

function UnscheduledDropSection(props: Omit<UnscheduledDrawerProps, "open" | "overdue" | "onClose">) {
  return (
    <section
      aria-label="待排期任务"
      onDragOver={(e) => {
        e.preventDefault();
        props.onUnscheduleDragOver();
      }}
      onDragLeave={(e) => {
        if (!e.currentTarget.contains(e.relatedTarget as Node | null)) props.onUnscheduleDragLeave();
      }}
      onDrop={(e) => {
        e.preventDefault();
        props.onUnscheduleDragLeave();
        const taskId = e.dataTransfer.getData("text/plain");
        if (taskId) props.onDropToUnschedule(taskId);
      }}
      className={`space-y-1.5 rounded-xl p-1.5 transition-[background-color,box-shadow] duration-[var(--duration-fast)] ${
        props.isUnscheduleDragOver ? "bg-[var(--accent-soft)] ring-2 ring-[var(--accent-focus)]" : "bg-transparent"
      }`}
    >
      <div className="flex items-center justify-between px-1">
        <span className="text-[11px] font-semibold text-[var(--text-secondary)]">
          待排期<span className="hidden md:inline">（拖入此处可取消日期）</span>
        </span>
        <span className="text-[11px] tabular-nums text-[var(--text-tertiary)]">{props.unscheduled.length}</span>
      </div>
      {props.unscheduled.length === 0 ? (
        <p className="rounded-xl border border-dashed border-[var(--border-default)] px-3 py-4 text-center text-xs text-[var(--text-tertiary)]">
          暂无未排期任务
        </p>
      ) : (
        <div className="space-y-1.5">
          {props.unscheduled.map((task) => (
            <DrawerTaskItem
              key={task.id}
              task={task}
              list={task.listId ? props.listMap.get(task.listId) : undefined}
              selected={task.id === props.selectedTaskId}
              dragging={task.id === props.draggingId}
              showDue={false}
              selectedDateLabel={props.selectedDateLabel}
              onDragStart={() => props.onDragStartTask(task.id)}
              onDragEnd={props.onDragEndTask}
              onSelect={() => props.onSelectTask(task.id)}
              onSchedule={() => props.onScheduleToSelected(task)}
            />
          ))}
        </div>
      )}
    </section>
  );
}

export function UnscheduledDrawer(props: UnscheduledDrawerProps) {
  if (!props.open) return null;

  return (
    <aside
      aria-label="待排期与已过期任务"
      className="tg-drawer-responsive-enter flex max-h-72 shrink-0 flex-col border-t border-[var(--border-subtle)] bg-[var(--bg-canvas)] min-[1160px]:max-h-none min-[1160px]:w-72 min-[1160px]:border-t-0 min-[1160px]:border-l"
    >
      <div className="flex items-center justify-between border-b border-[var(--border-subtle)] px-3.5 py-2.5">
        <div className="min-w-0">
          <h2 className="truncate text-xs font-semibold text-[var(--text-primary)]">待排期与已过期</h2>
          <p className="mt-0.5 text-[11px] leading-snug text-[var(--text-tertiary)]">
            <span className="hidden md:inline">拖拽到日期或排入 </span>
            <span className="md:hidden">点击「排入此日」排期至 </span>
            <span className="whitespace-nowrap font-medium text-[var(--text-primary)]">{props.selectedDateLabel}</span>
          </p>
        </div>
        <button
          type="button"
          onClick={props.onClose}
          aria-label="收起待排期面板"
          className="tg-btn-ghost flex h-10 w-10 shrink-0 items-center justify-center rounded-lg"
        >
          <CloseIcon className="h-4 w-4" />
        </button>
      </div>

      <div className="flex-1 space-y-4 overflow-y-auto overscroll-contain p-3">
        <OverdueSection
          overdue={props.overdue}
          listMap={props.listMap}
          selectedTaskId={props.selectedTaskId}
          selectedDateLabel={props.selectedDateLabel}
          todayDate={props.todayDate}
          draggingId={props.draggingId}
          onDragStartTask={props.onDragStartTask}
          onDragEndTask={props.onDragEndTask}
          onSelectTask={props.onSelectTask}
          onScheduleToSelected={props.onScheduleToSelected}
        />
        <UnscheduledDropSection
          unscheduled={props.unscheduled}
          listMap={props.listMap}
          selectedTaskId={props.selectedTaskId}
          selectedDateLabel={props.selectedDateLabel}
          draggingId={props.draggingId}
          isUnscheduleDragOver={props.isUnscheduleDragOver}
          onDragStartTask={props.onDragStartTask}
          onDragEndTask={props.onDragEndTask}
          onUnscheduleDragOver={props.onUnscheduleDragOver}
          onUnscheduleDragLeave={props.onUnscheduleDragLeave}
          onDropToUnschedule={props.onDropToUnschedule}
          onSelectTask={props.onSelectTask}
          onScheduleToSelected={props.onScheduleToSelected}
        />
      </div>
    </aside>
  );
}
