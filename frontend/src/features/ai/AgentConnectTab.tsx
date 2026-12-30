import { useEffect, useRef, useState } from "react";
import {
  AppService,
  type AgentIntegrationStatus,
  type AgentSkillTarget,
} from "../../generated/mygo";
import { formatUserError } from "../../lib/errors";

export interface AgentIntegrationClient {
  agentIntegration: () => Promise<AgentIntegrationStatus>;
  installCLISymlink: () => Promise<AgentIntegrationStatus>;
  installAgentSkill: (targetID: string) => Promise<AgentIntegrationStatus>;
}

export const defaultAgentIntegrationClient: AgentIntegrationClient = {
  agentIntegration: () => AppService.agentIntegration(),
  installCLISymlink: () => AppService.installCLISymlink(),
  installAgentSkill: (targetID) => AppService.installAgentSkill(targetID),
};

async function copyToClipboard(text: string): Promise<void> {
  if (typeof navigator !== "undefined" && navigator.clipboard?.writeText) {
    await navigator.clipboard.writeText(text);
    return;
  }
  if (typeof document === "undefined") {
    throw new Error("当前环境不支持剪贴板写入");
  }
  const ta = document.createElement("textarea");
  ta.value = text;
  ta.style.position = "fixed";
  ta.style.opacity = "0";
  document.body.appendChild(ta);
  ta.select();
  const ok = document.execCommand("copy");
  ta.remove();
  if (!ok) throw new Error("复制失败，请手动选中复制");
}

function cliLinkBadge(status: string): { label: string; cls: string } {
  switch (status) {
    case "installed":
      return { label: "已安装", cls: "bg-[var(--status-success-soft)] text-[var(--status-success-text)]" };
    case "outdated":
      return { label: "可更新", cls: "bg-[var(--status-warning-soft)] text-[var(--status-warning-text)]" };
    case "conflict":
      return { label: "存在同名文件", cls: "bg-[var(--status-danger-soft)] text-[var(--status-danger-text)]" };
    case "unsupported":
      return { label: "直接路径", cls: "bg-[var(--bg-active)] text-[var(--text-secondary)]" };
    default:
      return { label: "未链接", cls: "bg-[var(--bg-active)] text-[var(--text-secondary)]" };
  }
}

function skillStatusBadge(status: string): { label: string; cls: string } {
  switch (status) {
    case "installed":
      return { label: "已安装", cls: "bg-[var(--status-success-soft)] text-[var(--status-success-text)]" };
    case "symlink":
      return { label: "软链关联", cls: "bg-[var(--accent-soft)] text-[var(--accent-text)]" };
    case "outdated":
      return { label: "有更新", cls: "bg-[var(--status-warning-soft)] text-[var(--status-warning-text)]" };
    case "conflict":
      return { label: "存在冲突", cls: "bg-[var(--status-danger-soft)] text-[var(--status-danger-text)]" };
    default:
      return { label: "未安装", cls: "bg-[var(--bg-active)] text-[var(--text-secondary)]" };
  }
}

function mcpHelperCopy(status: AgentIntegrationStatus): string {
  if (status.bundledCliPath) {
    return "已使用应用内置绝对路径，直接粘贴到外部 Agent 的 MCP 配置即可生效，无需先配置 PATH。";
  }
  if (status.cliSource === "path") {
    return "已填入本机 PATH 中检测到的 tickgo 路径，直接粘贴到外部 Agent 的 MCP 配置即可生效。";
  }
  return "当前未检测到本机 tickgo 二进制；请先安装正式版应用或构建 CLI（bun run build:cli），再将此配置粘贴至外部 Agent。";
}

function CLIInstallCard({
  status,
  busy,
  copiedKey,
  onInstallCLI,
  onCopy,
}: {
  status: AgentIntegrationStatus;
  busy: boolean;
  copiedKey: string | null;
  onInstallCLI: () => void;
  onCopy: (key: string, text: string) => void;
}) {
  const badge = cliLinkBadge(status.linkStatus);
  const canInstallBtn = status.canInstallLink && status.bundledCliPath !== "" && status.linkStatus !== "conflict";
  const btnLabel =
    status.linkStatus === "installed" ? "重新链接" : status.linkStatus === "outdated" ? "更新链接" : "安装 tickgo 命令";

  return (
    <section aria-label="本机命令行工具" className="space-y-2.5 rounded-xl border border-[var(--border-default)] bg-[var(--bg-canvas)] p-3.5">
      <div className="flex items-center justify-between gap-2">
        <h3 className="text-xs font-semibold text-[var(--text-primary)]">1. 本机命令行（CLI）</h3>
        <span className={`rounded-md px-1.5 py-0.5 text-[11px] font-medium ${badge.cls}`}>{badge.label}</span>
      </div>
      {status.bundledCliPath ? (
        <p className="text-xs leading-relaxed text-[var(--text-secondary)] break-all">
          应用已内置 <code translate="no" className="rounded bg-[var(--bg-surface-muted)] px-1 py-0.5 text-[11px] text-[var(--text-primary)]">{status.bundledCliPath}</code>
        </p>
      ) : (
        <p className="text-xs leading-relaxed text-[var(--text-secondary)]">
          当前未检测到随包内置的 <span translate="no">tickgo</span> 二进制；正式安装桌面安装包后将自动内置（开发态可先执行 <code translate="no">bun run build:cli</code>）。
        </p>
      )}
      {status.canInstallLink && (
        <div className="flex flex-wrap items-center justify-between gap-2 pt-0.5">
          <span className="min-w-0 flex-1 text-[11px] text-[var(--text-tertiary)] break-all">
            目标路径：<code translate="no">{status.linkPath}</code>
          </span>
          <button
            type="button"
            disabled={busy || !canInstallBtn}
            onClick={onInstallCLI}
            className="tg-btn-primary min-h-10 shrink-0 rounded-lg px-3 text-xs font-medium disabled:opacity-50"
          >
            {btnLabel}
          </button>
        </div>
      )}
      {status.linkStatus === "conflict" && (
        <p className="text-xs leading-relaxed text-[var(--status-danger-text)]">
          检测到 <code translate="no">{status.linkPath}</code> 为非软链接文件，已跳过覆写以保护原文件；如需切换请手动移除后再点安装。
        </p>
      )}
      {status.pathExportHint && status.linkStatus === "installed" && (
        <div className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-[var(--border-subtle)] bg-[var(--bg-surface)] px-2.5 py-2">
          <code translate="no" className="min-w-0 flex-1 text-[11px] text-[var(--text-secondary)] break-all">
            {status.pathExportHint}
          </code>
          <button
            type="button"
            disabled={busy}
            onClick={() => onCopy("path", status.pathExportHint ?? "")}
            className="tg-btn-secondary min-h-10 shrink-0 rounded-lg px-2.5 text-xs font-medium disabled:opacity-50"
          >
            {copiedKey === "path" ? "已复制" : "复制 PATH"}
          </button>
        </div>
      )}
    </section>
  );
}

function MCPConfigCard({
  status,
  readOnly,
  busy,
  copiedKey,
  onToggleReadOnly,
  onCopy,
}: {
  status: AgentIntegrationStatus;
  readOnly: boolean;
  busy: boolean;
  copiedKey: string | null;
  onToggleReadOnly: (next: boolean) => void;
  onCopy: (key: string, text: string) => void;
}) {
  const snippet = readOnly ? status.mcpReadOnlyJson : status.mcpConfigJson;
  return (
    <section aria-label="MCP 配置" className="space-y-2.5 rounded-xl border border-[var(--border-default)] bg-[var(--bg-canvas)] p-3.5">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h3 className="text-xs font-semibold text-[var(--text-primary)]">2. MCP 配置（Claude Desktop / Cursor / Antigravity）</h3>
        <div role="group" aria-label="MCP 权限模式" className="inline-flex rounded-lg bg-[var(--bg-surface-muted)] p-0.5">
          {[
            { ro: false, label: "读写" },
            { ro: true, label: "只读" },
          ].map((opt) => (
            <button
              key={opt.label}
              type="button"
              aria-pressed={readOnly === opt.ro}
              onClick={() => onToggleReadOnly(opt.ro)}
              className={`min-h-8 rounded-md px-2.5 text-[11px] font-medium transition-colors ${
                readOnly === opt.ro
                  ? "bg-[var(--bg-surface)] text-[var(--accent-text)] shadow-[var(--shadow-control)]"
                  : "text-[var(--text-secondary)] hover:text-[var(--text-primary)]"
              }`}
            >
              {opt.label}
            </button>
          ))}
        </div>
      </div>
      <p className="text-xs leading-relaxed text-[var(--text-secondary)]">{mcpHelperCopy(status)}</p>
      <pre
        translate="no"
        className="max-h-44 overflow-auto rounded-lg border border-[var(--border-subtle)] bg-[var(--bg-surface)] p-2.5 font-mono text-[11px] leading-relaxed text-[var(--text-primary)]"
      >
        {snippet}
      </pre>
      <div className="flex justify-end">
        <button
          type="button"
          disabled={busy}
          onClick={() => onCopy("mcp", snippet)}
          className="tg-btn-secondary min-h-10 rounded-lg px-3 text-xs font-medium disabled:opacity-50"
        >
          {copiedKey === "mcp" ? "已复制 MCP 配置" : "复制 MCP 配置"}
        </button>
      </div>
    </section>
  );
}

function skillButtonLabel(status: string): string {
  switch (status) {
    case "installed":
      return "重新覆盖";
    case "outdated":
      return "更新 Skill";
    case "symlink":
      return "已软链";
    case "conflict":
      return "需手动处理";
    default:
      return "一键安装";
  }
}

function SkillTargetRow({
  skill,
  busy,
  onInstall,
}: {
  skill: AgentSkillTarget;
  busy: boolean;
  onInstall: (id: string) => void;
}) {
  const badge = skillStatusBadge(skill.status);
  const blocked = skill.status === "symlink" || skill.status === "conflict";
  return (
    <div className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-[var(--border-subtle)] bg-[var(--bg-surface)] px-3 py-2">
      <div className="min-w-0 flex-1 space-y-0.5">
        <div className="flex items-center gap-2">
          <span className="truncate text-xs font-medium text-[var(--text-primary)]">{skill.label}</span>
          <span className={`shrink-0 rounded-md px-1.5 py-0.5 text-[11px] font-medium ${badge.cls}`}>{badge.label}</span>
        </div>
        <p translate="no" className="truncate font-mono text-[11px] text-[var(--text-tertiary)]">
          {skill.displayPath}
        </p>
      </div>
      <button
        type="button"
        disabled={busy || blocked}
        onClick={() => onInstall(skill.id)}
        className={`min-h-10 shrink-0 rounded-lg px-3 text-xs font-medium disabled:opacity-50 ${
          skill.status === "missing" || skill.status === "outdated" ? "tg-btn-primary" : "tg-btn-secondary"
        }`}
      >
        {skillButtonLabel(skill.status)}
      </button>
    </div>
  );
}

function AgentSkillsCard({
  skills,
  busy,
  onInstallSkill,
}: {
  skills: AgentSkillTarget[];
  busy: boolean;
  onInstallSkill: (targetID: string) => void;
}) {
  return (
    <section aria-label="Agent Skill 安装" className="space-y-2.5 rounded-xl border border-[var(--border-default)] bg-[var(--bg-canvas)] p-3.5">
      <div className="space-y-1">
        <h3 className="text-xs font-semibold text-[var(--text-primary)]">3. Agent Skill（Claude Code / Codex / Antigravity）</h3>
        <p className="text-xs leading-relaxed text-[var(--text-secondary)]">
          离线写入 <span translate="no">SKILL.md</span> 与命令参考，规范外部 Agent 遵守「先探测库路径、批量写前先预览确认、禁止直改 SQLite」流程。
        </p>
      </div>
      <div className="space-y-2">
        {skills.map((skill) => (
          <SkillTargetRow key={skill.id} skill={skill} busy={busy} onInstall={onInstallSkill} />
        ))}
      </div>
    </section>
  );
}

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
  const [readOnlyMCP, setReadOnlyMCP] = useState(false);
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

  const st = s.status;
  return (
    <div className="space-y-3.5">
      <p className="text-xs leading-relaxed text-[var(--text-secondary)]">
        外部 Agent 通过本机 <span translate="no">CLI / MCP</span> 直接读写本地任务库，无需配置内嵌模型 <span translate="no">API Key</span>；保持 TickGo 运行即可自动刷新界面并同步至云端。
      </p>
      <AgentStatusBanners err={s.err} notice={s.notice} />
      <CLIInstallCard
        status={st}
        busy={s.acting}
        copiedKey={s.copiedKey}
        onInstallCLI={() =>
          s.runAction("安装 tickgo 命令行失败", () => client.installCLISymlink(), `已将 tickgo 链接至 ${st.linkPath}`)
        }
        onCopy={s.handleCopy}
      />
      <MCPConfigCard
        status={st}
        readOnly={s.readOnlyMCP}
        busy={s.acting}
        copiedKey={s.copiedKey}
        onToggleReadOnly={s.setReadOnlyMCP}
        onCopy={s.handleCopy}
      />
      <AgentSkillsCard
        skills={st.skills}
        busy={s.acting}
        onInstallSkill={(targetID) => {
          const matched = st.skills.find((item) => item.id === targetID);
          s.runAction(
            "安装 Agent Skill 失败",
            () => client.installAgentSkill(targetID),
            `已安装 TickGo Skill 到 ${matched?.displayPath ?? targetID}`
          );
        }}
      />
    </div>
  );
}
