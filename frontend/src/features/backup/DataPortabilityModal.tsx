import { useEffect, useId, useRef, useState, type ChangeEvent } from "react";
import { AppService, type AppInfo, type ImportConflictMode } from "../../generated/mygo";
import { ArchiveBoxIcon, CloseIcon } from "../../components/Icons";
import { useDialogA11y } from "../../hooks/useDialogA11y";
import { copyToClipboard } from "../../lib/clipboard";
import { formatSyncTimestamp } from "../../lib/date";
import {
  usePortabilityController,
  type PendingImportPreview,
  type PortabilityClient,
} from "./usePortabilityController";

export {
  buildBackupFilename,
  formatImportSummary,
  parseBackupPreview,
  type PortabilityClient,
} from "./usePortabilityController";

interface DataPortabilityModalProps {
  open: boolean;
  appInfo: AppInfo | null;
  client?: PortabilityClient;
  downloadFile?: (filename: string, content: string) => void;
  onClose: () => void;
  onImported: (summary: string) => void;
}

function triggerJsonDownload(filename: string, content: string): void {
  const blob = new Blob([content], { type: "application/json;charset=utf-8" });
  const url = URL.createObjectURL(blob);
  const anchor = document.createElement("a");
  anchor.href = url;
  anchor.download = filename;
  anchor.style.display = "none";
  document.body.appendChild(anchor);
  anchor.click();
  anchor.remove();
  window.setTimeout(() => URL.revokeObjectURL(url), 1000);
}

function ModalHeader({ titleId, busy, onClose }: { titleId: string; busy: boolean; onClose: () => void }) {
  return (
    <div className="mb-4 flex items-center justify-between gap-2">
      <div className="flex min-w-0 items-center gap-2.5">
        <span className="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg bg-[var(--accent-soft)] text-[var(--accent-text)]">
          <ArchiveBoxIcon className="h-4.5 w-4.5" />
        </span>
        <div className="min-w-0">
          <h2 id={titleId} className="truncate text-[15px] font-semibold tracking-tight text-[var(--text-primary)] text-balance">
            本地数据备份
          </h2>
          <p className="truncate text-xs text-[var(--text-tertiary)]">
            标准 JSON 快照导出与非破坏性导入
          </p>
        </div>
      </div>
      <button
        type="button"
        disabled={busy}
        onClick={onClose}
        aria-label="关闭本地数据备份"
        className="tg-btn-ghost flex h-10 w-10 shrink-0 items-center justify-center rounded-lg disabled:opacity-50"
      >
        <CloseIcon className="h-4 w-4" />
      </button>
    </div>
  );
}

function LocalDBPathSection({ dbPath }: { dbPath?: string }) {
  const [copyState, setCopyState] = useState<"idle" | "copied" | "failed">("idle");
  const mountedRef = useRef(true);
  const timerRef = useRef<number | null>(null);

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
      if (timerRef.current !== null) window.clearTimeout(timerRef.current);
    };
  }, []);

  if (!dbPath) return null;

  const clearTimer = () => {
    if (timerRef.current !== null) {
      window.clearTimeout(timerRef.current);
      timerRef.current = null;
    }
  };

  const handleCopy = async () => {
    clearTimer();
    try {
      await copyToClipboard(dbPath);
      if (!mountedRef.current) return;
      setCopyState("copied");
      timerRef.current = window.setTimeout(() => {
        timerRef.current = null;
        if (mountedRef.current) setCopyState("idle");
      }, 2000);
    } catch {
      if (mountedRef.current) setCopyState("failed");
    }
  };

  return (
    <section aria-label="本机数据库位置" className="space-y-2 rounded-xl border border-[var(--border-default)] bg-[var(--bg-canvas)] p-3.5">
      <div className="flex items-center justify-between gap-2">
        <h3 className="text-xs font-semibold text-[var(--text-primary)]">本机数据库位置（SQLite）</h3>
        <button
          type="button"
          onClick={() => void handleCopy()}
          className="tg-btn-secondary min-h-10 shrink-0 rounded-lg px-2.5 text-[11px] font-medium sm:min-h-8"
        >
          {copyState === "copied" ? "已复制路径" : "复制路径"}
        </button>
      </div>
      <code
        translate="no"
        className="block rounded-lg border border-[var(--border-subtle)] bg-[var(--bg-surface)] px-2.5 py-2 font-mono text-[11px] leading-relaxed text-[var(--text-primary)] break-all select-all"
      >
        {dbPath}
      </code>
      {copyState === "failed" && (
        <p role="status" className="text-[11px] text-[var(--status-warning-text)]">
          当前环境无法写入剪贴板，请直接选中上方路径手动复制。
        </p>
      )}
      <p className="text-[11px] leading-relaxed text-[var(--text-tertiary)]">
        待办、清单与专注记录默认保存在本机此文件内，无需账号或联网即可离线使用。
      </p>
    </section>
  );
}

function ExportSection({
  appInfo,
  busy,
  exporting,
  exportNotice,
  onExport,
}: {
  appInfo: AppInfo | null;
  busy: boolean;
  exporting: boolean;
  exportNotice: string | null;
  onExport: () => void;
}) {
  return (
    <section aria-label="导出 JSON 备份" className="space-y-2.5 rounded-xl border border-[var(--border-default)] bg-[var(--bg-canvas)] p-3.5">
      <div className="flex items-center justify-between gap-2">
        <h3 className="text-xs font-semibold text-[var(--text-primary)]">导出 JSON 备份</h3>
        {appInfo && (
          <span className="text-[11px] tabular-nums text-[var(--text-tertiary)]">
            {appInfo.stats.listsCount} 清单 · {appInfo.stats.tasksCount} 任务
          </span>
        )}
      </div>
      <p className="text-xs leading-relaxed text-[var(--text-secondary)]">
        导出全部清单、标签、任务（含已完成、不做了、时间块与重复规则）、子任务及专注统计。
        不包含账号密码、云同步令牌与 AI API 密钥。
      </p>
      <button
        type="button"
        disabled={busy}
        onClick={onExport}
        className="tg-btn-primary min-h-10 w-full rounded-xl px-4 py-2 text-xs font-medium disabled:opacity-50"
      >
        {exporting ? "导出中…" : "导出 JSON 备份"}
      </button>
      {exportNotice && (
        <p role="status" aria-live="polite" className="text-xs leading-relaxed text-[var(--status-success-text)]">
          {exportNotice}
        </p>
      )}
    </section>
  );
}

function PendingImportPreviewCard({
  pending,
  mode,
  busy,
  importing,
  onCancel,
  onConfirm,
}: {
  pending: PendingImportPreview;
  mode: ImportConflictMode;
  busy: boolean;
  importing: boolean;
  onCancel: () => void;
  onConfirm: () => void;
}) {
  const isOverwrite = mode === "overwrite";
  return (
    <div className="tg-panel-enter space-y-2.5 rounded-xl border border-[var(--border-strong)] bg-[var(--bg-surface)] p-3 text-xs">
      <div className="space-y-1">
        <div className="flex items-center justify-between gap-2">
          <span className="truncate font-semibold text-[var(--text-primary)]">{pending.filename}</span>
          {pending.exportedAtMs && (
            <span className="shrink-0 text-[11px] tabular-nums text-[var(--text-tertiary)]">
              {formatSyncTimestamp(pending.exportedAtMs)}
            </span>
          )}
        </div>
        <p className="tabular-nums text-[var(--text-secondary)]">
          包含 {pending.tasksCount} 条任务 · {pending.listsCount} 个清单 · {pending.tagsCount} 个标签 · {pending.subtasksCount} 条子任务 · {pending.focusCount} 条专注
        </p>
      </div>
      {isOverwrite && (
        <div
          role="note"
          className="rounded-lg border border-amber-500/30 bg-[var(--status-warning-soft)] px-2.5 py-2 leading-relaxed text-[var(--status-warning-text)]"
        >
          覆盖模式将直接覆盖本机同 ID 记录且无法一键撤销；备份文件之外的本地任务不会被删除。
        </div>
      )}
      <div className="flex items-center justify-end gap-2">
        <button
          type="button"
          disabled={busy}
          onClick={onCancel}
          className="tg-btn-secondary min-h-10 rounded-lg px-3 text-xs font-medium disabled:opacity-50"
        >
          取消
        </button>
        <button
          type="button"
          disabled={busy}
          onClick={onConfirm}
          className={`min-h-10 rounded-lg px-3.5 text-xs font-semibold disabled:opacity-50 ${
            isOverwrite
              ? "bg-[var(--status-danger)] text-white transition-colors hover:bg-[var(--status-danger-hover)]"
              : "tg-btn-primary"
          }`}
        >
          {importing ? "导入中…" : isOverwrite ? "确认覆盖导入" : "确认导入"}
        </button>
      </div>
    </div>
  );
}

function ConflictModeToggle({
  mode,
  busy,
  onChange,
}: {
  mode: ImportConflictMode;
  busy: boolean;
  onChange: (m: ImportConflictMode) => void;
}) {
  return (
    <div role="group" aria-label="同 ID 冲突策略" className="grid grid-cols-2 gap-1.5 rounded-lg bg-[var(--bg-surface-muted)] p-1">
      {(
        [
          { value: "skip", label: "保留本地已有（推荐）" },
          { value: "overwrite", label: "覆盖同 ID 记录" },
        ] as const
      ).map((opt) => {
        const active = mode === opt.value;
        return (
          <button
            key={opt.value}
            type="button"
            disabled={busy}
            aria-pressed={active}
            onClick={() => onChange(opt.value)}
            className={`min-h-10 rounded-md px-2 py-1 text-xs font-medium transition-colors ${
              active
                ? "bg-[var(--bg-surface)] text-[var(--accent-text)] shadow-[var(--shadow-control)]"
                : "text-[var(--text-secondary)] hover:text-[var(--text-primary)]"
            }`}
          >
            {opt.label}
          </button>
        );
      })}
    </div>
  );
}

function ImportSection({
  mode,
  busy,
  importing,
  readingFile,
  pendingImport,
  importNotice,
  fileInputRef,
  onModeChange,
  onFileSelected,
  onCancelPending,
  onConfirmImport,
}: {
  mode: ImportConflictMode;
  busy: boolean;
  importing: boolean;
  readingFile: boolean;
  pendingImport: PendingImportPreview | null;
  importNotice: string | null;
  fileInputRef: React.RefObject<HTMLInputElement | null>;
  onModeChange: (m: ImportConflictMode) => void;
  onFileSelected: (e: ChangeEvent<HTMLInputElement>) => void;
  onCancelPending: () => void;
  onConfirmImport: () => void;
}) {
  return (
    <section aria-label="导入 JSON 备份" className="space-y-3 rounded-xl border border-[var(--border-default)] bg-[var(--bg-canvas)] p-3.5">
      <h3 className="text-xs font-semibold text-[var(--text-primary)]">导入 JSON 备份</h3>
      <ConflictModeToggle mode={mode} busy={busy} onChange={onModeChange} />
      <p className="text-xs leading-relaxed text-[var(--text-secondary)]">
        导入不会删除备份文件之外的本地任务；选择文件后会先校验格式并展示待导入摘要，确认后写入本地（若已开启云同步将自动加入同步队列）。
      </p>
      <input
        ref={fileInputRef}
        type="file"
        accept=".json,application/json"
        aria-label="选择 JSON 备份文件"
        tabIndex={-1}
        disabled={busy}
        onChange={onFileSelected}
        className="hidden"
      />
      <button
        type="button"
        disabled={busy}
        onClick={() => fileInputRef.current?.click()}
        className="tg-btn-secondary min-h-10 w-full rounded-xl px-4 py-2 text-xs font-medium disabled:opacity-50"
      >
        {importing ? "导入中…" : readingFile ? "读取中…" : pendingImport ? "重新选择 JSON 文件" : "选择 JSON 文件并导入"}
      </button>
      {pendingImport && (
        <PendingImportPreviewCard
          pending={pendingImport}
          mode={mode}
          busy={busy}
          importing={importing}
          onCancel={onCancelPending}
          onConfirm={onConfirmImport}
        />
      )}
      {importNotice && (
        <p role="status" aria-live="polite" className="text-xs leading-relaxed text-[var(--status-success-text)]">
          {importNotice}
        </p>
      )}
    </section>
  );
}

export interface BackupSettingsContentProps {
  active: boolean;
  appInfo: AppInfo | null;
  client?: PortabilityClient;
  downloadFile?: (filename: string, content: string) => void;
  onImported: (summary: string) => void;
  onBusyChange?: (busy: boolean) => void;
}

export function BackupSettingsContent({
  active,
  appInfo,
  client = AppService,
  downloadFile = triggerJsonDownload,
  onImported,
  onBusyChange,
}: BackupSettingsContentProps) {
  const fileInputRef = useRef<HTMLInputElement | null>(null);
  const onBusyChangeRef = useRef(onBusyChange);
  onBusyChangeRef.current = onBusyChange;
  const c = usePortabilityController(active, client, downloadFile, onImported);

  useEffect(() => {
    onBusyChange?.(active && c.busy);
  }, [active, c.busy, onBusyChange]);

  useEffect(() => () => { onBusyChangeRef.current?.(false); }, []);

  return (
    <div className="space-y-3.5">
      {c.err && (
        <div
          role="alert"
          aria-live="assertive"
          className="rounded-xl border border-[var(--status-danger-border)] bg-[var(--status-danger-soft)] p-3 text-xs leading-relaxed text-[var(--status-danger-text)] break-words"
        >
          {c.err}
        </div>
      )}
      <LocalDBPathSection dbPath={appInfo?.dbPath} />
      <ExportSection appInfo={appInfo} busy={c.busy} exporting={c.busyAction === "export"} exportNotice={c.exportNotice} onExport={() => void c.handleExport()} />
      <ImportSection
        mode={c.mode}
        busy={c.busy}
        importing={c.busyAction === "import"}
        readingFile={c.readingFile}
        pendingImport={c.pendingImport}
        importNotice={c.importNotice}
        fileInputRef={fileInputRef}
        onModeChange={c.setMode}
        onFileSelected={(e) => void c.handleFileSelected(e)}
        onCancelPending={c.clearPendingImport}
        onConfirmImport={() => void c.handleConfirmImport()}
      />
    </div>
  );
}

export function DataPortabilityModal({
  open,
  appInfo,
  client = AppService,
  downloadFile = triggerJsonDownload,
  onClose,
  onImported,
}: DataPortabilityModalProps) {
  const fileInputRef = useRef<HTMLInputElement | null>(null);
  const titleId = useId();
  const c = usePortabilityController(open, client, downloadFile, onImported);
  const dialogRef = useDialogA11y(open, onClose, undefined, c.busy);

  if (!open) return null;

  return (
    <div
      className="tg-scrim-enter safe-p-modal fixed inset-0 z-[var(--z-modal)] flex items-center justify-center bg-[var(--bg-scrim)] px-4 backdrop-blur-[2px]"
      onClick={(e) => {
        if (e.target === e.currentTarget && !c.busy) onClose();
      }}
    >
      <div
        ref={dialogRef}
        role="dialog"
        aria-modal="true"
        aria-labelledby={titleId}
        tabIndex={-1}
        className="tg-dialog-enter max-h-[90dvh] w-full max-w-md overflow-y-auto overscroll-contain rounded-2xl border border-[var(--border-default)] bg-[var(--bg-floating)] p-5 shadow-[var(--shadow-floating)]"
      >
        <ModalHeader titleId={titleId} busy={c.busy} onClose={onClose} />
        <div className="space-y-3.5">
          {c.err && (
            <div
              role="alert"
              aria-live="assertive"
              className="rounded-xl border border-[var(--status-danger-border)] bg-[var(--status-danger-soft)] p-3 text-xs leading-relaxed text-[var(--status-danger-text)] break-words"
            >
              {c.err}
            </div>
          )}
          <LocalDBPathSection dbPath={appInfo?.dbPath} />
          <ExportSection appInfo={appInfo} busy={c.busy} exporting={c.busyAction === "export"} exportNotice={c.exportNotice} onExport={() => void c.handleExport()} />
          <ImportSection
            mode={c.mode}
            busy={c.busy}
            importing={c.busyAction === "import"}
            readingFile={c.readingFile}
            pendingImport={c.pendingImport}
            importNotice={c.importNotice}
            fileInputRef={fileInputRef}
            onModeChange={c.setMode}
            onFileSelected={(e) => void c.handleFileSelected(e)}
            onCancelPending={c.clearPendingImport}
            onConfirmImport={() => void c.handleConfirmImport()}
          />
        </div>
      </div>
    </div>
  );
}
