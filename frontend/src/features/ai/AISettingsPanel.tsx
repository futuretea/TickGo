import { useCallback, useEffect, useRef, useState } from "react";
import type {
  ConfigView,
  ConnectionTestInput,
  ConnectionTestResult,
  ListModelsInput,
  ModelInfo,
  SaveConfigInput,
} from "../../generated/mygo";
import { formatUserError } from "../../lib/errors";
import { AISettingsTab } from "./AISettingsTab";
import { defaultAIClient, type AIClient } from "./aiClient";

export interface AISettingsPanelProps {
  config: ConfigView;
  client?: AIClient;
  onConfigChange: (cfg: ConfigView) => void;
  onOpenAI?: () => void;
  onBusyChange?: (busy: boolean) => void;
}

type OpKind = "none" | "save" | "test" | "models";

function resolveSaveFeedback(input: SaveConfigInput, updated: ConfigView): { msg: string; goAI: boolean } {
  if (input.clearApiKey) return { msg: "已清除该预设保存的 API Key。", goAI: false };
  if (updated.enabled) return { msg: "AI 助手已保存并启用。", goAI: true };
  return { msg: "配置已保存，但 AI 助手当前仍为关闭状态。", goAI: false };
}

function useAISettingsPanelState(
  client: AIClient,
  onConfigChange: (cfg: ConfigView) => void,
  onBusyChange?: (busy: boolean) => void
) {
  const [opKind, setOpKind] = useState<OpKind>("none");
  const [err, setErr] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [showGoAI, setShowGoAI] = useState(false);
  const abortRef = useRef<AbortController | null>(null);
  const seqRef = useRef(0);
  const busyRef = useRef(false);
  const onBusyChangeRef = useRef(onBusyChange);
  onBusyChangeRef.current = onBusyChange;

  const busy = opKind !== "none";
  useEffect(() => { onBusyChange?.(busy); }, [busy, onBusyChange]);

  const abort = useCallback(() => {
    seqRef.current += 1;
    abortRef.current?.abort();
    abortRef.current = null;
    busyRef.current = false;
    setOpKind("none");
  }, []);

  useEffect(() => () => { abort(); onBusyChangeRef.current?.(false); }, [abort]);

  const run = useCallback(
    async <T,>(kind: Exclude<OpKind, "none">, label: string, fn: (sig: AbortSignal) => Promise<T>): Promise<T | null> => {
      if (busyRef.current) return null;
      busyRef.current = true;
      const controller = new AbortController();
      abortRef.current = controller;
      const seq = ++seqRef.current;
      setOpKind(kind);
      setErr(null);
      setNotice(null);
      setShowGoAI(false);
      try {
        const res = await fn(controller.signal);
        return seq === seqRef.current && !controller.signal.aborted ? res : null;
      } catch (e) {
        if (seq === seqRef.current && !controller.signal.aborted) setErr(formatUserError(label, e));
        return null;
      } finally {
        if (seq === seqRef.current) {
          abortRef.current = null;
          busyRef.current = false;
          setOpKind("none");
        }
      }
    },
    []
  );

  const save = async (input: SaveConfigInput): Promise<boolean> => {
    const updated = await run("save", "保存配置失败", () => client.saveConfig(input));
    if (!updated) return false;
    onConfigChange(updated);
    const fb = resolveSaveFeedback(input, updated);
    setNotice(fb.msg);
    setShowGoAI(fb.goAI);
    return true;
  };

  return {
    opKind,
    busy,
    err,
    notice,
    showGoAI,
    save,
    testConn: (input: ConnectionTestInput) => run("test", "测试连接失败", (sig) => client.testConnection(input, sig)),
    listModels: (input: ListModelsInput) => run("models", "拉取模型列表失败", (sig) => client.listModels(input, sig)),
    cancel: () => { abort(); setNotice("已取消本次请求。"); },
  };
}

export function AISettingsPanel({
  config,
  client = defaultAIClient,
  onConfigChange,
  onOpenAI,
  onBusyChange,
}: AISettingsPanelProps) {
  const s = useAISettingsPanelState(client, onConfigChange, onBusyChange);
  return (
    <div className="space-y-3.5">
      {s.err && (
        <div role="alert" aria-live="assertive" className="rounded-xl border border-[var(--status-danger-border)] bg-[var(--status-danger-soft)] p-3 text-xs text-[var(--status-danger-text)] break-words">
          {s.err}
        </div>
      )}
      {s.notice && (
        <div role="status" aria-live="polite" className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-emerald-500/30 bg-[var(--status-success-soft)] px-3 py-2 text-xs text-[var(--status-success-text)]">
          <span className="min-w-0 flex-1">{s.notice}</span>
          {s.showGoAI && onOpenAI && (
            <button type="button" onClick={onOpenAI} className="tg-btn-secondary min-h-9 shrink-0 rounded-lg px-2.5 text-xs font-medium">
              打开 AI 助手
            </button>
          )}
        </div>
      )}
      <AISettingsTab
        config={config}
        busy={s.busy}
        saving={s.opKind === "save"}
        testing={s.opKind === "test"}
        fetchingModels={s.opKind === "models"}
        onSave={s.save}
        onTest={s.testConn}
        onListModels={s.listModels}
        onCancelTest={s.cancel}
      />
    </div>
  );
}
