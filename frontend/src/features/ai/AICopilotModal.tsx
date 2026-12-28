import { useEffect, useId } from "react";
import type { ConfigView, List, TaskView } from "../../generated/mygo";
import { CloseIcon, SparklesIcon } from "../../components/Icons";
import { useDialogA11y } from "../../hooks/useDialogA11y";
import {
  BreakdownTab,
  CaptureTab,
  DisabledOnboarding,
  ReviewTab,
  ScheduleTab,
} from "./AIActionTabs";
import { AIProposalPreview, AIStreamStatusPanel, RecentBatchesStrip } from "./AIProposalPreview";
import { AISettingsTab } from "./AISettingsTab";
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
}

const TABS: Array<{ id: AITab; label: string }> = [
  { id: "capture", label: "混沌捕获" },
  { id: "schedule", label: "智能排期" },
  { id: "breakdown", label: "拆解任务" },
  { id: "review", label: "专注复盘" },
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
  const subtitle = config.enabled
    ? `当前模型：${config.preset} / ${config.model || "未命名"}`
    : "未启用 · 仅本地按需触发";
  return (
    <div className="mb-3 flex items-center justify-between gap-2">
      <div className="flex min-w-0 items-center gap-2.5">
        <span className="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg bg-[var(--accent-soft)] text-[var(--accent-text)]">
          <SparklesIcon className="h-4.5 w-4.5" />
        </span>
        <div className="min-w-0">
          <h2 id={titleId} className="truncate text-[15px] font-semibold tracking-tight text-[var(--text-primary)]">
            AI 副驾驶
          </h2>
          <p className="truncate text-[11px] text-[var(--text-tertiary)]">{subtitle}</p>
        </div>
      </div>
      <button
        type="button"
        disabled={busy}
        onClick={onClose}
        aria-label="关闭 AI 副驾驶"
        className="tg-btn-ghost flex h-10 w-10 shrink-0 items-center justify-center rounded-lg disabled:opacity-50"
      >
        <CloseIcon className="h-4 w-4" />
      </button>
    </div>
  );
}

function TabBar({
  active,
  disabled,
  onChange,
}: {
  active: AITab;
  disabled: boolean;
  onChange: (tab: AITab) => void;
}) {
  return (
    <div
      role="tablist"
      aria-label="AI 功能切换"
      className="mb-4 flex flex-wrap gap-1 rounded-xl bg-[var(--bg-surface-muted)] p-1"
    >
      {TABS.map((item) => {
        const selected = active === item.id;
        return (
          <button
            key={item.id}
            type="button"
            role="tab"
            aria-selected={selected}
            disabled={disabled && !selected}
            onClick={() => onChange(item.id)}
            className={`min-h-10 flex-1 rounded-lg px-2.5 py-1.5 text-xs font-medium whitespace-nowrap transition-colors ${
              selected
                ? "bg-[var(--bg-surface)] text-[var(--text-primary)] shadow-[var(--shadow-control)]"
                : "text-[var(--text-secondary)] hover:text-[var(--text-primary)] disabled:opacity-50"
            }`}
          >
            {item.label}
          </button>
        );
      })}
    </div>
  );
}

function ModalStatusBanners({ err, notice }: { err: string | null; notice: string | null }) {
  if (err) {
    return (
      <div
        role="alert"
        aria-live="assertive"
        className="mb-3 rounded-xl border border-[var(--status-danger-border)] bg-[var(--status-danger-soft)] p-3 text-xs text-[var(--status-danger-text)] break-words"
      >
        {err}
      </div>
    );
  }
  if (!notice) return null;
  return (
    <div
      role="status"
      aria-live="polite"
      className="mb-3 rounded-xl border border-emerald-500/30 bg-[var(--status-success-soft)] px-3 py-2 text-xs text-[var(--status-success-text)] break-words"
    >
      {notice}
    </div>
  );
}

function ActiveWorkflowTab({
  props,
  ctrl,
}: {
  props: AICopilotModalProps;
  ctrl: ReturnType<typeof useAICopilotController>;
}) {
  const { drafts: d, runner: r } = ctrl;
  if (ctrl.tab === "capture") {
    return (
      <CaptureTab
        rawText={d.captureText}
        listId={d.captureListId}
        lists={props.lists}
        generating={r.generating}
        onRawTextChange={d.setCaptureText}
        onListIdChange={d.setCaptureListId}
        onGenerate={ctrl.generateCapture}
        onCancel={r.cancel}
      />
    );
  }
  if (ctrl.tab === "schedule") {
    return (
      <ScheduleTab
        horizonDays={d.scheduleHorizon}
        listId={d.scheduleListId}
        goal={d.scheduleGoal}
        lists={props.lists}
        generating={r.generating}
        onHorizonChange={d.setScheduleHorizon}
        onListIdChange={d.setScheduleListId}
        onGoalChange={d.setScheduleGoal}
        onGenerate={ctrl.generateSchedule}
        onCancel={r.cancel}
      />
    );
  }
  if (ctrl.tab === "breakdown") {
    return (
      <BreakdownTab
        taskId={d.breakdownTaskId}
        extraContext={d.breakdownContext}
        tasks={props.tasks}
        fallbackTask={props.initialBreakdownTask}
        generating={r.generating}
        onTaskIdChange={d.setBreakdownTaskId}
        onExtraContextChange={d.setBreakdownContext}
        onGenerate={ctrl.generateBreakdown}
        onCancel={r.cancel}
      />
    );
  }
  return (
    <ReviewTab
      days={d.reviewDays}
      report={ctrl.reviewReport}
      generating={r.generating}
      applying={ctrl.mutations.mutating}
      onDaysChange={d.setReviewDays}
      onGenerate={ctrl.generateReview}
      onCancel={r.cancel}
      onApplySuggested={(p) => void ctrl.mutations.applyProposal(p)}
      onDiscardSuggested={() =>
        ctrl.setReviewReport((prev) => (prev ? { ...prev, suggestedProposal: undefined } : prev))
      }
    />
  );
}

function ActivePanel({
  props,
  ctrl,
}: {
  props: AICopilotModalProps;
  ctrl: ReturnType<typeof useAICopilotController>;
}) {
  if (ctrl.tab === "settings") {
    return (
      <AISettingsTab
        config={props.config}
        busy={ctrl.busy}
        testing={ctrl.runner.testing}
        fetchingModels={ctrl.runner.fetchingModels}
        onSave={ctrl.mutations.saveConfig}
        onTest={ctrl.testConnection}
        onListModels={ctrl.listModels}
        onCancelTest={ctrl.runner.cancel}
      />
    );
  }
  if (!props.config.enabled) {
    return <DisabledOnboarding onOpenSettings={() => ctrl.setTab("settings")} />;
  }
  return <ActiveWorkflowTab props={props} ctrl={ctrl} />;
}

export function AICopilotModal(props: AICopilotModalProps) {
  const ctrl = useAICopilotController({
    open: props.open,
    initialTab: props.initialTab,
    initialBreakdownTask: props.initialBreakdownTask,
    onConfigChange: props.onConfigChange,
    onApplied: props.onApplied,
    client: props.client,
  });
  const titleId = useId();
  const dialogRef = useDialogA11y(props.open, props.onClose, undefined, ctrl.busy);

  useEffect(() => {
    props.onBusyChange?.(props.open && ctrl.busy);
  }, [props.open, ctrl.busy, props.onBusyChange]);

  if (!props.open) return null;

  const showTopProposal = ctrl.proposal && ctrl.tab !== "settings" && ctrl.tab !== "review";

  return (
    <div
      className="fixed inset-0 z-[var(--z-modal)] flex items-center justify-center bg-[var(--bg-scrim)] p-3 backdrop-blur-[2px] sm:p-4"
      onClick={(e) => {
        if (e.target === e.currentTarget && !ctrl.busy) props.onClose();
      }}
    >
      <div
        ref={dialogRef}
        role="dialog"
        aria-modal="true"
        aria-labelledby={titleId}
        tabIndex={-1}
        className="tg-panel-enter max-h-[90dvh] w-full max-w-2xl overflow-y-auto overscroll-contain rounded-2xl border border-[var(--border-default)] bg-[var(--bg-floating)] p-4 shadow-[var(--shadow-floating)] sm:p-5"
      >
        <ModalHeader titleId={titleId} config={props.config} busy={ctrl.busy} onClose={props.onClose} />
        <TabBar
          active={ctrl.tab}
          disabled={ctrl.busy}
          onChange={(next) => {
            ctrl.setTab(next);
            ctrl.setErr(null);
          }}
        />
        <ModalStatusBanners err={ctrl.err} notice={ctrl.notice} />
        <ActivePanel props={props} ctrl={ctrl} />

        {ctrl.runner.streaming && ctrl.tab !== "settings" && (
          <AIStreamStatusPanel stream={ctrl.runner.stream} />
        )}

        {showTopProposal && ctrl.proposal && !ctrl.runner.generating && (
          <div className="mt-4">
            <AIProposalPreview
              proposal={ctrl.proposal}
              applying={ctrl.mutations.mutating}
              breakdownTaskId={
                ctrl.proposal.kind === "breakdown"
                  ? (ctrl.proposal.plan.ops.find((op) => op.taskId)?.taskId ?? ctrl.drafts.breakdownTaskId)
                  : undefined
              }
              onApply={() => void ctrl.mutations.applyProposal(ctrl.proposal!)}
              onDiscard={() => ctrl.setProposal(null)}
              onStartFocus={props.onStartFocus}
            />
          </div>
        )}

        <RecentBatchesStrip
          batches={ctrl.history.batches}
          busy={ctrl.busy}
          undoConflict={ctrl.history.undoConflict}
          onUndo={(id, force) => void ctrl.mutations.undoBatch(id, force)}
          onDismissConflict={() => ctrl.history.setUndoConflict(null)}
        />
      </div>
    </div>
  );
}
