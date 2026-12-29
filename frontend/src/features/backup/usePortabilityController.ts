import { useEffect, useRef, useState, type ChangeEvent } from "react";
import type { ExportResult, ImportConflictMode, ImportResult } from "../../generated/mygo";
import { formatUserError } from "../../lib/errors";

const MAX_IMPORT_FILE_BYTES = 32 * 1024 * 1024;
const SUPPORTED_BACKUP_VERSION = 1;

export interface PendingImportPreview {
  filename: string;
  raw: string;
  exportedAtMs?: number;
  listsCount: number;
  tagsCount: number;
  tasksCount: number;
  subtasksCount: number;
  focusCount: number;
}

export interface PortabilityClient {
  exportData: () => Promise<ExportResult>;
  importData: (rawJSON: string, mode: ImportConflictMode) => Promise<ImportResult>;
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

export function buildBackupFilename(exportedAtMs: number): string {
  const d = new Date(exportedAtMs);
  const pad = (n: number) => String(n).padStart(2, "0");
  return `tickgo-backup-${d.getFullYear()}${pad(d.getMonth() + 1)}${pad(d.getDate())}-${pad(d.getHours())}${pad(d.getMinutes())}${pad(d.getSeconds())}.json`;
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

export function formatExportSummary(res: ExportResult, filename: string): string {
  return `已导出 ${filename}（清单 ${res.listsCount}、标签 ${res.tagsCount}、任务 ${res.tasksCount}、子任务 ${res.subtasksCount}、专注 ${res.focusCount}）`;
}

async function readAndPreviewBackupFile(file: File): Promise<{ preview?: PendingImportPreview; error?: string }> {
  try {
    const text = await file.text();
    return { preview: parseBackupPreview(text, file.name) };
  } catch (parseErr) {
    return { error: formatUserError("导入备份失败", parseErr) };
  }
}

interface PortabilityRuntime {
  mounted: boolean;
  openSession: number;
  readSeq: number;
  opSeq: number;
  busy: boolean;
  pendingImport: PendingImportPreview | null;
  mode: ImportConflictMode;
  downloadFile: (filename: string, content: string) => void;
  onImported: (summary: string) => void;
}

interface PortabilityHost {
  client: PortabilityClient;
  rt: PortabilityRuntime;
  setBusyAction: (next: "export" | "import" | null) => void;
  setReadingFile: (next: boolean) => void;
  setPending: (next: PendingImportPreview | null) => void;
  setErr: (next: string | null) => void;
  setExportNotice: (next: string | null) => void;
  setImportNotice: (next: string | null) => void;
}

function isSessionActive(rt: PortabilityRuntime, session: number): boolean {
  return rt.mounted && rt.openSession === session;
}

function cancelPendingRead(host: PortabilityHost): void {
  host.rt.readSeq += 1;
  host.setReadingFile(false);
}

function releaseBusy(host: PortabilityHost, opSeq: number): void {
  if (host.rt.opSeq === opSeq) {
    host.rt.busy = false;
    if (host.rt.mounted) host.setBusyAction(null);
  }
}

async function runExport(host: PortabilityHost): Promise<void> {
  if (host.rt.busy) return;
  cancelPendingRead(host);
  host.rt.busy = true;
  const opSeq = ++host.rt.opSeq;
  const session = host.rt.openSession;
  host.setBusyAction("export");
  host.setErr(null);
  host.setExportNotice(null);
  try {
    const res = await host.client.exportData();
    if (!isSessionActive(host.rt, session)) return;
    const filename = buildBackupFilename(res.exportedAtMs);
    host.rt.downloadFile(filename, res.json);
    host.setExportNotice(formatExportSummary(res, filename));
  } catch (e) {
    if (isSessionActive(host.rt, session)) host.setErr(formatUserError("导出备份失败", e));
  } finally {
    releaseBusy(host, opSeq);
  }
}

async function runFileSelection(host: PortabilityHost, file: File): Promise<void> {
  if (host.rt.busy) return;
  cancelPendingRead(host);
  host.setPending(null);
  host.setErr(null);
  host.setImportNotice(null);
  if (file.size > MAX_IMPORT_FILE_BYTES) {
    host.setErr("导入失败：备份文件超出 32 MB 上限。");
    return;
  }
  const session = host.rt.openSession;
  const seq = host.rt.readSeq;
  host.setReadingFile(true);
  const outcome = await readAndPreviewBackupFile(file);
  if (!isSessionActive(host.rt, session) || host.rt.readSeq !== seq) return;
  host.setReadingFile(false);
  host.setPending(outcome.preview ?? null);
  if (outcome.error) host.setErr(outcome.error);
}

async function runConfirmImport(host: PortabilityHost): Promise<void> {
  const pending = host.rt.pendingImport;
  if (!pending || host.rt.busy) return;
  cancelPendingRead(host);
  host.rt.busy = true;
  const opSeq = ++host.rt.opSeq;
  const session = host.rt.openSession;
  host.setBusyAction("import");
  host.setErr(null);
  host.setImportNotice(null);
  try {
    const res = await host.client.importData(pending.raw, host.rt.mode);
    const summary = formatImportSummary(res);
    if (isSessionActive(host.rt, session)) {
      host.setPending(null);
      host.setImportNotice(summary);
    }
    if (host.rt.mounted) host.rt.onImported(summary);
  } catch (e) {
    if (isSessionActive(host.rt, session)) host.setErr(formatUserError("导入备份失败", e));
  } finally {
    releaseBusy(host, opSeq);
  }
}

export function usePortabilityController(
  open: boolean,
  client: PortabilityClient,
  downloadFile: (filename: string, content: string) => void,
  onImported: (summary: string) => void
) {
  const [mode, setMode] = useState<ImportConflictMode>("skip");
  const [busyAction, setBusyAction] = useState<"export" | "import" | null>(null);
  const [readingFile, setReadingFile] = useState(false);
  const [pendingImport, setPendingImport] = useState<PendingImportPreview | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const [exportNotice, setExportNotice] = useState<string | null>(null);
  const [importNotice, setImportNotice] = useState<string | null>(null);

  const rtRef = useRef<PortabilityRuntime>({
    mounted: true, openSession: 0, readSeq: 0, opSeq: 0, busy: false,
    pendingImport: null, mode: "skip", downloadFile, onImported,
  });
  rtRef.current.downloadFile = downloadFile;
  rtRef.current.onImported = onImported;

  useEffect(() => {
    const rt = rtRef.current;
    rt.mounted = true;
    return () => {
      rt.mounted = false;
      rt.readSeq += 1;
    };
  }, []);

  useEffect(() => {
    const rt = rtRef.current;
    rt.openSession += 1;
    rt.readSeq += 1;
    rt.pendingImport = null;
    rt.mode = "skip";
    setReadingFile(false);
    setPendingImport(null);
    setMode("skip");
    setErr(null);
    setExportNotice(null);
    setImportNotice(null);
  }, [open]);

  const setPending = (next: PendingImportPreview | null) => {
    rtRef.current.pendingImport = next;
    setPendingImport(next);
  };
  const setImportMode = (next: ImportConflictMode) => {
    rtRef.current.mode = next;
    setMode(next);
  };
  const host: PortabilityHost = {
    client, rt: rtRef.current, setBusyAction, setReadingFile, setPending, setErr, setExportNotice, setImportNotice,
  };

  return {
    mode, setMode: setImportMode, busy: busyAction !== null, busyAction, readingFile, pendingImport,
    clearPendingImport: () => { cancelPendingRead(host); setPending(null); },
    err, exportNotice, importNotice,
    handleExport: () => runExport(host),
    handleFileSelected: (e: ChangeEvent<HTMLInputElement>) => {
      const file = e.target.files?.[0];
      e.target.value = "";
      return file ? runFileSelection(host, file) : Promise.resolve();
    },
    handleConfirmImport: () => runConfirmImport(host),
  };
}
