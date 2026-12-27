import { useState, type FormEvent } from "react";
import type { List, Priority, TaskView } from "../../generated/mygo";
import { PlusIcon } from "../../components/Icons";
import { formatDueBadge } from "../../lib/format";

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
  headerBg: string;
  headerText: string;
  subText: string;
  border: string;
  ring: string;
}

interface QuadrantCardProps {
  quadrant: QuadrantMeta;
  items: TaskView[];
  listMap: Map<string, List>;
  selectedTaskId: string | null;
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

function QuadrantTaskRow({
  task,
  list,
  selected,
  onDragStart,
  onDragEnd,
  onToggleComplete,
  onSelect,
  onMovePriority,
}: {
  task: TaskView;
  list?: List;
  selected: boolean;
  onDragStart: () => void;
  onDragEnd: () => void;
  onToggleComplete: () => void;
  onSelect: () => void;
  onMovePriority: (p: Priority) => void;
}) {
  const due = formatDueBadge(task.dueAtMs, false);
  const hasMeta = Boolean(due || list || task.subtaskCount > 0);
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
      className={`group flex items-start gap-1.5 rounded-xl border px-1.5 py-1 transition-colors ${
        selected
          ? "border-indigo-400 bg-indigo-50/70 dark:border-indigo-600 dark:bg-indigo-950/40"
          : "border-slate-200/80 bg-white hover:border-slate-300 dark:border-slate-800 dark:bg-slate-950 dark:hover:border-slate-700"
      }`}
    >
      <button type="button" onClick={onToggleComplete} aria-label={`完成任务「${task.title}」`} className="flex h-10 w-10 shrink-0 items-center justify-center rounded-lg transition-colors hover:bg-slate-100 active:bg-slate-200 dark:hover:bg-slate-800">
        <span className="flex h-5 w-5 items-center justify-center rounded-full border-2 border-slate-400 transition-colors hover:border-emerald-600 dark:border-slate-500" />
      </button>

      <button type="button" onClick={onSelect} className="min-h-10 min-w-0 flex-1 rounded-lg px-1 py-1.5 text-left">
        <div className="text-sm leading-snug font-medium text-slate-900 break-words dark:text-slate-100">{task.title}</div>
        {hasMeta && (
          <div className="mt-1 flex flex-wrap items-center gap-x-2 gap-y-0.5 text-[11px]">
            {due && <span className={due.overdue ? "font-medium text-rose-700 dark:text-rose-400" : "text-slate-600 dark:text-slate-400"}>{due.text}</span>}
            {list && (
              <span className="inline-flex max-w-[110px] items-center gap-1 text-slate-600 dark:text-slate-400">
                <span aria-hidden="true" className="h-2 w-2 shrink-0 rounded-full" style={{ backgroundColor: list.color || "#6366f1" }} />
                <span className="truncate">{list.name}</span>
              </span>
            )}
            {task.subtaskCount > 0 && <span className="tabular-nums text-slate-600 dark:text-slate-400">{task.subtaskDoneCount}/{task.subtaskCount}</span>}
          </div>
        )}
      </button>

      <select
        aria-label={`调整「${task.title}」的象限`}
        title="切换象限"
        value={task.priority}
        onChange={(e) => onMovePriority(Number(e.target.value) as Priority)}
        className="mt-1 min-h-9 shrink-0 rounded-lg border border-slate-200 bg-white px-1.5 py-1 text-xs text-slate-700 transition-opacity focus-visible:ring-2 focus-visible:ring-indigo-500 md:opacity-0 md:group-hover:opacity-100 md:group-focus-within:opacity-100 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-200"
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
    <form onSubmit={handleSubmit} className="flex items-center gap-1.5 border-t border-slate-100 px-3 py-2 focus-within:bg-slate-50 focus-within:ring-2 focus-within:ring-inset focus-within:ring-indigo-500/40 dark:border-slate-800 dark:focus-within:bg-slate-950">
      <PlusIcon className="h-4 w-4 shrink-0 text-slate-600 dark:text-slate-400" />
      <input
        type="text"
        name={`quadrantQuickAdd-${quadrant.priority}`}
        autoComplete="off"
        aria-label={`添加任务到${quadrant.title}`}
        value={draft}
        onChange={(e) => setDraft(e.target.value)}
        placeholder={`添加到${quadrant.title}…`}
        className="min-h-9 min-w-0 flex-1 bg-transparent text-xs text-slate-900 placeholder:text-slate-500 focus:outline-none dark:text-slate-100 dark:placeholder:text-slate-400"
      />
      {draft.trim().length > 0 && (
        <button type="submit" disabled={submitting} className="min-h-8 shrink-0 rounded-md bg-indigo-600 px-2.5 text-xs font-medium text-white transition-colors hover:bg-indigo-700 disabled:opacity-50">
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
      className={`flex min-h-[240px] flex-col overflow-hidden rounded-2xl border bg-white transition-shadow dark:bg-slate-900 ${quadrant.border} ${props.isDragOver ? `ring-2 ${quadrant.ring}` : ""} ${props.isDraggingAny ? "select-none" : ""}`}
    >
      <div className={`flex items-center justify-between gap-2 px-3.5 py-2.5 ${quadrant.headerBg}`}>
        <div className="flex min-w-0 items-center gap-2">
          <span className={`flex h-6 w-6 shrink-0 items-center justify-center rounded-md bg-white/90 text-xs font-bold dark:bg-slate-950/80 ${quadrant.headerText}`}>{quadrant.badge}</span>
          <div className="min-w-0">
            <h2 className={`truncate text-sm font-semibold text-balance ${quadrant.headerText}`}>{quadrant.title}</h2>
            <p className={`truncate text-[11px] ${quadrant.subText}`}>{quadrant.subtitle}</p>
          </div>
        </div>
        <span className={`shrink-0 text-xs font-semibold tabular-nums ${quadrant.headerText}`}>{items.length}</span>
      </div>

      <div className="flex-1 space-y-1.5 overflow-y-auto p-2.5">
        {items.length === 0 ? (
          <div className="py-8 text-center text-xs text-slate-600 dark:text-slate-400">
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
