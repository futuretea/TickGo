import { useEffect, useId, useRef, useState, type FormEvent } from "react";
import { CloseIcon } from "../../components/Icons";
import { useDialogA11y } from "../../components/useDialogA11y";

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
          className="min-h-10 rounded-lg border border-slate-200 bg-slate-50 px-3 py-1.5 text-xs font-medium text-slate-700 transition-colors hover:bg-slate-100 active:bg-indigo-100 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-200 dark:hover:bg-slate-700 dark:active:bg-indigo-950"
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
        <h2 id={titleId} className="text-base font-semibold text-slate-900 text-balance dark:text-slate-100">
          快速添加任务
        </h2>
        <p className="truncate text-xs text-slate-600 dark:text-slate-400">将添加到：{contextLabel}</p>
      </div>
      <button type="button" disabled={disabled} onClick={onClose} aria-label="关闭快速添加" className="flex h-10 w-10 shrink-0 items-center justify-center rounded-lg text-slate-600 transition-colors hover:bg-slate-100 active:bg-slate-200 disabled:opacity-50 dark:text-slate-300 dark:hover:bg-slate-800">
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
      setError(err instanceof Error ? `保存失败：${err.message}` : "保存任务失败，请重试。");
    } finally {
      setSaving(false);
    }
  };

  return (
    <div className="fixed inset-0 z-50 flex items-end bg-black/45 md:hidden" onClick={(e) => { if (e.target === e.currentTarget && !saving) onClose(); }}>
      <div ref={dialogRef} role="dialog" aria-modal="true" aria-labelledby={titleId} tabIndex={-1} className="pb-safe-4 relative max-h-[85dvh] w-full overflow-y-auto overscroll-contain rounded-t-3xl border-t border-slate-200 bg-white px-4 pt-4 shadow-2xl dark:border-slate-800 dark:bg-slate-900">
        <SheetHeader titleId={titleId} contextLabel={contextLabel} disabled={saving} onClose={onClose} />
        <form onSubmit={handleSubmit} className="space-y-3">
          <input ref={inputRef} type="text" name="mobileQuickAdd" autoComplete="off" aria-label="快速添加任务内容" value={text} onChange={(e) => { setText(e.target.value); if (error) setError(null); }} placeholder="例如：准备周报 !高 #工作 明天…" className="min-h-12 w-full rounded-xl border border-indigo-400 bg-slate-50 px-3.5 py-3 text-base text-slate-900 placeholder:text-slate-500 focus:border-indigo-600 focus:bg-white focus-visible:ring-2 focus-visible:ring-indigo-500 dark:border-indigo-700 dark:bg-slate-950 dark:text-slate-100 dark:placeholder:text-slate-400" />
          <TokenChipBar onPick={appendToken} />
          {error && <div role="alert" aria-live="assertive" className="text-xs font-medium text-rose-700 dark:text-rose-400">{error}</div>}
          <button type="submit" disabled={saving} className="min-h-12 w-full rounded-xl bg-indigo-600 py-3 text-sm font-semibold text-white transition-colors hover:bg-indigo-700 active:bg-indigo-800 disabled:opacity-50">
            {saving ? "保存中…" : "保存任务"}
          </button>
        </form>
      </div>
    </div>
  );
}
