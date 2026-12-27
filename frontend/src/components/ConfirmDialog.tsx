import { useId, useRef } from "react";
import { useDialogA11y } from "./useDialogA11y";

export interface ConfirmRequest {
  title: string;
  description: string;
  confirmLabel: string;
  tone?: "danger" | "primary";
  onConfirm: () => Promise<void> | void;
}

interface ConfirmDialogProps {
  request: ConfirmRequest | null;
  busy?: boolean;
  onCancel: () => void;
  onConfirm: () => void;
}

export function ConfirmDialog({ request, busy = false, onCancel, onConfirm }: ConfirmDialogProps) {
  const titleId = useId();
  const descId = useId();
  const cancelBtnRef = useRef<HTMLButtonElement>(null);
  const dialogRef = useDialogA11y(Boolean(request), onCancel, cancelBtnRef, busy);

  if (!request) return null;

  const confirmClass =
    request.tone === "danger"
      ? "bg-rose-600 text-white hover:bg-rose-700 active:bg-rose-800"
      : "bg-indigo-600 text-white hover:bg-indigo-700 active:bg-indigo-800";

  return (
    <div
      className="fixed inset-0 z-60 flex items-center justify-center bg-black/50 p-4 backdrop-blur-[1px]"
      onClick={(e) => {
        if (e.target === e.currentTarget && !busy) onCancel();
      }}
    >
      <div
        ref={dialogRef}
        role="dialog"
        aria-modal="true"
        aria-labelledby={titleId}
        aria-describedby={descId}
        tabIndex={-1}
        className="max-h-[90dvh] w-full max-w-sm overflow-y-auto overscroll-contain rounded-2xl border border-slate-200 bg-white p-5 shadow-2xl dark:border-slate-800 dark:bg-slate-900"
      >
        <h2 id={titleId} className="text-base font-semibold text-slate-900 text-balance dark:text-slate-100">
          {request.title}
        </h2>
        <p id={descId} className="mt-2 text-sm leading-relaxed text-slate-600 break-words dark:text-slate-300">
          {request.description}
        </p>

        <div className="mt-5 flex justify-end gap-2">
          <button
            ref={cancelBtnRef}
            type="button"
            disabled={busy}
            onClick={onCancel}
            className="min-h-10 rounded-xl border border-slate-200 px-4 py-2 text-sm font-medium text-slate-700 transition-colors hover:bg-slate-100 active:bg-slate-200 disabled:opacity-50 dark:border-slate-700 dark:text-slate-200 dark:hover:bg-slate-800 dark:active:bg-slate-700"
          >
            取消
          </button>
          <button
            type="button"
            disabled={busy}
            onClick={onConfirm}
            className={`min-h-10 rounded-xl px-4 py-2 text-sm font-medium transition-colors disabled:opacity-50 ${confirmClass}`}
          >
            {busy ? "处理中…" : request.confirmLabel}
          </button>
        </div>
      </div>
    </div>
  );
}
