import { useEffect, useId, useRef, useState, type FormEvent, type RefObject } from "react";
import type { List, Priority } from "../../generated/mygo";
import { CloseIcon } from "../../components/Icons";
import { QuickAddPreviewStrip } from "../../components/QuickAddPreviewStrip";
import { useDialogA11y } from "../../hooks/useDialogA11y";
import { formatUserError } from "../../lib/errors";
import { preventIMEFormSubmit } from "../../lib/keyboard";
import {
  buildQuickAddOverrides,
  DUE_OPTIONS,
  PRIORITY_DOT,
  resolveEffectiveDueMode,
  type DraftDueMode,
} from "../../lib/quickaddPreview";
import { PRIORITY_LIST } from "../../lib/taskMeta";
import type { QuickAddContextDefaults } from "../../lib/types";

interface MobileQuickAddSheetProps {
  open: boolean;
  contextLabel: string;
  lists?: List[];
  defaultListId?: string;
  isTodayView?: boolean;
  onClose: () => void;
  onQuickAdd: (rawText: string, overrides?: QuickAddContextDefaults) => Promise<boolean | void>;
}

function PrioritySelectorRow({
  priority,
  disabled,
  onSelect,
}: {
  priority: Priority;
  disabled: boolean;
  onSelect: (p: Priority) => void;
}) {
  return (
    <div className="space-y-1">
      <span className="text-[11px] font-medium text-[var(--text-secondary)]">优先级</span>
      <div className="grid grid-cols-4 gap-1.5" role="group" aria-label="选择优先级">
        {PRIORITY_LIST.map((p) => {
          const active = priority === p.value;
          return (
            <button
              key={p.value}
              type="button"
              disabled={disabled}
              aria-pressed={active}
              aria-label={p.label}
              onClick={() => onSelect(p.value)}
              className={`flex min-h-10 items-center justify-center gap-1.5 rounded-lg border px-2 py-1.5 text-xs font-medium transition-colors disabled:opacity-50 ${
                active
                  ? "border-[var(--accent-border)] bg-[var(--accent-soft)] text-[var(--accent-text)]"
                  : "tg-btn-secondary"
              }`}
            >
              <span aria-hidden="true" className={`h-2 w-2 shrink-0 rounded-full ${PRIORITY_DOT[p.value]}`} />
              <span>{p.value === 0 ? "无" : p.shortLabel.replace("!", "")}</span>
            </button>
          );
        })}
      </div>
    </div>
  );
}

function DueSelectorRow({
  dueMode,
  isTodayView,
  disabled,
  onSelect,
}: {
  dueMode: DraftDueMode;
  isTodayView: boolean;
  disabled: boolean;
  onSelect: (m: DraftDueMode) => void;
}) {
  const effective = resolveEffectiveDueMode(dueMode, isTodayView);
  return (
    <div className="space-y-1">
      <span className="text-[11px] font-medium text-[var(--text-secondary)]">截止日期</span>
      <div className="grid grid-cols-4 gap-1.5" role="group" aria-label="选择截止日期">
        {DUE_OPTIONS.map((opt) => {
          const active = effective === opt.mode;
          return (
            <button
              key={opt.mode}
              type="button"
              disabled={disabled}
              aria-pressed={active}
              onClick={() => onSelect(opt.mode)}
              className={`min-h-10 rounded-lg border px-2 py-1.5 text-xs font-medium transition-colors disabled:opacity-50 ${
                active
                  ? "border-[var(--accent-border)] bg-[var(--accent-soft)] text-[var(--accent-text)]"
                  : "tg-btn-secondary"
              }`}
            >
              {opt.label}
            </button>
          );
        })}
      </div>
    </div>
  );
}

function SheetHeader({
  titleId,
  contextLabel,
  disabled,
  onClose,
}: {
  titleId: string;
  contextLabel: string;
  disabled: boolean;
  onClose: () => void;
}) {
  return (
    <div className="mb-3 flex items-center justify-between gap-2">
      <div className="min-w-0">
        <h2 id={titleId} className="text-[15px] font-semibold tracking-tight text-[var(--text-primary)] text-balance">
          快速添加任务
        </h2>
        <p className="truncate text-xs text-[var(--text-secondary)]">将添加到：{contextLabel}</p>
      </div>
      <button
        type="button"
        disabled={disabled}
        onClick={onClose}
        aria-label="关闭快速添加"
        className="tg-btn-ghost flex h-10 w-10 shrink-0 items-center justify-center rounded-lg disabled:opacity-50"
      >
        <CloseIcon className="h-5 w-5" />
      </button>
    </div>
  );
}

function ListSelectorField({
  lists,
  listId,
  disabled,
  onChange,
}: {
  lists: List[];
  listId: string;
  disabled: boolean;
  onChange: (id: string) => void;
}) {
  const listSelectId = useId();
  if (lists.length === 0) return null;
  return (
    <div className="space-y-1">
      <label htmlFor={listSelectId} className="block text-[11px] font-medium text-[var(--text-secondary)]">
        归属清单
      </label>
      <select
        id={listSelectId}
        name="mobileQuickAddList"
        value={listId}
        disabled={disabled}
        onChange={(e) => onChange(e.target.value)}
        className="tg-input min-h-10 w-full rounded-xl px-3 py-2 text-xs"
      >
        <option value="">收集箱</option>
        {lists.map((l) => (
          <option key={l.id} value={l.id}>
            {l.name}
          </option>
        ))}
      </select>
    </div>
  );
}

function MobileQuickAddForm({
  inputRef,
  text,
  priority,
  dueMode,
  listId,
  lists,
  isTodayView,
  saving,
  error,
  onTextChange,
  onPriorityChange,
  onDueModeChange,
  onListIdChange,
  onSubmit,
}: {
  inputRef: RefObject<HTMLInputElement | null>;
  text: string;
  priority: Priority;
  dueMode: DraftDueMode;
  listId: string;
  lists: List[];
  isTodayView: boolean;
  saving: boolean;
  error: string | null;
  onTextChange: (val: string) => void;
  onPriorityChange: (p: Priority) => void;
  onDueModeChange: (m: DraftDueMode) => void;
  onListIdChange: (id: string) => void;
  onSubmit: (e: FormEvent) => void;
}) {
  return (
    <form onSubmit={onSubmit} className="space-y-3">
      <div>
        <input
          ref={inputRef}
          type="text"
          name="mobileQuickAdd"
          autoComplete="off"
          aria-label="快速添加任务内容"
          value={text}
          onChange={(e) => onTextChange(e.target.value)}
          onKeyDown={preventIMEFormSubmit}
          placeholder="例如：准备周报 !高 #工作 明天…"
          className="tg-input min-h-12 w-full rounded-xl px-3.5 py-3 text-base"
        />
        <QuickAddPreviewStrip raw={text} />
      </div>
      <PrioritySelectorRow priority={priority} disabled={saving} onSelect={onPriorityChange} />
      <DueSelectorRow dueMode={dueMode} isTodayView={isTodayView} disabled={saving} onSelect={onDueModeChange} />
      <ListSelectorField lists={lists} listId={listId} disabled={saving} onChange={onListIdChange} />
      {error && (
        <div role="alert" aria-live="assertive" className="text-xs font-medium text-[var(--status-danger-text)]">
          {error}
        </div>
      )}
      <button
        type="submit"
        disabled={saving}
        className="tg-btn-primary min-h-12 w-full rounded-xl py-3 text-sm font-semibold disabled:opacity-50"
      >
        {saving ? "保存中…" : "保存任务"}
      </button>
    </form>
  );
}

function useMobileQuickAddForm({
  open,
  defaultListId,
  inputRef,
  onClose,
  onQuickAdd,
}: {
  open: boolean;
  defaultListId: string;
  inputRef: RefObject<HTMLInputElement | null>;
  onClose: () => void;
  onQuickAdd: (rawText: string, overrides?: QuickAddContextDefaults) => Promise<boolean | void>;
}) {
  const [text, setText] = useState("");
  const [priority, setPriority] = useState<Priority>(0);
  const [dueMode, setDueMode] = useState<DraftDueMode>("default");
  const [listId, setListId] = useState(defaultListId);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    if (open) {
      setError(null);
      setListId(defaultListId);
    }
  }, [open, defaultListId]);

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    const trimmed = text.trim();
    if (!trimmed) {
      setError("请输入任务内容后再保存。");
      inputRef.current?.focus();
      return;
    }
    if (saving) return;
    setSaving(true);
    setError(null);
    try {
      const ok = await onQuickAdd(trimmed, buildQuickAddOverrides(priority, dueMode, listId));
      if (ok === false) {
        setError("保存任务失败，请检查上方提示后重试。");
        return;
      }
      setText("");
      setPriority(0);
      setDueMode("default");
      onClose();
    } catch (err) {
      setError(formatUserError("保存失败", err));
    } finally {
      setSaving(false);
    }
  };

  return {
    text,
    priority,
    dueMode,
    listId,
    saving,
    error,
    setText: (val: string) => {
      setText(val);
      if (error) setError(null);
    },
    setPriority,
    setDueMode,
    setListId,
    handleSubmit,
  };
}

export function MobileQuickAddSheet({
  open,
  contextLabel,
  lists = [],
  defaultListId = "",
  isTodayView = false,
  onClose,
  onQuickAdd,
}: MobileQuickAddSheetProps) {
  const titleId = useId();
  const inputRef = useRef<HTMLInputElement>(null);
  const form = useMobileQuickAddForm({ open, defaultListId, inputRef, onClose, onQuickAdd });
  const dialogRef = useDialogA11y(open, onClose, inputRef, form.saving);

  if (!open) return null;

  const fallbackLabel = defaultListId ? "收集箱" : contextLabel;
  const selectedListName = form.listId
    ? lists.find((l) => l.id === form.listId)?.name ?? fallbackLabel
    : fallbackLabel;

  return (
    <div
      className="tg-scrim-enter fixed inset-0 z-[var(--z-modal)] flex items-end bg-[var(--bg-scrim)] backdrop-blur-[1px] md:hidden"
      onClick={(e) => {
        if (e.target === e.currentTarget && !form.saving) onClose();
      }}
    >
      <div
        ref={dialogRef}
        role="dialog"
        aria-modal="true"
        aria-labelledby={titleId}
        tabIndex={-1}
        className="tg-sheet-enter pb-safe-4 relative max-h-[85dvh] w-full overflow-y-auto overscroll-contain rounded-t-3xl border-t border-[var(--border-default)] bg-[var(--bg-floating)] px-4 pt-3 shadow-[var(--shadow-floating)]"
      >
        <div aria-hidden="true" className="mx-auto mb-3 h-1 w-9 rounded-full bg-[var(--border-strong)]" />
        <SheetHeader titleId={titleId} contextLabel={selectedListName} disabled={form.saving} onClose={onClose} />
        <MobileQuickAddForm
          inputRef={inputRef}
          text={form.text}
          priority={form.priority}
          dueMode={form.dueMode}
          listId={form.listId}
          lists={lists}
          isTodayView={isTodayView}
          saving={form.saving}
          error={form.error}
          onTextChange={form.setText}
          onPriorityChange={form.setPriority}
          onDueModeChange={form.setDueMode}
          onListIdChange={form.setListId}
          onSubmit={form.handleSubmit}
        />
      </div>
    </div>
  );
}
