import type { Status as SyncStatus } from "../../generated/mygo";
import { formatSyncTimestamp } from "../../lib/format";

interface SyncStatusPanelProps {
  status: SyncStatus;
  busy: boolean;
  err: string | null;
  onSyncNow: () => Promise<void>;
  onLogout: () => Promise<void>;
}

const STATE_LABEL: Record<string, string> = {
  idle: "已连接",
  syncing: "同步中…",
  offline: "离线（变更已本地排队）",
  auth_expired: "登录已过期，请重新登录",
  error: "同步异常",
};

function StatusMetaCard({ status }: { status: SyncStatus }) {
  return (
    <div className="space-y-2 rounded-xl border border-slate-200 bg-slate-50 p-3.5 text-xs dark:border-slate-800 dark:bg-slate-950">
      <div className="flex items-center justify-between gap-3">
        <span className="shrink-0 text-slate-600 dark:text-slate-400">账号</span>
        <span className="min-w-0 truncate font-medium text-slate-900 dark:text-slate-100">
          {status.userEmail || "已登录"}
        </span>
      </div>
      <div className="flex items-center justify-between gap-3">
        <span className="shrink-0 text-slate-600 dark:text-slate-400">服务器</span>
        <span translate="no" className="min-w-0 truncate font-mono text-slate-800 dark:text-slate-200">
          {status.serverUrl}
        </span>
      </div>
      <div className="flex items-center justify-between gap-3">
        <span className="shrink-0 text-slate-600 dark:text-slate-400">同步状态</span>
        <span className="shrink-0 font-medium text-indigo-700 dark:text-indigo-300">
          {STATE_LABEL[status.state] ?? status.state}
        </span>
      </div>
      <div className="flex items-center justify-between gap-3">
        <span className="shrink-0 text-slate-600 dark:text-slate-400">待推送变更</span>
        <span className="shrink-0 font-mono tabular-nums text-slate-900 dark:text-slate-100">
          {status.pendingCount}
        </span>
      </div>
      {status.lastSyncAtMs > 0 && (
        <div className="flex items-center justify-between gap-3">
          <span className="shrink-0 text-slate-600 dark:text-slate-400">上次同步</span>
          <span className="shrink-0 tabular-nums text-slate-700 dark:text-slate-300">
            {formatSyncTimestamp(status.lastSyncAtMs)}
          </span>
        </div>
      )}
    </div>
  );
}

export function SyncStatusPanel({ status, busy, err, onSyncNow, onLogout }: SyncStatusPanelProps) {
  const errorMessage = err || status.lastError;
  return (
    <div className="space-y-4">
      <StatusMetaCard status={status} />

      {status.insecureHttpWarning && (
        <div role="status" aria-live="polite" className="rounded-xl border border-amber-300 bg-amber-50 p-3 text-xs leading-relaxed text-amber-900 dark:border-amber-800 dark:bg-amber-950/50 dark:text-amber-200">
          当前通过明文 <span translate="no">HTTP</span> 连接远端服务器，账号与任务数据在公网传输存在泄露风险，建议启用 <span translate="no">HTTPS</span> 反向代理。
        </div>
      )}

      {errorMessage && (
        <div role="alert" aria-live="assertive" className="rounded-xl border border-rose-200 bg-rose-50 p-3 text-xs leading-relaxed text-rose-800 break-words dark:border-rose-900/60 dark:bg-rose-950/50 dark:text-rose-200">
          {errorMessage}
        </div>
      )}

      <div className="flex items-center gap-2">
        <button type="button" disabled={busy} onClick={() => void onSyncNow()} className="min-h-11 flex-1 rounded-xl bg-indigo-600 px-4 py-2.5 text-sm font-medium text-white transition-colors hover:bg-indigo-700 active:bg-indigo-800 disabled:opacity-50">
          {busy ? "同步中…" : "立即同步"}
        </button>
        <button type="button" disabled={busy} onClick={() => void onLogout()} className="min-h-11 rounded-xl border border-slate-200 bg-white px-4 py-2.5 text-sm font-medium text-slate-700 transition-colors hover:bg-slate-100 active:bg-slate-200 disabled:opacity-50 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-200 dark:hover:bg-slate-800">
          退出登录
        </button>
      </div>
      <p className="text-xs text-slate-600 dark:text-slate-400">
        退出登录不会删除本机 SQLite 中的任何任务，仅清除系统安全钥匙串中的同步凭据。
      </p>
    </div>
  );
}
