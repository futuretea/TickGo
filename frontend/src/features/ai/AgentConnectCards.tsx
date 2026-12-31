import { useState } from "react";
import type { AgentIntegrationStatus, AgentSkillTarget } from "../../generated/mygo";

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

function InlineUninstallConfirm({
  message,
  busy,
  onCancel,
  onConfirm,
}: {
  message: string;
  busy: boolean;
  onCancel: () => void;
  onConfirm: () => void;
}) {
  return (
    <div
      role="alert"
      className="tg-panel-enter flex flex-wrap items-center justify-between gap-2 rounded-lg border border-[var(--status-danger-border)] bg-[var(--status-danger-soft)] px-2.5 py-2 text-xs text-[var(--status-danger-text)]"
    >
      <span className="min-w-0 flex-1 leading-relaxed">{message}</span>
      <div className="flex shrink-0 items-center gap-1.5">
        <button type="button" disabled={busy} onClick={onCancel} className="tg-btn-secondary min-h-10 rounded-lg px-2.5 text-xs font-medium disabled:opacity-50 sm:min-h-9">
          取消
        </button>
        <button
          type="button"
          disabled={busy}
          onClick={onConfirm}
          className="min-h-10 rounded-lg bg-[var(--status-danger)] px-3 text-xs font-semibold text-white transition-colors hover:bg-[var(--status-danger-hover)] disabled:opacity-50 sm:min-h-9"
        >
          确认卸载
        </button>
      </div>
    </div>
  );
}

function cliInstallButtonLabel(linkStatus: string): string {
  if (linkStatus === "installed") return "重新链接";
  if (linkStatus === "outdated") return "更新链接";
  return "安装 tickgo 命令";
}

function CLIPathHintBanner({
  hint,
  busy,
  copied,
  onCopy,
}: {
  hint: string;
  busy: boolean;
  copied: boolean;
  onCopy: () => void;
}) {
  return (
    <div className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-[var(--border-subtle)] bg-[var(--bg-surface)] px-2.5 py-2">
      <code translate="no" className="min-w-0 flex-1 text-[11px] text-[var(--text-secondary)] break-all">
        {hint}
      </code>
      <button
        type="button"
        disabled={busy}
        onClick={onCopy}
        className="tg-btn-secondary min-h-10 shrink-0 rounded-lg px-2.5 text-xs font-medium disabled:opacity-50"
      >
        {copied ? "已复制" : "复制 PATH"}
      </button>
    </div>
  );
}

function CLIExamplesDetails() {
  return (
    <details className="rounded-lg border border-[var(--border-subtle)] bg-[var(--bg-surface)] px-3 py-2 text-xs">
      <summary className="cursor-pointer font-medium text-[var(--text-secondary)] hover:text-[var(--text-primary)]">
        查看常用 CLI 示例（含库路径探测说明）
      </summary>
      <div className="mt-2 space-y-1.5 text-[11px] leading-relaxed text-[var(--text-secondary)]">
        <p>若本机同时存在正式版、开发版或自定义数据目录，建议先执行探测确认当前指向的数据库：</p>
        <pre translate="no" className="overflow-x-auto rounded-md bg-[var(--bg-canvas)] p-2 font-mono text-[11px] text-[var(--text-primary)]">
{`tickgo doctor          # 探测当前数据库路径与运行状态
tickgo context --json  # 导出只读工作区上下文
tickgo tasks list      # 查看待办列表`}
        </pre>
      </div>
    </details>
  );
}

function CLILinkActionsRow({
  status,
  busy,
  confirmingUninstall,
  onRequestUninstall,
  onInstallCLI,
}: {
  status: AgentIntegrationStatus;
  busy: boolean;
  confirmingUninstall: boolean;
  onRequestUninstall: () => void;
  onInstallCLI: () => void;
}) {
  const canInstall = status.bundledCliPath !== "" && status.linkStatus !== "conflict";
  const canUninstall = status.linkStatus === "installed" || status.linkStatus === "outdated";
  return (
    <div className="flex flex-wrap items-center justify-between gap-2 pt-0.5">
      <span className="min-w-0 flex-1 text-[11px] text-[var(--text-tertiary)] break-all">
        目标路径：<code translate="no">{status.linkPath}</code>
      </span>
      <div className="flex shrink-0 items-center gap-1.5">
        {canUninstall && !confirmingUninstall && (
          <button
            type="button"
            disabled={busy}
            onClick={onRequestUninstall}
            className="tg-btn-secondary min-h-10 shrink-0 rounded-lg px-3 text-xs font-medium disabled:opacity-50"
          >
            卸载链接
          </button>
        )}
        <button
          type="button"
          disabled={busy || !canInstall}
          onClick={onInstallCLI}
          className="tg-btn-primary min-h-10 shrink-0 rounded-lg px-3 text-xs font-medium disabled:opacity-50"
        >
          {cliInstallButtonLabel(status.linkStatus)}
        </button>
      </div>
    </div>
  );
}

export function CLIInstallCard({
  status,
  busy,
  copiedKey,
  onInstallCLI,
  onUninstallCLI,
  onCopy,
}: {
  status: AgentIntegrationStatus;
  busy: boolean;
  copiedKey: string | null;
  onInstallCLI: () => void;
  onUninstallCLI: () => void;
  onCopy: (key: string, text: string) => void;
}) {
  const [confirmingUninstall, setConfirmingUninstall] = useState(false);
  const badge = cliLinkBadge(status.linkStatus);
  const canUninstall = status.canInstallLink && (status.linkStatus === "installed" || status.linkStatus === "outdated");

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
        <CLILinkActionsRow
          status={status}
          busy={busy}
          confirmingUninstall={confirmingUninstall}
          onRequestUninstall={() => setConfirmingUninstall(true)}
          onInstallCLI={() => {
            setConfirmingUninstall(false);
            onInstallCLI();
          }}
        />
      )}
      {canUninstall && confirmingUninstall && (
        <InlineUninstallConfirm
          message={`确认移除软链接 ${status.linkPath}？（仅移除软链接，不会删除应用本体或本地数据）`}
          busy={busy}
          onCancel={() => setConfirmingUninstall(false)}
          onConfirm={() => {
            setConfirmingUninstall(false);
            onUninstallCLI();
          }}
        />
      )}
      {status.linkStatus === "conflict" && (
        <p className="text-xs leading-relaxed text-[var(--status-danger-text)]">
          检测到 <code translate="no">{status.linkPath}</code> 为非软链接文件或指向其他程序的软链接，已跳过覆写以保护原文件；如需切换请手动移除后再点安装。
        </p>
      )}
      {status.pathExportHint && status.linkStatus === "installed" && (
        <CLIPathHintBanner
          hint={status.pathExportHint}
          busy={busy}
          copied={copiedKey === "path"}
          onCopy={() => onCopy("path", status.pathExportHint ?? "")}
        />
      )}
      <CLIExamplesDetails />
    </section>
  );
}

export function MCPConfigCard({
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
            { ro: true, label: "只读" },
            { ro: false, label: "读写" },
          ].map((opt) => (
            <button
              key={opt.label}
              type="button"
              aria-pressed={readOnly === opt.ro}
              onClick={() => onToggleReadOnly(opt.ro)}
              className={`min-h-10 rounded-md px-2.5 text-[11px] font-medium transition-colors sm:min-h-8 ${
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
      <p className="rounded-lg border border-[var(--border-subtle)] bg-[var(--bg-surface)] px-2.5 py-2 text-[11px] leading-relaxed text-[var(--text-secondary)]">
        此处仅切换下方待复制的 JSON 配置模板（不会影响外部客户端已粘贴的旧配置）。
        {readOnly
          ? "当前为「只读」模板：仅暴露 4 个查询工具，禁止任何写入操作。"
          : "当前为「读写」模板：除查询外额外开放任务/批次写入与撤销（仍禁止永久删除任务）。"}
      </p>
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
  onUninstall,
}: {
  skill: AgentSkillTarget;
  busy: boolean;
  onInstall: (id: string) => void;
  onUninstall: (id: string) => void;
}) {
  const [confirmingUninstall, setConfirmingUninstall] = useState(false);
  const badge = skillStatusBadge(skill.status);
  const blocked = skill.status === "symlink" || skill.status === "conflict";
  const canUninstall = skill.status === "installed" || skill.status === "outdated";

  return (
    <div className="space-y-2 rounded-lg border border-[var(--border-subtle)] bg-[var(--bg-surface)] px-3 py-2">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="min-w-0 flex-1 space-y-0.5">
          <div className="flex items-center gap-2">
            <span className="truncate text-xs font-medium text-[var(--text-primary)]">{skill.label}</span>
            <span className={`shrink-0 rounded-md px-1.5 py-0.5 text-[11px] font-medium ${badge.cls}`}>{badge.label}</span>
          </div>
          <p translate="no" className="truncate font-mono text-[11px] text-[var(--text-tertiary)]">
            {skill.displayPath}
          </p>
        </div>
        <div className="flex shrink-0 items-center gap-1.5">
          {canUninstall && !confirmingUninstall && (
            <button
              type="button"
              disabled={busy}
              aria-label={`卸载 ${skill.label} Skill`}
              onClick={() => setConfirmingUninstall(true)}
              className="tg-btn-secondary min-h-10 shrink-0 rounded-lg px-2.5 text-xs font-medium disabled:opacity-50"
            >
              卸载
            </button>
          )}
          <button
            type="button"
            disabled={busy || blocked}
            onClick={() => {
              setConfirmingUninstall(false);
              onInstall(skill.id);
            }}
            className={`min-h-10 shrink-0 rounded-lg px-3 text-xs font-medium disabled:opacity-50 ${
              skill.status === "missing" || skill.status === "outdated" ? "tg-btn-primary" : "tg-btn-secondary"
            }`}
          >
            {skillButtonLabel(skill.status)}
          </button>
        </div>
      </div>
      {canUninstall && confirmingUninstall && (
        <InlineUninstallConfirm
          message={`确认卸载 ${skill.displayPath} 下的 TickGo Skill？（仅删除受管 SKILL.md 与参考文档，保留你的自定义文件）`}
          busy={busy}
          onCancel={() => setConfirmingUninstall(false)}
          onConfirm={() => {
            setConfirmingUninstall(false);
            onUninstall(skill.id);
          }}
        />
      )}
    </div>
  );
}

export function AgentSkillsCard({
  skills,
  skillPreview,
  busy,
  onInstallSkill,
  onUninstallSkill,
}: {
  skills: AgentSkillTarget[];
  skillPreview?: string;
  busy: boolean;
  onInstallSkill: (targetID: string) => void;
  onUninstallSkill: (targetID: string) => void;
}) {
  return (
    <section aria-label="Agent Skill 安装" className="space-y-2.5 rounded-xl border border-[var(--border-default)] bg-[var(--bg-canvas)] p-3.5">
      <div className="space-y-1">
        <h3 className="text-xs font-semibold text-[var(--text-primary)]">3. Agent Skill（Claude Code / Codex / Antigravity）</h3>
        <p className="text-xs leading-relaxed text-[var(--text-secondary)]">
          离线写入 <span translate="no">SKILL.md</span> 与命令参考，规范外部 Agent 遵守「先探测库路径、批量写前先预览确认、禁止直改 SQLite」流程。
          使用 <span translate="no">Antigravity / Gemini</span> 请选第三项，<span translate="no">Codex</span> 等通用标准客户端选第一项。
        </p>
      </div>
      {skillPreview && (
        <details className="rounded-lg border border-[var(--border-subtle)] bg-[var(--bg-surface)] px-3 py-2 text-xs">
          <summary className="cursor-pointer font-medium text-[var(--text-secondary)] hover:text-[var(--text-primary)]">
            预览将写入的 SKILL.md 内容
          </summary>
          <pre
            translate="no"
            className="mt-2 max-h-56 overflow-auto rounded-md bg-[var(--bg-canvas)] p-2.5 font-mono text-[11px] leading-relaxed whitespace-pre-wrap text-[var(--text-primary)]"
          >
            {skillPreview}
          </pre>
        </details>
      )}
      <div className="space-y-2">
        {skills.map((skill) => (
          <SkillTargetRow
            key={skill.id}
            skill={skill}
            busy={busy}
            onInstall={onInstallSkill}
            onUninstall={onUninstallSkill}
          />
        ))}
      </div>
    </section>
  );
}
