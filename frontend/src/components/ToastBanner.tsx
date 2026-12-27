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
        <div className="safe-top pointer-events-none fixed inset-x-0 top-0 z-[70] px-3 pt-2 md:px-4">
          <div
            role="alert"
            aria-live="assertive"
            className="pointer-events-auto mx-auto flex max-w-2xl items-center justify-between gap-3 rounded-xl border border-rose-200 bg-rose-50 px-4 py-2.5 text-xs text-rose-800 shadow-lg dark:border-rose-800 dark:bg-rose-950 dark:text-rose-200"
          >
            <span className="min-w-0 flex-1 break-words">{error}</span>
            <div className="flex shrink-0 items-center gap-2">
              {onRetry && (
                <button
                  type="button"
                  onClick={onRetry}
                  className="min-h-8 rounded-md border border-rose-300 bg-white px-2.5 py-1 font-medium text-rose-700 transition-colors hover:bg-rose-100 active:bg-rose-200 dark:border-rose-800 dark:bg-rose-900 dark:text-rose-100 dark:hover:bg-rose-800"
                >
                  重试
                </button>
              )}
              <button
                type="button"
                onClick={onDismissError}
                aria-label="关闭错误提示"
                className="flex h-8 w-8 items-center justify-center rounded-md text-rose-700 transition-colors hover:bg-rose-100 active:bg-rose-200 dark:text-rose-200 dark:hover:bg-rose-900"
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
          className="fixed bottom-[calc(5rem+env(safe-area-inset-bottom))] left-1/2 z-[70] flex max-w-[calc(100vw-2rem)] -translate-x-1/2 items-center gap-2 rounded-xl border border-slate-700 bg-slate-900 px-3.5 py-2 text-xs font-medium text-white shadow-lg md:bottom-6 dark:border-slate-700 dark:bg-slate-800"
        >
          <span className="min-w-0 break-words">{toast}</span>
          <button
            type="button"
            onClick={onDismissToast}
            aria-label="关闭提示"
            className="flex h-6 w-6 shrink-0 items-center justify-center rounded text-slate-300 transition-colors hover:bg-slate-700 hover:text-white"
          >
            <CloseIcon className="h-3 w-3" />
          </button>
        </div>
      )}
    </>
  );
}
