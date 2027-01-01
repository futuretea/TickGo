import type { List, Tag, TaskView } from "../../generated/mygo";
import { ClockIcon, RepeatIcon } from "../../components/Icons";
import { TaskCheckButton } from "../../components/TaskCheckButton";
import { formatDueBadge } from "../../lib/date";
import { formatRecurrenceLabel } from "../../lib/recurrence";
import { formatCompletedTimestamp } from "../../lib/taskGrouping";
import { priorityMeta } from "../../lib/taskMeta";
import { DEFAULT_TIME_BLOCK_MINUTES, formatClockHM, formatTimeRange, hasTimeBlock } from "../../lib/timeBlock";

function formatRemindLabel(remindAtMs?: number): string | null {
  if (!remindAtMs) return null;
  const d = new Date(remindAtMs);
  if (Number.isNaN(d.getTime())) return null;
  return `提醒 ${formatClockHM(d.getHours(), d.getMinutes())}`;
}

function formatTaskTimeRange(task: TaskView): string | null {
  if (!hasTimeBlock(task) || !task.startAtMs) return null;
  return formatTimeRange(task.startAtMs, task.durationMin ?? DEFAULT_TIME_BLOCK_MINUTES);
}

function TaskScheduleMeta({
  task,
  done,
  completedLabel,
}: {
  task: TaskView;
  done: boolean;
  completedLabel: string | null;
}) {
  const due = formatDueBadge(task.dueAtMs, done);
  const timeRange = formatTaskTimeRange(task);
  const remindLabel = done ? null : formatRemindLabel(task.remindAtMs);
  const recurrenceLabel = formatRecurrenceLabel(task.recurrenceRule);
  return (
    <>
      {completedLabel && (
        <span className="tabular-nums text-[var(--text-secondary)]">{completedLabel}</span>
      )}
      {due && (
        <span className={due.overdue ? "font-medium text-[var(--status-danger-text)]" : "text-[var(--text-secondary)]"}>
          {due.text}
        </span>
      )}
      {timeRange && (
        <span className="inline-flex items-center gap-1 rounded-md bg-[var(--accent-soft)] px-1.5 py-0.5 font-mono text-[11px] font-medium tabular-nums text-[var(--accent-text)]">
          <ClockIcon className="h-3 w-3 shrink-0" />
          <span>{timeRange}</span>
        </span>
      )}
      {remindLabel && <span className="tabular-nums text-[var(--text-secondary)]">{remindLabel}</span>}
      {recurrenceLabel && (
        <span className="inline-flex items-center gap-1 text-[var(--text-secondary)]">
          <RepeatIcon className="h-3 w-3" />
          <span>{recurrenceLabel}</span>
        </span>
      )}
    </>
  );
}

function TaskMetaRow({
  task,
  done,
  list,
  taskTags,
}: {
  task: TaskView;
  done: boolean;
  list?: List;
  taskTags: Tag[];
}) {
  const completedLabel = task.status !== "todo" ? formatCompletedTimestamp(task.completedAtMs, task.updatedAtMs, task.status) : null;
  const hasSchedule = Boolean(
    completedLabel || task.dueAtMs || hasTimeBlock(task) || (!done && task.remindAtMs) || task.recurrenceRule
  );
  if (!hasSchedule && task.subtaskCount <= 0 && !list && taskTags.length === 0) return null;
  return (
    <div className="mt-1 flex flex-wrap items-center gap-x-2.5 gap-y-1 text-xs">
      <TaskScheduleMeta task={task} done={done} completedLabel={completedLabel} />
      {task.subtaskCount > 0 && (
        <span className="tabular-nums text-[var(--text-secondary)]">
          {task.subtaskDoneCount}/{task.subtaskCount} 子任务
        </span>
      )}
      {list && (
        <span className="inline-flex max-w-[140px] items-center gap-1.5 text-[var(--text-secondary)]">
          <span aria-hidden="true" className="h-2 w-2 shrink-0 rounded-full" style={{ backgroundColor: list.color || "#1f5fe0" }} />
          <span className="truncate">{list.name}</span>
        </span>
      )}
      {taskTags.map((tag) => (
        <span key={tag.id} className="max-w-[120px] truncate rounded-md bg-[var(--bg-surface-muted)] px-1.5 py-0.5 text-[11px] font-medium text-[var(--text-secondary)]">
          #{tag.name}
        </span>
      ))}
    </div>
  );
}

export function TaskRow({
  task,
  selected,
  optimisticDone,
  list,
  taskTags,
  onSelect,
  onToggleComplete,
}: {
  task: TaskView;
  selected: boolean;
  optimisticDone: boolean;
  list?: List;
  taskTags: Tag[];
  onSelect: () => void;
  onToggleComplete: () => void;
}) {
  const done = task.status === "done" || optimisticDone;
  const wontDo = !done && task.status === "wont_do";
  const pMeta = priorityMeta(task.priority);

  return (
    <li
      style={{ contentVisibility: "auto", containIntrinsicSize: "58px" }}
      className={`flex items-start gap-1 rounded-xl border px-1.5 py-1 transition-[background-color,border-color] duration-[var(--duration-fast)] ease-[var(--ease-standard)] ${
        selected
          ? "border-[var(--accent-border)] bg-[var(--accent-soft)]"
          : "border-transparent hover:bg-[var(--bg-hover)]"
      }`}
    >
      <TaskCheckButton
        itemId={task.id}
        done={done}
        ariaLabel={done ? `标记「${task.title}」为未完成` : `完成任务「${task.title}」`}
        borderClass={pMeta.border}
        onToggle={onToggleComplete}
      />

      <button
        type="button"
        onClick={onSelect}
        aria-current={selected ? "true" : undefined}
        className="min-h-10 min-w-0 flex-1 rounded-lg px-1.5 py-1.5 text-left transition-colors duration-[var(--duration-fast)]"
      >
        <div className="flex min-w-0 flex-wrap items-baseline gap-1.5">
          <span
            className={`min-w-0 max-w-full text-sm leading-snug break-words transition-colors duration-[var(--duration-fast)] ${
              done || wontDo ? "text-[var(--text-tertiary)] line-through" : "font-medium text-[var(--text-primary)]"
            }`}
          >
            {task.title}
          </span>
          {wontDo && (
            <span className="shrink-0 rounded-md bg-[var(--bg-surface-muted)] px-1.5 py-0.5 text-[11px] font-medium text-[var(--text-secondary)]">
              不做了
            </span>
          )}
        </div>
        <TaskMetaRow task={task} done={done || wontDo} list={list} taskTags={taskTags} />
      </button>
    </li>
  );
}

export function TaskRowList({
  tasks,
  listMap,
  tagMap,
  selectedTaskId,
  completingIds,
  onSelectTask,
  onToggleComplete,
}: {
  tasks: TaskView[];
  listMap: Map<string, List>;
  tagMap: Map<string, Tag>;
  selectedTaskId: string | null;
  completingIds?: ReadonlySet<string>;
  onSelectTask: (id: string) => void;
  onToggleComplete: (id: string) => Promise<void>;
}) {
  return (
    <ul className="divide-y divide-[var(--border-subtle)]">
      {tasks.map((task) => (
        <TaskRow
          key={task.id}
          task={task}
          selected={task.id === selectedTaskId}
          optimisticDone={Boolean(completingIds?.has(task.id))}
          list={task.listId ? listMap.get(task.listId) : undefined}
          taskTags={(task.tagIds ?? []).map((id) => tagMap.get(id)).filter((t): t is Tag => Boolean(t))}
          onSelect={() => onSelectTask(task.id)}
          onToggleComplete={() => void onToggleComplete(task.id)}
        />
      ))}
    </ul>
  );
}
