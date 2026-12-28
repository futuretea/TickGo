import { useEffect, useRef, useState, type FormEvent, type RefObject } from "react";
import { TaskService } from "../../generated/mygo";
import { PlusIcon } from "../../components/Icons";
import { formatUserError } from "../../lib/errors";
import { localTimezone } from "../../lib/date";
import { isIMEComposing, preventIMEFormSubmit } from "../../lib/keyboard";
import { parseQuickAddPreview } from "../../lib/quickaddPreview";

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

function QuickAddFooter({ raw, error }: { raw: string; error: string | null }) {
  if (error) {
    return (
      <div role="alert" aria-live="assertive" className="truncate text-xs font-medium text-[var(--status-danger-text)]">
        {error}
      </div>
    );
  }
  const parsed = parseQuickAddPreview(raw);
  const hasPreview = Boolean(parsed.priorityLabel || parsed.dueLabel || parsed.tags.length > 0);
  if (hasPreview) {
    return (
      <div className="flex items-center justify-between gap-2 text-xs">
        <div className="flex min-w-0 items-center gap-1.5 overflow-hidden">
          {parsed.priorityLabel && (
            <span className="tg-chip-enter shrink-0 rounded-md bg-[var(--bg-surface-muted)] px-1.5 py-0.5 text-[11px] font-medium text-[var(--text-primary)]">
              {parsed.priorityLabel}
            </span>
          )}
          {parsed.dueLabel && (
            <span className="tg-chip-enter shrink-0 rounded-md bg-[var(--accent-soft)] px-1.5 py-0.5 text-[11px] font-medium text-[var(--accent-text)]">
              {parsed.dueLabel}
            </span>
          )}
          {parsed.tags.slice(0, 3).map((t, idx) => (
            <span key={idx} className="tg-chip-enter truncate rounded-md bg-[var(--bg-surface-muted)] px-1.5 py-0.5 text-[11px] text-[var(--text-secondary)]">
              #{t}
            </span>
          ))}
        </div>
        <span translate="no" className="shrink-0 text-[11px] text-[var(--text-tertiary)]">
          Esc 关闭 · Enter 保存
        </span>
      </div>
    );
  }
  return (
    <div className="flex flex-wrap items-center justify-between gap-2 text-xs text-[var(--text-tertiary)]">
      <span>
        支持语法：<span translate="no" className="font-medium text-[var(--text-secondary)]">!高 / !中 / !低 · #标签 · 今天 / 明天 / 后天 / 下周</span>
      </span>
      <span translate="no" className="text-[11px]">Esc 关闭 · Enter 保存</span>
    </div>
  );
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
      setError(formatUserError("保存失败", err));
    } finally {
      setSaving(false);
    }
  };

  return (
    <div className="flex h-screen w-screen flex-col justify-between overflow-hidden bg-[var(--bg-floating)] p-3.5 text-[var(--text-primary)]">
      <form onSubmit={handleSubmit} className="flex items-center gap-2">
        <div className="flex min-w-0 flex-1 items-center gap-2 rounded-xl border border-[var(--border-default)] bg-[var(--bg-canvas)] px-3 py-1 transition-[border-color,background-color,box-shadow] focus-within:border-[var(--accent-focus)] focus-within:bg-[var(--bg-surface)] focus-within:ring-2 focus-within:ring-[var(--accent-soft-hover)]">
          <PlusIcon className="h-4 w-4 shrink-0 text-[var(--accent)]" />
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
            onKeyDown={preventIMEFormSubmit}
            placeholder="快速记录任务，例如：准备周报 !高 #工作 明天…"
            className="min-h-10 min-w-0 flex-1 bg-transparent text-[15px] text-[var(--text-primary)] placeholder:text-[var(--text-tertiary)] focus:outline-none"
          />
        </div>
        <button
          type="submit"
          disabled={saving}
          className="tg-btn-primary min-h-11 shrink-0 rounded-xl px-4 py-2 text-sm font-semibold disabled:opacity-50"
        >
          {saving ? "保存中…" : "保存"}
        </button>
      </form>
      <QuickAddFooter raw={text} error={error} />
    </div>
  );
}
