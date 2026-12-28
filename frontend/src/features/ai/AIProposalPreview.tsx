import { useEffect, useRef, type CSSProperties } from "react";
import type { AIProposal, BreakdownAdvice, ProposalItemView } from "../../generated/mygo";
import { ChevronRightIcon, TimerIcon } from "../../components/Icons";
import type { AppliedFocusReady, StreamProgressState } from "./aiClient";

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
      <summary className="flex min-h-10 cursor-pointer list-none items-center justify-between gap-2 rounded-xl px-3 py-2 font-medium text-[var(--text-secondary)] transition-colors hover:bg-[var(--bg-hover)] hover:text-[var(--text-primary)] select-none tabular-nums">
        <span>思考过程（{trimmed.length} 字）</span>
        <ChevronRightIcon className="h-4 w-4 shrink-0 text-[var(--text-tertiary)] transition-transform duration-[var(--duration-fast)] ease-[var(--ease-standard)] group-open:rotate-90" />
      </summary>
      <pre
        ref={preRef}
        onScroll={handleScroll}
        className="max-h-40 overflow-y-auto px-3 pb-2.5 whitespace-pre-wrap break-words font-mono text-[11.5px] leading-relaxed text-[var(--text-tertiary)]"
      >
        {trimmed}
      </pre>
    </details>
  );
}

export function AIStreamStatusPanel({ stream }: { stream: StreamProgressState }) {
  const statusText =
    stream.toolChars > 0
      ? `${stream.status || "正在生成结构化计划…"}（已接收 ${stream.toolChars} 字符）`
      : stream.status || "正在请求模型…";
  return (
    <section
      aria-label="流式生成进度"
      className="tg-panel-enter mt-3 space-y-2.5 rounded-2xl border border-[var(--accent-border)] bg-[var(--accent-soft)]/50 p-3.5"
    >
      <div
        role="status"
        aria-live="polite"
        className="flex items-center gap-2 text-xs font-medium text-[var(--accent-text)] tabular-nums"
      >
        <span aria-hidden="true" className="h-2 w-2 shrink-0 rounded-full bg-[var(--accent)] motion-safe:animate-pulse" />
        <span>{statusText}</span>
      </div>
      <ReasoningDisclosure reasoning={stream.reasoning} defaultOpen={true} autoScroll={true} />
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
      className="tg-panel-enter mt-3 rounded-2xl border border-[var(--accent-border)] bg-[var(--accent-soft)] p-3.5 text-xs"
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex min-w-0 items-center gap-2 font-semibold text-[var(--accent-text)] tabular-nums">
          <TimerIcon className="h-4 w-4 shrink-0" />
          <span className="break-words">
            已保存子任务 · 推荐番茄时长：{ready.advice.recommendedFocusMinutes} 分钟 · 预计 {ready.advice.estimatedPomodoros} 个番茄
          </span>
        </div>
        <div className="flex shrink-0 items-center gap-1.5">
          {onStartFocus && (
            <button
              type="button"
              disabled={busy}
              onClick={() => void onStartFocus(ready.taskId, ready.advice.recommendedFocusMinutes)}
              className="tg-btn-primary min-h-10 rounded-lg px-3 text-xs font-semibold disabled:opacity-50"
            >
              按推荐时长开始专注
            </button>
          )}
          <button
            type="button"
            disabled={busy}
            onClick={onDismiss}
            className="tg-btn-secondary min-h-10 rounded-lg px-2.5 text-xs font-medium disabled:opacity-50"
          >
            收起
          </button>
        </div>
      </div>
      {ready.advice.focusTip && (
        <p className="mt-1.5 leading-relaxed text-[var(--text-secondary)] break-words">
          {ready.advice.focusTip}
        </p>
      )}
    </section>
  );
}

export interface AIProposalPreviewProps {
  proposal: AIProposal;
  applying: boolean;
  breakdownTaskId?: string;
  onApply: () => void;
  onDiscard: () => void;
  onStartFocus?: (taskId: string, minutes: number) => void | Promise<void>;
  onApplyAndStartFocus?: (taskId: string, minutes: number) => void | Promise<void>;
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
  const ctaLabel = onApplyAndStartFocus ? "应用并按推荐时长开始专注" : "按推荐时长开始专注";
  return (
    <div className="rounded-xl border border-[var(--accent-border)] bg-[var(--accent-soft)] p-3 text-xs">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex min-w-0 items-center gap-2 font-medium text-[var(--accent-text)] tabular-nums">
          <TimerIcon className="h-4 w-4 shrink-0" />
          <span>
            推荐番茄时长：{advice.recommendedFocusMinutes} 分钟 · 预计 {advice.estimatedPomodoros} 个番茄
          </span>
        </div>
        {taskId && focusHandler && (
          <button
            type="button"
            disabled={disabled}
            onClick={() => void focusHandler(taskId, advice.recommendedFocusMinutes)}
            className="tg-btn-secondary min-h-10 shrink-0 rounded-lg px-3 text-xs font-medium disabled:opacity-50"
          >
            {ctaLabel}
          </button>
        )}
      </div>
      {advice.focusTip && (
        <p className="mt-1.5 leading-relaxed text-[var(--text-secondary)] break-words">{advice.focusTip}</p>
      )}
    </div>
  );
}

function ProposalItemCard({ item, order }: { item: ProposalItemView; order: number }) {
  const warnings = item.highImpactWarnings ?? [];
  return (
    <li
      style={{ "--stagger-i": order } as CSSProperties}
      className="tg-stagger-item rounded-xl border border-[var(--border-default)] bg-[var(--bg-surface)] p-3"
    >
      <div className="flex flex-wrap items-center gap-2">
        <span className="rounded-md bg-[var(--bg-surface-muted)] px-2 py-0.5 text-[11px] font-semibold text-[var(--text-secondary)]">
          {item.badge}
        </span>
        <span className="min-w-0 flex-1 text-sm font-medium text-[var(--text-primary)] break-words">
          {item.targetTitle}
        </span>
      </div>
      {item.details.length > 0 && (
        <ul className="mt-2 space-y-1 pl-4 text-xs text-[var(--text-secondary)] list-disc">
          {item.details.map((detail, idx) => (
            <li key={`${item.index}-${idx}`} className="break-words">
              {detail}
            </li>
          ))}
        </ul>
      )}
      {warnings.length > 0 && (
        <div
          role="note"
          className="mt-2.5 rounded-lg border border-amber-500/30 bg-[var(--status-warning-soft)] px-2.5 py-2 text-xs text-[var(--status-warning-text)]"
        >
          <div className="font-semibold">高影响变更提示</div>
          <ul className="mt-1 space-y-0.5 pl-4 list-disc">
            {warnings.map((w, idx) => (
              <li key={`${item.index}-w-${idx}`} className="break-words">
                {w}
              </li>
            ))}
          </ul>
        </div>
      )}
    </li>
  );
}

export function AIProposalPreview({
  proposal,
  applying,
  breakdownTaskId,
  onApply,
  onDiscard,
  onStartFocus,
  onApplyAndStartFocus,
}: AIProposalPreviewProps) {
  const sectionRef = useRef<HTMLElement>(null);

  useEffect(() => {
    const reduced =
      typeof window !== "undefined" &&
      typeof window.matchMedia === "function" &&
      window.matchMedia("(prefers-reduced-motion: reduce)").matches;
    sectionRef.current?.scrollIntoView?.({ block: "nearest", behavior: reduced ? "auto" : "smooth" });
  }, [proposal]);

  return (
    <section
      ref={sectionRef}
      aria-label="变更预览"
      className="tg-panel-enter space-y-3 rounded-2xl border border-[var(--border-default)] bg-[var(--bg-surface-muted)]/60 p-3.5"
    >
      <div className="flex flex-wrap items-start justify-between gap-2">
        <div className="min-w-0 flex-1">
          <h3 className="text-sm font-semibold text-[var(--text-primary)] break-words">
            {proposal.summary}
          </h3>
          {proposal.assistantMessage && (
            <p className="mt-0.5 text-xs leading-relaxed text-[var(--text-secondary)] break-words">
              {proposal.assistantMessage}
            </p>
          )}
        </div>
        <span className="shrink-0 rounded-full border border-[var(--border-default)] bg-[var(--bg-surface)] px-2.5 py-1 text-[11px] font-medium text-[var(--text-secondary)] tabular-nums">
          共 {proposal.items.length} 项变更（尚未写入）
        </span>
      </div>

      {proposal.reasoning && <ReasoningDisclosure reasoning={proposal.reasoning} />}

      {proposal.breakdownAdvice && (
        <BreakdownAdviceCard
          advice={proposal.breakdownAdvice}
          taskId={breakdownTaskId}
          disabled={applying}
          onStartFocus={onStartFocus}
          onApplyAndStartFocus={onApplyAndStartFocus}
        />
      )}

      <ul className="space-y-2">
        {proposal.items.map((item, idx) => (
          <ProposalItemCard key={`${item.index}-${item.op}`} item={item} order={idx} />
        ))}
      </ul>

      <div className="sticky bottom-0 flex flex-wrap items-center justify-end gap-2 border-t border-[var(--border-subtle)] bg-[var(--bg-floating)]/95 pt-2.5 pb-0.5 backdrop-blur-sm">
        <button
          type="button"
          disabled={applying}
          onClick={onDiscard}
          className="tg-btn-secondary min-h-10 rounded-xl px-3.5 text-xs font-medium disabled:opacity-50"
        >
          放弃提案
        </button>
        <button
          type="button"
          disabled={applying}
          onClick={onApply}
          className="tg-btn-primary min-h-10 rounded-xl px-4 text-xs font-semibold disabled:opacity-50"
        >
          {applying ? "应用中…" : "确认应用"}
        </button>
      </div>
    </section>
  );
}
