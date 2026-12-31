import { useMemo, type KeyboardEvent, type RefObject } from "react";
import type { Priority, TaskView } from "../../generated/mygo";
import { SearchIcon } from "../../components/Icons";
import { isIMEComposing } from "../../lib/keyboard";
import { truncateLabel } from "./aiDisplay";

export interface BreakdownChoice {
  id: string;
  title: string;
  priority?: Priority;
  subtaskCount?: number;
}

const PRIORITY_DOT: Record<Priority, string> = {
  3: "bg-rose-500",
  2: "bg-amber-500",
  1: "bg-sky-500",
  0: "bg-[var(--text-tertiary)]",
};

export function resolveBreakdownChoices(
  tasks: TaskView[],
  fallbackTask?: { id: string; title: string } | null
): BreakdownChoice[] {
  const openTasks = tasks.filter((t) => t.status === "todo");
  const out: BreakdownChoice[] = openTasks.map((t) => ({
    id: t.id,
    title: t.title,
    priority: t.priority,
    subtaskCount: t.subtaskCount,
  }));
  if (!fallbackTask) return out;
  const matched = tasks.find((t) => t.id === fallbackTask.id);
  const eligible = !matched || matched.status === "todo";
  if (eligible && !out.some((item) => item.id === fallbackTask.id)) {
    return [fallbackTask, ...out];
  }
  return out;
}

export function EmptyBreakdownCard({ onGoCapture }: { onGoCapture?: () => void }) {
  return (
    <div className="space-y-2.5 rounded-2xl border border-[var(--border-default)] bg-[var(--bg-surface)] p-4 text-center text-xs">
      <p className="font-medium text-[var(--text-primary)]">暂无可拆解的未完成任务</p>
      <p className="text-[var(--text-secondary)]">
        先通过「整理录入」或任务列表创建待办，即可在这里拆解子步骤并获取番茄专注建议。
      </p>
      {onGoCapture && (
        <button type="button" onClick={onGoCapture} className="tg-btn-secondary min-h-10 rounded-xl px-3.5 text-xs font-medium">
          前往整理录入
        </button>
      )}
    </div>
  );
}

function LockedBreakdownCard({
  task,
  canSwitch,
  busy,
  onStartPicking,
}: {
  task: BreakdownChoice;
  canSwitch: boolean;
  busy: boolean;
  onStartPicking: () => void;
}) {
  return (
    <div className="flex items-center justify-between gap-2 rounded-xl border border-[var(--accent-border)] bg-[var(--accent-soft)]/50 px-3 py-2.5">
      <div className="min-w-0 flex-1 space-y-0.5">
        <div className="flex items-center gap-2 text-[11px] font-medium text-[var(--accent-text)]">
          <span>当前拆解目标</span>
          {Boolean(task.subtaskCount && task.subtaskCount > 0) && (
            <span className="rounded bg-[var(--bg-surface)] px-1.5 py-0.5 text-[10px] tabular-nums text-[var(--text-secondary)]">
              已有 {task.subtaskCount} 条子任务
            </span>
          )}
        </div>
        <div className="truncate text-xs font-semibold text-[var(--text-primary)]" title={task.title}>
          {task.title}
        </div>
      </div>
      {canSwitch && (
        <button
          type="button"
          disabled={busy}
          onClick={onStartPicking}
          className="tg-btn-secondary min-h-9 shrink-0 rounded-lg px-2.5 text-xs font-medium disabled:opacity-50"
        >
          更换任务
        </button>
      )}
    </div>
  );
}

function BreakdownChoiceList({
  items,
  selectedId,
  busy,
  onSelect,
}: {
  items: BreakdownChoice[];
  selectedId?: string;
  busy: boolean;
  onSelect: (id: string) => void;
}) {
  if (items.length === 0) {
    return <p className="px-1 py-2 text-center text-xs text-[var(--text-tertiary)]">没有匹配的未完成任务</p>;
  }
  return (
    <div role="listbox" aria-label="可选拆解任务" className="max-h-40 space-y-1 overflow-y-auto">
      {items.map((item) => {
        const active = selectedId === item.id;
        const dotCls = PRIORITY_DOT[item.priority ?? 0] ?? PRIORITY_DOT[0];
        return (
          <button
            key={item.id}
            type="button"
            role="option"
            aria-selected={active}
            disabled={busy}
            onClick={() => onSelect(item.id)}
            className={`flex min-h-9 w-full items-center justify-between gap-2 rounded-lg px-2.5 py-1.5 text-left text-xs transition-colors ${
              active
                ? "bg-[var(--accent-soft)] font-medium text-[var(--accent-text)]"
                : "text-[var(--text-primary)] hover:bg-[var(--bg-hover)]"
            }`}
          >
            <span className="flex min-w-0 items-center gap-2">
              <span aria-hidden="true" className={`h-2 w-2 shrink-0 rounded-full ${dotCls}`} />
              <span className="truncate">{truncateLabel(item.title, 44)}</span>
            </span>
            {Boolean(item.subtaskCount && item.subtaskCount > 0) && (
              <span className="shrink-0 rounded bg-[var(--bg-surface-muted)] px-1.5 py-0.5 text-[10px] tabular-nums text-[var(--text-tertiary)]">
                已有 {item.subtaskCount} 条子任务
              </span>
            )}
          </button>
        );
      })}
    </div>
  );
}

function BreakdownSearchRow({
  query,
  busy,
  canCancel,
  searchRef,
  onQueryChange,
  onCancel,
}: {
  query: string;
  busy: boolean;
  canCancel: boolean;
  searchRef?: RefObject<HTMLInputElement | null>;
  onQueryChange: (v: string) => void;
  onCancel: () => void;
}) {
  const handleKeyDown = (e: KeyboardEvent<HTMLInputElement>) => {
    if (e.key === "Enter") {
      e.preventDefault();
      return;
    }
    if (e.key === "Escape" && canCancel && !isIMEComposing(e)) {
      e.preventDefault();
      e.stopPropagation();
      onCancel();
    }
  };
  return (
    <div className="flex items-center gap-1.5">
      <div className="relative min-w-0 flex-1">
        <SearchIcon className="pointer-events-none absolute top-1/2 left-2.5 h-3.5 w-3.5 -translate-y-1/2 text-[var(--text-tertiary)]" />
        <input
          ref={searchRef}
          type="search"
          aria-label="搜索要拆解的任务"
          value={query}
          disabled={busy}
          onChange={(e) => onQueryChange(e.target.value)}
          onKeyDown={handleKeyDown}
          placeholder="搜索未完成任务标题…"
          className="tg-input min-h-9 w-full rounded-lg py-1.5 pr-3 pl-8 text-xs"
        />
      </div>
      {canCancel && (
        <button
          type="button"
          disabled={busy}
          onClick={onCancel}
          className="tg-btn-secondary min-h-9 shrink-0 rounded-lg px-2.5 text-xs font-medium disabled:opacity-50"
        >
          取消
        </button>
      )}
    </div>
  );
}

export function BreakdownTaskPicker({
  choices,
  selectedTask,
  picking,
  query,
  busy,
  searchRef,
  onQueryChange,
  onStartPicking,
  onCancelPicking,
  onSelectTask,
}: {
  choices: BreakdownChoice[];
  selectedTask: BreakdownChoice | null;
  picking: boolean;
  query: string;
  busy: boolean;
  searchRef?: RefObject<HTMLInputElement | null>;
  onQueryChange: (v: string) => void;
  onStartPicking: () => void;
  onCancelPicking: () => void;
  onSelectTask: (id: string) => void;
}) {
  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!q) return choices.slice(0, 8);
    return choices.filter((item) => item.title.toLowerCase().includes(q)).slice(0, 8);
  }, [choices, query]);

  if (selectedTask && !picking) {
    return (
      <LockedBreakdownCard
        task={selectedTask}
        canSwitch={choices.length > 1}
        busy={busy}
        onStartPicking={onStartPicking}
      />
    );
  }

  return (
    <div className="space-y-2 rounded-xl border border-[var(--border-default)] bg-[var(--bg-surface)] p-2.5">
      <div className="px-0.5 text-[11px] font-medium text-[var(--text-secondary)]">选择要拆解的任务</div>
      <BreakdownSearchRow
        query={query}
        busy={busy}
        canCancel={Boolean(selectedTask)}
        searchRef={searchRef}
        onQueryChange={onQueryChange}
        onCancel={onCancelPicking}
      />
      <BreakdownChoiceList items={filtered} selectedId={selectedTask?.id} busy={busy} onSelect={onSelectTask} />
    </div>
  );
}
