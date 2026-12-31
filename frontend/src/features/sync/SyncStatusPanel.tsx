import type { Status as SyncStatus } from "../../generated/mygo";
import { formatSyncTimestamp } from "../../lib/date";
import { formatSyncError } from "../../lib/errors";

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
    <dl className="divide-y divide-[var(--border-subtle)] rounded-xl border border-[var(--border-default)] bg-[var(--bg-canvas)] px-3.5 text-xs">
      <div className="flex items-center justify-between gap-3 py-2.5">
        <dt className="shrink-0 text-[var(--text-secondary)]">账号</dt>
        <dd className="min-w-0 truncate font-medium text-[var(--text-primary)]">
          {status.userEmail || "已登录"}
        </dd>
      </div>
      <div className="flex items-center justify-between gap-3 py-2.5">
        <dt className="shrink-0 text-[var(--text-secondary)]">服务器</dt>
        <dd translate="no" title={status.serverUrl} className="min-w-0 truncate font-mono text-[var(--text-primary)]">
          {status.serverUrl}
        </dd>
      </div>
      <div className="flex items-center justify-between gap-3 py-2.5">
        <dt className="shrink-0 text-[var(--text-secondary)]">同步状态</dt>
        <dd className="shrink-0 font-medium text-[var(--accent-text)]">
          {STATE_LABEL[status.state] ?? status.state}
        </dd>
      </div>
      <div className="flex items-center justify-between gap-3 py-2.5">
        <dt className="shrink-0 text-[var(--text-secondary)]">待推送变更</dt>
        <dd className="shrink-0 font-medium tabular-nums text-[var(--text-primary)]">
          {status.pendingCount}
        </dd>
      </div>
      {status.lastSyncAtMs > 0 && (
        <div className="flex items-center justify-between gap-3 py-2.5">
          <dt className="shrink-0 text-[var(--text-secondary)]">上次同步</dt>
          <dd className="shrink-0 tabular-nums text-[var(--text-secondary)]">
            {formatSyncTimestamp(status.lastSyncAtMs)}
          </dd>
        </div>
      )}
    </dl>
  );
}

export function SyncStatusPanel({ status, busy, err, onSyncNow, onLogout }: SyncStatusPanelProps) {
  const errorMessage = err || (status.lastError ? formatSyncError(status.lastError) : null);
  return (
    <div className="space-y-4">
      <StatusMetaCard status={status} />

      {status.insecureHttpWarning && (
        <div role="status" aria-live="polite" className="rounded-xl border border-amber-500/30 bg-[var(--status-warning-soft)] p-3 text-xs leading-relaxed text-[var(--status-warning-text)]">
          当前通过明文 <span translate="no">HTTP</span> 连接远端服务器，账号与任务数据在公网传输存在泄露风险，建议启用 <span translate="no">HTTPS</span> 反向代理。
        </div>
      )}

      {errorMessage && (
        <div role="alert" aria-live="assertive" className="rounded-xl border border-[var(--status-danger-border)] bg-[var(--status-danger-soft)] p-3 text-xs leading-relaxed text-[var(--status-danger-text)] break-words">
          {errorMessage}
        </div>
      )}

      <div className="flex items-center gap-2">
        <button type="button" disabled={busy} onClick={() => void onSyncNow()} className="tg-btn-primary min-h-11 flex-1 rounded-xl px-4 py-2.5 text-sm font-medium disabled:opacity-50">
          {busy ? "同步中…" : "立即同步"}
        </button>
        <button type="button" disabled={busy} onClick={() => void onLogout()} className="tg-btn-secondary min-h-11 rounded-xl px-4 py-2.5 text-sm font-medium disabled:opacity-50">
          退出登录
        </button>
      </div>
      <p className="text-xs leading-relaxed text-[var(--text-tertiary)]">
        退出登录不会删除本机已保存的任何任务，仅清除本机系统钥匙串中的同步凭据。
      </p>
    </div>
  );
}
