import { useEffect, useId, useRef, useState, type FormEvent } from "react";
import { CloseIcon } from "../../components/Icons";
import { useDialogA11y } from "../../hooks/useDialogA11y";
import { formatUserError } from "../../lib/errors";
import { preventIMEFormSubmit } from "../../lib/keyboard";

interface MobileQuickAddSheetProps {
  open: boolean;
  contextLabel: string;
  onClose: () => void;
  onQuickAdd: (rawText: string) => Promise<boolean | void>;
}

const CHIPS = ["!高", "!中", "!低", "今天", "明天", "后天", "下周"];

function TokenChipBar({ onPick }: { onPick: (token: string) => void }) {
  return (
    <div className="flex flex-wrap gap-1.5" role="group" aria-label="快捷语法标签">
      {CHIPS.map((chip) => (
        <button
          key={chip}
          type="button"
          translate="no"
          onClick={() => onPick(chip)}
          className="tg-btn-secondary min-h-10 rounded-lg px-3 py-1.5 text-xs font-medium"
        >
          {chip}
        </button>
      ))}
    </div>
  );
}

function SheetHeader({ titleId, contextLabel, disabled, onClose }: { titleId: string; contextLabel: string; disabled: boolean; onClose: () => void }) {
  return (
    <div className="mb-3 flex items-center justify-between gap-2">
      <div className="min-w-0">
        <h2 id={titleId} className="text-[15px] font-semibold tracking-tight text-[var(--text-primary)] text-balance">
          快速添加任务
        </h2>
        <p className="truncate text-xs text-[var(--text-secondary)]">将添加到：{contextLabel}</p>
      </div>
      <button type="button" disabled={disabled} onClick={onClose} aria-label="关闭快速添加" className="tg-btn-ghost flex h-10 w-10 shrink-0 items-center justify-center rounded-lg disabled:opacity-50">
        <CloseIcon className="h-5 w-5" />
      </button>
    </div>
  );
}

export function MobileQuickAddSheet({ open, contextLabel, onClose, onQuickAdd }: MobileQuickAddSheetProps) {
  const [text, setText] = useState("");
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const titleId = useId();
  const inputRef = useRef<HTMLInputElement>(null);
  const dialogRef = useDialogA11y(open, onClose, inputRef, saving);

  useEffect(() => {
    if (open) setError(null);
  }, [open]);

  if (!open) return null;

  const appendToken = (token: string) => {
    setText((prev) => (prev.trim() ? `${prev.trim()} ${token} ` : `${token} `));
    if (error) setError(null);
    inputRef.current?.focus();
  };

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
      const ok = await onQuickAdd(trimmed);
      if (ok === false) {
        setError("保存任务失败，请检查上方提示后重试。");
        return;
      }
      setText("");
      onClose();
    } catch (err) {
      setError(formatUserError("保存失败", err));
    } finally {
      setSaving(false);
    }
  };

  return (
    <div className="tg-scrim-enter fixed inset-0 z-[var(--z-modal)] flex items-end bg-[var(--bg-scrim)] backdrop-blur-[1px] md:hidden" onClick={(e) => { if (e.target === e.currentTarget && !saving) onClose(); }}>
      <div ref={dialogRef} role="dialog" aria-modal="true" aria-labelledby={titleId} tabIndex={-1} className="tg-sheet-enter pb-safe-4 relative max-h-[85dvh] w-full overflow-y-auto overscroll-contain rounded-t-3xl border-t border-[var(--border-default)] bg-[var(--bg-floating)] px-4 pt-3 shadow-[var(--shadow-floating)]">
        <div aria-hidden="true" className="mx-auto mb-3 h-1 w-9 rounded-full bg-[var(--border-strong)]" />
        <SheetHeader titleId={titleId} contextLabel={contextLabel} disabled={saving} onClose={onClose} />
        <form onSubmit={handleSubmit} className="space-y-3">
          <input
            ref={inputRef}
            type="text"
            name="mobileQuickAdd"
            autoComplete="off"
            aria-label="快速添加任务内容"
            value={text}
            onChange={(e) => {
              setText(e.target.value);
              if (error) setError(null);
            }}
            onKeyDown={preventIMEFormSubmit}
            placeholder="例如：准备周报 !高 #工作 明天…"
            className="tg-input min-h-12 w-full rounded-xl px-3.5 py-3 text-base"
          />
          <TokenChipBar onPick={appendToken} />
          {error && <div role="alert" aria-live="assertive" className="text-xs font-medium text-[var(--status-danger-text)]">{error}</div>}
          <button type="submit" disabled={saving} className="tg-btn-primary min-h-12 w-full rounded-xl py-3 text-sm font-semibold disabled:opacity-50">
            {saving ? "保存中…" : "保存任务"}
          </button>
        </form>
      </div>
    </div>
  );
}
