import type { ToastMessage } from "../lib/types";
import { CloseIcon } from "./Icons";

interface ToastBannerProps {
  error: string | null;
  toast: string | ToastMessage | null;
  onDismissError: () => void;
  onRetry?: () => void;
  onDismissToast: () => void;
}

export function ToastBanner({
  error,
  toast,
  onDismissError,
  onRetry,
  onDismissToast,
}: ToastBannerProps) {
  const toastObj: ToastMessage | null = typeof toast === "string" ? { message: toast } : toast;

  return (
    <>
      {error && (
        <div className="safe-pt-2_5 pointer-events-none fixed inset-x-0 top-0 z-[70] px-3 md:px-4">
          <div
            role="alert"
            aria-live="assertive"
            className="tg-toast-top-enter pointer-events-auto mx-auto flex max-w-2xl items-center justify-between gap-2 rounded-xl border border-[var(--status-danger-border)] bg-[var(--bg-floating)] py-1.5 pr-1.5 pl-4 text-xs text-[var(--status-danger-text)] shadow-[var(--shadow-floating)] md:py-2 md:pr-2"
          >
            <span className="min-w-0 flex-1 leading-relaxed break-words font-medium">{error}</span>
            <div className="flex shrink-0 items-center gap-1">
              {onRetry && (
                <button
                  type="button"
                  onClick={onRetry}
                  className="tg-btn-secondary min-h-10 rounded-lg px-3 py-1 text-xs font-medium text-[var(--status-danger-text)] md:min-h-8 md:px-2.5"
                >
                  重试
                </button>
              )}
              <button
                type="button"
                onClick={onDismissError}
                aria-label="关闭错误提示"
                className="flex h-10 w-10 items-center justify-center rounded-lg text-[var(--status-danger-text)] transition-colors hover:bg-[var(--status-danger-soft)] md:h-8 md:w-8"
              >
                <CloseIcon className="h-3.5 w-3.5" />
              </button>
            </div>
          </div>
        </div>
      )}

      {toastObj && (
        <div
          role="status"
          aria-live="polite"
          className="pointer-events-none fixed inset-x-0 bottom-[calc(5rem+env(safe-area-inset-bottom))] z-[70] flex justify-center px-4 md:bottom-6"
        >
          <div className="tg-toast-bottom-enter pointer-events-auto flex max-w-full items-center gap-1.5 rounded-xl border border-slate-700/80 bg-slate-900 py-1 pr-1 pl-3.5 text-xs font-medium text-slate-50 shadow-[var(--shadow-floating)] md:py-1.5 md:pr-1.5 dark:border-[var(--border-strong)] dark:bg-[#222938]">
            <span className="min-w-0 break-words">{toastObj.message}</span>
            {toastObj.actionLabel && toastObj.onAction && (
              <button
                type="button"
                onClick={() => {
                  const fn = toastObj.onAction;
                  onDismissToast();
                  fn?.();
                }}
                className="flex min-h-10 shrink-0 items-center rounded-lg bg-white/15 px-3 text-xs font-semibold text-white transition-[background-color,scale] duration-[var(--duration-fast)] hover:bg-white/25 active:scale-95 md:min-h-7 md:px-2.5"
              >
                {toastObj.actionLabel}
              </button>
            )}
            <button
              type="button"
              onClick={onDismissToast}
              aria-label="关闭提示"
              className="flex h-10 w-10 shrink-0 items-center justify-center rounded-lg text-slate-300 transition-[background-color,color,scale] duration-[var(--duration-fast)] hover:bg-white/10 hover:text-white active:scale-95 md:h-7 md:w-7 md:rounded-md"
            >
              <CloseIcon className="h-3.5 w-3.5 md:h-3 md:w-3" />
            </button>
          </div>
        </div>
      )}
    </>
  );
}
