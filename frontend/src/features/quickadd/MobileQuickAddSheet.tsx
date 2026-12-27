import { useEffect, useRef, useState, type FormEvent } from "react";
import { CloseIcon } from "../../components/Icons";
import { localTimezone } from "../../lib/format";
import { TaskService } from "../../mygo";

interface MobileQuickAddSheetProps {
  open: boolean;
  onClose: () => void;
  onCreated: (taskId: string) => Promise<void>;
}

const QUICK_CHIPS = ["!高", "!中", "今天", "明天", "下周"] as const;

export function MobileQuickAddSheet({ open, onClose, onCreated }: MobileQuickAddSheetProps) {
  const [text, setText] = useState("");
  const [saving, setSaving] = useState(false);
  const [err, setErr] = useState<string | null>(null);
  const inputRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    if (!open) return;
    setErr(null);
    const id = window.setTimeout(() => inputRef.current?.focus(), 60);
    return () => window.clearTimeout(id);
  }, [open]);

  if (!open) return null;

  function appendToken(tok: string) {
    setText((prev) => {
      const trimmed = prev.trim();
      return trimmed ? `${trimmed} ${tok} ` : `${tok} `;
    });
    inputRef.current?.focus();
  }

  async function handleSubmit(e: FormEvent) {
    e.preventDefault();
    if (!text.trim() || saving) return;
    setSaving(true);
    setErr(null);
    try {
      const created = await TaskService.quickAdd(text, localTimezone());
      setText("");
      await onCreated(created.id);
      onClose();
    } catch (e2) {
      setErr(e2 instanceof Error ? e2.message : String(e2));
    } finally {
      setSaving(false);
    }
  }

  return (
    <div className="fixed inset-0 z-50 flex flex-col justify-end bg-slate-950/45 md:hidden">
      <button
        type="button"
        aria-label="关闭快速添加"
        onClick={onClose}
        className="flex-1"
      />
      <div className="safe-bottom rounded-t-2xl border-t border-slate-200 bg-white p-4 shadow-2xl dark:border-slate-800 dark:bg-slate-900">
        <div className="mb-3 flex items-center justify-between">
          <h2 className="text-sm font-semibold">快速添加任务</h2>
          <button
            type="button"
            onClick={onClose}
            className="flex h-9 w-9 items-center justify-center rounded-lg text-slate-400 active:bg-slate-100 dark:active:bg-slate-800"
            aria-label="关闭"
          >
            <CloseIcon className="h-4 w-4" />
          </button>
        </div>

        <form onSubmit={handleSubmit} className="space-y-3">
          <input
            ref={inputRef}
            type="text"
            value={text}
            onChange={(e) => setText(e.target.value)}
            placeholder="例如：准备周报 !高 #工作 明天"
            className="min-h-11 w-full rounded-xl border border-slate-200 bg-slate-50 px-3.5 py-2.5 text-base outline-none focus:border-indigo-500 focus:bg-white dark:border-slate-700 dark:bg-slate-950"
          />

          <div className="flex flex-wrap items-center gap-1.5">
            {QUICK_CHIPS.map((chip) => (
              <button
                key={chip}
                type="button"
                onClick={() => appendToken(chip)}
                className="min-h-8 rounded-lg border border-slate-200 bg-slate-50 px-2.5 py-1 text-xs font-medium text-slate-600 active:bg-indigo-50 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-300"
              >
                {chip}
              </button>
            ))}
          </div>

          {err && <p className="text-xs text-rose-500">{err}</p>}

          <button
            type="submit"
            disabled={saving || !text.trim()}
            className="min-h-11 w-full rounded-xl bg-indigo-600 text-sm font-medium text-white active:bg-indigo-700 disabled:opacity-50"
          >
            {saving ? "保存中..." : "保存任务"}
          </button>
        </form>
      </div>
    </div>
  );
}
