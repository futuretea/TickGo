import { useState, type FormEvent } from "react";
import type { Subtask } from "../../generated/mygo";
import { CloseIcon, PencilIcon } from "../../components/Icons";
import { isIMEComposing } from "../../lib/keyboard";

interface SubtaskSectionProps {
  taskId: string;
  subtasks: Subtask[];
  doneCount: number;
  onCreateSubtask: (taskId: string, title: string) => Promise<boolean>;
  onToggleSubtask: (taskId: string, subtaskId: string) => Promise<void>;
  onUpdateSubtaskTitle: (taskId: string, subtaskId: string, title: string) => Promise<boolean>;
  onRequestDeleteSubtask: (taskId: string, subtaskId: string, title: string) => void;
}

function SubtaskRow({ sub, editing, editTitle, onEditTitleChange, onStartEdit, onCancelEdit, onCommitEdit, onToggle, onDelete }: {
  sub: Subtask; editing: boolean; editTitle: string; onEditTitleChange: (v: string) => void;
  onStartEdit: () => void; onCancelEdit: () => void; onCommitEdit: () => void; onToggle: () => void; onDelete: () => void;
}) {
  return (
    <div className="group flex items-start gap-1 rounded-lg px-1 py-0.5 hover:bg-[var(--bg-hover)]">
      <button
        type="button"
        role="checkbox"
        aria-checked={sub.done}
        aria-label={sub.done ? `取消完成子任务「${sub.title}」` : `完成子任务「${sub.title}」`}
        onClick={onToggle}
        className="flex h-9 w-9 shrink-0 items-center justify-center rounded-md transition-colors hover:bg-[var(--bg-hover)]"
      >
        <span
          className={`flex h-4 w-4 items-center justify-center rounded border text-[10px] transition-colors ${
            sub.done
              ? "border-[var(--status-success)] bg-[var(--status-success)] text-white"
              : "border-[var(--border-strong)] bg-[var(--bg-surface)]"
          }`}
        >
          {sub.done && "✓"}
        </span>
      </button>
      {editing ? (
        <input
          type="text"
          name="editSubtaskTitle"
          autoComplete="off"
          aria-label="编辑子任务标题"
          value={editTitle}
          autoFocus
          onChange={(e) => onEditTitleChange(e.target.value)}
          onBlur={onCommitEdit}
          onKeyDown={(e) => {
            if (isIMEComposing(e)) return;
            if (e.key === "Enter") {
              e.preventDefault();
              e.currentTarget.blur();
            } else if (e.key === "Escape") {
              e.stopPropagation();
              onCancelEdit();
            }
          }}
          className="tg-input my-1 min-w-0 flex-1 rounded-lg px-2 py-1 text-sm"
        />
      ) : (
        <button
          type="button"
          onClick={onStartEdit}
          aria-label={`编辑子任务：${sub.title}`}
          className={`min-h-9 min-w-0 flex-1 rounded-md px-1 py-1.5 text-left text-sm break-words transition-colors hover:bg-[var(--bg-hover)] ${
            sub.done ? "text-[var(--text-tertiary)] line-through" : "text-[var(--text-primary)]"
          }`}
        >
          {sub.title}
        </button>
      )}
      <div className="flex shrink-0 items-center md:opacity-0 md:transition-opacity md:group-hover:opacity-100 md:group-focus-within:opacity-100">
        {!editing && (
          <button type="button" onClick={onStartEdit} aria-label={`重命名子任务 ${sub.title}`} title="编辑子任务" className="tg-btn-ghost flex h-9 w-9 items-center justify-center rounded-md">
            <PencilIcon className="h-3.5 w-3.5" />
          </button>
        )}
        <button type="button" onClick={onDelete} aria-label={`删除子任务 ${sub.title}`} title="删除子任务" className="flex h-9 w-9 items-center justify-center rounded-md text-[var(--text-secondary)] transition-colors hover:bg-[var(--status-danger-soft)] hover:text-[var(--status-danger-text)]">
          <CloseIcon className="h-3.5 w-3.5" />
        </button>
      </div>
    </div>
  );
}

function SubtaskProgressHeader({ doneCount, total }: { doneCount: number; total: number }) {
  const ratio = total > 0 ? Math.round((doneCount / total) * 100) : 0;
  return (
    <div className="flex items-center justify-between gap-3">
      <div className="text-[11px] font-medium text-[var(--text-secondary)]">
        子任务（<span className="tabular-nums">{doneCount}/{total}</span>）
      </div>
      {total > 0 && (
        <div className="h-1.5 w-20 overflow-hidden rounded-full bg-[var(--bg-surface-muted)]" aria-hidden="true">
          <div className="h-full rounded-full bg-[var(--status-success)] transition-[width] duration-200" style={{ width: `${ratio}%` }} />
        </div>
      )}
    </div>
  );
}

function SubtaskAddForm({
  value,
  submitting,
  onChange,
  onSubmit,
}: {
  value: string;
  submitting: boolean;
  onChange: (v: string) => void;
  onSubmit: (e: FormEvent) => void;
}) {
  return (
    <form onSubmit={onSubmit} className="flex items-center gap-1.5">
      <input
        type="text"
        name="newSubtask"
        autoComplete="off"
        aria-label="添加子任务"
        value={value}
        onChange={(e) => onChange(e.target.value)}
        placeholder="添加子任务…"
        className="tg-input min-h-10 min-w-0 flex-1 rounded-lg px-2.5 py-1.5 text-sm"
      />
      <button type="submit" disabled={submitting || !value.trim()} className="tg-btn-secondary min-h-10 shrink-0 rounded-lg px-3 text-xs font-medium disabled:opacity-50">
        添加
      </button>
    </form>
  );
}

export function SubtaskSection({
  taskId,
  subtasks,
  doneCount,
  onCreateSubtask,
  onToggleSubtask,
  onUpdateSubtaskTitle,
  onRequestDeleteSubtask,
}: SubtaskSectionProps) {
  const [newSubtask, setNewSubtask] = useState("");
  const [editingId, setEditingId] = useState<string | null>(null);
  const [editTitle, setEditTitle] = useState("");
  const [submitting, setSubmitting] = useState(false);

  const handleAdd = async (e: FormEvent) => {
    e.preventDefault();
    const trimmed = newSubtask.trim();
    if (!trimmed || submitting) return;
    setSubmitting(true);
    try {
      if (await onCreateSubtask(taskId, trimmed)) setNewSubtask("");
    } finally {
      setSubmitting(false);
    }
  };

  const commitSubtaskEdit = async (sub: Subtask) => {
    const trimmed = editTitle.trim();
    if (!trimmed || trimmed === sub.title) {
      setEditingId(null);
      return;
    }
    if (submitting) return;
    setSubmitting(true);
    try {
      if (await onUpdateSubtaskTitle(taskId, sub.id, trimmed)) setEditingId(null);
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <div className="space-y-2">
      <SubtaskProgressHeader doneCount={doneCount} total={subtasks.length} />

      {subtasks.length > 0 && (
        <div className="space-y-0.5">
          {subtasks.map((sub) => (
            <SubtaskRow
              key={sub.id}
              sub={sub}
              editing={editingId === sub.id}
              editTitle={editTitle}
              onEditTitleChange={setEditTitle}
              onStartEdit={() => {
                setEditingId(sub.id);
                setEditTitle(sub.title);
              }}
              onCancelEdit={() => setEditingId(null)}
              onCommitEdit={() => void commitSubtaskEdit(sub)}
              onToggle={() => void onToggleSubtask(taskId, sub.id)}
              onDelete={() => onRequestDeleteSubtask(taskId, sub.id, sub.title)}
            />
          ))}
        </div>
      )}

      <SubtaskAddForm value={newSubtask} submitting={submitting} onChange={setNewSubtask} onSubmit={handleAdd} />
    </div>
  );
}
