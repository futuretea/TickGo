import { useId, useRef, useState, type KeyboardEvent, type ReactNode } from "react";
import type { AppInfo, ConfigView, Status as SyncStatus } from "./generated/mygo";
import { ArchiveBoxIcon, CloseIcon, CloudIcon, SettingsIcon, SparklesIcon } from "./components/Icons";
import { AgentConnectTab, type AgentIntegrationClient } from "./features/ai/AgentConnectTab";
import { AISettingsPanel } from "./features/ai/AISettingsPanel";
import type { AIClient } from "./features/ai/aiClient";
import { BackupSettingsContent, type PortabilityClient } from "./features/backup/DataPortabilityModal";
import { SyncSettingsContent } from "./features/sync/SyncModal";
import { useDialogA11y } from "./hooks/useDialogA11y";

export type SettingsTab = "sync" | "ai" | "agents" | "backup";

interface SettingsNavItem {
  id: SettingsTab;
  label: string;
  subtitle: string;
  icon: ReactNode;
}

const SETTINGS_ITEMS: SettingsNavItem[] = [
  { id: "sync", label: "云同步", subtitle: "多端离线同步与账号", icon: <CloudIcon className="h-4 w-4 shrink-0" /> },
  { id: "ai", label: "AI 模型", subtitle: "内嵌助手模型与密钥", icon: <SparklesIcon className="h-4 w-4 shrink-0" /> },
  { id: "agents", label: "外部 Agent", subtitle: "CLI、MCP 与 Skill 接入", icon: <SettingsIcon className="h-4 w-4 shrink-0" /> },
  { id: "backup", label: "本地备份", subtitle: "JSON 快照导出与导入", icon: <ArchiveBoxIcon className="h-4 w-4 shrink-0" /> },
];

export interface SettingsModalProps {
  open: boolean;
  initialTab?: SettingsTab;
  appInfo: AppInfo | null;
  syncStatus: SyncStatus | null;
  aiConfig: ConfigView;
  onClose: () => void;
  onSyncLogin: (serverUrl: string, email: string, password: string) => Promise<void>;
  onSyncRegister: (serverUrl: string, email: string, password: string) => Promise<void>;
  onSyncNow: () => Promise<void>;
  onSyncLogout: () => Promise<void>;
  onAIConfigChange: (cfg: ConfigView) => void;
  onOpenAI?: () => void;
  onBackupImported: (summary: string) => void;
  aiClient?: AIClient;
  integrationClient?: AgentIntegrationClient;
  backupClient?: PortabilityClient;
  copyText?: (text: string) => Promise<void>;
}

function resolveNextSettingsTabIndex(curIdx: number, count: number, key: string): number {
  if (count <= 0) return -1;
  if (key === "ArrowRight" || key === "ArrowDown") return (curIdx + 1) % count;
  if (key === "ArrowLeft" || key === "ArrowUp") return (curIdx - 1 + count) % count;
  if (key === "Home") return 0;
  if (key === "End") return count - 1;
  return -1;
}

function SettingsNav({
  baseId,
  items,
  activeTab,
  busy,
  onSelect,
}: {
  baseId: string;
  items: SettingsNavItem[];
  activeTab: SettingsTab;
  busy: boolean;
  onSelect: (tab: SettingsTab) => void;
}) {
  const tabRefs = useRef<Array<HTMLButtonElement | null>>([]);
  const handleKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    if (busy) return;
    const nextIdx = resolveNextSettingsTabIndex(
      items.findIndex((i) => i.id === activeTab),
      items.length,
      e.key
    );
    if (nextIdx < 0) return;
    e.preventDefault();
    onSelect(items[nextIdx].id);
    tabRefs.current[nextIdx]?.focus();
  };

  const gridCols = items.length === 3 ? "grid-cols-3" : "grid-cols-4";
  return (
    <div
      role="tablist"
      aria-label="设置分类"
      onKeyDown={handleKeyDown}
      className={`grid shrink-0 ${gridCols} gap-1 border-b border-[var(--border-subtle)] bg-[var(--bg-sidebar)] p-1.5 sm:flex sm:w-48 sm:flex-col sm:border-r sm:border-b-0 sm:p-3`}
    >
      {items.map((item, idx) => {
        const active = activeTab === item.id;
        return (
          <button
            key={item.id}
            ref={(el) => { tabRefs.current[idx] = el; }}
            id={`${baseId}-tab-${item.id}`}
            type="button"
            role="tab"
            aria-selected={active}
            aria-controls={`${baseId}-panel-${item.id}`}
            tabIndex={active ? 0 : -1}
            disabled={busy && !active}
            onClick={() => onSelect(item.id)}
            className={`flex min-h-10 min-w-0 items-center justify-center gap-1 rounded-xl px-1.5 py-2 text-center text-xs font-medium transition-colors disabled:opacity-50 sm:w-full sm:justify-start sm:gap-2.5 sm:px-3 sm:text-left ${
              active
                ? "bg-[var(--accent-soft)] text-[var(--accent-text)]"
                : "text-[var(--text-secondary)] hover:bg-[var(--bg-hover)] hover:text-[var(--text-primary)]"
            }`}
          >
            <span className="hidden sm:inline-flex">{item.icon}</span>
            <span className="truncate">{item.label}</span>
          </button>
        );
      })}
    </div>
  );
}

function SettingsModalHeader({
  titleId,
  meta,
  busy,
  onClose,
}: {
  titleId: string;
  meta: SettingsNavItem;
  busy: boolean;
  onClose: () => void;
}) {
  return (
    <div className="flex shrink-0 items-center justify-between gap-2 border-b border-[var(--border-subtle)] px-4 py-3 sm:px-5">
      <div className="flex min-w-0 items-center gap-2.5">
        <span className="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg bg-[var(--bg-surface-muted)] text-[var(--text-primary)]">
          <SettingsIcon className="h-4 w-4" />
        </span>
        <div className="min-w-0">
          <h2 id={titleId} className="truncate text-[15px] font-semibold tracking-tight text-[var(--text-primary)]">
            设置
          </h2>
          <p className="truncate text-[11px] text-[var(--text-tertiary)]">
            {meta.label} · {meta.subtitle}
          </p>
        </div>
      </div>
      <button
        type="button"
        disabled={busy}
        onClick={onClose}
        aria-label="关闭设置"
        className="tg-btn-ghost flex h-10 w-10 shrink-0 items-center justify-center rounded-lg disabled:opacity-50"
      >
        <CloseIcon className="h-4 w-4" />
      </button>
    </div>
  );
}

function SettingsTabPanel({
  props,
  tab,
  setBusy,
}: {
  props: SettingsModalProps;
  tab: SettingsTab;
  setBusy: (busy: boolean) => void;
}) {
  if (tab === "sync") {
    return (
      <SyncSettingsContent
        active={props.open}
        status={props.syncStatus}
        onLogin={props.onSyncLogin}
        onRegister={props.onSyncRegister}
        onSyncNow={props.onSyncNow}
        onLogout={props.onSyncLogout}
        onBusyChange={setBusy}
      />
    );
  }
  if (tab === "ai") {
    return (
      <AISettingsPanel
        config={props.aiConfig}
        client={props.aiClient}
        onConfigChange={props.onAIConfigChange}
        onOpenAI={props.onOpenAI}
        onBusyChange={setBusy}
      />
    );
  }
  if (tab === "agents") {
    return (
      <AgentConnectTab
        client={props.integrationClient}
        copyText={props.copyText}
        onBusyChange={setBusy}
      />
    );
  }
  return (
    <BackupSettingsContent
      active={props.open}
      appInfo={props.appInfo}
      client={props.backupClient}
      onImported={props.onBackupImported}
      onBusyChange={setBusy}
    />
  );
}

function useSyncSettingsTabOnOpen(
  open: boolean,
  initialTab: SettingsTab,
  setTab: (t: SettingsTab) => void,
  setBusy: (b: boolean) => void
) {
  const [prev, setPrev] = useState({ open, initialTab });
  if (open && (!prev.open || prev.initialTab !== initialTab)) {
    setPrev({ open, initialTab });
    setTab(initialTab);
    setBusy(false);
  } else if (!open && prev.open) {
    setPrev({ open: false, initialTab });
    setBusy(false);
  }
}

export function SettingsModal(props: SettingsModalProps) {
  const { open, initialTab = "sync", onClose } = props;
  const isDesktop = !props.appInfo || (props.appInfo.os !== "ios" && props.appInfo.os !== "android");
  const visibleItems = isDesktop ? SETTINGS_ITEMS : SETTINGS_ITEMS.filter((item) => item.id !== "agents");
  const resolvedInitialTab: SettingsTab = !isDesktop && initialTab === "agents" ? "sync" : initialTab;
  const [tab, setTab] = useState<SettingsTab>(resolvedInitialTab);
  const [busy, setBusy] = useState(false);
  useSyncSettingsTabOnOpen(open, resolvedInitialTab, setTab, setBusy);
  const titleId = useId();
  const baseId = useId();
  const dialogRef = useDialogA11y(open, onClose, undefined, busy);

  if (!open) return null;

  const activeTab: SettingsTab = !isDesktop && tab === "agents" ? "sync" : tab;
  const currentMeta = visibleItems.find((i) => i.id === activeTab) ?? visibleItems[0];

  return (
    <div
      className="tg-scrim-enter safe-p-modal fixed inset-0 z-[var(--z-modal)] flex items-center justify-center bg-[var(--bg-scrim)] px-3 backdrop-blur-[2px] sm:px-4"
      onClick={(e) => {
        if (e.target === e.currentTarget && !busy) onClose();
      }}
    >
      <div
        ref={dialogRef}
        role="dialog"
        aria-modal="true"
        aria-labelledby={titleId}
        tabIndex={-1}
        className="tg-dialog-enter flex max-h-[88dvh] w-full max-w-3xl flex-col overflow-hidden rounded-2xl border border-[var(--border-default)] bg-[var(--bg-floating)] shadow-[var(--shadow-floating)]"
      >
        <SettingsModalHeader titleId={titleId} meta={currentMeta} busy={busy} onClose={onClose} />
        <div className="flex min-h-0 flex-1 flex-col sm:flex-row">
          <SettingsNav baseId={baseId} items={visibleItems} activeTab={activeTab} busy={busy} onSelect={setTab} />
          <div
            role="tabpanel"
            id={`${baseId}-panel-${activeTab}`}
            aria-labelledby={`${baseId}-tab-${activeTab}`}
            className="min-h-0 flex-1 overflow-y-auto overscroll-contain p-4 sm:p-5"
          >
            <SettingsTabPanel props={props} tab={activeTab} setBusy={setBusy} />
          </div>
        </div>
      </div>
    </div>
  );
}
