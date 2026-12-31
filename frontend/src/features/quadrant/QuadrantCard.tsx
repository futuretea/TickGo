import { useState, type FormEvent } from "react";
import type { List, Priority, TaskView } from "../../generated/mygo";
import { ClockIcon, PlusIcon, RepeatIcon } from "../../components/Icons";
import { TaskCheckButton } from "../../components/TaskCheckButton";
import { formatDueBadge } from "../../lib/date";
import { preventIMEFormSubmit } from "../../lib/keyboard";
import { formatRecurrenceLabel } from "../../lib/recurrence";
import { priorityMeta } from "../../lib/taskMeta";
import { DEFAULT_TIME_BLOCK_MINUTES, formatTimeRange, hasTimeBlock } from "../../lib/timeBlock";

const COMPACT_QUADRANT_OPTIONS: Array<{ value: Priority; label: string }> = [
  { value: 3, label: "I 象限" },
  { value: 2, label: "II 象限" },
  { value: 1, label: "III 象限" },
  { value: 0, label: "IV 象限" },
];

export interface QuadrantMeta {
  priority: Priority;
  badge: string;
  title: string;
  subtitle: string;
  badgeTone: string;
  titleTone: string;
  ring: string;
}

interface QuadrantCardProps {
  quadrant: QuadrantMeta;
  items: TaskView[];
  listMap: Map<string, List>;
  selectedTaskId: string | null;
  completingIds?: ReadonlySet<string>;
  draggingId?: string | null;
  isDragOver: boolean;
  isDraggingAny: boolean;
  onDragOver: () => void;
  onDragLeave: () => void;
  onDrop: (taskId: string, targetPriority: Priority) => Promise<void>;
  onDragStartTask: (taskId: string) => void;
  onDragEndTask: () => void;
  onSelectTask: (id: string) => void;
  onToggleComplete: (id: string) => Promise<void>;
  onMovePriority: (taskId: string, priority: Priority) => Promise<boolean>;
  onQuickAdd: (priority: Priority, rawText: string) => Promise<boolean>;
}

function formatQuadrantTimeRange(task: TaskView): string | null {
  if (!hasTimeBlock(task) || !task.startAtMs) return null;
  return formatTimeRange(task.startAtMs, task.durationMin ?? DEFAULT_TIME_BLOCK_MINUTES);
}

function QuadrantScheduleBadges({
  due,
  timeRange,
  recurrenceLabel,
}: {
  due: ReturnType<typeof formatDueBadge>;
  timeRange: string | null;
  recurrenceLabel: string | null;
}) {
  return (
    <>
      {due && (
        <span className={due.overdue ? "font-medium text-[var(--status-danger-text)]" : "text-[var(--text-secondary)]"}>
          {due.text}
        </span>
      )}
      {timeRange && (
        <span className="inline-flex items-center gap-0.5 rounded bg-[var(--accent-soft)] px-1 py-0.5 font-mono text-[10px] font-medium tabular-nums text-[var(--accent-text)]">
          <ClockIcon className="h-2.5 w-2.5 shrink-0" />
          <span>{timeRange}</span>
        </span>
      )}
      {recurrenceLabel && (
        <span className="inline-flex items-center gap-0.5 text-[var(--text-secondary)]">
          <RepeatIcon className="h-2.5 w-2.5 shrink-0" />
          <span>{recurrenceLabel}</span>
        </span>
      )}
    </>
  );
}

function QuadrantTaskMeta({ task, list }: { task: TaskView; list?: List }) {
  const due = formatDueBadge(task.dueAtMs, false);
  const timeRange = formatQuadrantTimeRange(task);
  const recurrenceLabel = formatRecurrenceLabel(task.recurrenceRule);
  if (!due && !timeRange && !recurrenceLabel && !list && task.subtaskCount <= 0) return null;
  return (
    <div className="mt-1 flex flex-wrap items-center gap-x-2 gap-y-0.5 text-[11px]">
      <QuadrantScheduleBadges due={due} timeRange={timeRange} recurrenceLabel={recurrenceLabel} />
      {list && (
        <span className="inline-flex max-w-[110px] items-center gap-1 text-[var(--text-secondary)]">
          <span aria-hidden="true" className="h-2 w-2 shrink-0 rounded-full" style={{ backgroundColor: list.color || "#1f5fe0" }} />
          <span className="truncate">{list.name}</span>
        </span>
      )}
      {task.subtaskCount > 0 && <span className="tabular-nums text-[var(--text-secondary)]">{task.subtaskDoneCount}/{task.subtaskCount} 子任务</span>}
    </div>
  );
}

function QuadrantTaskRow({
  task,
  list,
  selected,
  optimisticDone,
  dragging,
  onDragStart,
  onDragEnd,
  onToggleComplete,
  onSelect,
  onMovePriority,
}: {
  task: TaskView;
  list?: List;
  selected: boolean;
  optimisticDone: boolean;
  dragging: boolean;
  onDragStart: () => void;
  onDragEnd: () => void;
  onToggleComplete: () => void;
  onSelect: () => void;
  onMovePriority: (p: Priority) => void;
}) {
  const done = task.status === "done" || optimisticDone;
  const pMeta = priorityMeta(task.priority);
  return (
    <div
      draggable
      style={{ contentVisibility: "auto", containIntrinsicSize: "52px" }}
      onDragStart={(e) => {
        e.dataTransfer.setData("text/plain", task.id);
        e.dataTransfer.effectAllowed = "move";
        onDragStart();
      }}
      onDragEnd={onDragEnd}
      className={`group flex items-start gap-1 rounded-xl border px-1.5 py-1 transition-[background-color,border-color,opacity,scale] duration-[var(--duration-fast)] ease-[var(--ease-standard)] ${
        dragging ? "scale-[0.98] opacity-45" : ""
      } ${
        selected
          ? "border-[var(--accent-border)] bg-[var(--accent-soft)]"
          : "border-transparent hover:border-[var(--border-subtle)] hover:bg-[var(--bg-hover)]"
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

      <button type="button" onClick={onSelect} aria-current={selected ? "true" : undefined} className="min-h-10 min-w-0 flex-1 rounded-lg px-1 py-1.5 text-left">
        <div className={`text-sm leading-snug break-words ${done ? "text-[var(--text-tertiary)] line-through" : "font-medium text-[var(--text-primary)]"}`}>{task.title}</div>
        <QuadrantTaskMeta task={task} list={list} />
      </button>

      <select
        name={`quadrantPriority-${task.id}`}
        aria-label={`调整「${task.title}」的象限`}
        title="切换象限"
        value={task.priority}
        onChange={(e) => onMovePriority(Number(e.target.value) as Priority)}
        className="tg-input mt-0.5 min-h-10 shrink-0 rounded-lg px-1.5 py-1 text-xs transition-opacity md:mt-1 md:min-h-9 md:opacity-65 md:group-hover:opacity-100 md:group-focus-within:opacity-100"
      >
        {COMPACT_QUADRANT_OPTIONS.map((opt) => (
          <option key={opt.value} value={opt.value}>{opt.label}</option>
        ))}
      </select>
    </div>
  );
}

function QuadrantQuickAddForm({
  quadrant,
  onQuickAdd,
}: {
  quadrant: QuadrantMeta;
  onQuickAdd: (priority: Priority, rawText: string) => Promise<boolean>;
}) {
  const [draft, setDraft] = useState("");
  const [submitting, setSubmitting] = useState(false);

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    const trimmed = draft.trim();
    if (!trimmed || submitting) return;
    setSubmitting(true);
    try {
      if (await onQuickAdd(quadrant.priority, trimmed)) setDraft("");
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <form
      onSubmit={handleSubmit}
      className="flex items-center gap-1.5 border-t border-[var(--border-subtle)] bg-[var(--bg-canvas)]/60 px-3 py-1.5 transition-[background-color,box-shadow] focus-within:bg-[var(--bg-surface)] focus-within:ring-2 focus-within:ring-inset focus-within:ring-[var(--accent-focus)]"
    >
      <PlusIcon className="h-4 w-4 shrink-0 text-[var(--text-tertiary)]" />
      <input
        type="text"
        name={`quadrantQuickAdd-${quadrant.priority}`}
        autoComplete="off"
        aria-label={`添加任务到${quadrant.title}`}
        value={draft}
        onChange={(e) => setDraft(e.target.value)}
        onKeyDown={preventIMEFormSubmit}
        placeholder={`添加到${quadrant.title}…`}
        className="min-h-10 min-w-0 flex-1 bg-transparent text-xs text-[var(--text-primary)] placeholder:text-[var(--text-tertiary)] focus:outline-none md:min-h-9"
      />
      {draft.trim().length > 0 && (
        <button type="submit" disabled={submitting} className="tg-btn-primary tg-chip-enter min-h-10 shrink-0 rounded-lg px-3 text-xs font-medium disabled:opacity-50 md:min-h-8 md:px-2.5">
          {submitting ? "…" : "添加"}
        </button>
      )}
    </form>
  );
}

export function QuadrantCard(props: QuadrantCardProps) {
  const { quadrant, items } = props;
  return (
    <div
      onDragOver={(e) => {
        e.preventDefault();
        props.onDragOver();
      }}
      onDragLeave={(e) => {
        if (!e.currentTarget.contains(e.relatedTarget as Node | null)) props.onDragLeave();
      }}
      onDrop={(e) => {
        e.preventDefault();
        props.onDragLeave();
        const taskId = e.dataTransfer.getData("text/plain");
        if (taskId) void props.onDrop(taskId, quadrant.priority);
      }}
      className={`flex min-h-[248px] flex-col overflow-hidden rounded-2xl border bg-[var(--bg-surface)] shadow-[var(--shadow-card)] transition-[border-color,background-color,box-shadow] duration-[var(--duration-fast)] ${
        props.isDragOver ? `bg-[var(--accent-soft)]/25 ring-2 ${quadrant.ring}` : "border-[var(--border-default)]"
      } ${props.isDraggingAny ? "select-none" : ""}`}
    >
      <div className="flex items-center justify-between gap-2 border-b border-[var(--border-subtle)] px-3.5 py-2.5">
        <div className="flex min-w-0 items-center gap-2.5">
          <span className={`flex h-6 w-6 shrink-0 items-center justify-center rounded-md text-xs font-semibold ${quadrant.badgeTone}`}>
            {quadrant.badge}
          </span>
          <div className="min-w-0">
            <h2 className={`truncate text-sm font-semibold text-balance ${quadrant.titleTone}`}>{quadrant.title}</h2>
            <p className="truncate text-[11px] text-[var(--text-tertiary)]">{quadrant.subtitle}</p>
          </div>
        </div>
        <span className="shrink-0 rounded-md bg-[var(--bg-surface-muted)] px-2 py-0.5 text-xs font-medium tabular-nums text-[var(--text-secondary)]">
          {items.length}
        </span>
      </div>

      <div className="flex-1 divide-y divide-[var(--border-subtle)] overflow-y-auto px-2 py-1.5">
        {items.length === 0 ? (
          <div className="py-10 text-center text-xs text-[var(--text-tertiary)]">
            <span className="hidden md:inline">拖入任务或在下方快速新建</span>
            <span className="md:hidden">在下方快速新建或从其他象限切换移入</span>
          </div>
        ) : (
          items.map((task) => (
            <QuadrantTaskRow
              key={task.id}
              task={task}
              list={task.listId ? props.listMap.get(task.listId) : undefined}
              selected={task.id === props.selectedTaskId}
              optimisticDone={Boolean(props.completingIds?.has(task.id))}
              dragging={task.id === props.draggingId}
              onDragStart={() => props.onDragStartTask(task.id)}
              onDragEnd={props.onDragEndTask}
              onToggleComplete={() => void props.onToggleComplete(task.id)}
              onSelect={() => props.onSelectTask(task.id)}
              onMovePriority={(p) => void props.onMovePriority(task.id, p)}
            />
          ))
        )}
      </div>

      <QuadrantQuickAddForm quadrant={quadrant} onQuickAdd={props.onQuickAdd} />
    </div>
  );
}
