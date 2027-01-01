import type { TaskDetail } from "../../generated/mygo";
import { TaskCheckButton } from "../../components/TaskCheckButton";
import { priorityMeta } from "../../lib/taskMeta";

export interface LinkedFocusTaskCardProps {
  labelPrefix: string;
  fallbackTitle?: string;
  detail?: TaskDetail | null;
  onToggleComplete?: (id: string) => Promise<void>;
  onToggleSubtask?: (taskId: string, subtaskId: string) => Promise<void>;
}

function LinkedTaskStatusBadge({ status }: { status: TaskDetail["status"] }) {
  if (status === "done") {
    return (
      <span className="rounded-md bg-[var(--status-success-soft)] px-1.5 py-0.5 text-[11px] font-medium text-[var(--status-success-text)]">
        已完成
      </span>
    );
  }
  if (status === "wont_do") {
    return (
      <span className="rounded-md bg-[var(--bg-surface-muted)] px-1.5 py-0.5 text-[11px] font-medium text-[var(--text-secondary)]">
        不做了
      </span>
    );
  }
  return null;
}

function LinkedSubtaskList({
  taskId,
  subtasks,
  onToggleSubtask,
}: {
  taskId: string;
  subtasks: NonNullable<TaskDetail["subtasks"]>;
  onToggleSubtask?: (taskId: string, subtaskId: string) => Promise<void>;
}) {
  if (subtasks.length === 0) return null;
  return (
    <ul className="mt-1.5 space-y-0.5 border-t border-[var(--border-subtle)] pt-1.5">
      {subtasks.map((sub) => (
        <li key={sub.id} className="flex items-center gap-1 rounded-lg px-0.5">
          {onToggleSubtask ? (
            <TaskCheckButton
              itemId={sub.id}
              done={sub.done}
              size="sm"
              ariaLabel={sub.done ? `取消完成子任务「${sub.title}」` : `完成子任务「${sub.title}」`}
              borderClass="border-[var(--border-strong)]"
              onToggle={() => void onToggleSubtask(taskId, sub.id)}
            />
          ) : (
            <span aria-hidden="true" className="mx-2 h-2 w-2 rounded-full bg-[var(--border-strong)]" />
          )}
          <span
            className={`min-w-0 flex-1 text-xs break-words ${
              sub.done ? "text-[var(--text-tertiary)] line-through" : "text-[var(--text-primary)]"
            }`}
          >
            {sub.title}
          </span>
        </li>
      ))}
    </ul>
  );
}

function LinkedTaskMainRow({
  detail,
  subtaskCount,
  doneCount,
  onToggleComplete,
}: {
  detail: TaskDetail;
  subtaskCount: number;
  doneCount: number;
  onToggleComplete?: (id: string) => Promise<void>;
}) {
  const isDone = detail.status === "done";
  const isClosed = isDone || detail.status === "wont_do";
  const pMeta = priorityMeta(detail.priority);
  return (
    <div className="flex items-start gap-1.5">
      {onToggleComplete && (
        <TaskCheckButton
          itemId={detail.id}
          done={isDone}
          ariaLabel={isDone ? `标记「${detail.title}」为未完成` : `完成任务「${detail.title}」`}
          borderClass={pMeta.border}
          onToggle={() => void onToggleComplete(detail.id)}
        />
      )}
      <div className="min-w-0 flex-1 py-2">
        <div
          className={`text-sm leading-snug break-words ${
            isClosed ? "text-[var(--text-tertiary)] line-through" : "font-semibold text-[var(--text-primary)]"
          }`}
        >
          {detail.title}
        </div>
        {subtaskCount > 0 && (
          <div className="mt-0.5 text-[11px] tabular-nums text-[var(--text-tertiary)]">
            子任务 {doneCount}/{subtaskCount}
          </div>
        )}
      </div>
    </div>
  );
}

export function LinkedFocusTaskCard({
  labelPrefix,
  fallbackTitle,
  detail,
  onToggleComplete,
  onToggleSubtask,
}: LinkedFocusTaskCardProps) {
  const title = detail?.title || fallbackTitle;
  if (!title) return null;

  if (!detail) {
    return (
      <p className="mt-2 max-w-full truncate rounded-lg bg-[var(--accent-soft)] px-3 py-1 text-xs font-medium text-[var(--accent-text)]">
        {labelPrefix}：{title}
      </p>
    );
  }

  const subtasks = detail.subtasks ?? [];
  const doneCount = subtasks.filter((s) => s.done).length;

  return (
    <div
      aria-label="当前专注关联任务"
      className="mt-3 w-full max-w-md rounded-xl border border-[var(--border-default)] bg-[var(--bg-canvas)]/80 p-3 text-left"
    >
      <div className="flex items-center justify-between gap-2 pb-1.5">
        <span className="text-[11px] font-medium text-[var(--text-tertiary)]">{labelPrefix}</span>
        <LinkedTaskStatusBadge status={detail.status} />
      </div>
      <LinkedTaskMainRow
        detail={detail}
        subtaskCount={subtasks.length}
        doneCount={doneCount}
        onToggleComplete={onToggleComplete}
      />
      <LinkedSubtaskList taskId={detail.id} subtasks={subtasks} onToggleSubtask={onToggleSubtask} />
    </div>
  );
}
