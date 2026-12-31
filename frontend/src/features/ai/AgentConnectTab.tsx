import { useEffect, useRef, useState } from "react";
import { AppService, type AgentIntegrationStatus } from "../../generated/mygo";
import { copyToClipboard } from "../../lib/clipboard";
import { formatUserError } from "../../lib/errors";
import { AgentSkillsCard, CLIInstallCard, MCPConfigCard } from "./AgentConnectCards";

export interface AgentIntegrationClient {
  agentIntegration: () => Promise<AgentIntegrationStatus>;
  installCLISymlink: () => Promise<AgentIntegrationStatus>;
  uninstallCLISymlink?: () => Promise<AgentIntegrationStatus>;
  installAgentSkill: (targetID: string) => Promise<AgentIntegrationStatus>;
  uninstallAgentSkill?: (targetID: string) => Promise<AgentIntegrationStatus>;
}

export const defaultAgentIntegrationClient: AgentIntegrationClient = {
  agentIntegration: () => AppService.agentIntegration(),
  installCLISymlink: () => AppService.installCLISymlink(),
  uninstallCLISymlink: () => AppService.uninstallCLISymlink(),
  installAgentSkill: (targetID) => AppService.installAgentSkill(targetID),
  uninstallAgentSkill: (targetID) => AppService.uninstallAgentSkill(targetID),
};

export interface AgentConnectTabProps {
  client?: AgentIntegrationClient;
  copyText?: (text: string) => Promise<void>;
  onBusyChange?: (busy: boolean) => void;
}

interface ConnectActionHost {
  mountedRef: { current: boolean };
  seqRef: { current: number };
  actingRef: { current: boolean };
  setStatus: (next: AgentIntegrationStatus) => void;
  setActing: (next: boolean) => void;
  setErr: (next: string | null) => void;
  setNotice: (next: string | null) => void;
}

async function runIntegrationAction(
  host: ConnectActionHost,
  label: string,
  fn: () => Promise<AgentIntegrationStatus>,
  okMsg: string
) {
  host.actingRef.current = true;
  const seq = ++host.seqRef.current;
  host.setActing(true);
  host.setErr(null);
  host.setNotice(null);
  try {
    const next = await fn();
    if (!host.mountedRef.current || host.seqRef.current !== seq) return;
    host.setStatus(next);
    host.setNotice(okMsg);
  } catch (e) {
    if (host.mountedRef.current && host.seqRef.current === seq) {
      host.setErr(formatUserError(label, e));
    }
  } finally {
    if (host.seqRef.current === seq) {
      host.actingRef.current = false;
      if (host.mountedRef.current) host.setActing(false);
    }
  }
}

async function copyWithFeedback(
  copyText: (text: string) => Promise<void>,
  mountedRef: { current: boolean },
  timerRef: { current: number | null },
  key: string,
  text: string,
  setCopiedKey: (updater: string | null | ((prev: string | null) => string | null)) => void,
  setErr: (next: string | null) => void
) {
  setErr(null);
  try {
    await copyText(text);
    if (!mountedRef.current) return;
    if (timerRef.current !== null) window.clearTimeout(timerRef.current);
    setCopiedKey(key);
    timerRef.current = window.setTimeout(() => {
      timerRef.current = null;
      if (mountedRef.current) setCopiedKey((prev) => (prev === key ? null : prev));
    }, 2000);
  } catch (e) {
    if (mountedRef.current) setErr(formatUserError("复制失败", e));
  }
}

function useAgentConnectState(
  client: AgentIntegrationClient,
  copyText: (text: string) => Promise<void>,
  onBusyChange?: (busy: boolean) => void
) {
  const [status, setStatus] = useState<AgentIntegrationStatus | null>(null);
  const [loading, setLoading] = useState(true);
  const [acting, setActing] = useState(false);
  const [reloadTick, setReloadTick] = useState(0);
  const [readOnlyMCP, setReadOnlyMCP] = useState(true);
  const [err, setErr] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [copiedKey, setCopiedKey] = useState<string | null>(null);
  const mountedRef = useRef(true);
  const seqRef = useRef(0);
  const actingRef = useRef(false);
  const copyTimerRef = useRef<number | null>(null);
  const onBusyChangeRef = useRef(onBusyChange);
  onBusyChangeRef.current = onBusyChange;

  useEffect(() => {
    onBusyChange?.(acting);
  }, [acting, onBusyChange]);

  useEffect(() => {
    return () => {
      onBusyChangeRef.current?.(false);
      if (copyTimerRef.current !== null) window.clearTimeout(copyTimerRef.current);
    };
  }, []);

  useEffect(() => {
    mountedRef.current = true;
    actingRef.current = false;
    setActing(false);
    const seq = ++seqRef.current;
    setLoading(true);
    setErr(null);
    const isCurrent = () => mountedRef.current && seqRef.current === seq;
    void client
      .agentIntegration()
      .then((res) => { if (isCurrent()) setStatus(res); })
      .catch((e) => { if (isCurrent()) setErr(formatUserError("读取外部 Agent 接入状态失败", e)); })
      .finally(() => { if (isCurrent()) setLoading(false); });
    return () => { mountedRef.current = false; };
  }, [client, reloadTick]);

  const host: ConnectActionHost = { mountedRef, seqRef, actingRef, setStatus, setActing, setErr, setNotice };
  const runAction = (label: string, fn: () => Promise<AgentIntegrationStatus>, okMsg: string) => {
    if (!actingRef.current) void runIntegrationAction(host, label, fn, okMsg);
  };
  const handleCopy = (key: string, text: string) => {
    void copyWithFeedback(copyText, mountedRef, copyTimerRef, key, text, setCopiedKey, setErr);
  };
  const reload = () => setReloadTick((n) => n + 1);

  return { status, loading, acting, readOnlyMCP, setReadOnlyMCP, err, notice, copiedKey, runAction, handleCopy, reload };
}

function AgentStatusBanners({ err, notice }: { err: string | null; notice: string | null }) {
  return (
    <>
      {err && (
        <div role="alert" aria-live="assertive" className="rounded-xl border border-[var(--status-danger-border)] bg-[var(--status-danger-soft)] p-3 text-xs text-[var(--status-danger-text)] break-words">
          {err}
        </div>
      )}
      {notice && (
        <div role="status" aria-live="polite" className="rounded-xl border border-emerald-500/30 bg-[var(--status-success-soft)] px-3 py-2 text-xs text-[var(--status-success-text)]">
          {notice}
        </div>
      )}
    </>
  );
}

function AgentConnectLoadedView({
  status,
  client,
  state,
}: {
  status: AgentIntegrationStatus;
  client: AgentIntegrationClient;
  state: ReturnType<typeof useAgentConnectState>;
}) {
  const uninstallCLI = client.uninstallCLISymlink ?? (() => AppService.uninstallCLISymlink());
  const uninstallSkill = client.uninstallAgentSkill ?? ((id: string) => AppService.uninstallAgentSkill(id));

  return (
    <div className="space-y-3.5">
      <div className="rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-canvas)] px-3 py-2 text-xs leading-relaxed text-[var(--text-secondary)]">
        面向开发者与外部 AI 客户端：普通单机用户无需配置此页，不影响任何日常待办功能。
      </div>
      <p className="text-xs leading-relaxed text-[var(--text-secondary)]">
        外部 Agent 通过本机 <span translate="no">CLI / MCP</span> 直接访问本地任务库，无需配置内嵌模型 <span translate="no">API Key</span>；保持 TickGo 运行即可自动刷新界面（若已开启云同步将同步至云端）。
      </p>
      <AgentStatusBanners err={state.err} notice={state.notice} />
      <CLIInstallCard
        status={status}
        busy={state.acting}
        copiedKey={state.copiedKey}
        onInstallCLI={() =>
          state.runAction("安装 tickgo 命令行失败", () => client.installCLISymlink(), `已将 tickgo 链接至 ${status.linkPath}`)
        }
        onUninstallCLI={() =>
          state.runAction("卸载 tickgo 软链接失败", () => uninstallCLI(), `已移除软链接 ${status.linkPath}`)
        }
        onCopy={state.handleCopy}
      />
      <MCPConfigCard
        status={status}
        readOnly={state.readOnlyMCP}
        busy={state.acting}
        copiedKey={state.copiedKey}
        onToggleReadOnly={state.setReadOnlyMCP}
        onCopy={state.handleCopy}
      />
      <AgentSkillsCard
        skills={status.skills}
        skillPreview={status.skillPreview}
        busy={state.acting}
        onInstallSkill={(targetID) => {
          const matched = status.skills.find((item) => item.id === targetID);
          state.runAction(
            "安装 Agent Skill 失败",
            () => client.installAgentSkill(targetID),
            `已安装 TickGo Skill 到 ${matched?.displayPath ?? targetID}`
          );
        }}
        onUninstallSkill={(targetID) => {
          const matched = status.skills.find((item) => item.id === targetID);
          state.runAction(
            "卸载 Agent Skill 失败",
            () => uninstallSkill(targetID),
            `已卸载 ${matched?.displayPath ?? targetID} 下的 TickGo Skill`
          );
        }}
      />
    </div>
  );
}

export function AgentConnectTab({
  client = defaultAgentIntegrationClient,
  copyText = copyToClipboard,
  onBusyChange,
}: AgentConnectTabProps) {
  const s = useAgentConnectState(client, copyText, onBusyChange);

  if (s.loading) {
    return (
      <div className="rounded-xl border border-[var(--border-default)] bg-[var(--bg-surface)] p-4 text-xs text-[var(--text-secondary)]">
        正在检测本机 CLI 与 Agent Skill 状态…
      </div>
    );
  }
  if (!s.status) {
    return (
      <div role="alert" aria-live="assertive" className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-[var(--status-danger-border)] bg-[var(--status-danger-soft)] p-3 text-xs text-[var(--status-danger-text)] break-words">
        <span className="min-w-0 flex-1">{s.err ?? "无法加载外部 Agent 接入状态。"}</span>
        <button type="button" onClick={s.reload} className="tg-btn-secondary min-h-10 shrink-0 rounded-lg px-3 text-xs font-medium">
          重试
        </button>
      </div>
    );
  }
  if (!s.status.supported) {
    return (
      <div className="rounded-xl border border-[var(--border-default)] bg-[var(--bg-surface)] p-4 text-xs leading-relaxed text-[var(--text-secondary)]">
        本机 CLI 与 MCP 外部 Agent 接入仅支持桌面端（macOS / Linux / Windows）。
      </div>
    );
  }

  return <AgentConnectLoadedView status={s.status} client={client} state={s} />;
}
