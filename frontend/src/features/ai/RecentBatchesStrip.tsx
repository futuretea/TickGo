import type { ActionBatchSummary, List, TaskView, UndoConflictError } from "../../generated/mygo";
import { ChevronRightIcon } from "../../components/Icons";
import { formatSyncTimestamp } from "../../lib/date";
import { formatUndoConflictItem } from "./aiDisplay";

function UndoConflictBanner({
  conflict,
  tasks,
  lists,
  busy,
  onForceUndo,
  onDismiss,
}: {
  conflict: UndoConflictError;
  tasks: TaskView[];
  lists: List[];
  busy: boolean;
  onForceUndo: (batchId: string) => void;
  onDismiss: () => void;
}) {
  return (
    <div
      role="alert"
      aria-live="assertive"
      className="tg-panel-enter space-y-2.5 rounded-xl border border-[var(--status-danger-border)] bg-[var(--status-danger-soft)] p-3 text-xs text-[var(--status-danger-text)]"
    >
      <div className="font-semibold">检测到批后人工修改冲突，未执行撤销（强制撤销将覆盖下方修改）</div>
      <ul className="space-y-1 pl-4 list-disc">
        {conflict.conflicts.map((item, idx) => {
          const formatted = formatUndoConflictItem(item, tasks, lists);
          return (
            <li key={`${item.entityId}-${idx}`} className="break-words">
              <span title={formatted.rawId} className="font-medium">
                {formatted.label}
              </span>
              ：{formatted.reason}
            </li>
          );
        })}
      </ul>
      <div className="flex flex-wrap items-center justify-end gap-2">
        <button
          type="button"
          disabled={busy}
          onClick={onDismiss}
          className="tg-btn-secondary min-h-10 rounded-lg px-3 text-xs font-medium disabled:opacity-50"
        >
          取消
        </button>
        <button
          type="button"
          disabled={busy}
          onClick={() => onForceUndo(conflict.batchId)}
          className="min-h-10 rounded-lg bg-[var(--status-danger)] px-3 text-xs font-semibold text-white transition-colors hover:bg-[var(--status-danger-hover)] disabled:opacity-50"
        >
          强制覆盖撤销
        </button>
      </div>
    </div>
  );
}

function BatchHistoryRow({
  batch,
  busy,
  onUndo,
}: {
  batch: ActionBatchSummary;
  busy: boolean;
  onUndo: (batchId: string, force: boolean) => void;
}) {
  const undone = Boolean(batch.undoneAtMs);
  return (
    <li
      className={`flex flex-wrap items-center justify-between gap-2 rounded-xl border bg-[var(--bg-surface)] px-3 py-2 text-xs ${
        undone ? "border-dashed border-[var(--border-default)]" : "border-[var(--border-subtle)]"
      }`}
    >
      <div className="min-w-0 flex-1">
        <div
          title={batch.summary}
          className={`truncate font-medium ${undone ? "text-[var(--text-secondary)]" : "text-[var(--text-primary)]"}`}
        >
          {batch.summary}
        </div>
        <div className="text-[11px] text-[var(--text-tertiary)] tabular-nums">
          {batch.opCount} 项变更 · {formatSyncTimestamp(batch.createdAtMs)}
        </div>
      </div>
      {undone ? (
        <span className="shrink-0 rounded-md bg-[var(--bg-surface-muted)] px-2 py-1 text-[11px] font-medium text-[var(--text-secondary)]">
          已撤销
        </span>
      ) : (
        <button
          type="button"
          disabled={busy}
          onClick={() => onUndo(batch.id, false)}
          className="tg-btn-secondary min-h-10 shrink-0 rounded-lg px-3 text-xs font-medium disabled:opacity-50"
        >
          撤销
        </button>
      )}
    </li>
  );
}

export interface RecentBatchesStripProps {
  batches: ActionBatchSummary[];
  tasks: TaskView[];
  lists: List[];
  busy: boolean;
  undoConflict: UndoConflictError | null;
  onUndo: (batchId: string, force: boolean) => void;
  onDismissConflict: () => void;
}

export function RecentBatchesStrip({
  batches,
  tasks,
  lists,
  busy,
  undoConflict,
  onUndo,
  onDismissConflict,
}: RecentBatchesStripProps) {
  if (batches.length === 0 && !undoConflict) return null;

  const primary = batches[0];
  const rest = batches.slice(1);

  return (
    <section
      aria-label="最近 AI 变更记录"
      className="space-y-2.5 rounded-2xl border border-[var(--border-default)] bg-[var(--bg-surface-muted)]/50 p-3"
    >
      <h3 className="text-xs font-semibold text-[var(--text-secondary)]">最近 AI 变更（支持撤销）</h3>

      {undoConflict && (
        <UndoConflictBanner
          conflict={undoConflict}
          tasks={tasks}
          lists={lists}
          busy={busy}
          onForceUndo={(id) => onUndo(id, true)}
          onDismiss={onDismissConflict}
        />
      )}

      {primary && (
        <ul className="space-y-1.5">
          <BatchHistoryRow batch={primary} busy={busy} onUndo={onUndo} />
        </ul>
      )}

      {rest.length > 0 && (
        <details className="group rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-surface-muted)]/40 text-xs">
          <summary className="flex min-h-10 cursor-pointer list-none items-center justify-between gap-2 rounded-xl px-3 py-2 font-medium text-[var(--text-secondary)] transition-colors hover:bg-[var(--bg-hover)] hover:text-[var(--text-primary)] select-none tabular-nums">
            <span>更早的 {rest.length} 条变更记录</span>
            <ChevronRightIcon className="h-4 w-4 shrink-0 text-[var(--text-tertiary)] transition-transform duration-[var(--duration-fast)] ease-[var(--ease-standard)] group-open:rotate-90" />
          </summary>
          <ul className="space-y-1.5 px-2.5 pb-2.5">
            {rest.map((batch) => (
              <BatchHistoryRow key={batch.id} batch={batch} busy={busy} onUndo={onUndo} />
            ))}
          </ul>
        </details>
      )}
    </section>
  );
}
