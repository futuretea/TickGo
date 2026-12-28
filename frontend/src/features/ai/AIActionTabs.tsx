import { useId } from "react";
import type { AIProposal, AIReviewReport, List, TaskView } from "../../generated/mygo";
import { AIProposalPreview, ReasoningDisclosure } from "./AIProposalPreview";

export type ActionTabKind = "capture" | "schedule" | "breakdown" | "review";

const INPUT_CLS = "tg-input min-h-10 w-full rounded-xl px-3 py-2 text-sm";

function ActionButtons({
  submitLabel,
  generating,
  disabled,
  onSubmit,
  onCancel,
}: {
  submitLabel: string;
  generating: boolean;
  disabled: boolean;
  onSubmit: () => void;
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
        type="button"
        disabled={disabled || generating}
        onClick={onSubmit}
        className="tg-btn-primary min-h-10 rounded-xl px-4 text-xs font-semibold disabled:opacity-50"
      >
        {generating ? "生成中…" : submitLabel}
      </button>
    </div>
  );
}

export function DisabledOnboarding({ onOpenSettings }: { onOpenSettings: () => void }) {
  return (
    <div className="space-y-3 rounded-2xl border border-[var(--border-default)] bg-[var(--bg-surface)] p-5 text-center">
      <div className="text-sm font-semibold text-[var(--text-primary)]">AI 副驾驶默认关闭</div>
      <p className="mx-auto max-w-md text-xs leading-relaxed text-[var(--text-secondary)]">
        未开启前不会调用任何本地或云端模型，也不会自动修改你的任务。配置本地 Ollama 或自有 API Key 后，即可按需生成带预览确认的变更计划。
      </p>
      <div className="pt-1">
        <button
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
  onRawTextChange: (v: string) => void;
  onListIdChange: (v: string) => void;
  onGenerate: () => void;
  onCancel: () => void;
}

export function CaptureTab(props: CaptureTabProps) {
  const textId = useId();
  const listSelectId = useId();
  return (
    <div className="space-y-3">
      <div className="space-y-1.5">
        <label htmlFor={textId} className="block text-xs font-medium text-[var(--text-secondary)]">
          混沌捕获输入
        </label>
        <textarea
          id={textId}
          rows={4}
          value={props.rawText}
          onChange={(e) => props.onRawTextChange(e.target.value)}
          placeholder="粘贴会议纪要、随手想法或待办清单，例如：周五前补完接口文档，明天上午找后端确认迁移窗口，顺便预约牙医。"
          className="tg-input w-full resize-y rounded-xl p-3 text-sm leading-relaxed"
        />
      </div>
      <div className="flex flex-wrap items-end justify-between gap-3">
        <div className="min-w-[160px] flex-1 space-y-1">
          <label htmlFor={listSelectId} className="block text-xs font-medium text-[var(--text-secondary)]">
            默认归属清单（可选）
          </label>
          <select
            id={listSelectId}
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
          generating={props.generating}
          disabled={!props.rawText.trim()}
          onSubmit={props.onGenerate}
          onCancel={props.onCancel}
        />
      </div>
    </div>
  );
}

export interface ScheduleTabProps {
  horizonDays: number;
  listId: string;
  goal: string;
  lists: List[];
  generating: boolean;
  onHorizonChange: (days: number) => void;
  onListIdChange: (v: string) => void;
  onGoalChange: (v: string) => void;
  onGenerate: () => void;
  onCancel: () => void;
}

export function ScheduleTab(props: ScheduleTabProps) {
  const horizonId = useId();
  const listSelectId = useId();
  const goalId = useId();
  return (
    <div className="space-y-3">
      <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
        <div className="space-y-1">
          <label htmlFor={horizonId} className="block text-xs font-medium text-[var(--text-secondary)]">
            排期视野
          </label>
          <select
            id={horizonId}
            value={props.horizonDays}
            onChange={(e) => props.onHorizonChange(Number(e.target.value))}
            className={INPUT_CLS}
          >
            <option value={3}>未来 3 天</option>
            <option value={7}>未来 7 天</option>
            <option value={14}>未来 14 天</option>
          </select>
        </div>
        <div className="space-y-1">
          <label htmlFor={listSelectId} className="block text-xs font-medium text-[var(--text-secondary)]">
            限定清单（可选）
          </label>
          <select
            id={listSelectId}
            value={props.listId}
            onChange={(e) => props.onListIdChange(e.target.value)}
            className={INPUT_CLS}
          >
            <option value="">全部未完成任务</option>
            {props.lists.map((l) => (
              <option key={l.id} value={l.id}>
                {l.name}
              </option>
            ))}
          </select>
        </div>
      </div>
      <div className="space-y-1">
        <label htmlFor={goalId} className="block text-xs font-medium text-[var(--text-secondary)]">
          排期目标或偏好（可选）
        </label>
        <input
          id={goalId}
          type="text"
          value={props.goal}
          onChange={(e) => props.onGoalChange(e.target.value)}
          placeholder="例如：优先清理逾期任务，每天不超过 3 项高优工作"
          className={INPUT_CLS}
        />
      </div>
      <ActionButtons
        submitLabel="生成排期建议"
        generating={props.generating}
        disabled={false}
        onSubmit={props.onGenerate}
        onCancel={props.onCancel}
      />
    </div>
  );
}

export interface BreakdownTabProps {
  taskId: string;
  extraContext: string;
  tasks: TaskView[];
  fallbackTask?: { id: string; title: string } | null;
  generating: boolean;
  onTaskIdChange: (id: string) => void;
  onExtraContextChange: (v: string) => void;
  onGenerate: () => void;
  onCancel: () => void;
}

export function BreakdownTab(props: BreakdownTabProps) {
  const taskSelectId = useId();
  const contextId = useId();
  const openTasks = props.tasks.filter((t) => t.status !== "done");
  const hasFallback =
    props.fallbackTask && !openTasks.some((t) => t.id === props.fallbackTask?.id);

  return (
    <div className="space-y-3">
      <div className="space-y-1">
        <label htmlFor={taskSelectId} className="block text-xs font-medium text-[var(--text-secondary)]">
          选择要拆解的任务
        </label>
        <select
          id={taskSelectId}
          value={props.taskId}
          onChange={(e) => props.onTaskIdChange(e.target.value)}
          className={INPUT_CLS}
        >
          <option value="">请选择一个未完成任务</option>
          {hasFallback && props.fallbackTask && (
            <option value={props.fallbackTask.id}>{props.fallbackTask.title}</option>
          )}
          {openTasks.map((t) => (
            <option key={t.id} value={t.id}>
              {t.title}
            </option>
          ))}
        </select>
      </div>
      <div className="space-y-1">
        <label htmlFor={contextId} className="block text-xs font-medium text-[var(--text-secondary)]">
          补充拆解背景（可选）
        </label>
        <input
          id={contextId}
          type="text"
          value={props.extraContext}
          onChange={(e) => props.onExtraContextChange(e.target.value)}
          placeholder="例如：拆成可在单次 25 分钟番茄内完成的具体步骤"
          className={INPUT_CLS}
        />
      </div>
      <ActionButtons
        submitLabel="生成拆解计划"
        generating={props.generating}
        disabled={!props.taskId}
        onSubmit={props.onGenerate}
        onCancel={props.onCancel}
      />
    </div>
  );
}

function ReviewBulletSection({ title, items }: { title: string; items: string[] }) {
  if (items.length === 0) return null;
  return (
    <div className="space-y-1">
      <div className="text-xs font-semibold text-[var(--text-secondary)]">{title}</div>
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
  applying: boolean;
  onDaysChange: (days: number) => void;
  onGenerate: () => void;
  onCancel: () => void;
  onApplySuggested: (proposal: AIProposal) => void;
  onDiscardSuggested: () => void;
}

export function ReviewTab(props: ReviewTabProps) {
  const daysId = useId();
  return (
    <div className="space-y-3.5">
      <div className="flex flex-wrap items-end justify-between gap-3">
        <div className="min-w-[160px] flex-1 space-y-1">
          <label htmlFor={daysId} className="block text-xs font-medium text-[var(--text-secondary)]">
            复盘周期
          </label>
          <select
            id={daysId}
            value={props.days}
            onChange={(e) => props.onDaysChange(Number(e.target.value))}
            className={INPUT_CLS}
          >
            <option value={7}>最近 7 天</option>
            <option value={14}>最近 14 天</option>
            <option value={30}>最近 30 天</option>
          </select>
        </div>
        <ActionButtons
          submitLabel="生成复盘报告"
          generating={props.generating}
          disabled={false}
          onSubmit={props.onGenerate}
          onCancel={props.onCancel}
        />
      </div>

      {props.report && (
        <div className="space-y-3 rounded-2xl border border-[var(--border-default)] bg-[var(--bg-surface)] p-4">
          <div className="flex flex-wrap items-baseline justify-between gap-2">
            <h3 className="text-sm font-semibold text-[var(--text-primary)] break-words">
              {props.report.headline}
            </h3>
            <span className="text-[11px] text-[var(--text-tertiary)] tabular-nums">
              {props.report.periodStartDate} 至 {props.report.periodEndDate}
            </span>
          </div>
          {props.report.reasoning && <ReasoningDisclosure reasoning={props.report.reasoning} />}
          <ReviewBulletSection title="关键进展" items={props.report.highlights} />
          <ReviewBulletSection title="拖延与积压观察" items={props.report.procrastinationNotes} />
          <ReviewBulletSection title="下一步建议" items={props.report.nextActions} />
          {props.report.suggestedProposalNote && (
            <p className="rounded-lg bg-[var(--status-warning-soft)] px-2.5 py-2 text-xs text-[var(--status-warning-text)]">
              {props.report.suggestedProposalNote}
            </p>
          )}
          {props.report.suggestedProposal && (
            <AIProposalPreview
              proposal={props.report.suggestedProposal}
              applying={props.applying}
              onApply={() => props.onApplySuggested(props.report!.suggestedProposal!)}
              onDiscard={props.onDiscardSuggested}
            />
          )}
        </div>
      )}
    </div>
  );
}
