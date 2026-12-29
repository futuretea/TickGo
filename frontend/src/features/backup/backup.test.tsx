import { describe, expect, mock, test } from "bun:test";
import { fireEvent, render, waitFor } from "@testing-library/react";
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
      expect(view.queryByRole("status")).toBeNull();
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
