import { useState, type FormEvent } from "react";
import type { Subtask } from "../../generated/mygo";
import { CloseIcon, PencilIcon } from "../../components/Icons";
import { isIMEComposing } from "../../lib/format";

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
    <div className="group flex items-start gap-1 rounded-lg px-1 py-0.5 hover:bg-slate-100/70 dark:hover:bg-slate-900">
      <button type="button" role="checkbox" aria-checked={sub.done} aria-label={sub.done ? `取消完成子任务「${sub.title}」` : `完成子任务「${sub.title}」`} onClick={onToggle} className="flex h-9 w-9 shrink-0 items-center justify-center rounded-md transition-colors hover:bg-slate-200/70 dark:hover:bg-slate-800">
        <span className={`flex h-4 w-4 items-center justify-center rounded border text-[10px] transition-colors ${sub.done ? "border-emerald-600 bg-emerald-600 text-white" : "border-slate-400 bg-white dark:border-slate-500 dark:bg-slate-950"}`}>
          {sub.done && "✓"}
        </span>
      </button>
      {editing ? (
        <input
          type="text" name="editSubtaskTitle" autoComplete="off" aria-label="编辑子任务标题" value={editTitle} autoFocus
          onChange={(e) => onEditTitleChange(e.target.value)} onBlur={onCommitEdit}
          onKeyDown={(e) => {
            if (isIMEComposing(e)) return;
            if (e.key === "Enter") { e.preventDefault(); e.currentTarget.blur(); }
            else if (e.key === "Escape") { e.stopPropagation(); onCancelEdit(); }
          }}
          className="my-1 min-w-0 flex-1 rounded-md border border-indigo-400 bg-white px-2 py-1 text-sm text-slate-900 focus-visible:ring-2 focus-visible:ring-indigo-500 dark:border-indigo-600 dark:bg-slate-950 dark:text-slate-100"
        />
      ) : (
        <button type="button" onClick={onStartEdit} aria-label={`编辑子任务：${sub.title}`} className={`min-h-9 min-w-0 flex-1 rounded-md px-1 py-1.5 text-left text-sm break-words transition-colors hover:bg-slate-200/50 dark:hover:bg-slate-800/70 ${sub.done ? "text-slate-600 line-through dark:text-slate-400" : "text-slate-800 dark:text-slate-200"}`}>
          {sub.title}
        </button>
      )}
      <div className="flex shrink-0 items-center md:opacity-0 md:transition-opacity md:group-hover:opacity-100 md:group-focus-within:opacity-100">
        {!editing && (
          <button type="button" onClick={onStartEdit} aria-label={`重命名子任务 ${sub.title}`} title="编辑子任务" className="flex h-9 w-9 items-center justify-center rounded-md text-slate-600 transition-colors hover:bg-slate-200 hover:text-slate-900 dark:text-slate-400 dark:hover:bg-slate-800 dark:hover:text-slate-100">
            <PencilIcon className="h-3.5 w-3.5" />
          </button>
        )}
        <button type="button" onClick={onDelete} aria-label={`删除子任务 ${sub.title}`} title="删除子任务" className="flex h-9 w-9 items-center justify-center rounded-md text-slate-600 transition-colors hover:bg-rose-100 hover:text-rose-700 dark:text-slate-400 dark:hover:bg-rose-950/60 dark:hover:text-rose-300">
          <CloseIcon className="h-3.5 w-3.5" />
        </button>
      </div>
    </div>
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
      <div className="text-xs font-medium text-slate-600 dark:text-slate-400">
        子任务（<span className="tabular-nums">{doneCount}/{subtasks.length}</span>）
      </div>

      <div className="space-y-1">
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

      <form onSubmit={handleAdd} className="flex items-center gap-1.5">
        <input type="text" name="newSubtask" autoComplete="off" aria-label="添加子任务" value={newSubtask} onChange={(e) => setNewSubtask(e.target.value)} placeholder="添加子任务…" className="min-h-10 min-w-0 flex-1 rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 text-sm text-slate-900 placeholder:text-slate-500 focus-visible:ring-2 focus-visible:ring-indigo-500 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-100 dark:placeholder:text-slate-400" />
        <button type="submit" disabled={submitting || !newSubtask.trim()} className="min-h-10 shrink-0 rounded-lg border border-slate-200 bg-white px-3 text-xs font-medium text-slate-700 transition-colors hover:bg-slate-100 active:bg-slate-200 disabled:opacity-50 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-200 dark:hover:bg-slate-800">
          添加
        </button>
      </form>
    </div>
  );
}
