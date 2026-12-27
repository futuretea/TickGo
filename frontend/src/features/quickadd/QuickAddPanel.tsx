import { useEffect, useRef, useState, type FormEvent } from "react";
import { localTimezone } from "../../lib/format";
import { TaskService } from "../../mygo";

export function QuickAddPanel() {
  const [text, setText] = useState("");
  const [error, setError] = useState<string | null>(null);
  const inputRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    inputRef.current?.focus();
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        void TaskService.hideQuickAdd();
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

  async function handleSubmit(e: FormEvent) {
    e.preventDefault();
    if (!text.trim()) return;
    try {
      await TaskService.quickAdd(text, localTimezone());
      setText("");
      setError(null);
      await TaskService.hideQuickAdd();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    }
  }

  return (
    <div className="flex h-full flex-col justify-between bg-white p-4 text-slate-900 dark:bg-slate-900 dark:text-slate-100">
      <form onSubmit={handleSubmit} className="flex items-center gap-2">
        <input
          ref={inputRef}
          type="text"
          value={text}
          onChange={(e) => setText(e.target.value)}
          placeholder="快速记录任务，例如：准备周报 !高 #工作 明天"
          className="min-w-0 flex-1 rounded-xl border border-slate-200 bg-slate-50 px-3.5 py-2.5 text-base outline-none focus:border-indigo-500 focus:bg-white dark:border-slate-700 dark:bg-slate-950"
        />
        <button
          type="submit"
          className="shrink-0 rounded-xl bg-indigo-600 px-4 py-2.5 text-sm font-medium text-white hover:bg-indigo-500"
        >
          保存
        </button>
      </form>

      <div className="flex items-center justify-between text-xs text-slate-400">
        <span>支持语法：!高 / !中 / !低 · #标签 · 今天 / 明天 / 后天 / 下周</span>
        <span>Esc 关闭 · Enter 保存</span>
      </div>
      {error && <p className="text-xs text-rose-500">{error}</p>}
    </div>
  );
}
