import { useCallback, useEffect, useRef, useState } from "react";
import {
  AIService,
  type AIProposal,
  type AIReviewReport,
  type ActionBatchInput,
  type ActionBatchSummary,
  type BatchResult,
  type BreakdownRequest,
  type CaptureRequest,
  type ConfigView,
  type ConnectionTestInput,
  type ConnectionTestResult,
  type ReviewRequest,
  type SaveConfigInput,
  type ScheduleRequest,
  type UndoBatchOutcome,
  type UndoConflictError,
} from "../../generated/mygo";
import { formatUserError } from "../../lib/errors";
import { localTimezone } from "../../lib/format";

export type AITab = "capture" | "schedule" | "breakdown" | "review" | "settings";

export interface AIClient {
  saveConfig: (input: SaveConfigInput) => Promise<ConfigView>;
  testConnection: (input: ConnectionTestInput, signal?: AbortSignal) => Promise<ConnectionTestResult>;
  proposeCapture: (req: CaptureRequest, signal?: AbortSignal) => Promise<AIProposal>;
  proposeSchedule: (req: ScheduleRequest, signal?: AbortSignal) => Promise<AIProposal>;
  proposeBreakdown: (req: BreakdownRequest, signal?: AbortSignal) => Promise<AIProposal>;
  generateReview: (req: ReviewRequest, signal?: AbortSignal) => Promise<AIReviewReport>;
  applyProposal: (plan: ActionBatchInput) => Promise<BatchResult>;
  undoBatch: (batchId: string, force: boolean) => Promise<UndoBatchOutcome>;
  listRecentBatches: (limit: number) => Promise<ActionBatchSummary[]>;
}

export const defaultAIClient: AIClient = {
  saveConfig: (input) => AIService.saveConfig(input),
  testConnection: (input, signal) =>
    signal ? AIService.testConnection.with({ signal })(input) : AIService.testConnection(input),
  proposeCapture: (req, signal) =>
    signal ? AIService.proposeCapture.with({ signal })(req) : AIService.proposeCapture(req),
  proposeSchedule: (req, signal) =>
    signal ? AIService.proposeSchedule.with({ signal })(req) : AIService.proposeSchedule(req),
  proposeBreakdown: (req, signal) =>
    signal ? AIService.proposeBreakdown.with({ signal })(req) : AIService.proposeBreakdown(req),
  generateReview: (req, signal) =>
    signal ? AIService.generateReview.with({ signal })(req) : AIService.generateReview(req),
  applyProposal: (plan) => AIService.applyProposal(plan),
  undoBatch: (batchId, force) => AIService.undoBatch(batchId, force),
  listRecentBatches: (limit) => AIService.listRecentBatches(limit),
};

function useCancellableRunner(
  setErr: (msg: string | null) => void,
  setNotice: (msg: string | null) => void
) {
  const [generating, setGenerating] = useState(false);
  const abortRef = useRef<AbortController | null>(null);
  const reqIdRef = useRef(0);

  const abort = useCallback(() => {
    reqIdRef.current += 1;
    abortRef.current?.abort();
    abortRef.current = null;
    setGenerating(false);
  }, []);

  const run = useCallback(
    async <T,>(label: string, fn: (signal: AbortSignal) => Promise<T>, onSuccess: (res: T) => void) => {
      abort();
      const controller = new AbortController();
      abortRef.current = controller;
      const reqId = reqIdRef.current;
      setGenerating(true);
      setErr(null);
      setNotice(null);
      try {
        const res = await fn(controller.signal);
        if (reqId !== reqIdRef.current || controller.signal.aborted) return;
        onSuccess(res);
      } catch (e) {
        if (reqId !== reqIdRef.current || controller.signal.aborted) return;
        setErr(formatUserError(label, e));
      } finally {
        if (reqId === reqIdRef.current) {
          abortRef.current = null;
          setGenerating(false);
        }
      }
    },
    [abort, setErr, setNotice]
  );

  const cancel = useCallback(() => {
    abort();
    setNotice("已取消本次生成，输入草稿已保留。");
  }, [abort, setNotice]);

  return { generating, abort, run, cancel };
}

function useAIDrafts(initialBreakdownId: string) {
  const [captureText, setCaptureText] = useState("");
  const [captureListId, setCaptureListId] = useState("");
  const [scheduleHorizon, setScheduleHorizon] = useState(7);
  const [scheduleListId, setScheduleListId] = useState("");
  const [scheduleGoal, setScheduleGoal] = useState("");
  const [breakdownTaskId, setBreakdownTaskId] = useState(initialBreakdownId);
  const [breakdownContext, setBreakdownContext] = useState("");
  const [reviewDays, setReviewDays] = useState(7);

  return {
    captureText,
    setCaptureText,
    captureListId,
    setCaptureListId,
    scheduleHorizon,
    setScheduleHorizon,
    scheduleListId,
    setScheduleListId,
    scheduleGoal,
    setScheduleGoal,
    breakdownTaskId,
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

  const refreshBatches = useCallback(async () => {
    try {
      const list = await client.listRecentBatches(5);
      setBatches(list ?? []);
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
  onClearProposal: (kind: string) => void;
  refreshBatches: () => Promise<void>;
  setUndoConflict: (c: UndoConflictError | null) => void;
  setErr: (msg: string | null) => void;
  setNotice: (msg: string | null) => void;
}

function useAIMutations(deps: MutationDeps) {
  const [mutating, setMutating] = useState(false);

  const runMutation = useCallback(
    async <T,>(label: string, fn: () => Promise<T>): Promise<T | undefined> => {
      setMutating(true);
      deps.setErr(null);
      deps.setNotice(null);
      try {
        return await fn();
      } catch (e) {
        deps.setErr(formatUserError(label, e));
        return undefined;
      } finally {
        setMutating(false);
      }
    },
    [deps]
  );

  const applyProposal = useCallback(
    async (target: AIProposal) => {
      const res = await runMutation("应用变更失败", () => deps.client.applyProposal(target.plan));
      if (!res) return;
      deps.onClearProposal(target.kind);
      const msg = `已应用：${res.summary}（${res.opCount} 项）`;
      deps.setNotice(msg);
      await deps.refreshBatches();
      deps.onApplied?.(msg);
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

  const saveConfig = useCallback(
    async (input: SaveConfigInput): Promise<boolean> => {
      const updated = await runMutation("保存配置失败", () => deps.client.saveConfig(input));
      if (!updated) return false;
      deps.onConfigChange(updated);
      deps.setNotice("AI 配置已保存。");
      return true;
    },
    [deps, runMutation]
  );

  return { mutating, applyProposal, undoBatch, saveConfig };
}

export interface ControllerArgs {
  open: boolean;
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
  setReviewReport: (r: AIReviewReport) => void
) {
  const tz = localTimezone();
  return {
    generateCapture: () =>
      void runner.run(
        "生成混沌捕获计划失败",
        (sig) =>
          client.proposeCapture(
            { rawText: drafts.captureText, timezone: tz, listId: drafts.captureListId || undefined },
            sig
          ),
        setProposal
      ),
    generateSchedule: () =>
      void runner.run(
        "生成排期建议失败",
        (sig) =>
          client.proposeSchedule(
            {
              horizonDays: drafts.scheduleHorizon,
              timezone: tz,
              listId: drafts.scheduleListId || undefined,
              goal: drafts.scheduleGoal.trim() || undefined,
            },
            sig
          ),
        setProposal
      ),
    generateBreakdown: () =>
      void runner.run(
        "生成拆解计划失败",
        (sig) =>
          client.proposeBreakdown(
            {
              taskId: drafts.breakdownTaskId,
              timezone: tz,
              extraContext: drafts.breakdownContext.trim() || undefined,
            },
            sig
          ),
        setProposal
      ),
    generateReview: () =>
      void runner.run(
        "生成复盘报告失败",
        (sig) => client.generateReview({ days: drafts.reviewDays, timezone: tz }, sig),
        setReviewReport
      ),
    testConnection: async (input: ConnectionTestInput) => {
      let result: ConnectionTestResult | null = null;
      await runner.run("测试连接失败", (sig) => client.testConnection(input, sig), (res) => {
        result = res;
      });
      return result;
    },
  };
}

export function useAICopilotController(args: ControllerArgs) {
  const client = args.client ?? defaultAIClient;
  const [tab, setTab] = useState<AITab>(args.initialTab ?? "capture");
  const [proposal, setProposal] = useState<AIProposal | null>(null);
  const [reviewReport, setReviewReport] = useState<AIReviewReport | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);

  const drafts = useAIDrafts(args.initialBreakdownTask?.id ?? "");
  const runner = useCancellableRunner(setErr, setNotice);
  const history = useBatchHistory(client);
  const mutations = useAIMutations({
    client,
    onConfigChange: args.onConfigChange,
    onApplied: args.onApplied,
    onClearProposal: (kind) => {
      setProposal(null);
      setReviewReport((prev) => (prev ? { ...prev, suggestedProposal: undefined } : prev));
      if (kind === "capture") drafts.setCaptureText("");
    },
    refreshBatches: history.refreshBatches,
    setUndoConflict: history.setUndoConflict,
    setErr,
    setNotice,
  });

  useEffect(() => {
    if (!args.open) {
      runner.abort();
      return;
    }
    setErr(null);
    setNotice(null);
    setProposal(null);
    history.setUndoConflict(null);
    if (args.initialBreakdownTask?.id) {
      drafts.setBreakdownTaskId(args.initialBreakdownTask.id);
      setTab("breakdown");
    } else if (args.initialTab) {
      setTab(args.initialTab);
    }
    void history.refreshBatches();
  }, [
    args.open,
    args.initialTab,
    args.initialBreakdownTask,
    runner.abort,
    history.refreshBatches,
    history.setUndoConflict,
    drafts.setBreakdownTaskId,
  ]);

  const generators = createGenerators(client, drafts, runner, setProposal, setReviewReport);

  return {
    tab,
    setTab,
    proposal,
    setProposal,
    reviewReport,
    setReviewReport,
    err,
    setErr,
    notice,
    drafts,
    runner,
    history,
    mutations,
    busy: runner.generating || mutations.mutating,
    ...generators,
  };
}
