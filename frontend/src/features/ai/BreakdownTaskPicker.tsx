import type { RefObject } from "react";
import type { Priority, TaskView } from "../../generated/mygo";
import { SearchableTaskPicker, type SearchableTaskOption } from "../../components/SearchableTaskPicker";

export interface BreakdownChoice extends SearchableTaskOption {
  id: string;
  title: string;
  priority?: Priority;
  subtaskCount?: number;
}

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
      <SearchableTaskPicker
        options={choices}
        selectedId={selectedTask?.id}
        query={query}
        disabled={busy}
        canCancel={Boolean(selectedTask)}
        maxVisible={8}
        searchPlaceholder="搜索未完成任务标题…"
        searchAriaLabel="搜索要拆解的任务"
        listboxAriaLabel="可选拆解任务"
        searchRef={searchRef}
        onQueryChange={onQueryChange}
        onSelect={onSelectTask}
        onCancel={onCancelPicking}
      />
    </div>
  );
}
