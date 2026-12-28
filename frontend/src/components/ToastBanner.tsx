import { CloseIcon } from "./Icons";

interface ToastBannerProps {
  error: string | null;
  toast: string | null;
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
  return (
    <>
      {error && (
        <div className="safe-top pointer-events-none fixed inset-x-0 top-0 z-[70] px-3 pt-2.5 md:px-4">
          <div
            role="alert"
            aria-live="assertive"
            className="tg-toast-top-enter pointer-events-auto mx-auto flex max-w-2xl items-center justify-between gap-3 rounded-xl border border-[var(--status-danger-border)] bg-[var(--bg-floating)] px-4 py-2.5 text-xs text-[var(--status-danger-text)] shadow-[var(--shadow-floating)]"
          >
            <span className="min-w-0 flex-1 leading-relaxed break-words font-medium">{error}</span>
            <div className="flex shrink-0 items-center gap-1.5">
              {onRetry && (
                <button
                  type="button"
                  onClick={onRetry}
                  className="tg-btn-secondary min-h-8 rounded-lg px-2.5 py-1 text-xs font-medium text-[var(--status-danger-text)]"
                >
                  重试
                </button>
              )}
              <button
                type="button"
                onClick={onDismissError}
                aria-label="关闭错误提示"
                className="flex h-8 w-8 items-center justify-center rounded-lg text-[var(--status-danger-text)] transition-colors hover:bg-[var(--status-danger-soft)]"
              >
                <CloseIcon className="h-3.5 w-3.5" />
              </button>
            </div>
          </div>
        </div>
      )}

      {toast && (
        <div
          role="status"
          aria-live="polite"
          className="pointer-events-none fixed inset-x-0 bottom-[calc(5rem+env(safe-area-inset-bottom))] z-[70] flex justify-center px-4 md:bottom-6"
        >
          <div className="tg-toast-bottom-enter pointer-events-auto flex max-w-full items-center gap-2 rounded-xl border border-slate-700/80 bg-slate-900 px-3.5 py-2 text-xs font-medium text-slate-50 shadow-[var(--shadow-floating)] dark:border-[var(--border-strong)] dark:bg-[#222938]">
            <span className="min-w-0 break-words">{toast}</span>
            <button
              type="button"
              onClick={onDismissToast}
              aria-label="关闭提示"
              className="flex h-6 w-6 shrink-0 items-center justify-center rounded-md text-slate-300 transition-[background-color,color,scale] duration-[var(--duration-fast)] hover:bg-white/10 hover:text-white active:scale-95"
            >
              <CloseIcon className="h-3 w-3" />
            </button>
          </div>
        </div>
      )}
    </>
  );
}
