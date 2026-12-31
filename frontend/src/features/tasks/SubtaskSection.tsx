import { useEffect, useRef, useState, type FormEvent } from "react";
import type { Subtask } from "../../generated/mygo";
import { CloseIcon, PencilIcon } from "../../components/Icons";
import { TaskCheckButton } from "../../components/TaskCheckButton";
import { isIMEComposing, preventIMEFormSubmit } from "../../lib/keyboard";

interface SubtaskSectionProps {
  taskId: string;
  subtasks: Subtask[];
  doneCount: number;
  onCreateSubtask: (taskId: string, title: string) => Promise<boolean>;
  onToggleSubtask: (taskId: string, subtaskId: string) => Promise<void>;
  onUpdateSubtaskTitle: (taskId: string, subtaskId: string, title: string) => Promise<boolean>;
  onRequestDeleteSubtask: (taskId: string, subtaskId: string, title: string) => void;
}

function SubtaskRow({ sub, editing, editTitle, titleBtnRef, onEditTitleChange, onStartEdit, onCancelEdit, onCommitEdit, onToggle, onDelete }: {
  sub: Subtask; editing: boolean; editTitle: string;
  titleBtnRef: (el: HTMLButtonElement | null) => void;
  onEditTitleChange: (v: string) => void;
  onStartEdit: () => void; onCancelEdit: () => void; onCommitEdit: () => void; onToggle: () => void; onDelete: () => void;
}) {
  return (
    <div className="group flex items-start gap-1 rounded-lg px-1 py-0.5 transition-colors duration-[var(--duration-fast)] hover:bg-[var(--bg-hover)]">
      <TaskCheckButton
        itemId={sub.id}
        done={sub.done}
        variant="square"
        roleCheckbox={true}
        ariaLabel={sub.done ? `取消完成子任务「${sub.title}」` : `完成子任务「${sub.title}」`}
        buttonClassName="flex h-10 w-10 shrink-0 items-center justify-center rounded-md hover:bg-[var(--bg-hover)] lg:h-9 lg:w-9"
        onToggle={onToggle}
      />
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
              e.preventDefault();
              e.stopPropagation();
              onCancelEdit();
            }
          }}
          className="tg-input min-h-10 min-w-0 flex-1 rounded-lg px-2 py-1 text-sm lg:min-h-9"
        />
      ) : (
        <button
          ref={titleBtnRef}
          type="button"
          onClick={onStartEdit}
          aria-label={`编辑子任务：${sub.title}`}
          className={`min-h-10 min-w-0 flex-1 rounded-md px-1 py-1.5 text-left text-sm break-words transition-colors hover:bg-[var(--bg-hover)] lg:min-h-9 ${
            sub.done ? "text-[var(--text-tertiary)] line-through" : "text-[var(--text-primary)]"
          }`}
        >
          {sub.title}
        </button>
      )}
      <div className="flex shrink-0 items-center md:opacity-45 md:transition-opacity md:group-hover:opacity-100 md:group-focus-within:opacity-100">
        {!editing && (
          <button type="button" onClick={onStartEdit} aria-label={`重命名子任务 ${sub.title}`} title="编辑子任务" className="tg-btn-ghost flex h-10 w-10 items-center justify-center rounded-md lg:h-9 lg:w-9">
            <PencilIcon className="h-3.5 w-3.5" />
          </button>
        )}
        <button type="button" onClick={onDelete} aria-label={`删除子任务 ${sub.title}`} title="删除子任务" className="flex h-10 w-10 items-center justify-center rounded-md text-[var(--text-secondary)] transition-colors hover:bg-[var(--status-danger-soft)] hover:text-[var(--status-danger-text)] lg:h-9 lg:w-9">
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
        子任务 (<span className="tabular-nums">{doneCount}/{total}</span>)
      </div>
      {total > 0 && (
        <div className="h-1.5 w-20 overflow-hidden rounded-full bg-[var(--bg-surface-muted)]" aria-hidden="true">
          <div
            className="h-full w-full origin-left rounded-full bg-[var(--status-success)] transition-transform duration-300 ease-[var(--ease-decelerate)]"
            style={{ transform: `scaleX(${ratio / 100})` }}
          />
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
        onKeyDown={preventIMEFormSubmit}
        placeholder="添加子任务…"
        className="tg-input min-h-10 min-w-0 flex-1 rounded-lg px-2.5 py-1.5 text-sm"
      />
      <button type="submit" disabled={submitting || !value.trim()} className="tg-btn-secondary min-h-10 shrink-0 rounded-lg px-3 text-xs font-medium disabled:opacity-50">
        添加
      </button>
    </form>
  );
}

function useSubtaskRowFocusRestore(editingId: string | null) {
  const restoreFocusIdRef = useRef<string | null>(null);
  const rowBtnRefs = useRef<Map<string, HTMLButtonElement>>(new Map());

  useEffect(() => {
    if (editingId === null && restoreFocusIdRef.current) {
      const targetId = restoreFocusIdRef.current;
      restoreFocusIdRef.current = null;
      rowBtnRefs.current.get(targetId)?.focus();
    }
  }, [editingId]);

  const bindRowBtnRef = (id: string) => (el: HTMLButtonElement | null) => {
    if (el) rowBtnRefs.current.set(id, el);
    else rowBtnRefs.current.delete(id);
  };

  const scheduleRestore = (id: string) => {
    restoreFocusIdRef.current = id;
  };

  return { bindRowBtnRef, scheduleRestore };
}

function useSubtaskAdd(
  taskId: string,
  onCreateSubtask: (taskId: string, title: string) => Promise<boolean>,
  mountedRef: React.RefObject<boolean>
) {
  const [newSubtask, setNewSubtaskState] = useState("");
  const [adding, setAdding] = useState(false);
  const addingRef = useRef(false);
  const newSubtaskRef = useRef("");

  const setNewSubtask = (value: string) => {
    newSubtaskRef.current = value;
    setNewSubtaskState(value);
  };

  const handleAdd = async (e: FormEvent) => {
    e.preventDefault();
    const trimmed = newSubtaskRef.current.trim();
    if (!trimmed || addingRef.current) return;
    addingRef.current = true;
    setAdding(true);
    try {
      if ((await onCreateSubtask(taskId, trimmed)) && mountedRef.current && newSubtaskRef.current.trim() === trimmed) {
        setNewSubtask("");
      }
    } finally {
      addingRef.current = false;
      if (mountedRef.current) setAdding(false);
    }
  };

  return { newSubtask, setNewSubtask, adding, handleAdd };
}

function useSubtaskRename(
  taskId: string,
  onUpdateSubtaskTitle: (taskId: string, subtaskId: string, title: string) => Promise<boolean>,
  mountedRef: React.RefObject<boolean>
) {
  const [editingId, setEditingId] = useState<string | null>(null);
  const [editTitle, setEditTitleState] = useState("");
  const renamingIdsRef = useRef<Set<string>>(new Set());
  const editSessionRef = useRef(0);
  const editTitleRef = useRef("");

  const setEditTitle = (value: string) => {
    editTitleRef.current = value;
    setEditTitleState(value);
  };

  const startEdit = (sub: Subtask) => {
    editSessionRef.current += 1;
    editTitleRef.current = sub.title;
    setEditingId(sub.id);
    setEditTitleState(sub.title);
  };

  const cancelEdit = () => {
    editSessionRef.current += 1;
    setEditingId(null);
  };

  const commitEdit = async (sub: Subtask) => {
    const session = editSessionRef.current;
    const trimmed = editTitleRef.current.trim();
    if (!trimmed || trimmed === sub.title) {
      setEditingId((cur) => (cur === sub.id ? null : cur));
      return;
    }
    if (renamingIdsRef.current.has(sub.id)) return;
    renamingIdsRef.current.add(sub.id);
    try {
      const ok = await onUpdateSubtaskTitle(taskId, sub.id, trimmed);
      const stillSameEdit = editSessionRef.current === session && editTitleRef.current.trim() === trimmed;
      if (ok && mountedRef.current && stillSameEdit) {
        setEditingId((cur) => (cur === sub.id ? null : cur));
      }
    } finally {
      renamingIdsRef.current.delete(sub.id);
    }
  };

  return { editingId, editTitle, setEditTitle, startEdit, cancelEdit, commitEdit };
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
  const mountedRef = useRef(true);
  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
    };
  }, []);

  const add = useSubtaskAdd(taskId, onCreateSubtask, mountedRef);
  const rename = useSubtaskRename(taskId, onUpdateSubtaskTitle, mountedRef);
  const { bindRowBtnRef, scheduleRestore } = useSubtaskRowFocusRestore(rename.editingId);

  return (
    <div className="space-y-2">
      <SubtaskProgressHeader doneCount={doneCount} total={subtasks.length} />

      {subtasks.length > 0 && (
        <div className="space-y-0.5">
          {subtasks.map((sub) => (
            <SubtaskRow
              key={sub.id}
              sub={sub}
              editing={rename.editingId === sub.id}
              editTitle={rename.editTitle}
              titleBtnRef={bindRowBtnRef(sub.id)}
              onEditTitleChange={rename.setEditTitle}
              onStartEdit={() => rename.startEdit(sub)}
              onCancelEdit={() => {
                scheduleRestore(sub.id);
                rename.cancelEdit();
              }}
              onCommitEdit={() => void rename.commitEdit(sub)}
              onToggle={() => void onToggleSubtask(taskId, sub.id)}
              onDelete={() => onRequestDeleteSubtask(taskId, sub.id, sub.title)}
            />
          ))}
        </div>
      )}

      <SubtaskAddForm value={add.newSubtask} submitting={add.adding} onChange={add.setNewSubtask} onSubmit={add.handleAdd} />
    </div>
  );
}
