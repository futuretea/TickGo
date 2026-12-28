import { useId, type FormEvent, type KeyboardEvent, type RefObject } from "react";
import type { AIProposal, AIReviewReport, List, TaskView } from "../../generated/mygo";
import { isIMEComposing } from "../../lib/format";
import { summarizeScheduleScope, truncateLabel } from "./aiDisplay";
import {
  AIProposalPreview,
  AppliedFocusReadyCard,
  ReasoningDisclosure,
} from "./AIProposalPreview";
import type { AppliedFocusReady } from "./useAICopilotController";

export type ActionTabKind = "capture" | "schedule" | "breakdown" | "review";

const INPUT_CLS = "tg-input min-h-10 w-full rounded-xl px-3 py-2 text-sm";

function ActionButtons({
  submitLabel,
  shortcutHint,
  generating,
  busy,
  disabled,
  onCancel,
}: {
  submitLabel: string;
  shortcutHint?: string;
  generating: boolean;
  busy: boolean;
  disabled: boolean;
  onCancel: () => void;
}) {
  return (
    <div className="flex flex-wrap items-center justify-end gap-2">
      {generating && (
        <button
          type="button"
          onClick={onCancel}
          className="tg-btn-secondary min-h-10 rounded-xl px-3.5 text-xs font-medium"
        >
          取消生成
        </button>
      )}
      <button
        type="submit"
        disabled={disabled || busy}
        className="tg-btn-primary inline-flex min-h-10 items-center gap-1.5 rounded-xl px-4 text-xs font-semibold disabled:opacity-50"
      >
        <span>{generating ? "生成中…" : submitLabel}</span>
        {shortcutHint && !generating && (
          <kbd className="hidden rounded bg-black/20 px-1 py-0.5 font-mono text-[10px] font-medium text-white sm:inline">
            {shortcutHint}
          </kbd>
        )}
      </button>
    </div>
  );
}

export function DisabledOnboarding({
  ctaRef,
  onOpenSettings,
}: {
  ctaRef?: RefObject<HTMLButtonElement | null>;
  onOpenSettings: () => void;
}) {
  return (
    <div className="space-y-3 rounded-2xl border border-[var(--border-default)] bg-[var(--bg-surface)] p-5 text-center">
      <h3 className="text-sm font-semibold text-[var(--text-primary)]">AI 助手默认关闭</h3>
      <p className="mx-auto max-w-md text-xs leading-relaxed text-[var(--text-secondary)]">
        未开启前不会调用任何本地或云端模型，也不会自动修改你的任务。配置本地 <span translate="no">Ollama</span> 或自有{" "}
        <span translate="no">API Key</span> 后，即可按需生成带预览确认的变更计划。
      </p>
      <div className="pt-1">
        <button
          ref={ctaRef}
          type="button"
          onClick={onOpenSettings}
          className="tg-btn-primary min-h-10 rounded-xl px-4 text-xs font-semibold"
        >
          前往模型设置
        </button>
      </div>
    </div>
  );
}

export interface CaptureTabProps {
  rawText: string;
  listId: string;
  lists: List[];
  generating: boolean;
  busy: boolean;
  inputRef?: RefObject<HTMLTextAreaElement | null>;
  onRawTextChange: (v: string) => void;
  onListIdChange: (v: string) => void;
  onGenerate: () => void;
  onCancel: () => void;
}

export function CaptureTab(props: CaptureTabProps) {
  const textId = useId();
  const listSelectId = useId();
  const canSubmit = Boolean(props.rawText.trim()) && !props.busy;

  const handleSubmit = (e: FormEvent) => {
    e.preventDefault();
    if (canSubmit) props.onGenerate();
  };

  const handleKeyDown = (e: KeyboardEvent<HTMLTextAreaElement>) => {
    if ((e.metaKey || e.ctrlKey) && e.key === "Enter" && !isIMEComposing(e)) {
      e.preventDefault();
      if (canSubmit) props.onGenerate();
    }
  };

  return (
    <form onSubmit={handleSubmit} className="space-y-3">
      <div className="space-y-1.5">
        <label htmlFor={textId} className="block text-xs font-medium text-[var(--text-secondary)]">
          混沌捕获输入
        </label>
        <textarea
          ref={props.inputRef}
          id={textId}
          name="captureRawText"
          autoComplete="off"
          rows={3}
          value={props.rawText}
          onChange={(e) => props.onRawTextChange(e.target.value)}
          onKeyDown={handleKeyDown}
          placeholder="粘贴会议纪要、随手想法或待办清单，例如：周五前补完接口文档，明天上午找后端确认迁移窗口，顺便预约牙医…"
          className="tg-input min-h-[84px] w-full resize-y rounded-xl p-3 text-sm leading-relaxed sm:min-h-[104px]"
        />
      </div>
      <div className="flex flex-wrap items-end justify-between gap-3">
        <div className="min-w-[160px] flex-1 space-y-1">
          <label htmlFor={listSelectId} className="block text-xs font-medium text-[var(--text-secondary)]">
            默认归属清单（可选）
          </label>
          <select
            id={listSelectId}
            name="captureListId"
            value={props.listId}
            onChange={(e) => props.onListIdChange(e.target.value)}
            className={INPUT_CLS}
          >
            <option value="">由 AI 自动判断或入收集箱</option>
            {props.lists.map((l) => (
              <option key={l.id} value={l.id}>
                {l.name}
              </option>
            ))}
          </select>
        </div>
        <ActionButtons
          submitLabel="生成变更计划"
          shortcutHint="⌘↵"
          generating={props.generating}
          busy={props.busy}
          disabled={!props.rawText.trim()}
          onCancel={props.onCancel}
        />
      </div>
    </form>
  );
}

export interface ScheduleTabProps {
  horizonDays: number;
  listId: string;
  goal: string;
  lists: List[];
  tasks: TaskView[];
  generating: boolean;
  busy: boolean;
  inputRef?: RefObject<HTMLInputElement | null>;
  onHorizonChange: (days: number) => void;
  onListIdChange: (v: string) => void;
  onGoalChange: (v: string) => void;
  onGenerate: () => void;
  onCancel: () => void;
}

function ScheduleScopeFooter({
  summary,
  generating,
  busy,
  onCancel,
}: {
  summary: ReturnType<typeof summarizeScheduleScope>;
  generating: boolean;
  busy: boolean;
  onCancel: () => void;
}) {
  return (
    <div className="flex flex-wrap items-center justify-between gap-2">
      <p className="text-xs text-[var(--text-secondary)] tabular-nums">
        {summary.total === 0
          ? "当前范围内暂无待排期的未完成任务。"
          : `当前范围共 ${summary.total} 项待办（${summary.overdue} 项已过期 · ${summary.unscheduled} 项未排期）`}
      </p>
      <ActionButtons
        submitLabel="生成排期建议"
        generating={generating}
        busy={busy}
        disabled={summary.total === 0}
        onCancel={onCancel}
      />
    </div>
  );
}

export function ScheduleTab(props: ScheduleTabProps) {
  const horizonId = useId();
  const listSelectId = useId();
  const goalId = useId();
  const summary = summarizeScheduleScope(props.tasks, props.listId);
  const canSubmit = summary.total > 0 && !props.busy;

  const handleSubmit = (e: FormEvent) => {
    e.preventDefault();
    if (canSubmit) props.onGenerate();
  };

  return (
    <form onSubmit={handleSubmit} className="space-y-3">
      <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
        <div className="space-y-1">
          <label htmlFor={horizonId} className="block text-xs font-medium text-[var(--text-secondary)]">
            排期视野
          </label>
          <select id={horizonId} name="scheduleHorizon" value={props.horizonDays} onChange={(e) => props.onHorizonChange(Number(e.target.value))} className={INPUT_CLS}>
            <option value={3}>未来 3 天</option>
            <option value={7}>未来 7 天</option>
            <option value={14}>未来 14 天</option>
          </select>
        </div>
        <div className="space-y-1">
          <label htmlFor={listSelectId} className="block text-xs font-medium text-[var(--text-secondary)]">
            限定清单（可选）
          </label>
          <select id={listSelectId} name="scheduleListId" value={props.listId} onChange={(e) => props.onListIdChange(e.target.value)} className={INPUT_CLS}>
            <option value="">全部未完成任务</option>
            {props.lists.map((l) => <option key={l.id} value={l.id}>{l.name}</option>)}
          </select>
        </div>
      </div>
      <div className="space-y-1">
        <label htmlFor={goalId} className="block text-xs font-medium text-[var(--text-secondary)]">
          排期目标或偏好（可选）
        </label>
        <input
          ref={props.inputRef}
          id={goalId}
          name="scheduleGoal"
          type="text"
          autoComplete="off"
          value={props.goal}
          onChange={(e) => props.onGoalChange(e.target.value)}
          onKeyDown={(e) => { if (e.key === "Enter" && isIMEComposing(e)) e.preventDefault(); }}
          placeholder="例如：优先清理逾期任务，每天不超过 3 项高优工作…"
          className={INPUT_CLS}
        />
      </div>
      <ScheduleScopeFooter summary={summary} generating={props.generating} busy={props.busy} onCancel={props.onCancel} />
    </form>
  );
}

export interface BreakdownTabProps {
  taskId: string;
  extraContext: string;
  tasks: TaskView[];
  fallbackTask?: { id: string; title: string } | null;
  appliedFocusReady?: AppliedFocusReady | null;
  generating: boolean;
  busy: boolean;
  selectRef?: RefObject<HTMLSelectElement | null>;
  onTaskIdChange: (id: string) => void;
  onExtraContextChange: (v: string) => void;
  onGenerate: () => void;
  onCancel: () => void;
  onGoCapture?: () => void;
  onStartFocus?: (taskId: string, minutes: number) => void | Promise<void>;
  onDismissFocusReady?: () => void;
}

function resolveBreakdownChoices(
  tasks: TaskView[],
  fallbackTask?: { id: string; title: string } | null
): Array<{ id: string; title: string }> {
  const openTasks = tasks.filter((t) => t.status === "todo");
  const out = openTasks.map((t) => ({ id: t.id, title: t.title }));
  if (!fallbackTask) return out;
  const matched = tasks.find((t) => t.id === fallbackTask.id);
  const eligible = !matched || matched.status === "todo";
  if (eligible && !out.some((item) => item.id === fallbackTask.id)) {
    return [fallbackTask, ...out];
  }
  return out;
}

function EmptyBreakdownCard({ onGoCapture }: { onGoCapture?: () => void }) {
  return (
    <div className="space-y-2.5 rounded-2xl border border-[var(--border-default)] bg-[var(--bg-surface)] p-4 text-center text-xs">
      <p className="font-medium text-[var(--text-primary)]">暂无可拆解的未完成任务</p>
      <p className="text-[var(--text-secondary)]">
        先通过「混沌捕获」或任务列表创建待办，即可在这里生成可执行子步骤与番茄专注建议。
      </p>
      {onGoCapture && (
        <button type="button" onClick={onGoCapture} className="tg-btn-secondary min-h-10 rounded-xl px-3.5 text-xs font-medium">
          前往混沌捕获
        </button>
      )}
    </div>
  );
}

export function BreakdownTab(props: BreakdownTabProps) {
  const taskSelectId = useId();
  const contextId = useId();
  const choices = resolveBreakdownChoices(props.tasks, props.fallbackTask);
  const canSubmit = Boolean(props.taskId) && !props.busy;

  const handleSubmit = (e: FormEvent) => {
    e.preventDefault();
    if (canSubmit) props.onGenerate();
  };

  return (
    <div className="space-y-3">
      {choices.length === 0 ? (
        <EmptyBreakdownCard onGoCapture={props.onGoCapture} />
      ) : (
        <form onSubmit={handleSubmit} className="space-y-3">
          <div className="space-y-1">
            <label htmlFor={taskSelectId} className="block text-xs font-medium text-[var(--text-secondary)]">
              选择要拆解的任务
            </label>
            <select ref={props.selectRef} id={taskSelectId} name="breakdownTaskId" value={props.taskId} onChange={(e) => props.onTaskIdChange(e.target.value)} className={INPUT_CLS}>
              <option value="">请选择一个未完成任务</option>
              {choices.map((t) => <option key={t.id} value={t.id}>{truncateLabel(t.title)}</option>)}
            </select>
          </div>
          <div className="space-y-1">
            <label htmlFor={contextId} className="block text-xs font-medium text-[var(--text-secondary)]">
              补充拆解背景（可选）
            </label>
            <input
              id={contextId}
              name="breakdownContext"
              type="text"
              autoComplete="off"
              value={props.extraContext}
              onChange={(e) => props.onExtraContextChange(e.target.value)}
              onKeyDown={(e) => { if (e.key === "Enter" && isIMEComposing(e)) e.preventDefault(); }}
              placeholder="例如：拆成可在单次 25 分钟番茄内完成的具体步骤…"
              className={INPUT_CLS}
            />
          </div>
          <ActionButtons submitLabel="生成拆解计划" generating={props.generating} busy={props.busy} disabled={!props.taskId} onCancel={props.onCancel} />
        </form>
      )}
      {props.appliedFocusReady && props.onDismissFocusReady && (
        <AppliedFocusReadyCard ready={props.appliedFocusReady} busy={props.busy} onStartFocus={props.onStartFocus} onDismiss={props.onDismissFocusReady} />
      )}
    </div>
  );
}

function ReviewBulletSection({ title, items }: { title: string; items: string[] }) {
  if (items.length === 0) return null;
  return (
    <div className="space-y-1">
      <h4 className="text-xs font-semibold text-[var(--text-secondary)]">{title}</h4>
      <ul className="space-y-1 pl-4 text-xs leading-relaxed text-[var(--text-primary)] list-disc">
        {items.map((item, idx) => (
          <li key={`${title}-${idx}`} className="break-words">
            {item}
          </li>
        ))}
      </ul>
    </div>
  );
}

export interface ReviewTabProps {
  days: number;
  report: AIReviewReport | null;
  generating: boolean;
  busy: boolean;
  applying: boolean;
  selectRef?: RefObject<HTMLSelectElement | null>;
  onDaysChange: (days: number) => void;
  onGenerate: () => void;
  onCancel: () => void;
  onApplySuggested: (proposal: AIProposal) => void;
  onDiscardSuggested: () => void;
}

function ReviewReportCard({
  report,
  applying,
  onApplySuggested,
  onDiscardSuggested,
}: {
  report: AIReviewReport;
  applying: boolean;
  onApplySuggested: (proposal: AIProposal) => void;
  onDiscardSuggested: () => void;
}) {
  const hasBody =
    report.highlights.length > 0 || report.procrastinationNotes.length > 0 || report.nextActions.length > 0;
  return (
    <div className="space-y-3 rounded-2xl border border-[var(--border-default)] bg-[var(--bg-surface)] p-4">
      <div className="flex flex-wrap items-baseline justify-between gap-2">
        <h3 className="text-sm font-semibold text-[var(--text-primary)] break-words">
          {report.headline || "周期专注复盘"}
        </h3>
        <span className="text-[11px] text-[var(--text-tertiary)] tabular-nums">
          {report.periodStartDate} 至 {report.periodEndDate}
        </span>
      </div>
      {report.reasoning && <ReasoningDisclosure reasoning={report.reasoning} />}
      {hasBody ? (
        <>
          <ReviewBulletSection title="关键进展" items={report.highlights} />
          <ReviewBulletSection title="拖延与积压观察" items={report.procrastinationNotes} />
          <ReviewBulletSection title="下一步建议" items={report.nextActions} />
        </>
      ) : (
        <p className="text-xs text-[var(--text-secondary)]">
          该周期内暂无更多详细复盘要点，完成任务或开启番茄专注后再来查看变化。
        </p>
      )}
      {report.suggestedProposalNote && (
        <p className="rounded-lg bg-[var(--status-warning-soft)] px-2.5 py-2 text-xs text-[var(--status-warning-text)] break-words">
          {report.suggestedProposalNote}
        </p>
      )}
      {report.suggestedProposal && (
        <AIProposalPreview
          proposal={report.suggestedProposal}
          applying={applying}
          onApply={() => onApplySuggested(report.suggestedProposal!)}
          onDiscard={onDiscardSuggested}
        />
      )}
    </div>
  );
}

export function ReviewTab(props: ReviewTabProps) {
  const daysId = useId();
  const handleSubmit = (e: FormEvent) => {
    e.preventDefault();
    if (!props.busy) props.onGenerate();
  };

  return (
    <div className="space-y-3.5">
      <form onSubmit={handleSubmit} className="flex flex-wrap items-end justify-between gap-3">
        <div className="min-w-[160px] flex-1 space-y-1">
          <label htmlFor={daysId} className="block text-xs font-medium text-[var(--text-secondary)]">
            复盘周期
          </label>
          <select ref={props.selectRef} id={daysId} name="reviewDays" value={props.days} onChange={(e) => props.onDaysChange(Number(e.target.value))} className={INPUT_CLS}>
            <option value={7}>最近 7 天</option>
            <option value={14}>最近 14 天</option>
            <option value={30}>最近 30 天</option>
          </select>
        </div>
        <ActionButtons submitLabel="生成复盘报告" generating={props.generating} busy={props.busy} disabled={false} onCancel={props.onCancel} />
      </form>
      {props.report && !props.generating && (
        <ReviewReportCard
          report={props.report}
          applying={props.applying || props.busy}
          onApplySuggested={props.onApplySuggested}
          onDiscardSuggested={props.onDiscardSuggested}
        />
      )}
    </div>
  );
}
