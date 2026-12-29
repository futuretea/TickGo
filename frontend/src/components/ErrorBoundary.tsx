import { Component, Fragment, type ErrorInfo, type ReactNode } from "react";

interface ErrorBoundaryProps {
  children: ReactNode;
  onReload?: () => void;
}

interface ErrorBoundaryState {
  error: Error | null;
  resetKey: number;
}

export class ErrorBoundary extends Component<ErrorBoundaryProps, ErrorBoundaryState> {
  state: ErrorBoundaryState = { error: null, resetKey: 0 };

  static getDerivedStateFromError(error: Error): Partial<ErrorBoundaryState> {
    return { error };
  }

  componentDidCatch(error: Error, info: ErrorInfo) {
    console.error("TickGo render error:", error.message, info.componentStack);
  }

  private handleRetry = () => {
    this.setState((prev) => ({ error: null, resetKey: prev.resetKey + 1 }));
  };

  private handleReload = () => {
    if (this.props.onReload) {
      this.props.onReload();
      return;
    }
    window.location.reload();
  };

  render() {
    const { error, resetKey } = this.state;
    if (!error) {
      return <Fragment key={resetKey}>{this.props.children}</Fragment>;
    }

    const detailMessage = error.message?.trim() || "未知渲染错误";
    return (
      <div className="safe-p-modal flex h-full min-h-full w-full justify-center overflow-y-auto bg-[var(--bg-canvas)] px-3 text-[var(--text-primary)] sm:px-6">
        <div
          role="alert"
          aria-live="assertive"
          className="my-auto w-full max-w-md rounded-2xl border border-[var(--status-danger-border)] bg-[var(--bg-floating)] p-4 shadow-[var(--shadow-floating)] sm:p-6"
        >
          <h1 className="text-base font-semibold text-[var(--status-danger-text)]">界面渲染遇到异常</h1>
          <p className="mt-1.5 text-xs leading-relaxed text-[var(--text-secondary)]">
            本地数据安全保存在 SQLite 中。你可以尝试恢复渲染，或重新加载当前窗口。
          </p>
          <div className="mt-4 flex flex-wrap items-center gap-2">
            <button
              type="button"
              onClick={this.handleRetry}
              className="tg-btn-primary min-h-10 rounded-lg px-4 text-xs font-medium"
            >
              重试渲染
            </button>
            <button
              type="button"
              onClick={this.handleReload}
              className="tg-btn-secondary min-h-10 rounded-lg px-4 text-xs font-medium"
            >
              重载界面
            </button>
          </div>
          <details className="mt-3 rounded-lg border border-[var(--border-subtle)] bg-[var(--bg-surface-muted)] px-3 py-2 text-xs text-[var(--text-secondary)]">
            <summary className="flex min-h-10 cursor-pointer items-center font-medium text-[var(--text-primary)] select-none sm:min-h-7">
              查看错误详情
            </summary>
            <p className="mt-1.5 font-mono text-[11px] leading-relaxed break-words text-[var(--text-secondary)]">
              {detailMessage}
            </p>
          </details>
        </div>
      </div>
    );
  }
}
