import { describe, expect, mock, test } from "bun:test";
import { act, fireEvent, render, waitFor } from "@testing-library/react";
import type {
  AIProposal,
  AIReviewReport,
  ActionBatchInput,
  ActionBatchSummary,
  BatchResult,
  CaptureRequest,
  ConfigView,
  ConnectionTestInput,
  ConnectionTestResult,
  List,
  SaveConfigInput,
  StreamEvent,
  TaskView,
  UndoBatchOutcome,
} from "../../generated/mygo";
import { AICopilotModal, type AIClient, type AICopilotModalProps } from "./AICopilotModal";
import { isAIConfigError } from "./aiClient";
import { formatUndoConflictItem } from "./aiDisplay";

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
  model: "qwen3:8b",
  hasApiKey: false,
};

const enabledConfig: ConfigView = {
  enabled: true,
  preset: "ollama",
  baseUrl: "http://127.0.0.1:11434/v1",
  model: "qwen3:8b",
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
      details: ["状态：改为不做了", "截止：清空截止日期"],
      highImpactWarnings: ["将标记任务为不做了", "将清空现有截止日期"],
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
  preview: { dryRun: true, summary: "AI 混沌捕获", opCount: 2, effects: [] },
};

const sampleScheduleProposal: AIProposal = {
  ...sampleCaptureProposal,
  kind: "schedule",
  summary: "AI 智能排期",
  plan: { ...sampleCaptureProposal.plan, summary: "AI 智能排期" },
};

const sampleBreakdownProposal: AIProposal = {
  kind: "breakdown",
  assistantMessage: "已拆解为 2 个可执行步骤。",
  summary: "拆解任务：筹备版本发布",
  items: [
    {
      index: 0,
      op: "add_subtasks",
      badge: "拆分子任务",
      targetTitle: "筹备版本发布",
      details: ["+ 整理发版说明", "+ 回归核心流程"],
    },
  ],
  plan: {
    source: "ai",
    summary: "拆解任务：筹备版本发布",
    ops: [{ op: "add_subtasks", taskId: "task-launch", titles: ["整理发版说明", "回归核心流程"] }],
  },
  preview: { dryRun: true, summary: "拆解任务：筹备版本发布", opCount: 1, effects: [] },
  breakdownAdvice: {
    recommendedFocusMinutes: 35,
    estimatedPomodoros: 2,
    focusTip: "先完成发版说明再进入联调验证",
  },
};

const sampleReviewProposal: AIProposal = {
  ...sampleCaptureProposal,
  kind: "review",
  summary: "复盘后续整理",
  plan: { ...sampleCaptureProposal.plan, summary: "复盘后续整理" },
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
    testConnection: mock(async (): Promise<ConnectionTestResult> => ({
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
    proposeSchedule: mock(async () => sampleScheduleProposal),
    proposeBreakdown: mock(async () => sampleBreakdownProposal),
    generateReview: mock(async (): Promise<AIReviewReport> => ({
      periodStartDate: "2026-12-20",
      periodEndDate: "2026-12-27",
      headline: "本周节奏稳定",
      highlights: ["完成 5 项高优任务"],
      procrastinationNotes: ["有 1 项发布任务延期"],
      nextActions: ["优先处理发版清单"],
      suggestedProposal: sampleReviewProposal,
    })),
    applyProposal: mock(
      async (plan): Promise<BatchResult> => ({
        batchId: "batch-102",
        dryRun: false,
        summary: plan.summary || "AI 混沌捕获",
        opCount: plan.ops.length,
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
  const onBusyChange = overrides.onBusyChange ?? mock(() => {});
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
      onBusyChange={onBusyChange}
      client={client}
      {...overrides}
    />
  );
  return { view, client, onClose, onConfigChange, onApplied, onStartFocus, onBusyChange };
}

describe("AICopilotModal invariants", () => {
  test("blocks actions while AI is disabled, surfaces onboarding/warnings, supports save-and-enable, and clears API key after save", async () => {
    const client = createMockClient();
    const { view, onConfigChange } = renderModal({
      config: { ...disabledConfig, keychainWarning: "系统钥匙串暂不可用，请检查权限" },
      client,
    });

    expect(view.getByText(/默认关闭/)).toBeTruthy();
    expect(client.proposeCapture).toHaveBeenCalledTimes(0);

    // Recent batches should not clutter DisabledOnboarding
    expect(view.queryByLabelText("最近 AI 变更记录")).toBeNull();

    fireEvent.click(view.getByRole("button", { name: /前往.*设置/ }));
    expect(view.getByText(/系统钥匙串暂不可用/)).toBeTruthy();
    expect(view.queryByLabelText("最近 AI 变更记录")).toBeNull();

    fireEvent.click(view.getByRole("button", { name: "自定义" }));
    const urlInput = view.getByLabelText("接口 Base URL") as HTMLInputElement;
    fireEvent.change(urlInput, { target: { value: "http://192.168.1.50:8000/v1" } });
    expect(view.getByText(/明文/)).toBeTruthy();
    expect(view.getByText("有未保存的设置更改")).toBeTruthy();

    // Unsaved API key clears immediately when switching presets
    const keyInput = view.getByLabelText(/API Key/) as HTMLInputElement;
    fireEvent.change(keyInput, { target: { value: "sk-must-clear-on-switch" } });
    fireEvent.click(view.getByRole("button", { name: "OpenAI" }));
    expect(keyInput.value).toBe("");

    fireEvent.click(view.getByRole("button", { name: "自定义" }));
    fireEvent.change(urlInput, { target: { value: "http://192.168.1.50:8000/v1" } });
    fireEvent.change(view.getByLabelText("模型名称"), { target: { value: "custom-model" } });
    fireEvent.change(keyInput, { target: { value: "sk-live-secret-999" } });

    // One-click explicit "保存并启用" enables AI and provides "开始使用" jump
    fireEvent.click(view.getByRole("button", { name: "保存并启用" }));
    await waitFor(() => {
      expect(client.saveConfig).toHaveBeenCalledWith({
        enabled: true,
        preset: "custom",
        baseUrl: "http://192.168.1.50:8000/v1",
        model: "custom-model",
        apiKey: "sk-live-secret-999",
      });
      expect(onConfigChange).toHaveBeenCalledTimes(1);
      expect(keyInput.value).toBe("");
      expect(view.getByText(/已保存并启用/)).toBeTruthy();
      expect(view.getByRole("button", { name: "开始使用" })).toBeTruthy();
    });
  });

  test("renders field-level diff, isolates proposals per tab, supports Cmd+Enter capture, discard, and failure retention", async () => {
    let failApply = true;
    const client = createMockClient({
      applyProposal: mock(async (plan: ActionBatchInput) => {
        if (failApply) {
          failApply = false;
          throw new Error("disk locked");
        }
        return { batchId: "batch-102", dryRun: false, summary: plan.summary || "AI 混沌捕获", opCount: 2, effects: [] };
      }),
    });
    const { view, onApplied } = renderModal({ client });

    const captureInput = view.getByLabelText("混沌捕获输入") as HTMLTextAreaElement;
    fireEvent.change(captureInput, { target: { value: "明天提交发版检查清单" } });
    // Cmd+Enter submits capture
    fireEvent.keyDown(captureInput, { key: "Enter", metaKey: true });

    await waitFor(() => {
      expect(view.getByText("提交发版检查清单")).toBeTruthy();
      expect(view.getByText(/将标记任务为不做了/)).toBeTruthy();
    });

    // Cross-tab isolation: Capture proposal must NOT bleed onto Schedule tab, and background tab exposes sr-only cue
    fireEvent.click(view.getByRole("tab", { name: "智能排期" }));
    expect(view.queryByLabelText("变更预览")).toBeNull();
    fireEvent.click(view.getByRole("tab", { name: /混沌捕获.*有待确认提案/ }));
    expect(view.getByLabelText("变更预览")).toBeTruthy();

    // Failed applyProposal preserves preview & draft
    fireEvent.click(view.getByRole("button", { name: "确认应用" }));
    await waitFor(() => {
      expect(view.getByRole("alert").textContent).toContain("disk locked");
      expect(view.getByLabelText("变更预览")).toBeTruthy();
      expect((view.getByLabelText("混沌捕获输入") as HTMLTextAreaElement).value).toBe("明天提交发版检查清单");
    });

    // Second apply succeeds, clears capture draft, and calls onApplied
    fireEvent.click(view.getByRole("button", { name: "确认应用" }));
    await waitFor(() => {
      expect(client.applyProposal).toHaveBeenCalledTimes(2);
      expect(onApplied).toHaveBeenCalledTimes(1);
      expect((view.getByLabelText("混沌捕获输入") as HTMLTextAreaElement).value).toBe("");
    });

    // Generate again and discard
    fireEvent.change(view.getByLabelText("混沌捕获输入"), { target: { value: "放弃测试" } });
    fireEvent.click(view.getByRole("button", { name: /生成变更计划/ }));
    await waitFor(() => expect(view.getByLabelText("变更预览")).toBeTruthy());
    fireEvent.click(view.getByRole("button", { name: "放弃提案" }));
    expect(view.queryByLabelText("变更预览")).toBeNull();
  });

  test("covers ScheduleTab scope counts, empty-scope guard, Enter submit, and ReviewTab report + suggested proposal", async () => {
    const client = createMockClient();
    const { view, onApplied } = renderModal({ client, initialTab: "schedule" });

    expect(view.getByText(/当前范围共 1 项待办/)).toBeTruthy();
    fireEvent.change(view.getByLabelText("排期视野"), { target: { value: "14" } });
    fireEvent.change(view.getByLabelText("限定清单（可选）"), { target: { value: "list-work" } });
    const goalInput = view.getByLabelText("排期目标或偏好（可选）");
    fireEvent.change(goalInput, { target: { value: "轻负荷排期" } });
    fireEvent.submit(goalInput.closest("form")!);

    await waitFor(() => {
      expect(client.proposeSchedule).toHaveBeenCalledTimes(1);
      const calls = (client.proposeSchedule as unknown as { mock: { calls: unknown[][] } }).mock.calls;
      const req = calls[0][0] as { horizonDays?: number; listId?: string; goal?: string };
      expect(req.horizonDays).toBe(14);
      expect(req.listId).toBe("list-work");
      expect(req.goal).toBe("轻负荷排期");
      expect(view.getByText("AI 智能排期")).toBeTruthy();
    });

    // ReviewTab: renders narrative + nested suggestedProposal; discard preserves narrative
    fireEvent.click(view.getByRole("tab", { name: "专注复盘" }));
    fireEvent.change(view.getByLabelText("复盘周期"), { target: { value: "14" } });
    fireEvent.click(view.getByRole("button", { name: "生成复盘报告" }));

    await waitFor(() => {
      expect(view.getByText("本周节奏稳定")).toBeTruthy();
      expect(view.getByText("完成 5 项高优任务")).toBeTruthy();
      expect(view.getByText("复盘后续整理")).toBeTruthy();
    });

    fireEvent.click(view.getByRole("button", { name: "放弃提案" }));
    expect(view.getByText("本周节奏稳定")).toBeTruthy();
    expect(view.queryByText("复盘后续整理")).toBeNull();

    // Regenerate review with suggestedProposalNote & apply nested proposal
    client.generateReview = mock(async () => ({
      periodStartDate: "2026-12-20",
      periodEndDate: "2026-12-27",
      headline: "空要点周期",
      highlights: [],
      procrastinationNotes: [],
      nextActions: [],
      suggestedProposalNote: "部分建议操作已自动忽略",
      suggestedProposal: sampleReviewProposal,
    }));
    fireEvent.click(view.getByRole("button", { name: "生成复盘报告" }));
    await waitFor(() => {
      expect(view.getByText(/暂无更多详细复盘要点/)).toBeTruthy();
      expect(view.getByText("部分建议操作已自动忽略")).toBeTruthy();
    });
    fireEvent.click(view.getByRole("button", { name: "确认应用" }));
    await waitFor(() => {
      expect(onApplied).toHaveBeenCalledTimes(1);
      expect(view.getByText("空要点周期")).toBeTruthy();
    });

    // Empty Schedule scope disables submit cleanly
    view.unmount();
    const emptySchedule = renderModal({ client, initialTab: "schedule", tasks: [] });
    await waitFor(() => expect(emptySchedule.view.getByText(/暂无待排期/)).toBeTruthy());
    expect((emptySchedule.view.getByRole("button", { name: "生成排期建议" }) as HTMLButtonElement).disabled).toBe(true);
    await waitFor(() => expect(emptySchedule.view.getByLabelText("最近 AI 变更记录")).toBeTruthy());
  });

  test("Breakdown preserves Pomodoro focus CTA after apply, applies before focus in preview, excludes wont_do, and handles empty state", async () => {
    const otherTask: TaskView = { ...sampleTask, id: "task-other", title: "另一个任务" };
    const wontDoTask: TaskView = { ...sampleTask, id: "task-drop", title: "已放弃任务", status: "wont_do" };
    const { view, client, onStartFocus } = renderModal({
      tasks: [sampleTask, otherTask, wontDoTask],
      initialTab: "breakdown",
      initialBreakdownTask: { id: "task-launch", title: "筹备版本发布" },
    });

    // wont_do excluded from Breakdown dropdown
    expect(view.queryByRole("option", { name: "已放弃任务" })).toBeNull();

    // Flow A: Apply first -> post-apply focus-ready card remains usable even after changing dropdown
    fireEvent.click(view.getByRole("button", { name: "生成拆解计划" }));
    await waitFor(() => expect(view.getByText("+ 整理发版说明")).toBeTruthy());

    fireEvent.change(view.getByLabelText("选择要拆解的任务"), { target: { value: "task-other" } });
    fireEvent.click(view.getByRole("button", { name: "确认应用" }));
    await waitFor(() => {
      expect(client.applyProposal).toHaveBeenCalledTimes(1);
      expect(view.getByLabelText("拆解已应用专注建议")).toBeTruthy();
    });
    fireEvent.click(view.getByRole("button", { name: "按推荐时长开始专注" }));
    expect(onStartFocus).toHaveBeenCalledWith("task-launch", 35);

    // Flow B: Click "应用并按推荐时长开始专注" inside preview -> commits subtasks BEFORE starting focus,
    // and skips focus if applyProposal fails
    const events: string[] = [];
    let failFlowB = true;
    client.applyProposal = mock(async (plan: ActionBatchInput) => {
      events.push("apply-start");
      if (failFlowB) {
        failFlowB = false;
        throw new Error("write busy");
      }
      events.push("apply-done");
      return { batchId: "batch-flowb", dryRun: false, summary: plan.summary || "拆解", opCount: 1, effects: [] };
    });
    const orderedFocus = mock((_taskId: string, _minutes: number) => {
      events.push("focus-start");
    });
    view.rerender(
      <AICopilotModal
        open={true}
        config={enabledConfig}
        lists={[sampleList]}
        tasks={[sampleTask, otherTask, wontDoTask]}
        initialTab="breakdown"
        initialBreakdownTask={{ id: "task-launch", title: "筹备版本发布" }}
        onClose={() => {}}
        onConfigChange={() => {}}
        onStartFocus={orderedFocus}
        client={client}
      />
    );
    fireEvent.change(view.getByLabelText("选择要拆解的任务"), { target: { value: "task-launch" } });
    fireEvent.click(view.getByRole("button", { name: "生成拆解计划" }));
    await waitFor(() => expect(view.getByRole("button", { name: /应用并按推荐时长开始专注/ })).toBeTruthy());

    // First attempt fails -> must NOT invoke onStartFocus
    fireEvent.click(view.getByRole("button", { name: /应用并按推荐时长开始专注/ }));
    await waitFor(() => expect(view.getByRole("alert").textContent).toContain("write busy"));
    expect(orderedFocus).toHaveBeenCalledTimes(0);

    // Second attempt succeeds -> apply resolves BEFORE focus starts
    fireEvent.click(view.getByRole("button", { name: /应用并按推荐时长开始专注/ }));
    await waitFor(() => expect(orderedFocus).toHaveBeenCalledWith("task-launch", 35));
    expect(events).toEqual(["apply-start", "apply-start", "apply-done", "focus-start"]);

    // Empty open tasks renders guidance card with shortcut to Capture
    view.unmount();
    const emptyBd = renderModal({ initialTab: "breakdown", tasks: [wontDoTask] });
    await waitFor(() => expect(emptyBd.view.getByLabelText("最近 AI 变更记录")).toBeTruthy());
    expect(emptyBd.view.getByText("暂无可拆解的未完成任务")).toBeTruthy();
    fireEvent.click(emptyBd.view.getByRole("button", { name: "前往混沌捕获" }));
    expect(emptyBd.view.getByLabelText("混沌捕获输入")).toBeTruthy();
  });

  test("cancelling in-flight request aborts AbortSignal, modal close aborts, and errors offer Settings recovery link", async () => {
    let capturedSignal: AbortSignal | undefined;
    let resolvePending!: (proposal: AIProposal) => void;
    let callCount = 0;

    const client = createMockClient({
      proposeCapture: mock((_req: CaptureRequest, signal?: AbortSignal) => {
        callCount++;
        if (callCount === 1) {
          capturedSignal = signal;
          return new Promise<AIProposal>((resolve) => { resolvePending = resolve; });
        }
        return Promise.reject(new Error("dial tcp 127.0.0.1:11434: connect: connection refused"));
      }),
    });

    const { view } = renderModal({ client });
    const textarea = view.getByLabelText("混沌捕获输入") as HTMLTextAreaElement;
    fireEvent.change(textarea, { target: { value: "保留这段不能丢失的草稿" } });
    fireEvent.click(view.getByRole("button", { name: /生成变更计划/ }));

    await waitFor(() => expect(capturedSignal).toBeDefined());
    fireEvent.click(view.getByRole("button", { name: "取消生成" }));
    expect(capturedSignal?.aborted).toBe(true);
    expect(textarea.value).toBe("保留这段不能丢失的草稿");

    await act(async () => {
      resolvePending(sampleCaptureProposal);
      await Promise.resolve();
    });
    expect(view.queryByText("提交发版检查清单")).toBeNull();

    // Connection refused error shows Chinese copy + one-click "前往模型设置" recovery button
    fireEvent.click(view.getByRole("button", { name: /生成变更计划/ }));
    await waitFor(() => {
      expect(view.getByRole("alert").textContent).toContain("无法连接到模型服务");
      expect(textarea.value).toBe("保留这段不能丢失的草稿");
      expect(view.getByRole("button", { name: "前往模型设置" })).toBeTruthy();
    });
    fireEvent.click(view.getByRole("button", { name: "前往模型设置" }));
    expect(view.getByLabelText("接口 Base URL")).toBeTruthy();
  });

  test("recent batch undo humanizes conflicts, supports dismiss, force undo, normal undo, error alert, and undone badge", async () => {
    let mode: "conflict" | "normal" | "error" = "conflict";
    const undoMock = mock(async (_batchId: string, force: boolean): Promise<UndoBatchOutcome> => {
      if (mode === "error") throw new Error("undo failed");
      if (mode === "conflict" && !force) {
        return {
          undone: false,
          conflict: {
            batchId: "batch-101",
            conflicts: [
              { entityType: "task", entityId: "task-launch", reason: "created task modified after batch" },
              { entityType: "tag", entityId: "0195a3b2-4444-7000-8000-000000000005", reason: "original tag deleted after batch" },
            ],
          },
        };
      }
      return {
        undone: true,
        result: {
          batchId: "batch-101",
          summary: "AI 混沌捕获：2 项变更",
          forced: force,
          restoredTasks: ["task-launch"],
          restoredSubtasks: [],
          deletedTasks: [],
          deletedSubtasks: [],
          deletedLists: [],
        },
      };
    });

    const olderUndone: ActionBatchSummary = {
      id: "batch-100",
      source: "ai",
      summary: "更早的已撤销批次",
      opCount: 1,
      createdAtMs: 1_699_999_000_000,
      undoneAtMs: 1_699_999_500_000,
    };
    const client = createMockClient({
      undoBatch: undoMock,
      listRecentBatches: mock(async () => [sampleBatch, olderUndone]),
    });
    const { view, onApplied } = renderModal({ client });

    await waitFor(() => expect(view.getByText("AI 混沌捕获：2 项变更")).toBeTruthy());
    // Older batches collapse cleanly inside disclosure showing 已撤销 badge
    expect(view.getByText("更早的 1 条变更记录")).toBeTruthy();
    expect(view.getByText("已撤销")).toBeTruthy();

    fireEvent.click(view.getByRole("button", { name: "撤销" }));
    await waitFor(() => {
      const alertText = view.getByRole("alert").textContent || "";
      expect(alertText).toContain("任务「筹备版本发布」");
      expect(alertText).toContain("应用后已被人工编辑过");
      expect(alertText).toContain("标签（0195a3b2…）");
      expect(alertText).toContain("该标签在应用后已被删除");
      expect(view.getByRole("button", { name: "强制覆盖撤销" })).toBeTruthy();
    });
    expect(undoMock).toHaveBeenCalledWith("batch-101", false);
    expect(onApplied).toHaveBeenCalledTimes(0);

    // Dismiss conflict banner
    fireEvent.click(view.getByRole("button", { name: "取消" }));
    expect(view.queryByRole("button", { name: "强制覆盖撤销" })).toBeNull();

    // Trigger conflict again and force undo
    fireEvent.click(view.getByRole("button", { name: "撤销" }));
    await waitFor(() => expect(view.getByRole("button", { name: "强制覆盖撤销" })).toBeTruthy());
    fireEvent.click(view.getByRole("button", { name: "强制覆盖撤销" }));
    await waitFor(() => {
      expect(undoMock).toHaveBeenCalledWith("batch-101", true);
      expect(onApplied).toHaveBeenCalledTimes(1);
    });

    // Normal undo & error alert paths
    mode = "normal";
    fireEvent.click(view.getByRole("button", { name: "撤销" }));
    await waitFor(() => expect(onApplied).toHaveBeenCalledTimes(2));

    mode = "error";
    fireEvent.click(view.getByRole("button", { name: "撤销" }));
    await waitFor(() => expect(view.getByRole("alert").textContent).toContain("undo failed"));
  });

  test("enforces accessible tabs, busy locks (Escape/backdrop/close/tab/onBusyChange), and close-abort", async () => {
    let capturedSignal: AbortSignal | undefined;
    let resolvePending!: (proposal: AIProposal) => void;
    const client = createMockClient({
      proposeCapture: mock((_req: CaptureRequest, signal?: AbortSignal) => {
        capturedSignal = signal;
        return new Promise<AIProposal>((resolve) => { resolvePending = resolve; });
      }),
    });
    const { view, onClose, onBusyChange } = renderModal({ client });

    // WAI-ARIA tablist/tab/tabpanel & ArrowRight/Home/End keyboard navigation
    const tablist = view.getByRole("tablist");
    const captureTab = view.getByRole("tab", { name: "混沌捕获" });
    expect(view.getByRole("tabpanel").getAttribute("aria-labelledby")).toBe(captureTab.id);
    fireEvent.keyDown(tablist, { key: "ArrowRight" });
    expect(view.getByRole("tab", { name: "智能排期" }).getAttribute("aria-selected")).toBe("true");
    fireEvent.keyDown(tablist, { key: "End" });
    expect(view.getByRole("tab", { name: "模型设置" }).getAttribute("aria-selected")).toBe("true");
    fireEvent.keyDown(tablist, { key: "Home" });
    expect(view.getByRole("tab", { name: "混沌捕获" }).getAttribute("aria-selected")).toBe("true");

    // Start in-flight request -> Escape, backdrop click, close button, and sibling tabs are locked
    fireEvent.change(view.getByLabelText("混沌捕获输入"), { target: { value: "测试忙锁" } });
    fireEvent.click(view.getByRole("button", { name: /生成变更计划/ }));
    await waitFor(() => expect(view.getByRole("button", { name: "取消生成" })).toBeTruthy());
    expect(onBusyChange).toHaveBeenCalledWith(true);

    fireEvent.keyDown(window, { key: "Escape" });
    fireEvent.click(view.getByRole("dialog").parentElement!);
    expect((view.getByRole("button", { name: "关闭 AI 助手" }) as HTMLButtonElement).disabled).toBe(true);
    expect((view.getByRole("tab", { name: "智能排期" }) as HTMLButtonElement).disabled).toBe(true);
    expect(onClose).toHaveBeenCalledTimes(0);

    // Closing modal via open=false aborts in-flight signal cleanly
    view.rerender(
      <AICopilotModal
        open={false}
        config={enabledConfig}
        lists={[sampleList]}
        tasks={[sampleTask]}
        onClose={onClose}
        onConfigChange={() => {}}
        onBusyChange={onBusyChange}
        client={client}
      />
    );
    expect(capturedSignal?.aborted).toBe(true);
    await act(async () => { resolvePending(sampleCaptureProposal); });
  });

  test("covers settings testConnection/cancel, two-step ClearAPIKey, save failure key retention, /models discovery, and streaming reasoning status", async () => {
    let finishStream!: (proposal: AIProposal) => void;
    let streamCb: ((ev: StreamEvent) => void) | undefined;
    let testAbortSignal: AbortSignal | undefined;
    let resolveStaleTest!: (res: ConnectionTestResult) => void;
    let testCall = 0;
    let failSave = true;

    const client = createMockClient({
      testConnection: mock((_in: ConnectionTestInput, signal?: AbortSignal) => {
        testCall += 1;
        testAbortSignal = signal;
        if (testCall === 1) {
          return new Promise<ConnectionTestResult>(() => {});
        }
        if (testCall === 2) {
          return Promise.resolve({ ok: true, model: "deepseek-flash", latencyMs: 42, message: "ok" });
        }
        return new Promise<ConnectionTestResult>((resolve) => {
          resolveStaleTest = resolve;
        });
      }),
      saveConfig: mock(async (input: SaveConfigInput) => {
        if (failSave && !input.clearApiKey) {
          failSave = false;
          throw new Error("keychain locked");
        }
        return {
          enabled: input.enabled,
          preset: input.preset,
          baseUrl: input.baseUrl,
          model: input.model,
          hasApiKey: !input.clearApiKey && Boolean(input.apiKey),
        };
      }),
      proposeCapture: mock(
        (_req: CaptureRequest, _signal?: AbortSignal, onEvent?: (ev: StreamEvent) => void) => {
          streamCb = onEvent;
          return new Promise<AIProposal>((resolve) => { finishStream = resolve; });
        }
      ),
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

    // 1) Two-step ClearAPIKey confirmation clears ONLY saved key without committing edited model
    fireEvent.change(view.getByLabelText("模型名称"), { target: { value: "edited-draft-model" } });
    fireEvent.click(view.getByRole("button", { name: "清除已存密钥" }));
    expect(client.saveConfig).toHaveBeenCalledTimes(0);
    expect(view.getByText(/确认从系统钥匙串永久删除/)).toBeTruthy();
    fireEvent.click(view.getByRole("button", { name: "确认清除密钥" }));
    await waitFor(() => {
      expect(client.saveConfig).toHaveBeenCalledWith({
        enabled: true,
        preset: "deepseek",
        baseUrl: "https://api.deepseek.com",
        model: "deepseek-flash",
        clearApiKey: true,
      });
      expect(view.getByText(/已清除该预设保存的 API Key/)).toBeTruthy();
    });

    // 2) Failed save preserves unsaved API key input
    const keyInput = view.getByLabelText(/API Key/) as HTMLInputElement;
    fireEvent.change(keyInput, { target: { value: "sk-keep-on-fail" } });
    fireEvent.click(view.getByRole("button", { name: "保存配置" }));
    await waitFor(() => {
      expect(view.getByRole("alert").textContent).toContain("keychain locked");
      expect(keyInput.value).toBe("sk-keep-on-fail");
    });

    // 3) Test connection cancel, success banner, and stale-result suppression (versionRef)
    fireEvent.click(view.getByRole("button", { name: "测试连接" }));
    await waitFor(() => expect(view.getByRole("button", { name: "取消请求" })).toBeTruthy());
    fireEvent.click(view.getByRole("button", { name: "取消请求" }));
    expect(testAbortSignal?.aborted).toBe(true);

    fireEvent.click(view.getByRole("button", { name: "测试连接" }));
    await waitFor(() => {
      const statuses = view.getAllByRole("status").map((el) => el.textContent ?? "");
      expect(statuses.some((txt) => txt.includes("连接成功：deepseek-flash（42 ms）"))).toBe(true);
    });

    // Start a third testConnection, mutate model before it resolves -> stale result must be suppressed
    fireEvent.click(view.getByRole("button", { name: "测试连接" }));
    await waitFor(() => expect(resolveStaleTest).toBeDefined());
    fireEvent.change(view.getByLabelText("模型名称"), { target: { value: "deepseek-v4-pro" } });
    await act(async () => {
      resolveStaleTest({ ok: true, model: "stale-model", latencyMs: 99, message: "stale" });
      await Promise.resolve();
    });
    expect(view.queryByText(/stale-model/)).toBeNull();

    // 4) Dynamic /models discovery picker
    fireEvent.click(view.getByRole("button", { name: "拉取模型" }));
    await waitFor(() => expect(view.getByLabelText("选择已拉取模型")).toBeTruthy());
    fireEvent.change(view.getByLabelText("选择已拉取模型"), { target: { value: "deepseek-v4-pro" } });
    expect((view.getByLabelText("模型名称") as HTMLInputElement).value).toBe("deepseek-v4-pro");

    // 5) Live streaming reasoning transitions status to "正在思考…" outside <details> and collapses on completion
    fireEvent.click(view.getByRole("tab", { name: "混沌捕获" }));
    fireEvent.change(view.getByLabelText("混沌捕获输入"), { target: { value: "整理本周发布计划" } });
    fireEvent.click(view.getByRole("button", { name: /生成变更计划/ }));

    await waitFor(() => expect(streamCb).toBeDefined());
    await act(async () => {
      streamCb?.({ kind: "status", delta: "正在连接模型…" });
      streamCb?.({ kind: "reasoning", delta: "正在拆解任务优先级和截止日期…" });
    });
    await waitFor(() => {
      expect(view.getByRole("status").textContent).toContain("正在思考…");
      const liveDetails = view.getByLabelText("流式生成进度").querySelector("details");
      expect(liveDetails?.open).toBe(true);
      expect(view.getByLabelText("流式生成进度").getAttribute("role")).toBeNull();
    });
    await act(async () => {
      streamCb?.({ kind: "tool_progress", chars: 256 });
    });
    await waitFor(() => expect(view.getByText(/256 字符/)).toBeTruthy());

    await act(async () => {
      finishStream({ ...sampleCaptureProposal, reasoning: "完整推理摘要：按重要紧急排序。" });
    });
    await waitFor(() => {
      expect(view.getByText("提交发版检查清单")).toBeTruthy();
      const doneDetails = view.getByLabelText("变更预览").querySelector("details");
      expect(doneDetails?.open).toBe(false);
    });
  });

  test("shows empty-models feedback and clears saved-key indicator when editing Base URL origin", async () => {
    const client = createMockClient({ listModels: mock(async () => []) });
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

    fireEvent.change(view.getByLabelText("接口 Base URL"), { target: { value: "https://proxy.example.com/v1" } });
    expect(view.queryByText("已保存在系统钥匙串")).toBeNull();
    expect(view.queryByText(/未发现可用模型/)).toBeNull();
  });

  test("formatUndoConflictItem maps all Go actions_undo.go entity types and reasons to humanized Chinese", () => {
    const cases: Array<{
      item: { entityType: string; entityId: string; reason: string };
      wantLabel: string;
      wantReason: string;
    }> = [
      {
        item: { entityType: "task", entityId: "task-launch", reason: "task modified after batch" },
        wantLabel: "任务「筹备版本发布」",
        wantReason: "该任务在应用后已被人工编辑过",
      },
      {
        item: { entityType: "task", entityId: "task-launch", reason: "created task modified after batch" },
        wantLabel: "任务「筹备版本发布」",
        wantReason: "该新建任务在应用后已被人工编辑过",
      },
      {
        item: { entityType: "task", entityId: "0195a3b2-9999-7000-8000-000000000001", reason: "task deleted after batch" },
        wantLabel: "任务（0195a3b2…）",
        wantReason: "该任务在应用后已被删除",
      },
      {
        item: { entityType: "task_tags", entityId: "task-launch", reason: "task tags modified after batch" },
        wantLabel: "任务「筹备版本发布」",
        wantReason: "该任务的标签在应用后已被人工修改过",
      },
      {
        item: { entityType: "task_tags", entityId: "task-launch", reason: "tags on created task changed after batch" },
        wantLabel: "任务「筹备版本发布」",
        wantReason: "该新建任务的标签在应用后已被人工修改过",
      },
      {
        item: { entityType: "subtasks", entityId: "task-launch", reason: "subtasks on created task changed after batch" },
        wantLabel: "任务「筹备版本发布」",
        wantReason: "该新建任务下的子任务在应用后已被人工修改过",
      },
      {
        item: { entityType: "subtask", entityId: "0195a3b2-1111-7000-8000-000000000002", reason: "created subtask modified after batch" },
        wantLabel: "子任务（0195a3b2…）",
        wantReason: "该子任务在应用后已被人工修改过",
      },
      {
        item: { entityType: "subtask", entityId: "sub-short", reason: "subtask deleted after batch" },
        wantLabel: "子任务（sub-short）",
        wantReason: "该子任务在应用后已被删除",
      },
      {
        item: { entityType: "list", entityId: "list-work", reason: "created list modified after batch" },
        wantLabel: "清单「工作」",
        wantReason: "该清单在应用后已被人工编辑过",
      },
      {
        item: { entityType: "list", entityId: "0195a3b2-2222-7000-8000-000000000003", reason: "original list deleted after batch" },
        wantLabel: "清单（0195a3b2…）",
        wantReason: "该清单在应用后已被删除",
      },
      {
        item: { entityType: "tag", entityId: "0195a3b2-4444-7000-8000-000000000005", reason: "original tag deleted after batch" },
        wantLabel: "标签（0195a3b2…）",
        wantReason: "该标签在应用后已被删除",
      },
      {
        item: { entityType: "list", entityId: "list-work", reason: "list contains post-batch task task-launch" },
        wantLabel: "清单「工作」",
        wantReason: "批后该清单下新增了任务「筹备版本发布」",
      },
      {
        item: { entityType: "list", entityId: "list-work", reason: "list contains post-batch task 0195a3b2-3333-7000-8000-000000000004" },
        wantLabel: "清单「工作」",
        wantReason: "批后该清单下新增了任务（0195a3b2…）",
      },
    ];

    for (const tc of cases) {
      const got = formatUndoConflictItem(tc.item, [sampleTask], [sampleList]);
      expect(got.label).toBe(tc.wantLabel);
      expect(got.reason).toBe(tc.wantReason);
      expect(got.rawId).toBe(tc.item.entityId);
    }
  });

  test("isAIConfigError identifies AI configuration/model 404 errors without misclassifying domain record misses", () => {
    expect(isAIConfigError(new Error(`model "qwen3:8b" not found`))).toBe(true);
    expect(isAIConfigError(new Error("models endpoint returned HTTP 404: 404 page not found"))).toBe(true);
    expect(isAIConfigError(new Error("task not found"))).toBe(false);
    expect(isAIConfigError(new Error('op[0] (update_task): task "0195" not found'))).toBe(false);
    expect(isAIConfigError(new Error("action batch not found"))).toBe(false);
    expect(isAIConfigError(new Error("AI generation failed: AI response was truncated by output token limit (finish_reason=length)"))).toBe(false);
    expect(isAIConfigError(new Error("AI generation failed: AI response was blocked by provider content filter (finish_reason=content-filter)"))).toBe(false);
    expect(isAIConfigError(new Error("AI generation failed: AI response stopped due to an upstream provider error (finish_reason=error)"))).toBe(false);
    expect(isAIConfigError(new Error("AI generation failed: AI response stream ended before completion"))).toBe(false);
    expect(isAIConfigError(new Error("AI generation failed: stream transport error: unexpected EOF"))).toBe(false);
  });
});
