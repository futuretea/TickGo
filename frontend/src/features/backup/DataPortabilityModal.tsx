import { useEffect, useId, useRef, useState, type ChangeEvent } from "react";
import {
  AppService,
  type AppInfo,
  type ExportResult,
  type ImportConflictMode,
  type ImportResult,
} from "../../generated/mygo";
import { ArchiveBoxIcon, CloseIcon } from "../../components/Icons";
import { useDialogA11y } from "../../hooks/useDialogA11y";
import { formatSyncTimestamp } from "../../lib/date";
import { formatUserError } from "../../lib/errors";

const MAX_IMPORT_FILE_BYTES = 32 * 1024 * 1024;
const SUPPORTED_BACKUP_VERSION = 1;

interface PendingImportPreview {
  filename: string;
  raw: string;
  exportedAtMs?: number;
  listsCount: number;
  tagsCount: number;
  tasksCount: number;
  subtasksCount: number;
  focusCount: number;
}

function arrayFieldLength(obj: Record<string, unknown>, key: string): number {
  const val = obj[key];
  return Array.isArray(val) ? val.length : 0;
}

export function parseBackupPreview(raw: string, filename: string): PendingImportPreview {
  let parsed: unknown;
  try {
    parsed = JSON.parse(raw);
  } catch {
    throw new Error("invalid backup snapshot: decode JSON");
  }
  if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) {
    throw new Error("invalid backup snapshot: root must be a JSON object");
  }
  const obj = parsed as Record<string, unknown>;
  if (obj.version !== SUPPORTED_BACKUP_VERSION) {
    throw new Error(`unsupported snapshot version ${String(obj.version ?? "unknown")}`);
  }
  const exportedAtMs = typeof obj.exportedAtMs === "number" && obj.exportedAtMs > 0 ? obj.exportedAtMs : undefined;
  return {
    filename,
    raw,
    exportedAtMs,
    listsCount: arrayFieldLength(obj, "lists"),
    tagsCount: arrayFieldLength(obj, "tags"),
    tasksCount: arrayFieldLength(obj, "tasks"),
    subtasksCount: arrayFieldLength(obj, "subtasks"),
    focusCount: arrayFieldLength(obj, "focusSessions"),
  };
}

export interface PortabilityClient {
  exportData: () => Promise<ExportResult>;
  importData: (rawJSON: string, mode: ImportConflictMode) => Promise<ImportResult>;
}

interface DataPortabilityModalProps {
  open: boolean;
  appInfo: AppInfo | null;
  client?: PortabilityClient;
  downloadFile?: (filename: string, content: string) => void;
  onClose: () => void;
  onImported: (summary: string) => void;
}

export function buildBackupFilename(exportedAtMs: number): string {
  const d = new Date(exportedAtMs);
  const pad = (n: number) => String(n).padStart(2, "0");
  return `tickgo-backup-${d.getFullYear()}${pad(d.getMonth() + 1)}${pad(d.getDate())}-${pad(d.getHours())}${pad(d.getMinutes())}${pad(d.getSeconds())}.json`;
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

export function formatImportSummary(res: ImportResult): string {
  const imported =
    res.listsImported +
    res.tagsImported +
    res.tasksImported +
    res.subtasksImported +
    res.taskTagsImported +
    res.focusImported;
  const skipped =
    res.listsSkipped +
    res.tagsSkipped +
    res.tasksSkipped +
    res.subtasksSkipped +
    res.taskTagsSkipped +
    res.focusSkipped;
  if (imported === 0) {
    return `导入完成：未新增记录（已跳过 ${skipped} 条已存在条目）`;
  }
  return `导入完成：任务 ${res.tasksImported} 条、清单 ${res.listsImported} 个、标签 ${res.tagsImported} 个、子任务 ${res.subtasksImported} 条、专注 ${res.focusImported} 条（跳过 ${skipped} 条）`;
}

function formatExportSummary(res: ExportResult, filename: string): string {
  return `已导出 ${filename}（清单 ${res.listsCount}、标签 ${res.tagsCount}、任务 ${res.tasksCount}、子任务 ${res.subtasksCount}、专注 ${res.focusCount}）`;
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
        导出所有活跃清单、标签、任务（含时间块与重复规则）、子任务及专注统计。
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
        选择文件后会先校验格式并展示待导入摘要，确认后才会写入本地并加入云同步队列。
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
        {importing ? "导入中…" : pendingImport ? "重新选择 JSON 文件" : "选择 JSON 文件并导入"}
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

async function readAndPreviewBackupFile(file: File): Promise<{ preview?: PendingImportPreview; error?: string }> {
  if (file.size > MAX_IMPORT_FILE_BYTES) {
    return { error: "导入失败：备份文件超出 32 MB 上限。" };
  }
  try {
    const text = await file.text();
    return { preview: parseBackupPreview(text, file.name) };
  } catch (parseErr) {
    return { error: formatUserError("导入备份失败", parseErr) };
  }
}

function usePortabilityController(
  open: boolean,
  client: PortabilityClient,
  downloadFile: (filename: string, content: string) => void,
  onImported: (summary: string) => void
) {
  const [mode, setMode] = useState<ImportConflictMode>("skip");
  const [busyAction, setBusyAction] = useState<"export" | "import" | null>(null);
  const [pendingImport, setPendingImport] = useState<PendingImportPreview | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const [exportNotice, setExportNotice] = useState<string | null>(null);
  const [importNotice, setImportNotice] = useState<string | null>(null);
  const busy = busyAction !== null;

  useEffect(() => {
    if (!open) return;
    setErr(null);
    setExportNotice(null);
    setImportNotice(null);
    setPendingImport(null);
    setMode("skip");
  }, [open]);

  const handleExport = async () => {
    if (busy) return;
    setBusyAction("export");
    setErr(null);
    setExportNotice(null);
    try {
      const res = await client.exportData();
      const filename = buildBackupFilename(res.exportedAtMs);
      downloadFile(filename, res.json);
      setExportNotice(formatExportSummary(res, filename));
    } catch (e) {
      setErr(formatUserError("导出备份失败", e));
    } finally {
      setBusyAction(null);
    }
  };

  const handleFileSelected = async (e: ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    e.target.value = "";
    if (!file || busy) return;
    setErr(null);
    setImportNotice(null);
    const outcome = await readAndPreviewBackupFile(file);
    setPendingImport(outcome.preview ?? null);
    if (outcome.error) setErr(outcome.error);
  };

  const handleConfirmImport = async () => {
    if (!pendingImport || busy) return;
    setBusyAction("import");
    setErr(null);
    setImportNotice(null);
    try {
      const res = await client.importData(pendingImport.raw, mode);
      const summary = formatImportSummary(res);
      setPendingImport(null);
      setImportNotice(summary);
      onImported(summary);
    } catch (e) {
      setErr(formatUserError("导入备份失败", e));
    } finally {
      setBusyAction(null);
    }
  };

  return {
    mode, setMode, busy, busyAction, pendingImport,
    clearPendingImport: () => setPendingImport(null),
    err, exportNotice, importNotice,
    handleExport, handleFileSelected, handleConfirmImport,
  };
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
          <ExportSection appInfo={appInfo} busy={c.busy} exporting={c.busyAction === "export"} exportNotice={c.exportNotice} onExport={() => void c.handleExport()} />
          <ImportSection
            mode={c.mode}
            busy={c.busy}
            importing={c.busyAction === "import"}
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
