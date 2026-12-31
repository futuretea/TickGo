import { StrictMode } from "react";
import { describe, expect, mock, test } from "bun:test";
import { act, fireEvent, render, waitFor } from "@testing-library/react";
import type { AppInfo, ExportResult, ImportConflictMode, ImportResult } from "../../generated/mygo";
import { formatUserError } from "../../lib/errors";
import {
  buildBackupFilename,
  DataPortabilityModal,
  formatImportSummary,
  type PortabilityClient,
} from "./DataPortabilityModal";

const sampleInfo: AppInfo = {
  name: "TickGo",
  version: "0.1.0",
  os: "darwin",
  arch: "arm64",
  goVersion: "go1.27.5",
  deviceId: "dev-1",
  dbPath: "/tmp/tickgo.db",
  schemaVersion: 4,
  stats: { listsCount: 2, tasksCount: 5, pendingOutbox: 0 },
};

describe("DataPortabilityModal export, import, and validation", () => {
  test("exports JSON backup with filename formatting and displays exported counts", async () => {
    const exportedAtMs = new Date(2026, 11, 28, 9, 5, 3).getTime();
    expect(buildBackupFilename(exportedAtMs)).toBe("tickgo-backup-20261228-090503.json");

    const exportRes: ExportResult = {
      version: 1,
      exportedAtMs,
      listsCount: 2,
      tagsCount: 3,
      tasksCount: 5,
      subtasksCount: 4,
      taskTagsCount: 2,
      focusCount: 1,
      json: '{"version":1,"lists":[],"tags":[],"tasks":[],"subtasks":[],"taskTags":[],"focusSessions":[]}\n',
    };
    const client: PortabilityClient = {
      exportData: mock(async () => exportRes),
      importData: mock(async () => ({
        mode: "skip",
        listsImported: 0, listsSkipped: 0, tagsImported: 0, tagsSkipped: 0,
        tasksImported: 0, tasksSkipped: 0, subtasksImported: 0, subtasksSkipped: 0,
        taskTagsImported: 0, taskTagsSkipped: 0, focusImported: 0, focusSkipped: 0,
      })),
    };

    const downloads: Array<{ filename: string; content: string }> = [];
    const view = render(
      <DataPortabilityModal
        open={true}
        appInfo={sampleInfo}
        client={client}
        downloadFile={(filename, content) => downloads.push({ filename, content })}
        onClose={() => {}}
        onImported={() => {}}
      />
    );
    expect(view.getByText("2 清单 · 5 任务")).toBeTruthy();
    expect(view.getByText("/tmp/tickgo.db")).toBeTruthy();
    expect(view.getByRole("button", { name: "复制路径" })).toBeTruthy();

    fireEvent.click(view.getByRole("button", { name: "导出 JSON 备份" }));
    await waitFor(() => {
      expect(view.getByRole("status").textContent).toContain("tickgo-backup-20261228-090503.json");
      expect(view.getByRole("status").textContent).toContain("任务 5");
    });
    expect(downloads).toEqual([{ filename: "tickgo-backup-20261228-090503.json", content: exportRes.json }]);
  });

  test("imports backup JSON with conflict mode toggle, surfaces friendly error on corrupt file, and rejects oversized files", async () => {
    const impRes: ImportResult = {
      mode: "overwrite",
      listsImported: 1,
      listsSkipped: 0,
      tagsImported: 1,
      tagsSkipped: 0,
      tasksImported: 2,
      tasksSkipped: 1,
      subtasksImported: 1,
      subtasksSkipped: 0,
      taskTagsImported: 1,
      taskTagsSkipped: 0,
      focusImported: 0,
      focusSkipped: 0,
    };
    expect(formatImportSummary({
      ...impRes,
      listsImported: 0, tagsImported: 0, tasksImported: 0,
      subtasksImported: 0, taskTagsImported: 0, tasksSkipped: 3,
    })).toContain("未新增记录");

    let call = 0;
    const importMock = mock(async (_raw: string, _mode: ImportConflictMode): Promise<ImportResult> => {
      call += 1;
      if (call === 1) return impRes;
      throw new Error("invalid backup snapshot: decode JSON");
    });
    const client: PortabilityClient = {
      exportData: mock(async () => ({
        version: 1, exportedAtMs: 0, listsCount: 0, tagsCount: 0,
        tasksCount: 0, subtasksCount: 0, taskTagsCount: 0, focusCount: 0, json: "{}",
      })),
      importData: importMock,
    };
    const onImported = mock(() => {});

    const view = render(
      <DataPortabilityModal open={true} appInfo={sampleInfo} client={client} onClose={() => {}} onImported={onImported} />
    );

    fireEvent.click(view.getByRole("button", { name: "覆盖同 ID 记录" }));
    const fileInput = view.getByLabelText("选择 JSON 备份文件") as HTMLInputElement;
    const validFile = new File(['{"version":1}'], "backup.json", { type: "application/json" });
    fireEvent.change(fileInput, { target: { files: [validFile] } });

    await waitFor(() => {
      expect(view.getByRole("button", { name: "确认覆盖导入" })).toBeTruthy();
    });
    expect(importMock).toHaveBeenCalledTimes(0);
    fireEvent.click(view.getByRole("button", { name: "确认覆盖导入" }));

    await waitFor(() => {
      expect(importMock).toHaveBeenCalledWith('{"version":1}', "overwrite");
      expect(onImported).toHaveBeenCalledTimes(1);
      expect(view.getByRole("status").textContent).toContain("任务 2 条");
    });

    // Cancelling preview does NOT call importData.
    fireEvent.change(fileInput, { target: { files: [new File(['{"version":1}'], "cancel-me.json", { type: "application/json" })] } });
    await waitFor(() => expect(view.getByRole("button", { name: "取消" })).toBeTruthy());
    fireEvent.click(view.getByRole("button", { name: "取消" }));
    expect(view.queryByRole("button", { name: "确认覆盖导入" })).toBeNull();
    expect(importMock).toHaveBeenCalledTimes(1);

    // Unsupported version fails fast in preview without calling importData.
    fireEvent.change(fileInput, { target: { files: [new File(['{"version":99}'], "v99.json", { type: "application/json" })] } });
    await waitFor(() => {
      expect(view.getByRole("alert").textContent).toContain("备份文件版本不受支持");
    });
    expect(importMock).toHaveBeenCalledTimes(1);

    const badFile = new File(["{bad"], "corrupt.json", { type: "application/json" });
    fireEvent.change(fileInput, { target: { files: [badFile] } });

    await waitFor(() => {
      expect(view.getByRole("alert").textContent).toContain("备份文件格式无效或已损坏");
    });

    // Backend validation error after confirmation still surfaces friendly alert.
    fireEvent.change(fileInput, { target: { files: [new File(['{"version":1,"tasks":[{"id":"bad"}]}'], "backend-reject.json", { type: "application/json" })] } });
    await waitFor(() => expect(view.getByRole("button", { name: "确认覆盖导入" })).toBeTruthy());
    fireEvent.click(view.getByRole("button", { name: "确认覆盖导入" }));
    await waitFor(() => {
      expect(view.getByRole("alert").textContent).toContain("备份文件格式无效或已损坏");
    });

    const hugeFile = { name: "huge.json", size: 33 * 1024 * 1024, text: async () => "" } as unknown as File;
    fireEvent.change(fileInput, { target: { files: [hugeFile] } });
    await waitFor(() => {
      expect(view.getByRole("alert").textContent).toContain("超出 32 MB 上限");
      expect(view.queryByRole("status") === null).toBe(true);
    });

    // Hidden file input is excluded from keyboard Tab order.
    expect(fileInput.tabIndex).toBe(-1);
    expect(fileInput.className).toContain("hidden");

    // Snapshot error patterns take precedence over AI / generic domain validation regexes.
    expect(formatUserError("导入备份失败", new Error("invalid backup snapshot: snapshot exceeds 33554432 bytes"))).toContain("32 MB");
    expect(formatUserError("导入备份失败", new Error("invalid backup snapshot: unauthorized token in title"))).toContain("未对现有数据做任何修改");
  });

  test("locks modal dismissal and file input while exporting, and keeps Export vs Import labels distinct", async () => {
    let resolveExport!: (res: ExportResult) => void;
    const client: PortabilityClient = {
      exportData: mock(
        () =>
          new Promise<ExportResult>((resolve) => {
            resolveExport = resolve;
          })
      ),
      importData: mock(async () => ({
        mode: "skip",
        listsImported: 0, listsSkipped: 0, tagsImported: 0, tagsSkipped: 0,
        tasksImported: 0, tasksSkipped: 0, subtasksImported: 0, subtasksSkipped: 0,
        taskTagsImported: 0, taskTagsSkipped: 0, focusImported: 0, focusSkipped: 0,
      })),
    };
    const onClose = mock(() => {});
    const view = render(
      <DataPortabilityModal open={true} appInfo={sampleInfo} client={client} downloadFile={() => {}} onClose={onClose} onImported={() => {}} />
    );

    fireEvent.click(view.getByRole("button", { name: "导出 JSON 备份" }));
    expect(view.getByRole("button", { name: "导出中…" })).toBeTruthy();
    expect(view.getByRole("button", { name: "选择 JSON 文件并导入" })).toBeTruthy();
    expect((view.getByLabelText("选择 JSON 备份文件") as HTMLInputElement).disabled).toBe(true);

    // Escape is blocked while busy.
    fireEvent.keyDown(window, { key: "Escape" });
    expect(onClose).not.toHaveBeenCalled();

    resolveExport({
      version: 1, exportedAtMs: Date.now(), listsCount: 0, tagsCount: 0,
      tasksCount: 0, subtasksCount: 0, taskTagsCount: 0, focusCount: 0, json: "{}",
    });
    await waitFor(() => expect(view.getByRole("button", { name: "导出 JSON 备份" })).toBeTruthy());
  });

  test("previews selected backup snapshot and requires explicit confirmation before importing (with warning in overwrite mode)", async () => {
    const impRes: ImportResult = {
      mode: "overwrite",
      listsImported: 1, listsSkipped: 0, tagsImported: 1, tagsSkipped: 0,
      tasksImported: 2, tasksSkipped: 0, subtasksImported: 1, subtasksSkipped: 0,
      taskTagsImported: 0, taskTagsSkipped: 0, focusImported: 1, focusSkipped: 0,
    };
    const importMock = mock(async (_raw: string, _mode: ImportConflictMode): Promise<ImportResult> => impRes);
    const client: PortabilityClient = {
      exportData: mock(async () => ({
        version: 1, exportedAtMs: 0, listsCount: 0, tagsCount: 0,
        tasksCount: 0, subtasksCount: 0, taskTagsCount: 0, focusCount: 0, json: "{}",
      })),
      importData: importMock,
    };
    const onImported = mock(() => {});

    const view = render(
      <DataPortabilityModal open={true} appInfo={sampleInfo} client={client} onClose={() => {}} onImported={onImported} />
    );

    const payload = JSON.stringify({
      version: 1,
      exportedAtMs: new Date(2026, 11, 28, 9, 0, 0).getTime(),
      lists: [{ id: "l1" }],
      tags: [{ id: "g1" }],
      tasks: [{ id: "t1" }, { id: "t2" }],
      subtasks: [{ id: "s1" }],
      focusSessions: [{ id: "f1" }],
    });
    const fileInput = view.getByLabelText("选择 JSON 备份文件") as HTMLInputElement;
    fireEvent.change(fileInput, {
      target: { files: [new File([payload], "tickgo-backup-20261228.json", { type: "application/json" })] },
    });

    // Selecting a file MUST preview counts without immediately mutating DB.
    await waitFor(() => {
      expect(view.getByText(/tickgo-backup-20261228\.json/)).toBeTruthy();
      expect(view.getByText(/2 条任务/)).toBeTruthy();
    });
    expect(importMock).toHaveBeenCalledTimes(0);

    // Switching to overwrite shows irreversible warning and dedicated confirmation label.
    fireEvent.click(view.getByRole("button", { name: "覆盖同 ID 记录" }));
    expect(view.getByText(/无法一键撤销/)).toBeTruthy();
    const confirmBtn = view.getByRole("button", { name: "确认覆盖导入" });
    fireEvent.click(confirmBtn);

    await waitFor(() => {
      expect(importMock).toHaveBeenCalledTimes(1);
      expect(importMock).toHaveBeenCalledWith(payload, "overwrite");
      expect(onImported).toHaveBeenCalledTimes(1);
    });
  });
});

interface Deferred<T> {
  promise: Promise<T>;
  resolve: (value: T) => void;
  reject: (err: unknown) => void;
}

function makeDeferred<T>(): Deferred<T> {
  let resolve!: (value: T) => void;
  let reject!: (err: unknown) => void;
  const promise = new Promise<T>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

function makeDeferredFile(name: string, size = 64): { file: File; deferred: Deferred<string> } {
  const deferred = makeDeferred<string>();
  const file = { name, size, text: () => deferred.promise } as unknown as File;
  return { file, deferred };
}

function emptyExportResult(exportedAtMs = 1700000000000): ExportResult {
  return {
    version: 1, exportedAtMs, listsCount: 1, tagsCount: 0,
    tasksCount: 1, subtasksCount: 0, taskTagsCount: 0, focusCount: 0,
    json: '{"version":1,"lists":[],"tags":[],"tasks":[],"subtasks":[],"taskTags":[],"focusSessions":[]}',
  };
}

function emptyImportResult(mode: ImportConflictMode = "skip"): ImportResult {
  return {
    mode, listsImported: 1, listsSkipped: 0, tagsImported: 0, tagsSkipped: 0,
    tasksImported: 1, tasksSkipped: 0, subtasksImported: 0, subtasksSkipped: 0,
    taskTagsImported: 0, taskTagsSkipped: 0, focusImported: 0, focusSkipped: 0,
  };
}

describe("DataPortabilityModal async races and lifecycle guards", () => {
  test("enforces latest-wins file reads, clears old preview synchronously, and ignores late stale resolutions or rejections", async () => {
    const importMock = mock(async (_raw: string, mode: ImportConflictMode) => emptyImportResult(mode));
    const client: PortabilityClient = {
      exportData: mock(async () => emptyExportResult()),
      importData: importMock,
    };

    const view = render(
      <StrictMode>
        <DataPortabilityModal open={true} appInfo={sampleInfo} client={client} onClose={() => {}} onImported={() => {}} />
      </StrictMode>
    );
    const fileInput = view.getByLabelText("选择 JSON 备份文件") as HTMLInputElement;

    // 1) Load an initial valid preview.
    const initialPayload = JSON.stringify({ version: 1, tasks: [{ id: "old" }] });
    fireEvent.change(fileInput, { target: { files: [new File([initialPayload], "old.json", { type: "application/json" })] } });
    await waitFor(() => expect(view.getByText("old.json")).toBeTruthy());

    // 2) Start slow File A: old preview must clear immediately and button shows non-blocking "读取中…" without adding role="status".
    const slowA = makeDeferredFile("slow-a.json");
    fireEvent.change(fileInput, { target: { files: [slowA.file] } });
    expect(view.queryByText("old.json")).toBeNull();
    expect(view.queryByRole("button", { name: "确认导入" })).toBeNull();
    expect(view.queryByRole("status")).toBeNull();
    const pickerBtn = view.getByRole("button", { name: "读取中…" }) as HTMLButtonElement;
    expect(pickerBtn.disabled).toBe(false);

    // 3) Select fast File B while File A is still pending.
    const payloadB = JSON.stringify({ version: 1, tasks: [{ id: "b1" }, { id: "b2" }] });
    const fastB = makeDeferredFile("fast-b.json");
    fireEvent.change(fileInput, { target: { files: [fastB.file] } });
    await act(async () => {
      fastB.deferred.resolve(payloadB);
      await fastB.deferred.promise;
    });
    await waitFor(() => {
      expect(view.getByText("fast-b.json")).toBeTruthy();
      expect(view.getByRole("button", { name: "重新选择 JSON 文件" })).toBeTruthy();
    });

    // 4) Late resolution of slow File A must NOT clobber File B's preview or show an alert.
    await act(async () => {
      slowA.deferred.resolve("{corrupt-late-a");
      await slowA.deferred.promise;
    });
    expect(view.getByText("fast-b.json")).toBeTruthy();
    expect(view.queryByText("slow-a.json")).toBeNull();
    expect(view.queryByRole("alert")).toBeNull();

    // 5) Start slow File C (which will reject later), then supersede with fast File D.
    const slowC = makeDeferredFile("slow-c.json");
    fireEvent.change(fileInput, { target: { files: [slowC.file] } });
    const payloadD = JSON.stringify({ version: 1, tasks: [{ id: "d1" }] });
    const fastD = makeDeferredFile("fast-d.json");
    fireEvent.change(fileInput, { target: { files: [fastD.file] } });
    await act(async () => {
      fastD.deferred.resolve(payloadD);
      await fastD.deferred.promise;
    });
    await waitFor(() => expect(view.getByText("fast-d.json")).toBeTruthy());

    await act(async () => {
      slowC.deferred.reject(new Error("stale disk error"));
      await slowC.deferred.promise.catch(() => {});
    });
    expect(view.getByText("fast-d.json")).toBeTruthy();
    expect(view.queryByRole("alert")).toBeNull();

    // Confirming imports File D's exact payload.
    fireEvent.click(view.getByRole("button", { name: "确认导入" }));
    await waitFor(() => {
      expect(importMock).toHaveBeenCalledTimes(1);
      expect(importMock).toHaveBeenCalledWith(payloadD, "skip");
    });
  });

  test("clears reading indicator when superseded by an oversized file or when file.text rejects", async () => {
    const client: PortabilityClient = {
      exportData: mock(async () => emptyExportResult()),
      importData: mock(async (_raw: string, mode: ImportConflictMode) => emptyImportResult(mode)),
    };
    const view = render(
      <DataPortabilityModal open={true} appInfo={sampleInfo} client={client} onClose={() => {}} onImported={() => {}} />
    );
    const fileInput = view.getByLabelText("选择 JSON 备份文件") as HTMLInputElement;

    const slowA = makeDeferredFile("slow.json");
    fireEvent.change(fileInput, { target: { files: [slowA.file] } });
    expect(view.getByRole("button", { name: "读取中…" })).toBeTruthy();

    // Selecting an oversized file immediately cancels the pending read and clears "读取中…".
    const huge = { name: "huge.json", size: 33 * 1024 * 1024, text: async () => "" } as unknown as File;
    fireEvent.change(fileInput, { target: { files: [huge] } });
    expect(view.getByRole("button", { name: "选择 JSON 文件并导入" })).toBeTruthy();
    expect(view.getByRole("alert").textContent).toContain("超出 32 MB 上限");

    // Late resolution of slowA must not replace the oversized error or open a preview.
    await act(async () => {
      slowA.deferred.resolve('{"version":1}');
      await slowA.deferred.promise;
    });
    expect(view.getByRole("alert").textContent).toContain("超出 32 MB 上限");
    expect(view.queryByRole("button", { name: "确认导入" })).toBeNull();

    // Rejecting file.text() clears "读取中…" and shows a friendly alert.
    const failing = makeDeferredFile("unreadable.json");
    fireEvent.change(fileInput, { target: { files: [failing.file] } });
    expect(view.getByRole("button", { name: "读取中…" })).toBeTruthy();
    await act(async () => {
      failing.deferred.reject(new Error("permission denied"));
      await failing.deferred.promise.catch(() => {});
    });
    await waitFor(() => {
      expect(view.getByRole("button", { name: "选择 JSON 文件并导入" })).toBeTruthy();
      expect(view.getByRole("alert").textContent).toContain("导入备份失败");
    });
  });

  test("keeps dismissal and export responsive during slow file reads and invalidates stale reads across close/reopen", async () => {
    const exportDeferred = makeDeferred<ExportResult>();
    const exportMock = mock(() => exportDeferred.promise);
    const client: PortabilityClient = {
      exportData: exportMock,
      importData: mock(async (_raw: string, mode: ImportConflictMode) => emptyImportResult(mode)),
    };
    const onClose = mock(() => {});
    const downloads: Array<{ filename: string; content: string }> = [];

    const view = render(
      <DataPortabilityModal
        open={true}
        appInfo={sampleInfo}
        client={client}
        downloadFile={(filename, content) => downloads.push({ filename, content })}
        onClose={onClose}
        onImported={() => {}}
      />
    );
    const fileInput = view.getByLabelText("选择 JSON 备份文件") as HTMLInputElement;

    // Slow file read must NOT trap Escape, Close button, or backdrop click.
    const slowA = makeDeferredFile("hung-icloud.json");
    fireEvent.change(fileInput, { target: { files: [slowA.file] } });
    expect(view.getByRole("button", { name: "读取中…" })).toBeTruthy();
    expect((view.getByRole("button", { name: "关闭本地数据备份" }) as HTMLButtonElement).disabled).toBe(false);
    fireEvent.keyDown(window, { key: "Escape" });
    expect(onClose).toHaveBeenCalledTimes(1);
    const scrim = view.getByRole("dialog").parentElement!;
    fireEvent.click(scrim);
    expect(onClose).toHaveBeenCalledTimes(2);

    // Export remains clickable while reading, cancels the pending read, and ignores late slowA resolution.
    fireEvent.click(view.getByRole("button", { name: "导出 JSON 备份" }));
    expect(exportMock).toHaveBeenCalledTimes(1);
    expect(view.queryByRole("button", { name: "读取中…" })).toBeNull();
    await act(async () => {
      exportDeferred.resolve(emptyExportResult());
      await exportDeferred.promise;
    });
    await act(async () => {
      slowA.deferred.resolve('{"version":1}');
      await slowA.deferred.promise;
    });
    expect(view.queryByText("hung-icloud.json")).toBeNull();
    expect(downloads).toHaveLength(1);

    // Close and reopen while another slow read is pending: late read must not leak into reopened session.
    const slowB = makeDeferredFile("stale-session.json");
    fireEvent.change(fileInput, { target: { files: [slowB.file] } });
    expect(view.getByRole("button", { name: "读取中…" })).toBeTruthy();

    view.rerender(
      <DataPortabilityModal open={false} appInfo={sampleInfo} client={client} onClose={onClose} onImported={() => {}} />
    );
    view.rerender(
      <DataPortabilityModal open={true} appInfo={sampleInfo} client={client} onClose={onClose} onImported={() => {}} />
    );
    expect(view.getByRole("button", { name: "选择 JSON 文件并导入" })).toBeTruthy();
    await act(async () => {
      slowB.deferred.resolve('{"version":1,"tasks":[{"id":"leaked"}]}');
      await slowB.deferred.promise;
    });
    expect(view.queryByText("stale-session.json")).toBeNull();
    expect(view.queryByRole("button", { name: "确认导入" })).toBeNull();
  });

  test("guards same-tick double submit, prevents same-tick cancel+confirm submission, and preserves preview on export or failed import", async () => {
    const exportDeferred = makeDeferred<ExportResult>();
    const importDeferred = makeDeferred<ImportResult>();
    const exportMock = mock(() => exportDeferred.promise);
    const importMock = mock(() => importDeferred.promise);
    const client: PortabilityClient = {
      exportData: exportMock,
      importData: importMock,
    };

    const view = render(
      <DataPortabilityModal open={true} appInfo={sampleInfo} client={client} downloadFile={() => {}} onClose={() => {}} onImported={() => {}} />
    );
    const fileInput = view.getByLabelText("选择 JSON 备份文件") as HTMLInputElement;

    // Load a valid preview first.
    const payload = JSON.stringify({ version: 1, tasks: [{ id: "keep-me" }] });
    fireEvent.change(fileInput, { target: { files: [new File([payload], "keep.json", { type: "application/json" })] } });
    await waitFor(() => expect(view.getByText("keep.json")).toBeTruthy());

    // Same-tick double click on Export (before React flushes disabled={busy}) invokes exportData only once AND preserves preview afterwards.
    const exportBtn = view.getByRole("button", { name: "导出 JSON 备份" });
    act(() => {
      exportBtn.dispatchEvent(new MouseEvent("click", { bubbles: true }));
      exportBtn.dispatchEvent(new MouseEvent("click", { bubbles: true }));
    });
    expect(exportMock).toHaveBeenCalledTimes(1);
    await act(async () => {
      exportDeferred.resolve(emptyExportResult());
      await exportDeferred.promise;
    });
    await waitFor(() => expect(view.getByRole("button", { name: "导出 JSON 备份" })).toBeTruthy());
    expect(view.getByText("keep.json")).toBeTruthy();

    // Same-tick double click on Confirm Import (before React flushes disabled={busy}) invokes importData only once; rejection preserves preview draft.
    const confirmBtn = view.getByRole("button", { name: "确认导入" });
    act(() => {
      confirmBtn.dispatchEvent(new MouseEvent("click", { bubbles: true }));
      confirmBtn.dispatchEvent(new MouseEvent("click", { bubbles: true }));
    });
    expect(importMock).toHaveBeenCalledTimes(1);
    await act(async () => {
      importDeferred.reject(new Error("invalid backup snapshot: bad task"));
      await importDeferred.promise.catch(() => {});
    });
    await waitFor(() => expect(view.getByRole("alert").textContent).toContain("备份文件格式无效或已损坏"));
    expect(view.getByText("keep.json")).toBeTruthy();

    // Same-tick Cancel + Confirm (before React unmounts preview card) must NOT submit the cancelled preview.
    const cancelBtn = view.getByRole("button", { name: "取消" });
    const confirmAgainBtn = view.getByRole("button", { name: "确认导入" });
    act(() => {
      cancelBtn.dispatchEvent(new MouseEvent("click", { bubbles: true }));
      confirmAgainBtn.dispatchEvent(new MouseEvent("click", { bubbles: true }));
    });
    expect(importMock).toHaveBeenCalledTimes(1);

    // Same-tick new file selection + Confirm on previous preview card must NOT submit the stale file.
    fireEvent.change(fileInput, { target: { files: [new File([payload], "prev.json", { type: "application/json" })] } });
    await waitFor(() => expect(view.getByText("prev.json")).toBeTruthy());
    const staleConfirmBtn = view.getByRole("button", { name: "确认导入" });
    const nextSlow = makeDeferredFile("next-slow.json");
    act(() => {
      Object.defineProperty(fileInput, "files", { value: [nextSlow.file], configurable: true });
      fileInput.dispatchEvent(new Event("change", { bubbles: true }));
      staleConfirmBtn.dispatchEvent(new MouseEvent("click", { bubbles: true }));
    });
    expect(importMock).toHaveBeenCalledTimes(1);
    expect(view.getByRole("button", { name: "读取中…" })).toBeTruthy();
    await act(async () => {
      nextSlow.deferred.resolve(JSON.stringify({ version: 1, tasks: [{ id: "next" }] }));
      await nextSlow.deferred.promise;
    });
    await waitFor(() => expect(view.getByText("next-slow.json")).toBeTruthy());
  });

  test("does not leak notices/downloads or deadlock busy across programmatic open toggles and unmount", async () => {
    const firstExport = makeDeferred<ExportResult>();
    const secondExport = makeDeferred<ExportResult>();
    let exportCalls = 0;
    const exportMock = mock(() => {
      exportCalls += 1;
      return exportCalls === 1 ? firstExport.promise : secondExport.promise;
    });
    const firstImport = makeDeferred<ImportResult>();
    const importMock = mock(() => firstImport.promise);
    const client: PortabilityClient = {
      exportData: exportMock,
      importData: importMock,
    };
    const downloads: Array<{ filename: string; content: string }> = [];
    const onImported = mock(() => {});

    const view = render(
      <StrictMode>
        <DataPortabilityModal
          open={true}
          appInfo={sampleInfo}
          client={client}
          downloadFile={(filename, content) => downloads.push({ filename, content })}
          onClose={() => {}}
          onImported={onImported}
        />
      </StrictMode>
    );

    // 1) Start export, programmatically close & reopen while in flight.
    fireEvent.click(view.getByRole("button", { name: "导出 JSON 备份" }));
    expect(exportMock).toHaveBeenCalledTimes(1);
    view.rerender(
      <StrictMode>
        <DataPortabilityModal
          open={false}
          appInfo={sampleInfo}
          client={client}
          downloadFile={(filename, content) => downloads.push({ filename, content })}
          onClose={() => {}}
          onImported={onImported}
        />
      </StrictMode>
    );
    view.rerender(
      <StrictMode>
        <DataPortabilityModal
          open={true}
          appInfo={sampleInfo}
          client={client}
          downloadFile={(filename, content) => downloads.push({ filename, content })}
          onClose={() => {}}
          onImported={onImported}
        />
      </StrictMode>
    );

    // Reopened modal remains locked while old export is still running (no concurrent export).
    expect(view.getByRole("button", { name: "导出中…" })).toBeTruthy();
    fireEvent.click(view.getByRole("button", { name: "导出中…" }));
    expect(exportMock).toHaveBeenCalledTimes(1);

    // When old export settles: no download/notice leak into new session, AND busy unlocks cleanly!
    await act(async () => {
      firstExport.resolve(emptyExportResult());
      await firstExport.promise;
    });
    expect(downloads).toHaveLength(0);
    expect(view.queryByRole("status")).toBeNull();
    await waitFor(() => expect(view.getByRole("button", { name: "导出 JSON 备份" })).toBeTruthy());

    // 2) Start import, programmatically close & reopen while in flight.
    const fileInput = view.getByLabelText("选择 JSON 备份文件") as HTMLInputElement;
    fireEvent.change(fileInput, { target: { files: [new File(['{"version":1}'], "imp.json", { type: "application/json" })] } });
    await waitFor(() => expect(view.getByRole("button", { name: "确认导入" })).toBeTruthy());
    fireEvent.click(view.getByRole("button", { name: "确认导入" }));
    expect(importMock).toHaveBeenCalledTimes(1);

    view.rerender(
      <StrictMode>
        <DataPortabilityModal
          open={false}
          appInfo={sampleInfo}
          client={client}
          downloadFile={(filename, content) => downloads.push({ filename, content })}
          onClose={() => {}}
          onImported={onImported}
        />
      </StrictMode>
    );
    view.rerender(
      <StrictMode>
        <DataPortabilityModal
          open={true}
          appInfo={sampleInfo}
          client={client}
          downloadFile={(filename, content) => downloads.push({ filename, content })}
          onClose={() => {}}
          onImported={onImported}
        />
      </StrictMode>
    );

    // Committed import still notifies mounted parent via onImported, does NOT leak stale notice, and unlocks busy!
    await act(async () => {
      firstImport.resolve(emptyImportResult("skip"));
      await firstImport.promise;
    });
    expect(onImported).toHaveBeenCalledTimes(1);
    expect(view.queryByRole("status")).toBeNull();
    await waitFor(() => expect(view.getByRole("button", { name: "导出 JSON 备份" })).toBeTruthy());

    // 3) Unmount mid-export: settling must NOT invoke downloadFile.
    fireEvent.click(view.getByRole("button", { name: "导出 JSON 备份" }));
    expect(exportMock).toHaveBeenCalledTimes(2);
    view.unmount();
    await act(async () => {
      secondExport.resolve(emptyExportResult());
      await secondExport.promise;
    });
    expect(downloads).toHaveLength(0);

    // 4) Unmount mid-import: settling must NOT invoke onImported on an unmounted component.
    const unmountImport = makeDeferred<ImportResult>();
    const onImportedUnmount = mock(() => {});
    const unmountView = render(
      <DataPortabilityModal
        open={true}
        appInfo={sampleInfo}
        client={{ exportData: mock(async () => emptyExportResult()), importData: mock(() => unmountImport.promise) }}
        onClose={() => {}}
        onImported={onImportedUnmount}
      />
    );
    const input2 = unmountView.getByLabelText("选择 JSON 备份文件") as HTMLInputElement;
    fireEvent.change(input2, { target: { files: [new File(['{"version":1}'], "u.json", { type: "application/json" })] } });
    await waitFor(() => expect(unmountView.getByRole("button", { name: "确认导入" })).toBeTruthy());
    fireEvent.click(unmountView.getByRole("button", { name: "确认导入" }));
    unmountView.unmount();
    await act(async () => {
      unmountImport.resolve(emptyImportResult("skip"));
      await unmountImport.promise;
    });
    expect(onImportedUnmount).toHaveBeenCalledTimes(0);

    // 5) Rejected export after programmatic close/reopen must NOT leak stale alert and must still unlock busy.
    const failingExport = makeDeferred<ExportResult>();
    const retryView = render(
      <DataPortabilityModal
        open={true}
        appInfo={sampleInfo}
        client={{ exportData: mock(() => failingExport.promise), importData: mock(async () => emptyImportResult()) }}
        onClose={() => {}}
        onImported={() => {}}
      />
    );
    fireEvent.click(retryView.getByRole("button", { name: "导出 JSON 备份" }));
    retryView.rerender(
      <DataPortabilityModal
        open={false}
        appInfo={sampleInfo}
        client={{ exportData: mock(() => failingExport.promise), importData: mock(async () => emptyImportResult()) }}
        onClose={() => {}}
        onImported={() => {}}
      />
    );
    retryView.rerender(
      <DataPortabilityModal
        open={true}
        appInfo={sampleInfo}
        client={{ exportData: mock(() => failingExport.promise), importData: mock(async () => emptyImportResult()) }}
        onClose={() => {}}
        onImported={() => {}}
      />
    );
    await act(async () => {
      failingExport.reject(new Error("old session failed"));
      await failingExport.promise.catch(() => {});
    });
    expect(retryView.queryByRole("alert")).toBeNull();
    await waitFor(() => expect(retryView.getByRole("button", { name: "导出 JSON 备份" })).toBeTruthy());
  });
});
