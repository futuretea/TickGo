import { useEffect, useRef, useState, type FormEvent, type RefObject } from "react";
import { TaskService } from "../../generated/mygo";
import { isIMEComposing, localTimezone } from "../../lib/format";

function useQuickAddPanelWindow(
  inputRef: RefObject<HTMLInputElement | null>,
  clearError: () => void
) {
  const clearErrRef = useRef(clearError);
  clearErrRef.current = clearError;

  useEffect(() => {
    const focusInput = () => {
      clearErrRef.current();
      inputRef.current?.focus();
    };
    focusInput();

    const onVisibility = () => {
      if (document.visibilityState === "visible") focusInput();
    };
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape" && !isIMEComposing(e)) {
        e.preventDefault();
        void TaskService.hideQuickAdd();
      }
    };

    window.addEventListener("focus", focusInput);
    document.addEventListener("visibilitychange", onVisibility);
    window.addEventListener("keydown", onKeyDown);
    return () => {
      window.removeEventListener("focus", focusInput);
      document.removeEventListener("visibilitychange", onVisibility);
      window.removeEventListener("keydown", onKeyDown);
    };
  }, [inputRef]);
}

export function QuickAddPanel() {
  const [text, setText] = useState("");
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const inputRef = useRef<HTMLInputElement>(null);

  useQuickAddPanelWindow(inputRef, () => setError(null));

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
      await TaskService.quickAdd(trimmed, localTimezone());
      setText("");
      await TaskService.hideQuickAdd();
    } catch (err) {
      setError(err instanceof Error ? `保存失败：${err.message}` : "保存任务失败，请重试。");
    } finally {
      setSaving(false);
    }
  };

  return (
    <div className="flex h-screen w-screen flex-col justify-between bg-white p-4 text-slate-900 dark:bg-slate-900 dark:text-slate-100">
      <form onSubmit={handleSubmit} className="flex items-center gap-2">
        <input
          ref={inputRef}
          type="text"
          name="desktopQuickAdd"
          autoComplete="off"
          aria-label="快速记录任务"
          value={text}
          onChange={(e) => {
            setText(e.target.value);
            if (error) setError(null);
          }}
          placeholder="快速记录任务，例如：准备周报 !高 #工作 明天…"
          className="min-h-11 min-w-0 flex-1 rounded-xl border border-indigo-400 bg-slate-50 px-3.5 py-2.5 text-base text-slate-900 placeholder:text-slate-500 focus:border-indigo-600 focus:bg-white focus-visible:ring-2 focus-visible:ring-indigo-500 dark:border-indigo-700 dark:bg-slate-950 dark:text-slate-100 dark:placeholder:text-slate-400"
        />
        <button
          type="submit"
          disabled={saving}
          className="min-h-11 shrink-0 rounded-xl bg-indigo-600 px-4 py-2.5 text-sm font-semibold text-white transition-colors hover:bg-indigo-700 active:bg-indigo-800 disabled:opacity-50"
        >
          {saving ? "保存中…" : "保存"}
        </button>
      </form>
      <div className="flex flex-wrap items-center justify-between gap-2 text-xs text-slate-600 dark:text-slate-400">
        <span>
          支持语法：<span translate="no">!高 / !中 / !低 · #标签 · 今天 / 明天 / 后天 / 下周</span>
        </span>
        <span translate="no">Esc 关闭 · Enter 保存</span>
      </div>
      {error && (
        <div role="alert" aria-live="assertive" className="text-xs font-medium text-rose-700 dark:text-rose-400">
          {error}
        </div>
      )}
    </div>
  );
}
