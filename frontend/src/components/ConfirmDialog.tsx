import { useId, useRef } from "react";
import { useDialogA11y } from "../hooks/useDialogA11y";
import type { ConfirmRequest } from "../lib/types";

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
      ? "bg-[var(--status-danger)] text-[var(--text-inverse)] hover:bg-[var(--status-danger-hover)] active:scale-[0.97]"
      : "tg-btn-primary";

  return (
    <div
      className="tg-scrim-enter safe-p-modal fixed inset-0 z-[var(--z-confirm)] flex items-center justify-center bg-[var(--bg-scrim)] px-4 backdrop-blur-[2px]"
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
        className="tg-dialog-enter max-h-[90dvh] w-full max-w-sm overflow-y-auto overscroll-contain rounded-2xl border border-[var(--border-default)] bg-[var(--bg-floating)] p-5 shadow-[var(--shadow-floating)]"
      >
        <h2 id={titleId} className="text-[15px] font-semibold tracking-tight text-[var(--text-primary)] text-balance">
          {request.title}
        </h2>
        <p id={descId} className="mt-2 text-sm leading-relaxed text-[var(--text-secondary)] break-words">
          {request.description}
        </p>

        <div className="mt-5 flex justify-end gap-2">
          <button
            ref={cancelBtnRef}
            type="button"
            disabled={busy}
            onClick={onCancel}
            className="tg-btn-secondary min-h-10 rounded-xl px-4 py-2 text-sm font-medium disabled:opacity-50"
          >
            取消
          </button>
          <button
            type="button"
            disabled={busy}
            onClick={onConfirm}
            className={`min-h-10 rounded-xl px-4 py-2 text-sm font-medium transition-[background-color,transform,scale,opacity] disabled:opacity-50 ${confirmClass}`}
          >
            {busy ? "处理中…" : request.confirmLabel}
          </button>
        </div>
      </div>
    </div>
  );
}
