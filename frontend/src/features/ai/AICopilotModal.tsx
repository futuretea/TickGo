import { useEffect, useId, useRef, useState, type KeyboardEvent, type RefObject } from "react";
import type { ConfigView, List, TaskView } from "../../generated/mygo";
import { CloseIcon, SparklesIcon } from "../../components/Icons";
import { SlidingPill } from "../../components/SlidingIndicator";
import { useDialogA11y } from "../../hooks/useDialogA11y";
import { useAnimateOnKeyChange, useSlidingIndicator } from "../../hooks/useSlidingIndicator";
import { presetDisplayLabel } from "./aiDisplay";
import {
  BreakdownTab,
  CaptureTab,
  DisabledOnboarding,
  ScheduleTab,
} from "./AIActionTabs";
import { AIProposalPreview, AIStreamStatusPanel } from "./AIProposalPreview";
import { AISettingsTab } from "./AISettingsTab";
import { AgentConnectTab, type AgentIntegrationClient } from "./AgentConnectTab";
import { RecentBatchesStrip } from "./RecentBatchesStrip";
import { ReviewTab } from "./ReviewTab";
import { useAICopilotController, type AIClient, type AITab } from "./useAICopilotController";

export type { AIClient, AITab };

export interface AICopilotModalProps {
  open: boolean;
  config: ConfigView;
  lists: List[];
  tasks: TaskView[];
  initialTab?: AITab;
  initialBreakdownTask?: { id: string; title: string } | null;
  onClose: () => void;
  onConfigChange: (cfg: ConfigView) => void;
  onApplied?: (message: string) => void;
  onStartFocus?: (taskId: string, minutes: number) => void | Promise<void>;
  onBusyChange?: (busy: boolean) => void;
  client?: AIClient;
  integrationClient?: AgentIntegrationClient;
  copyText?: (text: string) => Promise<void>;
}

const TABS: Array<{ id: AITab; label: string }> = [
  { id: "capture", label: "混沌捕获" },
  { id: "schedule", label: "智能排期" },
  { id: "breakdown", label: "拆解任务" },
  { id: "review", label: "专注复盘" },
  { id: "agents", label: "外部 Agent" },
  { id: "settings", label: "模型设置" },
];

function ModalHeader({
  titleId,
  config,
  busy,
  onClose,
}: {
  titleId: string;
  config: ConfigView;
  busy: boolean;
  onClose: () => void;
}) {
  return (
    <div className="mb-3 flex items-center justify-between gap-2">
      <div className="flex min-w-0 items-center gap-2.5">
        <span className="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg bg-[var(--accent-soft)] text-[var(--accent-text)]">
          <SparklesIcon className="h-4.5 w-4.5" />
        </span>
        <div className="min-w-0">
          <h2 id={titleId} className="truncate text-[15px] font-semibold tracking-tight text-balance text-[var(--text-primary)]">
            AI 助手
          </h2>
          <p className="truncate text-[11px] text-[var(--text-tertiary)]">
            {config.enabled ? (
              <>
                当前模型：<span translate="no">{presetDisplayLabel(config.preset)}</span> ·{" "}
                <span translate="no">{config.model || "未命名"}</span>
              </>
            ) : (
              "未开启 · 仅本地按需触发"
            )}
          </p>
        </div>
      </div>
      <button
        type="button"
        disabled={busy}
        onClick={onClose}
        aria-label="关闭 AI 助手"
        className="tg-btn-ghost flex h-10 w-10 shrink-0 items-center justify-center rounded-lg disabled:opacity-50"
      >
        <CloseIcon className="h-4 w-4" />
      </button>
    </div>
  );
}

function resolveNextTabIndex(curIdx: number, key: string): number {
  if (key === "ArrowRight") return (curIdx + 1) % TABS.length;
  if (key === "ArrowLeft") return (curIdx - 1 + TABS.length) % TABS.length;
  if (key === "Home") return 0;
  if (key === "End") return TABS.length - 1;
  return -1;
}

function TabBar({
  baseId,
  active,
  pendingProposalTab,
  disabled,
  onChange,
}: {
  baseId: string;
  active: AITab;
  pendingProposalTab: string | null;
  disabled: boolean;
  onChange: (tab: AITab) => void;
}) {
  const tabRefs = useRef<Array<HTMLButtonElement | null>>([]);
  const slider = useSlidingIndicator(active, undefined, pendingProposalTab);

  useEffect(() => {
    const idx = TABS.findIndex((t) => t.id === active);
    if (idx >= 0) tabRefs.current[idx]?.scrollIntoView?.({ inline: "nearest", block: "nearest" });
  }, [active]);

  const handleKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    if (disabled) return;
    const nextIdx = resolveNextTabIndex(TABS.findIndex((t) => t.id === active), e.key);
    if (nextIdx < 0) return;
    e.preventDefault();
    onChange(TABS[nextIdx].id);
    tabRefs.current[nextIdx]?.focus();
  };

  return (
    <div
      ref={slider.containerRef}
      role="tablist"
      aria-label="AI 功能切换"
      onKeyDown={handleKeyDown}
      className="relative flex flex-nowrap gap-0.5 overflow-x-auto rounded-xl bg-[var(--bg-surface-muted)] p-1 sm:gap-1"
    >
      <SlidingPill ready={slider.ready} style={slider.style} className="rounded-lg" />
      {TABS.map((item, idx) => {
        const selected = active === item.id;
        const hasPendingDot = pendingProposalTab === item.id && !selected;
        const activeTone = slider.ready
          ? "text-[var(--text-primary)]"
          : "bg-[var(--bg-surface)] text-[var(--text-primary)] shadow-[var(--shadow-control)]";
        return (
          <button
            key={item.id}
            ref={(el) => { tabRefs.current[idx] = el; }}
            id={`${baseId}-tab-${item.id}`}
            data-segment-key={item.id}
            type="button"
            role="tab"
            aria-selected={selected}
            aria-controls={`${baseId}-panel-${item.id}`}
            tabIndex={selected ? 0 : -1}
            disabled={disabled && !selected}
            onClick={() => onChange(item.id)}
            className={`relative z-10 flex min-h-10 flex-1 shrink-0 items-center justify-center gap-1 rounded-lg px-1.5 py-1.5 text-xs font-medium whitespace-nowrap transition-colors duration-[var(--duration-fast)] sm:px-2.5 ${
              selected ? activeTone : "text-[var(--text-secondary)] hover:text-[var(--text-primary)] disabled:opacity-50"
            }`}
          >
            <span>{item.label}</span>
            {hasPendingDot && (
              <>
                <span aria-hidden="true" className="h-1.5 w-1.5 shrink-0 rounded-full bg-[var(--accent)]" />
                <span className="sr-only">（有待确认提案）</span>
              </>
            )}
          </button>
        );
      })}
    </div>
  );
}

function ModalStatusBanners({
  err,
  showSettingsLink,
  notice,
  showGoWorkflow,
  busy,
  onOpenSettings,
  onGoWorkflow,
}: {
  err: string | null;
  showSettingsLink: boolean;
  notice: string | null;
  showGoWorkflow: boolean;
  busy: boolean;
  onOpenSettings: () => void;
  onGoWorkflow: () => void;
}) {
  if (err) {
    return (
      <div
        role="alert"
        aria-live="assertive"
        className="tg-panel-enter mt-3 flex flex-wrap items-center justify-between gap-2 rounded-xl border border-[var(--status-danger-border)] bg-[var(--status-danger-soft)] p-3 text-xs text-[var(--status-danger-text)] break-words"
      >
        <span className="min-w-0 flex-1">{err}</span>
        {showSettingsLink && (
          <button
            type="button"
            disabled={busy}
            onClick={onOpenSettings}
            className="tg-btn-secondary min-h-10 shrink-0 rounded-lg px-2.5 text-xs font-medium disabled:opacity-50"
          >
            前往模型设置
          </button>
        )}
      </div>
    );
  }
  if (!notice) return null;
  return (
    <div
      role="status"
      aria-live="polite"
      className="tg-panel-enter mt-3 flex flex-wrap items-center justify-between gap-2 rounded-xl border border-emerald-500/30 bg-[var(--status-success-soft)] px-3 py-2 text-xs text-[var(--status-success-text)] break-words"
    >
      <span className="min-w-0 flex-1">{notice}</span>
      {showGoWorkflow && (
        <button
          type="button"
          disabled={busy}
          onClick={onGoWorkflow}
          className="tg-btn-secondary min-h-10 shrink-0 rounded-lg px-2.5 text-xs font-medium disabled:opacity-50"
        >
          开始使用
        </button>
      )}
    </div>
  );
}

function ActiveWorkflowTab({
  props,
  ctrl,
  primaryFocusRef,
}: {
  props: AICopilotModalProps;
  ctrl: ReturnType<typeof useAICopilotController>;
  primaryFocusRef: RefObject<HTMLElement | null>;
}) {
  const { drafts: d, runner: r } = ctrl;
  if (ctrl.tab === "capture") {
    return (
      <CaptureTab
        rawText={d.captureText} listId={d.captureListId} lists={props.lists}
        generating={r.generating} busy={ctrl.busy}
        inputRef={primaryFocusRef as RefObject<HTMLTextAreaElement | null>}
        onRawTextChange={d.setCaptureText} onListIdChange={d.setCaptureListId}
        onGenerate={ctrl.generateCapture} onCancel={r.cancel}
      />
    );
  }
  if (ctrl.tab === "schedule") {
    return (
      <ScheduleTab
        horizonDays={d.scheduleHorizon} listId={d.scheduleListId} goal={d.scheduleGoal}
        lists={props.lists} tasks={props.tasks} generating={r.generating} busy={ctrl.busy}
        inputRef={primaryFocusRef as RefObject<HTMLInputElement | null>}
        onHorizonChange={d.setScheduleHorizon} onListIdChange={d.setScheduleListId}
        onGoalChange={d.setScheduleGoal} onGenerate={ctrl.generateSchedule} onCancel={r.cancel}
      />
    );
  }
  if (ctrl.tab === "breakdown") {
    return (
      <BreakdownTab
        taskId={d.breakdownTaskId} extraContext={d.breakdownContext}
        tasks={props.tasks} fallbackTask={props.initialBreakdownTask}
        appliedFocusReady={ctrl.appliedFocusReady} generating={r.generating} busy={ctrl.busy}
        selectRef={primaryFocusRef as RefObject<HTMLSelectElement | null>}
        onTaskIdChange={d.setBreakdownTaskId} onExtraContextChange={d.setBreakdownContext}
        onGenerate={ctrl.generateBreakdown} onCancel={r.cancel}
        onGoCapture={() => ctrl.setTab("capture")} onStartFocus={props.onStartFocus}
        onDismissFocusReady={() => ctrl.setAppliedFocusReady(null)}
      />
    );
  }
  return (
    <ReviewTab
      days={d.reviewDays} report={ctrl.reviewReport}
      generating={r.generating} busy={ctrl.busy} applying={ctrl.mutations.mutating}
      selectRef={primaryFocusRef as RefObject<HTMLSelectElement | null>}
      onDaysChange={d.setReviewDays} onGenerate={ctrl.generateReview} onCancel={r.cancel}
      onApplySuggested={(p) => void ctrl.mutations.applyProposal(p)}
      onDiscardSuggested={() => ctrl.setReviewReport((prev) => (prev ? { ...prev, suggestedProposal: undefined } : prev))}
    />
  );
}

function ActivePanel({
  props,
  ctrl,
  primaryFocusRef,
  onAgentBusyChange,
}: {
  props: AICopilotModalProps;
  ctrl: ReturnType<typeof useAICopilotController>;
  primaryFocusRef: RefObject<HTMLElement | null>;
  onAgentBusyChange: (busy: boolean) => void;
}) {
  if (ctrl.tab === "settings") {
    return (
      <AISettingsTab
        config={props.config}
        busy={ctrl.busy}
        saving={ctrl.mutations.savingConfig}
        testing={ctrl.runner.testing}
        fetchingModels={ctrl.runner.fetchingModels}
        onSave={ctrl.mutations.saveConfig}
        onTest={ctrl.testConnection}
        onListModels={ctrl.listModels}
        onCancelTest={ctrl.runner.cancel}
      />
    );
  }
  if (ctrl.tab === "agents") {
    return <AgentConnectTab client={props.integrationClient} copyText={props.copyText} onBusyChange={onAgentBusyChange} />;
  }
  if (!props.config.enabled) {
    return (
      <DisabledOnboarding
        ctaRef={primaryFocusRef as RefObject<HTMLButtonElement | null>}
        onOpenSettings={() => ctrl.setTab("settings")}
        onOpenAgents={() => ctrl.setTab("agents")}
      />
    );
  }
  return <ActiveWorkflowTab props={props} ctrl={ctrl} primaryFocusRef={primaryFocusRef} />;
}

function ModalProposalSection({
  props,
  ctrl,
}: {
  props: AICopilotModalProps;
  ctrl: ReturnType<typeof useAICopilotController>;
}) {
  const prop = ctrl.proposal;
  if (!props.config.enabled || !prop || ctrl.runner.streaming) return null;
  if (prop.kind !== ctrl.tab || ctrl.tab === "settings" || ctrl.tab === "agents" || ctrl.tab === "review") return null;

  const isBreakdown = prop.kind === "breakdown";
  const boundTaskId = isBreakdown
    ? (prop.plan.ops.find((op) => op.taskId)?.taskId ?? ctrl.drafts.breakdownTaskId)
    : undefined;

  const handleApplyAndFocus = async (taskId: string, minutes: number) => {
    if (!props.onStartFocus) return;
    if (await ctrl.mutations.applyProposal(prop)) {
      await props.onStartFocus(taskId, minutes);
    }
  };

  return (
    <div className="mt-4">
      <AIProposalPreview
        proposal={prop}
        applying={ctrl.mutations.mutating}
        breakdownTaskId={boundTaskId}
        onApply={() => void ctrl.mutations.applyProposal(prop)}
        onDiscard={() => ctrl.setProposal(null)}
        onStartFocus={props.onStartFocus}
        onApplyAndStartFocus={isBreakdown && props.onStartFocus ? handleApplyAndFocus : undefined}
      />
    </div>
  );
}

function ModalScrollBody({
  props,
  ctrl,
  tabBaseId,
  primaryFocusRef,
  modalBusy,
  onAgentBusyChange,
}: {
  props: AICopilotModalProps;
  ctrl: ReturnType<typeof useAICopilotController>;
  tabBaseId: string;
  primaryFocusRef: RefObject<HTMLElement | null>;
  modalBusy: boolean;
  onAgentBusyChange: (busy: boolean) => void;
}) {
  const showRecentBatches =
    (ctrl.tab !== "settings" && ctrl.tab !== "agents" && props.config.enabled) || Boolean(ctrl.history.undoConflict);
  const tabAnimated = useAnimateOnKeyChange(ctrl.tab);
  return (
    <div className="min-h-0 flex-1 overflow-y-auto overscroll-contain px-4 py-3.5 sm:px-5 sm:py-4">
      <div
        key={ctrl.tab}
        role="tabpanel"
        id={`${tabBaseId}-panel-${ctrl.tab}`}
        aria-labelledby={`${tabBaseId}-tab-${ctrl.tab}`}
        className={tabAnimated ? "tg-view-enter" : undefined}
      >
        <ActivePanel props={props} ctrl={ctrl} primaryFocusRef={primaryFocusRef} onAgentBusyChange={onAgentBusyChange} />
      </div>
      {ctrl.runner.streaming && ctrl.tab !== "settings" && ctrl.tab !== "agents" && (
        <AIStreamStatusPanel stream={ctrl.runner.stream} />
      )}
      <ModalProposalSection props={props} ctrl={ctrl} />
      {showRecentBatches && (
        <RecentBatchesStrip
          batches={ctrl.history.batches}
          tasks={props.tasks}
          lists={props.lists}
          busy={modalBusy}
          undoConflict={ctrl.history.undoConflict}
          onUndo={(id, force) => void ctrl.mutations.undoBatch(id, force)}
          onDismissConflict={() => ctrl.history.setUndoConflict(null)}
        />
      )}
    </div>
  );
}

export function AICopilotModal(props: AICopilotModalProps) {
  const ctrl = useAICopilotController({
    open: props.open,
    lists: props.lists,
    tasks: props.tasks,
    initialTab: props.initialTab,
    initialBreakdownTask: props.initialBreakdownTask,
    onConfigChange: props.onConfigChange,
    onApplied: props.onApplied,
    client: props.client,
  });
  const [agentBusy, setAgentBusy] = useState(false);
  const modalBusy = ctrl.busy || agentBusy;
  const titleId = useId();
  const tabBaseId = useId();
  const primaryFocusRef = useRef<HTMLElement | null>(null);
  const dialogRef = useDialogA11y(props.open, props.onClose, primaryFocusRef, modalBusy);

  useEffect(() => {
    if (!props.open) setAgentBusy(false);
  }, [props.open]);

  useEffect(() => {
    props.onBusyChange?.(props.open && modalBusy);
  }, [props.open, modalBusy, props.onBusyChange]);

  if (!props.open) return null;

  const pendingTab = props.config.enabled && ctrl.proposal ? ctrl.proposal.kind : null;

  return (
    <div
      className="tg-scrim-enter safe-p-modal fixed inset-0 z-[var(--z-modal)] flex items-center justify-center bg-[var(--bg-scrim)] px-3 backdrop-blur-[2px] sm:px-4"
      onClick={(e) => { if (e.target === e.currentTarget && !modalBusy) props.onClose(); }}
    >
      <div
        ref={dialogRef}
        role="dialog"
        aria-modal="true"
        aria-labelledby={titleId}
        tabIndex={-1}
        className="tg-dialog-enter flex max-h-[90dvh] w-full max-w-2xl flex-col overflow-hidden rounded-2xl border border-[var(--border-default)] bg-[var(--bg-floating)] shadow-[var(--shadow-floating)]"
      >
        <div className="shrink-0 border-b border-[var(--border-subtle)] px-4 pt-4 pb-3 sm:px-5 sm:pt-5">
          <ModalHeader titleId={titleId} config={props.config} busy={modalBusy} onClose={props.onClose} />
          <TabBar
            baseId={tabBaseId}
            active={ctrl.tab}
            pendingProposalTab={pendingTab}
            disabled={modalBusy}
            onChange={(next) => { ctrl.setTab(next); ctrl.clearErr(); }}
          />
          <ModalStatusBanners
            err={ctrl.err}
            showSettingsLink={ctrl.errNeedsSettings && ctrl.tab !== "settings"}
            notice={ctrl.notice}
            showGoWorkflow={ctrl.noticeAction === "go_workflow" && ctrl.tab === "settings"}
            busy={modalBusy}
            onOpenSettings={() => { ctrl.setTab("settings"); ctrl.clearErr(); }}
            onGoWorkflow={() => { ctrl.setTab("capture"); ctrl.clearNotice(); }}
          />
        </div>
        <ModalScrollBody props={props} ctrl={ctrl} tabBaseId={tabBaseId} primaryFocusRef={primaryFocusRef} modalBusy={modalBusy} onAgentBusyChange={setAgentBusy} />
      </div>
    </div>
  );
}
