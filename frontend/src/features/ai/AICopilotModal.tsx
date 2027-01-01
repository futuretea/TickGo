import { useEffect, useId, useRef, useState, type KeyboardEvent, type RefObject } from "react";
import type { ActionBatchInput, ConfigView, List, TaskView } from "../../generated/mygo";
import { ClockIcon, CloseIcon, SettingsIcon, SparklesIcon } from "../../components/Icons";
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
import { RecentBatchesStrip } from "./RecentBatchesStrip";
import { ReviewTab } from "./ReviewTab";
import { useAICopilotController, type AIClient, type AITab } from "./useAICopilotController";

export type { AIClient, AITab };

export interface AICopilotModalProps {
  open: boolean;
  /** "docked" renders as a non-blocking right side panel on desktop; "overlay" renders as a slide-over drawer dialog. */
  layout?: "docked" | "overlay";
  config: ConfigView;
  lists: List[];
  tasks: TaskView[];
  initialTab?: AITab;
  initialScheduleListId?: string;
  initialBreakdownTask?: { id: string; title: string } | null;
  activationKey?: number;
  onClose: () => void;
  onOpenSettings?: (tab: "ai" | "agents") => void;
  onApplied?: (message: string) => void;
  onStartFocus?: (taskId: string, minutes: number) => void | Promise<void>;
  onBusyChange?: (busy: boolean) => void;
  onPendingChange?: (hasPending: boolean) => void;
  allowExternalAgents?: boolean;
  client?: AIClient;
}

const TABS: Array<{ id: AITab; label: string }> = [
  { id: "capture", label: "整理录入" },
  { id: "schedule", label: "日程排期" },
  { id: "breakdown", label: "任务拆解" },
  { id: "review", label: "周期复盘" },
];

function DrawerHeaderActions({
  showHistoryBtn,
  activeBatchCount,
  historyOpen,
  hasConflict,
  busy,
  onToggleHistory,
  onOpenSettings,
  onClose,
}: {
  showHistoryBtn: boolean;
  activeBatchCount: number;
  historyOpen: boolean;
  hasConflict: boolean;
  busy: boolean;
  onToggleHistory: () => void;
  onOpenSettings?: () => void;
  onClose: () => void;
}) {
  return (
    <div className="flex shrink-0 items-center gap-0.5">
      {showHistoryBtn && (
        <button
          type="button"
          disabled={busy}
          aria-pressed={historyOpen}
          aria-label={historyOpen ? "收起变更记录" : "查看变更记录"}
          title="最近 AI 变更记录（支持撤销）"
          onClick={onToggleHistory}
          className={`relative flex h-9 min-w-9 items-center justify-center gap-1 rounded-lg px-2 text-xs font-medium transition-colors disabled:opacity-50 ${
            historyOpen || hasConflict
              ? "bg-[var(--accent-soft)] text-[var(--accent-text)]"
              : "tg-btn-ghost text-[var(--text-secondary)]"
          }`}
        >
          <ClockIcon className="h-4 w-4 shrink-0" />
          {activeBatchCount > 0 && <span className="tabular-nums text-[11px]">{activeBatchCount}</span>}
        </button>
      )}
      {onOpenSettings && (
        <button
          type="button"
          disabled={busy}
          onClick={onOpenSettings}
          aria-label="打开 AI 设置"
          title="AI 模型与外部 Agent 设置"
          className="tg-btn-ghost flex h-9 w-9 items-center justify-center rounded-lg text-[var(--text-secondary)] disabled:opacity-50"
        >
          <SettingsIcon className="h-4 w-4" />
        </button>
      )}
      <button
        type="button"
        disabled={busy}
        onClick={onClose}
        aria-label="关闭 AI 助手"
        className="tg-btn-ghost flex h-9 w-9 items-center justify-center rounded-lg disabled:opacity-50"
      >
        <CloseIcon className="h-4 w-4" />
      </button>
    </div>
  );
}

function DrawerHeader({
  titleId,
  config,
  busy,
  hasBatches,
  activeBatchCount,
  historyOpen,
  hasConflict,
  onToggleHistory,
  onOpenSettings,
  onClose,
}: {
  titleId: string;
  config: ConfigView;
  busy: boolean;
  hasBatches: boolean;
  activeBatchCount: number;
  historyOpen: boolean;
  hasConflict: boolean;
  onToggleHistory: () => void;
  onOpenSettings?: () => void;
  onClose: () => void;
}) {
  return (
    <div className="flex items-center justify-between gap-2">
      <div className="flex min-w-0 items-center gap-2">
        <span className="flex h-7 w-7 shrink-0 items-center justify-center rounded-lg bg-[var(--accent-soft)] text-[var(--accent-text)]">
          <SparklesIcon className="h-4 w-4" />
        </span>
        <div className="min-w-0">
          <h2 id={titleId} className="truncate text-sm font-semibold tracking-tight text-[var(--text-primary)]">
            AI 助手
          </h2>
          <p className="truncate text-[11px] text-[var(--text-tertiary)]">
            {config.enabled ? (
              <>
                <span translate="no">{presetDisplayLabel(config.preset)}</span> ·{" "}
                <span translate="no">{config.model || "未命名"}</span>
              </>
            ) : (
              "未开启 · 仅按需触发"
            )}
          </p>
        </div>
      </div>
      <DrawerHeaderActions
        showHistoryBtn={config.enabled && (hasBatches || hasConflict || historyOpen)}
        activeBatchCount={activeBatchCount}
        historyOpen={historyOpen}
        hasConflict={hasConflict}
        busy={busy}
        onToggleHistory={onToggleHistory}
        onOpenSettings={onOpenSettings}
        onClose={onClose}
      />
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
      className="relative mt-3 flex flex-nowrap gap-0.5 rounded-xl bg-[var(--bg-surface-muted)] p-1"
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
            className={`relative z-10 flex min-h-9 flex-1 shrink-0 items-center justify-center gap-1 rounded-lg px-2 py-1 text-xs font-medium whitespace-nowrap transition-colors duration-[var(--duration-fast)] ${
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

function DrawerStatusBanners({
  err,
  showSettingsLink,
  notice,
  busy,
  onOpenSettings,
}: {
  err: string | null;
  showSettingsLink: boolean;
  notice: string | null;
  busy: boolean;
  onOpenSettings?: () => void;
}) {
  if (err) {
    return (
      <div
        role="alert"
        aria-live="assertive"
        className="tg-panel-enter mt-2.5 flex flex-wrap items-center justify-between gap-2 rounded-xl border border-[var(--status-danger-border)] bg-[var(--status-danger-soft)] p-2.5 text-xs text-[var(--status-danger-text)] break-words"
      >
        <span className="min-w-0 flex-1">{err}</span>
        {showSettingsLink && onOpenSettings && (
          <button
            type="button"
            disabled={busy}
            onClick={onOpenSettings}
            className="tg-btn-secondary min-h-9 shrink-0 rounded-lg px-2.5 text-xs font-medium disabled:opacity-50"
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
      className="tg-panel-enter mt-2.5 rounded-xl border border-emerald-500/30 bg-[var(--status-success-soft)] px-3 py-2 text-xs text-[var(--status-success-text)] break-words"
    >
      {notice}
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
        selectRef={primaryFocusRef as RefObject<HTMLInputElement | null>}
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
      suggestedSelected={ctrl.reviewProposalSelected}
      generating={r.generating} busy={ctrl.busy} applying={ctrl.mutations.mutating}
      selectRef={primaryFocusRef as RefObject<HTMLButtonElement | null>}
      onDaysChange={d.setReviewDays} onGenerate={ctrl.generateReview} onCancel={r.cancel}
      onSuggestedSelectedChange={ctrl.setReviewProposalSelected}
      onApplySuggested={(p, plan) => void ctrl.mutations.applyProposal(p, plan)}
      onDiscardSuggested={ctrl.discardReviewProposal}
    />
  );
}

function DrawerProposalSection({
  props,
  ctrl,
}: {
  props: AICopilotModalProps;
  ctrl: ReturnType<typeof useAICopilotController>;
}) {
  const prop = ctrl.proposal;
  if (!props.config.enabled || !prop || ctrl.runner.streaming) return null;
  if (prop.kind !== ctrl.tab || ctrl.tab === "review") return null;

  const isBreakdown = prop.kind === "breakdown";
  const boundTaskId = isBreakdown
    ? (prop.plan.ops.find((op) => op.taskId)?.taskId ?? ctrl.drafts.breakdownTaskId)
    : undefined;

  const handleApplyAndFocus = async (taskId: string, minutes: number, filteredPlan?: ActionBatchInput) => {
    if (!props.onStartFocus) return;
    if (await ctrl.mutations.applyProposal(prop, filteredPlan)) {
      await props.onStartFocus(taskId, minutes);
    }
  };

  return (
    <div className="mt-3.5">
      <AIProposalPreview
        proposal={prop}
        applying={ctrl.mutations.mutating}
        breakdownTaskId={boundTaskId}
        selectedIndices={ctrl.proposalSelected}
        onSelectedChange={ctrl.setProposalSelected}
        onApply={(filteredPlan) => void ctrl.mutations.applyProposal(prop, filteredPlan)}
        onDiscard={() => ctrl.setProposal(null)}
        onStartFocus={props.onStartFocus}
        onApplyAndStartFocus={isBreakdown && props.onStartFocus ? handleApplyAndFocus : undefined}
      />
    </div>
  );
}

function DrawerBody({
  props,
  ctrl,
  tabBaseId,
  historyOpen,
  primaryFocusRef,
}: {
  props: AICopilotModalProps;
  ctrl: ReturnType<typeof useAICopilotController>;
  tabBaseId: string;
  historyOpen: boolean;
  primaryFocusRef: RefObject<HTMLElement | null>;
}) {
  const tabAnimated = useAnimateOnKeyChange(ctrl.tab);
  const showHistory = props.config.enabled && (historyOpen || Boolean(ctrl.history.undoConflict));
  return (
    <div className="min-h-0 flex-1 overflow-y-auto overscroll-contain px-4 py-3.5">
      {showHistory && (
        <div className="mb-3.5">
          <RecentBatchesStrip
            batches={ctrl.history.batches}
            tasks={props.tasks}
            lists={props.lists}
            busy={ctrl.busy}
            undoConflict={ctrl.history.undoConflict}
            onUndo={(id, force) => void ctrl.mutations.undoBatch(id, force)}
            onDismissConflict={() => ctrl.history.setUndoConflict(null)}
          />
        </div>
      )}
      {!props.config.enabled ? (
        <DisabledOnboarding
          ctaRef={primaryFocusRef as RefObject<HTMLButtonElement | null>}
          onOpenSettings={() => props.onOpenSettings?.("ai")}
          onOpenAgents={
            props.allowExternalAgents !== false && props.onOpenSettings
              ? () => props.onOpenSettings?.("agents")
              : undefined
          }
        />
      ) : (
        <div
          key={ctrl.tab}
          role="tabpanel"
          id={`${tabBaseId}-panel-${ctrl.tab}`}
          aria-labelledby={`${tabBaseId}-tab-${ctrl.tab}`}
          className={tabAnimated ? "tg-view-enter" : undefined}
        >
          <ActiveWorkflowTab props={props} ctrl={ctrl} primaryFocusRef={primaryFocusRef} />
        </div>
      )}
      {ctrl.runner.streaming && <AIStreamStatusPanel stream={ctrl.runner.stream} />}
      <DrawerProposalSection props={props} ctrl={ctrl} />
    </div>
  );
}

function DrawerShell({
  layout,
  titleId,
  dialogRef,
  busy,
  onClose,
  children,
}: {
  layout: "docked" | "overlay";
  titleId: string;
  dialogRef: RefObject<HTMLDivElement | null>;
  busy: boolean;
  onClose: () => void;
  children: React.ReactNode;
}) {
  if (layout === "docked") {
    return (
      <aside
        aria-labelledby={titleId}
        className="flex h-full w-[340px] shrink-0 flex-col border-l border-[var(--border-subtle)] bg-[var(--bg-floating)] xl:w-[380px]"
      >
        {children}
      </aside>
    );
  }
  return (
    <div
      className="tg-scrim-enter fixed inset-0 z-[var(--z-modal)] flex justify-end bg-[var(--bg-scrim)] backdrop-blur-[1px]"
      onClick={(e) => { if (e.target === e.currentTarget && !busy) onClose(); }}
    >
      <div
        ref={dialogRef}
        role="dialog"
        aria-modal="true"
        aria-labelledby={titleId}
        tabIndex={-1}
        className="tg-dialog-enter safe-top flex h-full w-full max-w-md flex-col border-l border-[var(--border-default)] bg-[var(--bg-floating)] shadow-[var(--shadow-floating)]"
      >
        {children}
      </div>
    </div>
  );
}

export function AICopilotModal(props: AICopilotModalProps) {
  const layout = props.layout ?? "overlay";
  const ctrl = useAICopilotController({
    open: props.open,
    lists: props.lists,
    tasks: props.tasks,
    initialTab: props.initialTab,
    initialScheduleListId: props.initialScheduleListId,
    initialBreakdownTask: props.initialBreakdownTask,
    activationKey: props.activationKey,
    onApplied: props.onApplied,
    client: props.client,
  });
  const [historyOpen, setHistoryOpen] = useState(false);
  const titleId = useId();
  const tabBaseId = useId();
  const primaryFocusRef = useRef<HTMLElement | null>(null);
  const dialogRef = useDialogA11y(props.open && layout === "overlay", props.onClose, primaryFocusRef, ctrl.busy);

  useEffect(() => { if (!props.open) setHistoryOpen(false); }, [props.open]);
  useEffect(() => { props.onBusyChange?.(props.open && ctrl.busy); }, [props.open, ctrl.busy, props.onBusyChange]);
  useEffect(() => {
    props.onPendingChange?.(props.config.enabled && ctrl.hasPendingProposal);
  }, [props.config.enabled, ctrl.hasPendingProposal, props.onPendingChange]);
  useEffect(() => {
    if (props.open && layout === "docked") primaryFocusRef.current?.focus();
  }, [props.open, layout, props.activationKey, props.initialTab, props.config.enabled]);

  if (!props.open) return null;

  const pendingTab = props.config.enabled ? ctrl.pendingProposalTab : null;
  const activeBatchCount = ctrl.history.batches.filter((b) => !b.undoneAtMs).length;
  const openAISettings = props.onOpenSettings ? () => props.onOpenSettings?.("ai") : undefined;

  return (
    <DrawerShell layout={layout} titleId={titleId} dialogRef={dialogRef} busy={ctrl.busy} onClose={props.onClose}>
      <div className="shrink-0 border-b border-[var(--border-subtle)] px-4 pt-3.5 pb-3">
        <DrawerHeader
          titleId={titleId}
          config={props.config}
          busy={ctrl.busy}
          hasBatches={ctrl.history.batches.length > 0}
          activeBatchCount={activeBatchCount}
          historyOpen={historyOpen}
          hasConflict={Boolean(ctrl.history.undoConflict)}
          onToggleHistory={() => setHistoryOpen((prev) => !prev)}
          onOpenSettings={openAISettings}
          onClose={props.onClose}
        />
        {props.config.enabled && (
          <TabBar
            baseId={tabBaseId}
            active={ctrl.tab}
            pendingProposalTab={pendingTab}
            disabled={ctrl.busy}
            onChange={(next) => { ctrl.setTab(next); ctrl.clearErr(); }}
          />
        )}
        <DrawerStatusBanners
          err={ctrl.err}
          showSettingsLink={ctrl.errNeedsSettings}
          notice={ctrl.notice}
          busy={ctrl.busy}
          onOpenSettings={openAISettings}
        />
      </div>
      <DrawerBody props={props} ctrl={ctrl} tabBaseId={tabBaseId} historyOpen={historyOpen} primaryFocusRef={primaryFocusRef} />
    </DrawerShell>
  );
}
