import { useEffect, useId, useMemo, useRef, useState, type CSSProperties } from "react";
import type { ActionBatchInput, AIProposal, BreakdownAdvice, ProposalItemView } from "../../generated/mygo";
import { ChevronRightIcon, TimerIcon } from "../../components/Icons";
import type { AppliedFocusReady, StreamProgressState } from "./aiClient";
import {
  buildFilteredPlan,
  buildProposalDependencyGraph,
  createInitialSelection,
  toggleProposalIndex,
} from "./proposalSelection";

export function ReasoningDisclosure({
  reasoning,
  defaultOpen = false,
  autoScroll = false,
}: {
  reasoning?: string;
  defaultOpen?: boolean;
  autoScroll?: boolean;
}) {
  const preRef = useRef<HTMLPreElement>(null);
  const stickBottomRef = useRef(true);
  const trimmed = reasoning?.trim() ?? "";

  useEffect(() => {
    if (!autoScroll || !stickBottomRef.current) return;
    const el = preRef.current;
    if (el) el.scrollTop = el.scrollHeight;
  }, [trimmed, autoScroll]);

  if (!trimmed) return null;

  const handleScroll = () => {
    const el = preRef.current;
    if (!el) return;
    stickBottomRef.current = el.scrollHeight - el.scrollTop - el.clientHeight < 24;
  };

  return (
    <details
      open={defaultOpen}
      className="group rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-surface)] text-xs"
    >
      <summary className="flex min-h-9 cursor-pointer list-none items-center justify-between gap-2 rounded-xl px-3 py-1.5 font-medium text-[var(--text-secondary)] transition-colors hover:bg-[var(--bg-hover)] hover:text-[var(--text-primary)] select-none tabular-nums">
        <span>思考过程（{trimmed.length} 字）</span>
        <ChevronRightIcon className="h-4 w-4 shrink-0 text-[var(--text-tertiary)] transition-transform duration-[var(--duration-fast)] ease-[var(--ease-standard)] group-open:rotate-90" />
      </summary>
      <pre
        ref={preRef}
        onScroll={handleScroll}
        className="max-h-36 overflow-y-auto px-3 pb-2.5 whitespace-pre-wrap break-words font-mono text-xs leading-relaxed text-[var(--text-tertiary)]"
      >
        {trimmed}
      </pre>
    </details>
  );
}

export function AIStreamStatusPanel({ stream }: { stream: StreamProgressState }) {
  const statusText =
    stream.toolChars > 0
      ? `${stream.status || "正在整理建议…"}（已生成 ${stream.toolChars} 字）`
      : stream.status || "正在思考…";
  return (
    <section
      aria-label="流式生成进度"
      className="tg-panel-enter mt-3 space-y-2 rounded-2xl border border-[var(--accent-border)] bg-[var(--accent-soft)]/50 p-3"
    >
      <div
        role="status"
        aria-live="polite"
        className="flex items-center gap-2 text-xs font-medium text-[var(--accent-text)] tabular-nums"
      >
        <span aria-hidden="true" className="h-2 w-2 shrink-0 rounded-full bg-[var(--accent)] motion-safe:animate-pulse" />
        <span>{statusText}</span>
      </div>
      <ReasoningDisclosure reasoning={stream.reasoning} defaultOpen={false} autoScroll={true} />
    </section>
  );
}

export function AppliedFocusReadyCard({
  ready,
  busy,
  onStartFocus,
  onDismiss,
}: {
  ready: AppliedFocusReady;
  busy: boolean;
  onStartFocus?: (taskId: string, minutes: number) => void | Promise<void>;
  onDismiss: () => void;
}) {
  return (
    <section
      aria-label="拆解已应用专注建议"
      className="tg-panel-enter mt-3 space-y-2 rounded-2xl border border-[var(--accent-border)] bg-[var(--accent-soft)] p-3 text-xs"
    >
      <div className="flex items-start gap-2 font-semibold text-[var(--accent-text)] tabular-nums">
        <TimerIcon className="mt-0.5 h-4 w-4 shrink-0" />
        <span className="break-words">
          已保存子任务 · 推荐专注 {ready.advice.recommendedFocusMinutes} 分钟 · 预计 {ready.advice.estimatedPomodoros} 个番茄
        </span>
      </div>
      {ready.advice.focusTip && (
        <p className="leading-relaxed text-[var(--text-secondary)] break-words">
          {ready.advice.focusTip}
        </p>
      )}
      <div className="flex flex-wrap items-center justify-end gap-1.5">
        <button
          type="button"
          disabled={busy}
          onClick={onDismiss}
          className="tg-btn-secondary min-h-9 rounded-lg px-2.5 text-xs font-medium disabled:opacity-50"
        >
          收起
        </button>
        {onStartFocus && (
          <button
            type="button"
            disabled={busy}
            onClick={() => void onStartFocus(ready.taskId, ready.advice.recommendedFocusMinutes)}
            className="tg-btn-primary min-h-9 rounded-lg px-3 text-xs font-semibold disabled:opacity-50"
          >
            立即开始专注
          </button>
        )}
      </div>
    </section>
  );
}

export interface AIProposalPreviewProps {
  proposal: AIProposal;
  applying: boolean;
  breakdownTaskId?: string;
  selectedIndices?: ReadonlySet<number>;
  onSelectedChange?: (next: Set<number>) => void;
  onApply: (filteredPlan?: ActionBatchInput) => void;
  onDiscard: () => void;
  onStartFocus?: (taskId: string, minutes: number) => void | Promise<void>;
  onApplyAndStartFocus?: (taskId: string, minutes: number, filteredPlan?: ActionBatchInput) => void | Promise<void>;
}

function BreakdownAdviceCard({
  advice,
  taskId,
  disabled,
  onStartFocus,
  onApplyAndStartFocus,
}: {
  advice: BreakdownAdvice;
  taskId?: string;
  disabled?: boolean;
  onStartFocus?: (taskId: string, minutes: number) => void | Promise<void>;
  onApplyAndStartFocus?: (taskId: string, minutes: number) => void | Promise<void>;
}) {
  const focusHandler = onApplyAndStartFocus ?? onStartFocus;
  const ctaLabel = onApplyAndStartFocus ? "应用并开始专注" : "按推荐时长开始专注";
  return (
    <div className="space-y-2 rounded-xl border border-[var(--accent-border)] bg-[var(--accent-soft)] p-3 text-xs">
      <div className="flex items-start gap-2 font-medium text-[var(--accent-text)] tabular-nums">
        <TimerIcon className="mt-0.5 h-4 w-4 shrink-0" />
        <span>
          推荐专注 {advice.recommendedFocusMinutes} 分钟 · 预计 {advice.estimatedPomodoros} 个番茄
        </span>
      </div>
      {advice.focusTip && (
        <p className="leading-relaxed text-[var(--text-secondary)] break-words">{advice.focusTip}</p>
      )}
      {taskId && focusHandler && (
        <div className="flex justify-end">
          <button
            type="button"
            disabled={disabled}
            onClick={() => void focusHandler(taskId, advice.recommendedFocusMinutes)}
            className="tg-btn-secondary min-h-9 shrink-0 rounded-lg px-3 text-xs font-medium disabled:opacity-50"
          >
            {ctaLabel}
          </button>
        </div>
      )}
    </div>
  );
}

function ProposalItemCard({
  item,
  order,
  checked,
  hasDependency,
  disabled,
  onToggle,
}: {
  item: ProposalItemView;
  order: number;
  checked: boolean;
  hasDependency: boolean;
  disabled: boolean;
  onToggle: () => void;
}) {
  const checkId = useId();
  const warnings = item.highImpactWarnings ?? [];
  return (
    <li
      style={{ "--stagger-i": order } as CSSProperties}
      className={`tg-stagger-item rounded-xl border p-3 transition-colors ${
        checked
          ? "border-[var(--border-default)] bg-[var(--bg-surface)]"
          : "border-dashed border-[var(--border-subtle)] bg-[var(--bg-surface-muted)]/60"
      }`}
    >
      <div className="flex items-start gap-2.5">
        <input
          id={checkId}
          type="checkbox"
          checked={checked}
          disabled={disabled}
          onChange={onToggle}
          aria-label={`选择变更：${item.targetTitle}`}
          className="mt-0.5 h-4 w-4 shrink-0 cursor-pointer accent-[var(--accent)]"
        />
        <div className="min-w-0 flex-1">
          <label htmlFor={checkId} className="flex cursor-pointer flex-wrap items-center gap-1.5">
            <span className="rounded-md bg-[var(--bg-surface-muted)] px-1.5 py-0.5 text-[11px] font-semibold text-[var(--text-secondary)]">
              {item.badge}
            </span>
            <span className={`min-w-0 flex-1 text-xs font-medium break-words ${checked ? "text-[var(--text-primary)]" : "line-through text-[var(--text-secondary)]"}`}>
              {item.targetTitle}
            </span>
          </label>
          {hasDependency && (
            <p className="mt-1 text-[11px] text-[var(--text-tertiary)]">关联上方新建条目，勾选将自动联动</p>
          )}
          {item.details.length > 0 && (
            <ul className="mt-1.5 space-y-0.5 pl-4 text-xs text-[var(--text-secondary)] list-disc">
              {item.details.map((detail, idx) => (
                <li key={`${item.index}-${idx}`} className="break-words">
                  {detail}
                </li>
              ))}
            </ul>
          )}
          {warnings.length > 0 && checked && (
            <div
              role="note"
              className="mt-2 rounded-lg border border-amber-500/30 bg-[var(--status-warning-soft)] px-2.5 py-1.5 text-xs text-[var(--status-warning-text)]"
            >
              <div className="font-semibold">注意</div>
              <ul className="mt-0.5 space-y-0.5 pl-4 list-disc">
                {warnings.map((w, idx) => (
                  <li key={`${item.index}-w-${idx}`} className="break-words">
                    {w}
                  </li>
                ))}
              </ul>
            </div>
          )}
        </div>
      </div>
    </li>
  );
}

function resolveApplyLabel(applying: boolean, selectedCount: number, totalCount: number): string {
  if (applying) return "应用中…";
  if (selectedCount === 0) return "请先勾选条目";
  if (selectedCount === totalCount && totalCount === 1) return "确认应用";
  return `应用已选 ${selectedCount} 项`;
}

function prefersReducedMotion(): boolean {
  return (
    typeof window !== "undefined" &&
    typeof window.matchMedia === "function" &&
    window.matchMedia("(prefers-reduced-motion: reduce)").matches
  );
}

function ProposalHeader({
  summary,
  assistantMessage,
  selectedCount,
  totalCount,
  allSelected,
  applying,
  onToggleAll,
}: {
  summary: string;
  assistantMessage?: string;
  selectedCount: number;
  totalCount: number;
  allSelected: boolean;
  applying: boolean;
  onToggleAll: () => void;
}) {
  return (
    <div className="space-y-1">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h3 className="min-w-0 flex-1 text-xs font-semibold text-[var(--text-primary)] break-words">
          {summary}
        </h3>
        <div className="flex shrink-0 items-center gap-1.5">
          <span className="rounded-full border border-[var(--border-default)] bg-[var(--bg-surface)] px-2 py-0.5 text-[11px] font-medium text-[var(--text-secondary)] tabular-nums">
            已选 {selectedCount}/{totalCount} 项
          </span>
          {totalCount > 1 && (
            <button
              type="button"
              disabled={applying}
              onClick={onToggleAll}
              className="tg-btn-ghost min-h-9 rounded-lg px-2.5 text-xs font-medium text-[var(--accent-text)] disabled:opacity-50"
            >
              {allSelected ? "取消全选" : "全选"}
            </button>
          )}
        </div>
      </div>
      {assistantMessage && (
        <p className="text-xs leading-relaxed text-[var(--text-secondary)] break-words">{assistantMessage}</p>
      )}
    </div>
  );
}

function useProposalSelection(
  proposal: AIProposal,
  controlled?: ReadonlySet<number>,
  onChange?: (next: Set<number>) => void
) {
  const initialSelected = useMemo(() => createInitialSelection(proposal), [proposal]);
  const [state, setState] = useState<{ proposal: AIProposal; selected: Set<number> }>(() => ({
    proposal,
    selected: initialSelected,
  }));
  const localSelected = state.proposal === proposal ? state.selected : initialSelected;
  const selected = controlled ?? localSelected;

  const setSelected = (next: Set<number> | ((prev: ReadonlySet<number>) => Set<number>)) => {
    const resolved = typeof next === "function" ? next(selected) : next;
    if (onChange) {
      onChange(resolved);
    } else {
      setState({ proposal, selected: resolved });
    }
  };

  return [selected, setSelected] as const;
}

export function AIProposalPreview({
  proposal,
  applying,
  breakdownTaskId,
  selectedIndices,
  onSelectedChange,
  onApply,
  onDiscard,
  onStartFocus,
  onApplyAndStartFocus,
}: AIProposalPreviewProps) {
  const sectionRef = useRef<HTMLElement>(null);
  const [selected, setSelected] = useProposalSelection(proposal, selectedIndices, onSelectedChange);
  const depGraph = useMemo(() => buildProposalDependencyGraph(proposal.plan.ops), [proposal]);

  useEffect(() => {
    sectionRef.current?.scrollIntoView?.({ block: "nearest", behavior: prefersReducedMotion() ? "auto" : "smooth" });
  }, [proposal]);

  const totalCount = proposal.items.length;
  const selectedCount = proposal.items.filter((i) => selected.has(i.index)).length;
  const allSelected = selectedCount === totalCount && totalCount > 0;
  const filteredPlan = useMemo(() => buildFilteredPlan(proposal.plan, selected), [proposal.plan, selected]);

  return (
    <section
      ref={sectionRef}
      aria-label="变更预览"
      className="tg-panel-enter space-y-2.5 rounded-2xl border border-[var(--border-default)] bg-[var(--bg-surface-muted)]/60 p-3"
    >
      <ProposalHeader
        summary={proposal.summary}
        assistantMessage={proposal.assistantMessage}
        selectedCount={selectedCount}
        totalCount={totalCount}
        allSelected={allSelected}
        applying={applying}
        onToggleAll={() => setSelected(allSelected ? new Set() : createInitialSelection(proposal))}
      />
      {proposal.reasoning && <ReasoningDisclosure reasoning={proposal.reasoning} />}
      {proposal.breakdownAdvice && (
        <BreakdownAdviceCard
          advice={proposal.breakdownAdvice}
          taskId={breakdownTaskId}
          disabled={applying || !filteredPlan}
          onStartFocus={onStartFocus}
          onApplyAndStartFocus={
            onApplyAndStartFocus ? (tid, min) => onApplyAndStartFocus(tid, min, filteredPlan ?? undefined) : undefined
          }
        />
      )}
      <ul className="space-y-2">
        {proposal.items.map((item, idx) => (
          <ProposalItemCard
            key={`${item.index}-${item.op}`}
            item={item}
            order={idx}
            checked={selected.has(item.index)}
            hasDependency={(depGraph.parents.get(item.index)?.length ?? 0) > 0}
            disabled={applying}
            onToggle={() => setSelected((prev) => toggleProposalIndex(proposal.plan.ops, prev, item.index))}
          />
        ))}
      </ul>
      <div className="sticky bottom-0 flex flex-wrap items-center justify-end gap-2 border-t border-[var(--border-subtle)] bg-[var(--bg-floating)]/95 pt-2.5 pb-0.5 backdrop-blur-sm">
        <button type="button" disabled={applying} onClick={onDiscard} className="tg-btn-secondary min-h-10 rounded-xl px-3.5 text-xs font-medium disabled:opacity-50">
          放弃
        </button>
        <button
          type="button"
          disabled={applying || !filteredPlan}
          onClick={() => { if (filteredPlan) onApply(filteredPlan); }}
          className="tg-btn-primary min-h-10 rounded-xl px-4 text-xs font-semibold disabled:opacity-50"
        >
          {resolveApplyLabel(applying, selectedCount, totalCount)}
        </button>
      </div>
    </section>
  );
}
