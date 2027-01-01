import type { FormEvent, RefObject } from "react";
import type { ActionBatchInput, AIProposal, AIReviewReport } from "../../generated/mygo";
import { ActionButtons } from "./AIActionTabs";
import { AIProposalPreview, ReasoningDisclosure } from "./AIProposalPreview";

const REVIEW_DAY_OPTIONS = [
  { value: 7, label: "近 7 天" },
  { value: 14, label: "近 14 天" },
  { value: 30, label: "近 30 天" },
] as const;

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
  suggestedSelected?: ReadonlySet<number>;
  generating: boolean;
  busy: boolean;
  applying: boolean;
  selectRef?: RefObject<HTMLButtonElement | null>;
  onDaysChange: (days: number) => void;
  onGenerate: () => void;
  onCancel: () => void;
  onSuggestedSelectedChange?: (next: Set<number>) => void;
  onApplySuggested: (proposal: AIProposal, filteredPlan?: ActionBatchInput) => void;
  onDiscardSuggested: () => void;
}

function ReviewReportCard({
  report,
  suggestedSelected,
  applying,
  onSuggestedSelectedChange,
  onApplySuggested,
  onDiscardSuggested,
}: {
  report: AIReviewReport;
  suggestedSelected?: ReadonlySet<number>;
  applying: boolean;
  onSuggestedSelectedChange?: (next: Set<number>) => void;
  onApplySuggested: (proposal: AIProposal, filteredPlan?: ActionBatchInput) => void;
  onDiscardSuggested: () => void;
}) {
  const hasBody =
    report.highlights.length > 0 || report.procrastinationNotes.length > 0 || report.nextActions.length > 0;
  return (
    <div className="tg-panel-enter space-y-3 rounded-2xl border border-[var(--border-default)] bg-[var(--bg-surface)] p-3.5">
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
          selectedIndices={suggestedSelected}
          onSelectedChange={onSuggestedSelectedChange}
          onApply={(filteredPlan) => onApplySuggested(report.suggestedProposal!, filteredPlan)}
          onDiscard={onDiscardSuggested}
        />
      )}
    </div>
  );
}

export function ReviewTab(props: ReviewTabProps) {
  const handleSubmit = (e: FormEvent) => {
    e.preventDefault();
    if (!props.busy) props.onGenerate();
  };

  return (
    <div className="space-y-3.5">
      <form onSubmit={handleSubmit} className="space-y-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div role="group" aria-label="复盘周期" className="inline-flex rounded-xl bg-[var(--bg-surface-muted)] p-1">
            {REVIEW_DAY_OPTIONS.map((opt, idx) => {
              const active = props.days === opt.value;
              return (
                <button
                  key={opt.value}
                  ref={idx === 0 ? props.selectRef : undefined}
                  type="button"
                  disabled={props.busy}
                  aria-pressed={active}
                  onClick={() => props.onDaysChange(opt.value)}
                  className={`min-h-8 rounded-lg px-2.5 text-xs font-medium transition-colors disabled:opacity-50 ${
                    active
                      ? "bg-[var(--bg-surface)] text-[var(--accent-text)] shadow-[var(--shadow-control)]"
                      : "text-[var(--text-secondary)] hover:text-[var(--text-primary)]"
                  }`}
                >
                  {opt.label}
                </button>
              );
            })}
          </div>
          <ActionButtons submitLabel="生成复盘" generating={props.generating} busy={props.busy} disabled={false} onCancel={props.onCancel} />
        </div>
      </form>
      {props.report && !props.generating && (
        <ReviewReportCard
          report={props.report}
          suggestedSelected={props.suggestedSelected}
          applying={props.applying || props.busy}
          onSuggestedSelectedChange={props.onSuggestedSelectedChange}
          onApplySuggested={props.onApplySuggested}
          onDiscardSuggested={props.onDiscardSuggested}
        />
      )}
    </div>
  );
}
