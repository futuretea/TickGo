import {
  AIService,
  type AIProposal,
  type AIReviewReport,
  type ActionBatchInput,
  type ActionBatchSummary,
  type BatchResult,
  type BreakdownAdvice,
  type BreakdownRequest,
  type CaptureRequest,
  type ConfigView,
  type ConnectionTestInput,
  type ConnectionTestResult,
  type ListModelsInput,
  type ModelInfo,
  type ReviewRequest,
  type SaveConfigInput,
  type ScheduleRequest,
  type StreamEvent,
  type UndoBatchOutcome,
} from "../../generated/mygo";
import { runWithMyGoChannel } from "../../lib/mygoChannel";

export type AITab = "capture" | "schedule" | "breakdown" | "review" | "agents" | "settings";

export interface StreamProgressState {
  status: string;
  reasoning: string;
  toolChars: number;
}

export interface AppliedFocusReady {
  taskId: string;
  taskTitle: string;
  advice: BreakdownAdvice;
}

export const EMPTY_STREAM: StreamProgressState = {
  status: "",
  reasoning: "",
  toolChars: 0,
};

const MAX_UI_REASONING_CHARS = 16000;

export type StreamCallback = (ev: StreamEvent) => void;

export interface AIClient {
  saveConfig: (input: SaveConfigInput) => Promise<ConfigView>;
  testConnection: (input: ConnectionTestInput, signal?: AbortSignal) => Promise<ConnectionTestResult>;
  listModels: (input: ListModelsInput, signal?: AbortSignal) => Promise<ModelInfo[]>;
  proposeCapture: (req: CaptureRequest, signal?: AbortSignal, onEvent?: StreamCallback) => Promise<AIProposal>;
  proposeSchedule: (req: ScheduleRequest, signal?: AbortSignal, onEvent?: StreamCallback) => Promise<AIProposal>;
  proposeBreakdown: (req: BreakdownRequest, signal?: AbortSignal, onEvent?: StreamCallback) => Promise<AIProposal>;
  generateReview: (req: ReviewRequest, signal?: AbortSignal, onEvent?: StreamCallback) => Promise<AIReviewReport>;
  applyProposal: (plan: ActionBatchInput) => Promise<BatchResult>;
  undoBatch: (batchId: string, force: boolean) => Promise<UndoBatchOutcome>;
  listRecentBatches: (limit: number) => Promise<ActionBatchSummary[]>;
}

export const defaultAIClient: AIClient = {
  saveConfig: (input) => AIService.saveConfig(input),
  testConnection: (input, signal) =>
    signal ? AIService.testConnection.with({ signal })(input) : AIService.testConnection(input),
  listModels: (input, signal) =>
    signal ? AIService.listModels.with({ signal })(input) : AIService.listModels(input),
  proposeCapture: (req, signal, onEvent) =>
    runWithMyGoChannel(
      (ch) => (signal ? AIService.proposeCapture.with({ signal })(req, ch) : AIService.proposeCapture(req, ch)),
      signal,
      onEvent
    ),
  proposeSchedule: (req, signal, onEvent) =>
    runWithMyGoChannel(
      (ch) => (signal ? AIService.proposeSchedule.with({ signal })(req, ch) : AIService.proposeSchedule(req, ch)),
      signal,
      onEvent
    ),
  proposeBreakdown: (req, signal, onEvent) =>
    runWithMyGoChannel(
      (ch) => (signal ? AIService.proposeBreakdown.with({ signal })(req, ch) : AIService.proposeBreakdown(req, ch)),
      signal,
      onEvent
    ),
  generateReview: (req, signal, onEvent) =>
    runWithMyGoChannel(
      (ch) => (signal ? AIService.generateReview.with({ signal })(req, ch) : AIService.generateReview(req, ch)),
      signal,
      onEvent
    ),
  applyProposal: (plan) => AIService.applyProposal(plan),
  undoBatch: (batchId, force) => AIService.undoBatch(batchId, force),
  listRecentBatches: (limit) => AIService.listRecentBatches(limit),
};

export function reduceStreamEvent(prev: StreamProgressState, ev: StreamEvent): StreamProgressState {
  if (ev.kind === "status" && ev.delta) {
    return { ...prev, status: ev.delta };
  }
  if (ev.kind === "reasoning" && ev.delta) {
    const next = prev.reasoning.length < MAX_UI_REASONING_CHARS ? prev.reasoning + ev.delta : prev.reasoning;
    return { ...prev, status: prev.toolChars > 0 ? prev.status : "正在思考…", reasoning: next };
  }
  if (ev.kind === "tool_progress" && typeof ev.chars === "number") {
    return { ...prev, status: "正在生成结构化计划…", toolChars: ev.chars };
  }
  return prev;
}

const AI_CONFIG_ERROR_RE =
  /ai assistant is disabled|keychain|google gemini preset|redirects are blocked|baseUrl|invalid provider preset|model name|model\s+["'`]?[^"'`\n]+["'`]?\s+not found|models endpoint returned http 404|http 40[134]|unauthorized|invalid api key|incorrect api key|authentication|connection refused|no such host|dial tcp/i;

export function isAIConfigError(err: unknown): boolean {
  const raw = err instanceof Error ? err.message : typeof err === "string" ? err : "";
  return AI_CONFIG_ERROR_RE.test(raw);
}
