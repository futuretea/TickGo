import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import type {
  AIProposal,
  AIReviewReport,
  ActionBatchSummary,
  ConfigView,
  ConnectionTestInput,
  ConnectionTestResult,
  List,
  ListModelsInput,
  ModelInfo,
  SaveConfigInput,
  TaskView,
  UndoConflictError,
} from "../../generated/mygo";
import { localTimezone } from "../../lib/date";
import { formatUserError } from "../../lib/errors";
import {
  defaultAIClient,
  EMPTY_STREAM,
  isAIConfigError,
  reduceStreamEvent,
  type AIClient,
  type AITab,
  type AppliedFocusReady,
  type StreamCallback,
  type StreamProgressState,
} from "./aiClient";

export type { AIClient, AITab, AppliedFocusReady, StreamCallback, StreamProgressState };
export { defaultAIClient, reduceStreamEvent };

type RunnerKind = "none" | "workflow" | "test" | "models";

function useCancellableRunner(
  setErrState: (msg: string | null, needsSettings?: boolean) => void,
  setNoticeState: (msg: string | null, action?: "go_workflow" | null) => void
) {
  const [activeKind, setActiveKind] = useState<RunnerKind>("none");
  const [stream, setStream] = useState<StreamProgressState>(EMPTY_STREAM);
  const abortRef = useRef<AbortController | null>(null);
  const reqIdRef = useRef(0);

  useEffect(
    () => () => {
      reqIdRef.current += 1;
      abortRef.current?.abort();
      abortRef.current = null;
    },
    []
  );

  const abort = useCallback(() => {
    reqIdRef.current += 1;
    abortRef.current?.abort();
    abortRef.current = null;
    setActiveKind("none");
    setStream(EMPTY_STREAM);
  }, []);

  const run = useCallback(
    async <T,>(
      kind: Exclude<RunnerKind, "none">,
      label: string,
      fn: (signal: AbortSignal, onEvent: StreamCallback) => Promise<T>,
      onSuccess: (res: T) => void
    ) => {
      abort();
      const controller = new AbortController();
      abortRef.current = controller;
      const reqId = reqIdRef.current;
      setActiveKind(kind);
      setStream(kind === "workflow" ? { ...EMPTY_STREAM, status: "正在请求模型…" } : EMPTY_STREAM);
      setErrState(null, false);
      setNoticeState(null, null);
      const onEvent: StreamCallback = (ev) => {
        if (reqId !== reqIdRef.current || controller.signal.aborted) return;
        setStream((prev) => reduceStreamEvent(prev, ev));
      };
      try {
        const res = await fn(controller.signal, onEvent);
        if (reqId !== reqIdRef.current || controller.signal.aborted) return;
        onSuccess(res);
      } catch (e) {
        if (reqId !== reqIdRef.current || controller.signal.aborted) return;
        setErrState(formatUserError(label, e), isAIConfigError(e));
      } finally {
        if (reqId === reqIdRef.current) {
          abortRef.current = null;
          setActiveKind("none");
          setStream(EMPTY_STREAM);
        }
      }
    },
    [abort, setErrState, setNoticeState]
  );

  const cancel = useCallback(() => {
    abort();
    setNoticeState("已取消本次请求，输入草稿已保留。", null);
  }, [abort, setNoticeState]);

  return {
    generating: activeKind !== "none",
    streaming: activeKind === "workflow",
    testing: activeKind === "test",
    fetchingModels: activeKind === "models",
    stream,
    abort,
    run,
    cancel,
  };
}

function useAIDrafts(
  initialBreakdownId: string,
  lists: List[],
  tasks: TaskView[],
  fallbackTask?: { id: string; title: string } | null
) {
  const [captureText, setCaptureText] = useState("");
  const [captureListId, setCaptureListId] = useState("");
  const [scheduleHorizon, setScheduleHorizon] = useState(7);
  const [scheduleListId, setScheduleListId] = useState("");
  const [scheduleGoal, setScheduleGoal] = useState("");
  const [breakdownTaskId, setBreakdownTaskId] = useState(initialBreakdownId);
  const [breakdownContext, setBreakdownContext] = useState("");
  const [reviewDays, setReviewDays] = useState(7);

  const validListIds = useMemo(() => new Set(lists.map((l) => l.id)), [lists]);
  const validTodoTaskIds = useMemo(() => {
    const ids = new Set(tasks.filter((t) => t.status === "todo").map((t) => t.id));
    if (fallbackTask?.id) {
      const matched = tasks.find((t) => t.id === fallbackTask.id);
      if (!matched || matched.status === "todo") ids.add(fallbackTask.id);
    }
    return ids;
  }, [tasks, fallbackTask]);

  const effectiveCaptureListId = captureListId && validListIds.has(captureListId) ? captureListId : "";
  const effectiveScheduleListId = scheduleListId && validListIds.has(scheduleListId) ? scheduleListId : "";
  const effectiveBreakdownTaskId = breakdownTaskId && validTodoTaskIds.has(breakdownTaskId) ? breakdownTaskId : "";

  return {
    captureText,
    setCaptureText,
    captureListId: effectiveCaptureListId,
    setCaptureListId,
    scheduleHorizon,
    setScheduleHorizon,
    scheduleListId: effectiveScheduleListId,
    setScheduleListId,
    scheduleGoal,
    setScheduleGoal,
    breakdownTaskId: effectiveBreakdownTaskId,
    setBreakdownTaskId,
    breakdownContext,
    setBreakdownContext,
    reviewDays,
    setReviewDays,
  };
}

function useBatchHistory(client: AIClient) {
  const [batches, setBatches] = useState<ActionBatchSummary[]>([]);
  const [undoConflict, setUndoConflict] = useState<UndoConflictError | null>(null);
  const seqRef = useRef(0);

  const refreshBatches = useCallback(async () => {
    const seq = ++seqRef.current;
    try {
      const list = await client.listRecentBatches(5);
      if (seq === seqRef.current) setBatches(list ?? []);
    } catch (e) {
      console.debug("AI recent batches unavailable:", e);
    }
  }, [client]);

  return { batches, undoConflict, setUndoConflict, refreshBatches };
}

interface MutationDeps {
  client: AIClient;
  onConfigChange: (cfg: ConfigView) => void;
  onApplied?: (msg: string) => void;
  onAppliedProposal: (target: AIProposal) => void;
  refreshBatches: () => Promise<void>;
  setUndoConflict: (c: UndoConflictError | null) => void;
  setErrState: (msg: string | null, needsSettings?: boolean) => void;
  setNoticeState: (msg: string | null, action?: "go_workflow" | null) => void;
}

function useAIMutations(deps: MutationDeps) {
  const [mutating, setMutating] = useState(false);
  const [savingConfig, setSavingConfig] = useState(false);
  const mutatingRef = useRef(false);

  const runMutation = useCallback(
    async <T,>(label: string, fn: () => Promise<T>, isSave = false): Promise<T | undefined> => {
      if (mutatingRef.current) return undefined;
      mutatingRef.current = true;
      setMutating(true);
      if (isSave) setSavingConfig(true);
      deps.setErrState(null, false);
      deps.setNoticeState(null, null);
      try {
        return await fn();
      } catch (e) {
        deps.setErrState(formatUserError(label, e), isAIConfigError(e));
        return undefined;
      } finally {
        mutatingRef.current = false;
        setMutating(false);
        if (isSave) setSavingConfig(false);
      }
    },
    [deps]
  );

  const applyProposal = useCallback(
    async (target: AIProposal): Promise<boolean> => {
      const res = await runMutation("应用变更失败", () => deps.client.applyProposal(target.plan));
      if (!res) return false;
      deps.onAppliedProposal(target);
      const msg = `已应用：${res.summary}（${res.opCount} 项）`;
      deps.setNoticeState(msg, null);
      await deps.refreshBatches();
      deps.onApplied?.(msg);
      return true;
    },
    [deps, runMutation]
  );

  const undoBatch = useCallback(
    async (batchId: string, force: boolean) => {
      const outcome = await runMutation("撤销失败", () => deps.client.undoBatch(batchId, force));
      if (!outcome) return;
      if (!outcome.undone && outcome.conflict) {
        deps.setUndoConflict(outcome.conflict);
        return;
      }
      deps.setUndoConflict(null);
      const msg = `已撤销：${outcome.result?.summary || "最近变更"}`;
      deps.setNoticeState(msg, null);
      await deps.refreshBatches();
      deps.onApplied?.(msg);
    },
    [deps, runMutation]
  );

  const saveConfig = useCallback(
    async (input: SaveConfigInput): Promise<boolean> => {
      const updated = await runMutation("保存配置失败", () => deps.client.saveConfig(input), true);
      if (!updated) return false;
      deps.onConfigChange(updated);
      if (input.clearApiKey) {
        deps.setNoticeState("已清除该预设保存的 API Key。", null);
      } else if (updated.enabled) {
        deps.setNoticeState("AI 助手已保存并启用。", "go_workflow");
      } else {
        deps.setNoticeState("配置已保存，但 AI 助手当前仍为关闭状态。", null);
      }
      return true;
    },
    [deps, runMutation]
  );

  return { mutating, savingConfig, applyProposal, undoBatch, saveConfig };
}

export interface ControllerArgs {
  open: boolean;
  lists: List[];
  tasks: TaskView[];
  initialTab?: AITab;
  initialBreakdownTask?: { id: string; title: string } | null;
  onConfigChange: (cfg: ConfigView) => void;
  onApplied?: (message: string) => void;
  client?: AIClient;
}

function createGenerators(
  client: AIClient,
  drafts: ReturnType<typeof useAIDrafts>,
  runner: ReturnType<typeof useCancellableRunner>,
  setProposal: (p: AIProposal) => void,
  setReviewReport: (r: AIReviewReport) => void,
  onStartBreakdown: () => void
) {
  const tz = localTimezone();
  return {
    generateCapture: () =>
      void runner.run(
        "workflow",
        "生成混沌捕获计划失败",
        (sig, onEv) =>
          client.proposeCapture(
            { rawText: drafts.captureText, timezone: tz, listId: drafts.captureListId || undefined },
            sig,
            onEv
          ),
        setProposal
      ),
    generateSchedule: () =>
      void runner.run(
        "workflow",
        "生成排期建议失败",
        (sig, onEv) =>
          client.proposeSchedule(
            {
              horizonDays: drafts.scheduleHorizon,
              timezone: tz,
              listId: drafts.scheduleListId || undefined,
              goal: drafts.scheduleGoal.trim() || undefined,
            },
            sig,
            onEv
          ),
        setProposal
      ),
    generateBreakdown: () => {
      onStartBreakdown();
      void runner.run(
        "workflow",
        "生成拆解计划失败",
        (sig, onEv) =>
          client.proposeBreakdown(
            {
              taskId: drafts.breakdownTaskId,
              timezone: tz,
              extraContext: drafts.breakdownContext.trim() || undefined,
            },
            sig,
            onEv
          ),
        setProposal
      );
    },
    generateReview: () =>
      void runner.run(
        "workflow",
        "生成复盘报告失败",
        (sig, onEv) => client.generateReview({ days: drafts.reviewDays, timezone: tz }, sig, onEv),
        setReviewReport
      ),
    testConnection: async (input: ConnectionTestInput) => {
      let result: ConnectionTestResult | null = null;
      await runner.run("test", "测试连接失败", (sig) => client.testConnection(input, sig), (res) => {
        result = res;
      });
      return result;
    },
    listModels: async (input: ListModelsInput) => {
      let result: ModelInfo[] | null = null;
      await runner.run("models", "拉取模型列表失败", (sig) => client.listModels(input, sig), (res) => {
        result = res;
      });
      return result;
    },
  };
}

function buildAppliedFocusReady(target: AIProposal, fallbackTaskId: string): AppliedFocusReady | null {
  if (target.kind !== "breakdown" || !target.breakdownAdvice) return null;
  const boundTaskId = target.plan.ops.find((op) => op.taskId)?.taskId ?? fallbackTaskId;
  if (!boundTaskId) return null;
  return {
    taskId: boundTaskId,
    taskTitle: target.items[0]?.targetTitle || "",
    advice: target.breakdownAdvice,
  };
}

function useModalLifecycleSync(
  open: boolean,
  initialTab: AITab | undefined,
  initialBreakdownTask: { id: string; title: string } | null | undefined,
  callbacks: {
    abort: () => void;
    refreshBatches: () => Promise<void>;
    resetView: () => void;
    setTab: (t: AITab) => void;
    setBreakdownTaskId: (id: string) => void;
  }
) {
  const cbRef = useRef(callbacks);
  cbRef.current = callbacks;

  useEffect(() => {
    if (!open) {
      cbRef.current.abort();
      return;
    }
    cbRef.current.resetView();
    if (initialBreakdownTask?.id) {
      cbRef.current.setBreakdownTaskId(initialBreakdownTask.id);
      cbRef.current.setTab("breakdown");
    } else if (initialTab) {
      cbRef.current.setTab(initialTab);
    }
    void cbRef.current.refreshBatches();
  }, [open, initialTab, initialBreakdownTask]);
}

function useSyncTargetTabOnOpen(
  open: boolean,
  initialTab: AITab | undefined,
  breakdownId: string | undefined,
  tab: AITab,
  setTab: (t: AITab) => void
) {
  const [prev, setPrev] = useState({ open, initialTab, breakdownId });
  const target: AITab | null = breakdownId ? "breakdown" : initialTab ?? null;
  if (open && (!prev.open || prev.initialTab !== initialTab || prev.breakdownId !== breakdownId)) {
    setPrev({ open, initialTab, breakdownId });
    if (target && tab !== target) setTab(target);
  } else if (!open && prev.open) {
    setPrev({ open: false, initialTab, breakdownId });
  }
}

export function useAICopilotController(args: ControllerArgs) {
  const client = args.client ?? defaultAIClient;
  const [tab, setTab] = useState<AITab>(args.initialBreakdownTask?.id ? "breakdown" : args.initialTab ?? "capture");
  useSyncTargetTabOnOpen(args.open, args.initialTab, args.initialBreakdownTask?.id, tab, setTab);
  const [proposal, setProposal] = useState<AIProposal | null>(null);
  const [appliedFocusReady, setAppliedFocusReady] = useState<AppliedFocusReady | null>(null);
  const [reviewReport, setReviewReport] = useState<AIReviewReport | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const [errNeedsSettings, setErrNeedsSettings] = useState(false);
  const [notice, setNotice] = useState<string | null>(null);
  const [noticeAction, setNoticeAction] = useState<"go_workflow" | null>(null);

  const setErrState = useCallback((msg: string | null, needsSettings = false) => {
    setErr(msg);
    setErrNeedsSettings(Boolean(msg && needsSettings));
  }, []);

  const setNoticeState = useCallback((msg: string | null, action: "go_workflow" | null = null) => {
    setNotice(msg);
    setNoticeAction(msg ? action : null);
  }, []);

  const drafts = useAIDrafts(args.initialBreakdownTask?.id ?? "", args.lists, args.tasks, args.initialBreakdownTask);
  const runner = useCancellableRunner(setErrState, setNoticeState);
  const history = useBatchHistory(client);
  const mutations = useAIMutations({
    client,
    onConfigChange: args.onConfigChange,
    onApplied: args.onApplied,
    onAppliedProposal: (target) => {
      setProposal(null);
      setReviewReport((prev) => (prev ? { ...prev, suggestedProposal: undefined } : prev));
      if (target.kind === "capture") drafts.setCaptureText("");
      const ready = buildAppliedFocusReady(target, drafts.breakdownTaskId);
      if (ready) setAppliedFocusReady(ready);
    },
    refreshBatches: history.refreshBatches,
    setUndoConflict: history.setUndoConflict,
    setErrState,
    setNoticeState,
  });

  useModalLifecycleSync(args.open, args.initialTab, args.initialBreakdownTask, {
    abort: runner.abort,
    refreshBatches: history.refreshBatches,
    resetView: () => {
      setErrState(null, false);
      setNoticeState(null, null);
      setProposal(null);
      setAppliedFocusReady(null);
      setReviewReport((prev) => (prev ? { ...prev, suggestedProposal: undefined } : prev));
      history.setUndoConflict(null);
    },
    setTab,
    setBreakdownTaskId: drafts.setBreakdownTaskId,
  });

  const generators = createGenerators(client, drafts, runner, setProposal, setReviewReport, () => setAppliedFocusReady(null));

  return {
    tab, setTab, proposal, setProposal, appliedFocusReady, setAppliedFocusReady,
    reviewReport, setReviewReport, err, errNeedsSettings, clearErr: () => setErrState(null, false),
    notice, noticeAction, clearNotice: () => setNoticeState(null, null),
    drafts, runner, history, mutations, busy: runner.generating || mutations.mutating, ...generators,
  };
}
