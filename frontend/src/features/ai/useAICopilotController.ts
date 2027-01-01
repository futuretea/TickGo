import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import type {
  AIProposal,
  AIReviewReport,
  ActionBatchInput,
  ActionBatchSummary,
  List,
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
import { createInitialSelection } from "./proposalSelection";

export type { AIClient, AITab, AppliedFocusReady, StreamCallback, StreamProgressState };
export { defaultAIClient, reduceStreamEvent };

function useCancellableRunner(
  setErrState: (msg: string | null, needsSettings?: boolean) => void,
  setNotice: (msg: string | null) => void
) {
  const [generating, setGenerating] = useState(false);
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
    setGenerating(false);
    setStream(EMPTY_STREAM);
  }, []);

  const run = useCallback(
    async <T,>(
      label: string,
      fn: (signal: AbortSignal, onEvent: StreamCallback) => Promise<T>,
      onSuccess: (res: T) => void
    ) => {
      abort();
      const controller = new AbortController();
      abortRef.current = controller;
      const reqId = reqIdRef.current;
      setGenerating(true);
      setStream({ ...EMPTY_STREAM, status: "正在请求模型…" });
      setErrState(null, false);
      setNotice(null);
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
          setGenerating(false);
          setStream(EMPTY_STREAM);
        }
      }
    },
    [abort, setErrState, setNotice]
  );

  const cancel = useCallback(() => {
    abort();
    setNotice("已取消本次请求，输入草稿已保留。");
  }, [abort, setNotice]);

  return {
    generating,
    streaming: generating,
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
  onApplied?: (msg: string) => void;
  onAppliedProposal: (target: AIProposal) => void;
  refreshBatches: () => Promise<void>;
  setUndoConflict: (c: UndoConflictError | null) => void;
  setErrState: (msg: string | null, needsSettings?: boolean) => void;
  setNotice: (msg: string | null) => void;
}

function useAIMutations(deps: MutationDeps) {
  const [mutating, setMutating] = useState(false);
  const mutatingRef = useRef(false);

  const runMutation = useCallback(
    async <T,>(label: string, fn: () => Promise<T>): Promise<T | undefined> => {
      if (mutatingRef.current) return undefined;
      mutatingRef.current = true;
      setMutating(true);
      deps.setErrState(null, false);
      deps.setNotice(null);
      try {
        return await fn();
      } catch (e) {
        deps.setErrState(formatUserError(label, e), isAIConfigError(e));
        return undefined;
      } finally {
        mutatingRef.current = false;
        setMutating(false);
      }
    },
    [deps]
  );

  const applyProposal = useCallback(
    async (target: AIProposal, overridePlan?: ActionBatchInput): Promise<boolean> => {
      const planToApply = overridePlan ?? target.plan;
      if (planToApply.ops.length === 0) return false;
      const res = await runMutation("应用变更失败", () => deps.client.applyProposal(planToApply));
      if (!res) return false;
      deps.onAppliedProposal(target);
      const msg = `已应用：${res.summary}（${res.opCount} 项）`;
      deps.setNotice(msg);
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
      deps.setNotice(msg);
      await deps.refreshBatches();
      deps.onApplied?.(msg);
    },
    [deps, runMutation]
  );

  return { mutating, applyProposal, undoBatch };
}

export interface ControllerArgs {
  open: boolean;
  lists: List[];
  tasks: TaskView[];
  initialTab?: AITab;
  initialScheduleListId?: string;
  initialBreakdownTask?: { id: string; title: string } | null;
  activationKey?: number;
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
        "提取任务失败",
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
        "生成复盘报告失败",
        (sig, onEv) => client.generateReview({ days: drafts.reviewDays, timezone: tz }, sig, onEv),
        setReviewReport
      ),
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
  initialScheduleListId: string | undefined,
  initialBreakdownTask: { id: string; title: string } | null | undefined,
  activationKey: number | undefined,
  callbacks: {
    abort: () => void;
    refreshBatches: () => Promise<void>;
    resetView: () => void;
    setTab: (t: AITab) => void;
    setScheduleListId: (id: string) => void;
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
      if (initialTab === "schedule" && initialScheduleListId !== undefined) {
        cbRef.current.setScheduleListId(initialScheduleListId);
      }
    }
    void cbRef.current.refreshBatches();
  }, [open, initialTab, initialScheduleListId, initialBreakdownTask, activationKey]);
}

function useSyncTargetTabOnOpen(
  open: boolean,
  initialTab: AITab | undefined,
  breakdownId: string | undefined,
  activationKey: number | undefined,
  pendingProposalTab: AITab | null,
  tab: AITab,
  setTab: (t: AITab) => void
) {
  const [prev, setPrev] = useState({ open, initialTab, breakdownId, activationKey });
  const target: AITab | null = breakdownId ? "breakdown" : initialTab ?? pendingProposalTab;
  if (
    open &&
    (!prev.open ||
      prev.initialTab !== initialTab ||
      prev.breakdownId !== breakdownId ||
      prev.activationKey !== activationKey)
  ) {
    setPrev({ open, initialTab, breakdownId, activationKey });
    if (target && tab !== target) setTab(target);
  } else if (!open && prev.open) {
    setPrev({ open: false, initialTab, breakdownId, activationKey });
  }
}

function usePendingProposals() {
  const [proposal, setProposalRaw] = useState<AIProposal | null>(null);
  const [proposalSelected, setProposalSelected] = useState<Set<number>>(() => new Set());
  const [reviewReport, setReviewReportRaw] = useState<AIReviewReport | null>(null);
  const [reviewProposalSelected, setReviewProposalSelected] = useState<Set<number>>(() => new Set());

  const setProposal = useCallback((next: AIProposal | null) => {
    setProposalRaw(next);
    setProposalSelected(next ? createInitialSelection(next) : new Set());
  }, []);

  const setReviewReport = useCallback((next: AIReviewReport | null) => {
    setReviewReportRaw(next);
    setReviewProposalSelected(next?.suggestedProposal ? createInitialSelection(next.suggestedProposal) : new Set());
  }, []);

  const discardReviewProposal = useCallback(() => {
    setReviewReportRaw((prev) => (prev ? { ...prev, suggestedProposal: undefined } : prev));
    setReviewProposalSelected(new Set());
  }, []);

  const pendingProposalTab: AITab | null = proposal
    ? (proposal.kind as AITab)
    : reviewReport?.suggestedProposal
      ? "review"
      : null;

  return {
    proposal, setProposal, proposalSelected, setProposalSelected,
    reviewReport, setReviewReport, reviewProposalSelected, setReviewProposalSelected,
    discardReviewProposal, pendingProposalTab, hasPendingProposal: pendingProposalTab !== null,
  };
}

export function useAICopilotController(args: ControllerArgs) {
  const client = args.client ?? defaultAIClient;
  const pending = usePendingProposals();
  const [appliedFocusReady, setAppliedFocusReady] = useState<AppliedFocusReady | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const [errNeedsSettings, setErrNeedsSettings] = useState(false);
  const [notice, setNotice] = useState<string | null>(null);

  const [tab, setTab] = useState<AITab>(args.initialBreakdownTask?.id ? "breakdown" : args.initialTab ?? "capture");
  useSyncTargetTabOnOpen(
    args.open,
    args.initialTab,
    args.initialBreakdownTask?.id,
    args.activationKey,
    pending.pendingProposalTab,
    tab,
    setTab
  );

  const setErrState = useCallback((msg: string | null, needsSettings = false) => {
    setErr(msg);
    setErrNeedsSettings(Boolean(msg && needsSettings));
  }, []);

  const drafts = useAIDrafts(args.initialBreakdownTask?.id ?? "", args.lists, args.tasks, args.initialBreakdownTask);
  const runner = useCancellableRunner(setErrState, setNotice);
  const history = useBatchHistory(client);
  const mutations = useAIMutations({
    client,
    onApplied: args.onApplied,
    onAppliedProposal: (target) => {
      if (target.kind === "review") pending.discardReviewProposal();
      else pending.setProposal(null);
      if (target.kind === "capture") drafts.setCaptureText("");
      const ready = buildAppliedFocusReady(target, drafts.breakdownTaskId);
      if (ready) setAppliedFocusReady(ready);
    },
    refreshBatches: history.refreshBatches,
    setUndoConflict: history.setUndoConflict,
    setErrState,
    setNotice,
  });

  useModalLifecycleSync(
    args.open,
    args.initialTab,
    args.initialScheduleListId,
    args.initialBreakdownTask,
    args.activationKey,
    {
      abort: runner.abort,
      refreshBatches: history.refreshBatches,
      resetView: () => {
        setErrState(null, false);
        setNotice(null);
        history.setUndoConflict(null);
      },
      setTab,
      setScheduleListId: drafts.setScheduleListId,
      setBreakdownTaskId: drafts.setBreakdownTaskId,
    }
  );

  const generators = createGenerators(client, drafts, runner, pending.setProposal, pending.setReviewReport, () => setAppliedFocusReady(null));

  return {
    tab, setTab, ...pending, appliedFocusReady, setAppliedFocusReady,
    err, errNeedsSettings, clearErr: () => setErrState(null, false),
    notice, clearNotice: () => setNotice(null),
    drafts, runner, history, mutations, busy: runner.generating || mutations.mutating, ...generators,
  };
}
