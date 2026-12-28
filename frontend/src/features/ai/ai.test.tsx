import { describe, expect, mock, test } from "bun:test";
import { act, fireEvent, render, waitFor } from "@testing-library/react";
import type {
  AIProposal,
  ActionBatchSummary,
  BatchResult,
  CaptureRequest,
  ConfigView,
  List,
  StreamEvent,
  TaskView,
  UndoBatchOutcome,
} from "../../generated/mygo";
import { AICopilotModal, type AIClient, type AICopilotModalProps } from "./AICopilotModal";

const sampleList: List = {
  id: "list-work",
  name: "工作",
  color: "#1f5fe0",
  sortOrder: 1,
  archived: false,
  updatedAtMs: 1,
  updatedByDevice: "dev-1",
  serverSeq: 0,
};

const sampleTask: TaskView = {
  id: "task-launch",
  listId: "list-work",
  title: "筹备版本发布",
  status: "todo",
  priority: 3,
  dueAllDay: true,
  sortOrder: 1,
  createdAtMs: 1,
  updatedAtMs: 1,
  updatedByDevice: "dev-1",
  serverSeq: 0,
  tagIds: [],
  subtaskCount: 0,
  subtaskDoneCount: 0,
};

const disabledConfig: ConfigView = {
  enabled: false,
  preset: "ollama",
  baseUrl: "http://127.0.0.1:11434/v1",
  model: "qwen2.5:7b",
  hasApiKey: false,
};

const enabledConfig: ConfigView = {
  enabled: true,
  preset: "ollama",
  baseUrl: "http://127.0.0.1:11434/v1",
  model: "qwen2.5:7b",
  hasApiKey: false,
};

const sampleCaptureProposal: AIProposal = {
  kind: "capture",
  assistantMessage: "已提取 2 项任务变更，请确认后写入。",
  summary: "AI 混沌捕获",
  items: [
    {
      index: 0,
      op: "create_task",
      badge: "新建任务",
      targetTitle: "提交发版检查清单",
      details: ["清单：工作", "截止：2026-12-28", "优先级：高", "子任务：核对变更日志", "子任务：通知测试组"],
    },
    {
      index: 1,
      op: "update_task",
      badge: "更新任务",
      targetTitle: "筹备版本发布",
      details: ["状态：改为放弃 (wont_do)", "截止：清空截止日期"],
      highImpactWarnings: ["将任务状态标记为「放弃 (wont_do)」", "将清空任务截止日期"],
    },
  ],
  plan: {
    source: "ai",
    summary: "AI 混沌捕获",
    ops: [
      { op: "create_task", title: "提交发版检查清单", listId: "list-work", priority: 3 },
      { op: "update_task", taskId: "task-launch", status: "wont_do", clearDue: true },
    ],
  },
  preview: {
    dryRun: true,
    summary: "AI 混沌捕获",
    opCount: 2,
    effects: [],
  },
};

const sampleBreakdownProposal: AIProposal = {
  kind: "breakdown",
  assistantMessage: "已拆解为 2 个可执行步骤。",
  summary: "拆解任务：筹备版本发布",
  items: [
    {
      index: 0,
      op: "add_subtasks",
      badge: "添加子任务",
      targetTitle: "筹备版本发布",
      details: ["子任务：整理发版说明", "子任务：回归核心流程"],
    },
  ],
  plan: {
    source: "ai",
    summary: "拆解任务：筹备版本发布",
    ops: [{ op: "add_subtasks", taskId: "task-launch", titles: ["整理发版说明", "回归核心流程"] }],
  },
  preview: {
    dryRun: true,
    summary: "拆解任务：筹备版本发布",
    opCount: 1,
    effects: [],
  },
  breakdownAdvice: {
    recommendedFocusMinutes: 35,
    estimatedPomodoros: 2,
    focusTip: "先完成发版说明再进入联调验证",
  },
};

const sampleBatch: ActionBatchSummary = {
  id: "batch-101",
  source: "ai",
  summary: "AI 混沌捕获：2 项变更",
  opCount: 2,
  createdAtMs: 1_700_000_000_000,
};

function createMockClient(overrides: Partial<AIClient> = {}): AIClient {
  return {
    saveConfig: mock(async (input) => ({
      enabled: input.enabled,
      preset: input.preset,
      baseUrl: input.baseUrl,
      model: input.model,
      hasApiKey: Boolean(input.apiKey) && !input.clearApiKey,
    })),
    testConnection: mock(async () => ({
      ok: true,
      model: "qwen3:8b",
      latencyMs: 42,
      message: "ok",
    })),
    listModels: mock(async () => [
      { id: "deepseek-flash", ownedBy: "deepseek" },
      { id: "deepseek-v4-pro", ownedBy: "deepseek" },
    ]),
    proposeCapture: mock(async () => sampleCaptureProposal),
    proposeSchedule: mock(async () => sampleCaptureProposal),
    proposeBreakdown: mock(async () => sampleBreakdownProposal),
    generateReview: mock(async () => ({
      periodStartDate: "2026-12-20",
      periodEndDate: "2026-12-27",
      headline: "本周节奏稳定",
      highlights: ["完成 5 项高优任务"],
      procrastinationNotes: ["有 1 项发布任务延期"],
      nextActions: ["优先处理发版清单"],
    })),
    applyProposal: mock(
      async (): Promise<BatchResult> => ({
        batchId: "batch-102",
        dryRun: false,
        summary: "AI 混沌捕获",
        opCount: 2,
        effects: [],
      })
    ),
    undoBatch: mock(
      async (): Promise<UndoBatchOutcome> => ({
        undone: true,
        result: {
          batchId: "batch-101",
          summary: "AI 混沌捕获：2 项变更",
          forced: false,
          restoredTasks: [],
          restoredSubtasks: [],
          deletedTasks: ["task-new"],
          deletedSubtasks: [],
          deletedLists: [],
        },
      })
    ),
    listRecentBatches: mock(async () => [sampleBatch]),
    ...overrides,
  };
}

function renderModal(overrides: Partial<AICopilotModalProps> = {}) {
  const client = overrides.client ?? createMockClient();
  const onClose = overrides.onClose ?? mock(() => {});
  const onConfigChange = overrides.onConfigChange ?? mock(() => {});
  const onApplied = overrides.onApplied ?? mock(() => {});
  const onStartFocus = overrides.onStartFocus ?? mock(() => {});
  const view = render(
    <AICopilotModal
      open={true}
      config={enabledConfig}
      lists={[sampleList]}
      tasks={[sampleTask]}
      onClose={onClose}
      onConfigChange={onConfigChange}
      onApplied={onApplied}
      onStartFocus={onStartFocus}
      client={client}
      {...overrides}
    />
  );
  return { view, client, onClose, onConfigChange, onApplied, onStartFocus };
}

describe("AICopilotModal invariants", () => {
  test("blocks actions while AI is disabled, surfaces keychain/HTTP warnings, and clears API key input after save", async () => {
    const client = createMockClient();
    const { view, onConfigChange } = renderModal({
      config: {
        ...disabledConfig,
        keychainWarning: "系统钥匙串暂不可用，请检查权限",
      },
      client,
    });

    // Default-off onboarding blocks capture without calling backend
    expect(view.getByText(/默认关闭/)).toBeTruthy();
    expect(client.proposeCapture).toHaveBeenCalledTimes(0);

    // Navigate to settings tab
    fireEvent.click(view.getByRole("button", { name: /前往.*设置/ }));
    expect(view.getByText(/系统钥匙串暂不可用/)).toBeTruthy();

    // Switch to custom preset with remote cleartext HTTP -> insecure HTTP warning appears
    fireEvent.click(view.getByRole("button", { name: "自定义" }));
    const urlInput = view.getByLabelText("接口 Base URL") as HTMLInputElement;
    fireEvent.change(urlInput, { target: { value: "http://192.168.1.50:8000/v1" } });
    expect(view.getByText(/明文/)).toBeTruthy();

    // Fill model, enable AI, enter API key, switch preset -> unsaved key clears immediately (no cross-preset carryover)
    const keyInput = view.getByLabelText(/API Key/) as HTMLInputElement;
    fireEvent.change(keyInput, { target: { value: "sk-must-clear-on-switch" } });
    fireEvent.click(view.getByRole("button", { name: "OpenAI" }));
    expect(keyInput.value).toBe("");
    fireEvent.click(view.getByRole("button", { name: "自定义" }));
    fireEvent.change(urlInput, { target: { value: "http://192.168.1.50:8000/v1" } });

    const modelInput = view.getByLabelText("模型名称") as HTMLInputElement;
    fireEvent.change(modelInput, { target: { value: "custom-model" } });
    const enableToggle = view.getByLabelText("启用 AI 副驾驶") as HTMLInputElement;
    fireEvent.click(enableToggle);
    fireEvent.change(keyInput, { target: { value: "sk-live-secret-999" } });

    fireEvent.click(view.getByRole("button", { name: "保存配置" }));
    await waitFor(() => {
      expect(client.saveConfig).toHaveBeenCalledTimes(1);
      expect(onConfigChange).toHaveBeenCalledTimes(1);
      expect(keyInput.value).toBe("");
    });
  });

  test("renders field-level diff and high-impact warnings before writing, and commits only on explicit confirm", async () => {
    const client = createMockClient();
    const { view, onApplied } = renderModal({ client });

    const captureInput = view.getByLabelText("混沌捕获输入") as HTMLTextAreaElement;
    fireEvent.change(captureInput, { target: { value: "明天提交发版检查清单，顺便把旧发布任务标记放弃" } });
    fireEvent.click(view.getByRole("button", { name: "生成变更计划" }));

    await waitFor(() => {
      expect(view.getByText("提交发版检查清单")).toBeTruthy();
      expect(view.getByText("子任务：核对变更日志")).toBeTruthy();
      expect(view.getByText(/将任务状态标记为「放弃/)).toBeTruthy();
      expect(view.getByText(/将清空任务截止日期/)).toBeTruthy();
    });

    // Zero writes before user clicks confirm
    expect(client.applyProposal).toHaveBeenCalledTimes(0);

    fireEvent.click(view.getByRole("button", { name: "确认应用" }));
    await waitFor(() => {
      expect(client.applyProposal).toHaveBeenCalledTimes(1);
      expect(onApplied).toHaveBeenCalledTimes(1);
    });
  });

  test("displays breakdown subtasks and Pomodoro focus recommendation bound to generated task even if dropdown changes", async () => {
    const otherTask: TaskView = { ...sampleTask, id: "task-other", title: "另一个任务" };
    const { view, onStartFocus } = renderModal({
      tasks: [sampleTask, otherTask],
      initialTab: "breakdown",
      initialBreakdownTask: { id: "task-launch", title: "筹备版本发布" },
    });

    fireEvent.click(view.getByRole("button", { name: "生成拆解计划" }));
    await waitFor(() => {
      expect(view.getByText("子任务：整理发版说明")).toBeTruthy();
      expect(view.getByText(/35 分钟/)).toBeTruthy();
      expect(view.getByText(/2 个番茄/)).toBeTruthy();
      expect(view.getByText(/先完成发版说明再进入联调验证/)).toBeTruthy();
    });

    // Changing dropdown after generation must NOT redirect focus CTA away from proposal's taskId
    fireEvent.change(view.getByLabelText("选择要拆解的任务"), { target: { value: "task-other" } });
    fireEvent.click(view.getByRole("button", { name: /按推荐时长开始专注/ }));
    expect(onStartFocus).toHaveBeenCalledWith("task-launch", 35);
  });

  test("cancelling an in-flight proposal aborts AbortSignal, discards stale response, and errors preserve user draft", async () => {
    let capturedSignal: AbortSignal | undefined;
    let resolvePending!: (proposal: AIProposal) => void;
    let callCount = 0;

    const client = createMockClient({
      proposeCapture: mock((_req: CaptureRequest, signal?: AbortSignal) => {
        callCount++;
        if (callCount === 1) {
          capturedSignal = signal;
          return new Promise<AIProposal>((resolve) => {
            resolvePending = resolve;
          });
        }
        return Promise.reject(new Error("upstream timeout"));
      }),
    });

    const { view } = renderModal({ client });
    const textarea = view.getByLabelText("混沌捕获输入") as HTMLTextAreaElement;
    fireEvent.change(textarea, { target: { value: "保留这段不能丢失的草稿" } });
    fireEvent.click(view.getByRole("button", { name: "生成变更计划" }));

    await waitFor(() => expect(capturedSignal).toBeDefined());
    expect(capturedSignal?.aborted).toBe(false);

    // Click cancel while request is in flight
    fireEvent.click(view.getByRole("button", { name: "取消生成" }));
    expect(capturedSignal?.aborted).toBe(true);
    expect(textarea.value).toBe("保留这段不能丢失的草稿");

    // Stale promise resolves later -> must NOT render proposal
    resolvePending(sampleCaptureProposal);
    await new Promise((r) => setTimeout(r, 10));
    expect(view.queryByText("提交发版检查清单")).toBeNull();

    // Next attempt fails -> error alert shown AND draft still preserved
    fireEvent.click(view.getByRole("button", { name: "生成变更计划" }));
    await waitFor(() => {
      expect(view.getByRole("alert").textContent).toContain("upstream timeout");
      expect(textarea.value).toBe("保留这段不能丢失的草稿");
    });
  });

  test("recent batch undo surfaces structured conflict and never auto-forces without explicit confirmation", async () => {
    const undoMock = mock(
      async (_batchId: string, force: boolean): Promise<UndoBatchOutcome> => {
        if (!force) {
          return {
            undone: false,
            conflict: {
              batchId: "batch-101",
              conflicts: [
                {
                  entityType: "task",
                  entityId: "task-launch",
                  reason: "task was modified after batch applied",
                },
              ],
            },
          };
        }
        return {
          undone: true,
          result: {
            batchId: "batch-101",
            summary: "AI 混沌捕获：2 项变更",
            forced: true,
            restoredTasks: ["task-launch"],
            restoredSubtasks: [],
            deletedTasks: [],
            deletedSubtasks: [],
            deletedLists: [],
          },
        };
      }
    );

    const client = createMockClient({ undoBatch: undoMock });
    const { view, onApplied } = renderModal({ client });

    await waitFor(() => expect(view.getByText("AI 混沌捕获：2 项变更")).toBeTruthy());
    fireEvent.click(view.getByRole("button", { name: "撤销" }));

    await waitFor(() => {
      expect(view.getByRole("alert").textContent).toContain("task-launch");
      expect(view.getByRole("button", { name: "强制覆盖撤销" })).toBeTruthy();
    });

    // Must have called undoBatch ONLY once with force=false (never auto-forced)
    expect(undoMock).toHaveBeenCalledTimes(1);
    expect(undoMock).toHaveBeenCalledWith("batch-101", false);
    expect(onApplied).toHaveBeenCalledTimes(0);

    // Explicit click on force button triggers force=true
    fireEvent.click(view.getByRole("button", { name: "强制覆盖撤销" }));
    await waitFor(() => {
      expect(undoMock).toHaveBeenCalledTimes(2);
      expect(undoMock).toHaveBeenCalledWith("batch-101", true);
      expect(onApplied).toHaveBeenCalledTimes(1);
    });
  });

  test("exposes accessible dialog semantics and locks Escape while a request is busy", async () => {
    let resolvePending!: (proposal: AIProposal) => void;
    const client = createMockClient({
      proposeCapture: mock(
        () =>
          new Promise<AIProposal>((resolve) => {
            resolvePending = resolve;
          })
      ),
    });
    const { view, onClose } = renderModal({ client });

    const dialog = view.getByRole("dialog");
    expect(dialog.getAttribute("aria-modal")).toBe("true");

    // Start in-flight request -> Escape MUST be blocked while busy
    fireEvent.change(view.getByLabelText("混沌捕获输入"), { target: { value: "测试忙锁" } });
    fireEvent.click(view.getByRole("button", { name: "生成变更计划" }));
    await waitFor(() => expect(view.getByRole("button", { name: "取消生成" })).toBeTruthy());

    fireEvent.keyDown(window, { key: "Escape" });
    expect(onClose).toHaveBeenCalledTimes(0);

    // Cancel generation -> now idle -> Escape closes modal
    fireEvent.click(view.getByRole("button", { name: "取消生成" }));
    resolvePending(sampleCaptureProposal);
    await waitFor(() => expect(view.queryByRole("button", { name: "取消生成" })).toBeNull());

    fireEvent.keyDown(window, { key: "Escape" });
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  test("supports modern provider presets, dynamic /models discovery picker, and live streaming reasoning disclosure", async () => {
    let finishStream!: (proposal: AIProposal) => void;
    let streamCb: ((ev: StreamEvent) => void) | undefined;

    const client = createMockClient({
      proposeCapture: mock(
        (_req: CaptureRequest, _signal?: AbortSignal, onEvent?: (ev: StreamEvent) => void) => {
          streamCb = onEvent;
          return new Promise<AIProposal>((resolve) => {
            finishStream = resolve;
          });
        }
      ),
    });

    const { view } = renderModal({ client, initialTab: "settings" });

    // 1) Modern provider presets (DeepSeek, Anthropic, Google Gemini, OpenRouter) + dynamic /models discovery
    expect(view.getByRole("button", { name: "Anthropic" })).toBeTruthy();
    expect(view.getByRole("button", { name: "Google Gemini" })).toBeTruthy();
    expect(view.getByRole("button", { name: "OpenRouter" })).toBeTruthy();

    fireEvent.click(view.getByRole("button", { name: "DeepSeek" }));
    const urlInput = view.getByLabelText("接口 Base URL") as HTMLInputElement;
    const modelInput = view.getByLabelText("模型名称") as HTMLInputElement;
    expect(urlInput.value).toBe("https://api.deepseek.com");
    expect(modelInput.value).toBe("deepseek-flash");

    fireEvent.click(view.getByRole("button", { name: "拉取模型" }));
    await waitFor(() => {
      expect(client.listModels).toHaveBeenCalledTimes(1);
      expect(view.getByLabelText("选择已拉取模型")).toBeTruthy();
    });
    fireEvent.change(view.getByLabelText("选择已拉取模型"), { target: { value: "deepseek-v4-pro" } });
    expect(modelInput.value).toBe("deepseek-v4-pro");

    // 2) Live streaming reasoning & tool progress during capture, plus collapsible reasoning after completion
    fireEvent.click(view.getByRole("tab", { name: "混沌捕获" }));
    fireEvent.change(view.getByLabelText("混沌捕获输入"), { target: { value: "整理本周发布计划" } });
    fireEvent.click(view.getByRole("button", { name: "生成变更计划" }));

    await waitFor(() => expect(streamCb).toBeDefined());
    await act(async () => {
      streamCb?.({ kind: "reasoning", delta: "正在拆解任务优先级和截止日期…" });
      streamCb?.({ kind: "tool_progress", chars: 256 });
    });
    await waitFor(() => {
      expect(view.getByText(/正在拆解任务优先级和截止日期/)).toBeTruthy();
      expect(view.getByText(/256 字符/)).toBeTruthy();
    });

    await act(async () => {
      finishStream({ ...sampleCaptureProposal, reasoning: "完整推理摘要：按重要紧急排序。" });
    });
    await waitFor(() => {
      expect(view.getByText("提交发版检查清单")).toBeTruthy();
      expect(view.getByText(/完整推理摘要：按重要紧急排序/)).toBeTruthy();
    });
  });

  test("shows empty-models feedback and clears saved-key indicator when editing Base URL origin", async () => {
    const client = createMockClient({
      listModels: mock(async () => []),
    });
    const { view } = renderModal({
      client,
      initialTab: "settings",
      config: {
        enabled: true,
        preset: "deepseek",
        baseUrl: "https://api.deepseek.com",
        model: "deepseek-flash",
        hasApiKey: true,
      },
    });

    expect(view.getByText("已保存在系统钥匙串")).toBeTruthy();
    fireEvent.click(view.getByRole("button", { name: "拉取模型" }));
    await waitFor(() => expect(view.getByText(/未发现可用模型/)).toBeTruthy());

    // Changing Base URL to a different origin hides saved-key indicator and clears stale empty-models notice
    fireEvent.change(view.getByLabelText("接口 Base URL"), {
      target: { value: "https://proxy.example.com/v1" },
    });
    expect(view.queryByText("已保存在系统钥匙串")).toBeNull();
    expect(view.queryByText(/未发现可用模型/)).toBeNull();
  });
});
