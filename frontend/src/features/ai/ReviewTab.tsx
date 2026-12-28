import { useId, type FormEvent, type RefObject } from "react";
import type { AIProposal, AIReviewReport } from "../../generated/mygo";
import { AI_INPUT_CLS, ActionButtons } from "./AIActionTabs";
import { AIProposalPreview, ReasoningDisclosure } from "./AIProposalPreview";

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
    <div className="tg-panel-enter space-y-3 rounded-2xl border border-[var(--border-default)] bg-[var(--bg-surface)] p-4">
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
          <select ref={props.selectRef} id={daysId} name="reviewDays" value={props.days} onChange={(e) => props.onDaysChange(Number(e.target.value))} className={AI_INPUT_CLS}>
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
