import { parseQuickAddPreview } from "../lib/quickaddPreview";

export function QuickAddPreviewStrip({ raw, className = "mt-1.5" }: { raw: string; className?: string }) {
  const parsed = parseQuickAddPreview(raw);
  if (!parsed.priorityLabel && !parsed.dueLabel && parsed.tags.length === 0) return null;
  return (
    <div className={`${className} flex flex-wrap items-center gap-1.5 px-1 text-[11px] text-[var(--text-secondary)]`}>
      <span className="text-[var(--text-tertiary)]">识别：</span>
      {parsed.priorityLabel && (
        <span className="tg-chip-enter rounded-md bg-[var(--bg-surface-muted)] px-1.5 py-0.5 font-medium text-[var(--text-primary)]">
          {parsed.priorityLabel}
        </span>
      )}
      {parsed.dueLabel && (
        <span className="tg-chip-enter rounded-md bg-[var(--accent-soft)] px-1.5 py-0.5 font-medium text-[var(--accent-text)]">
          {parsed.dueLabel}
        </span>
      )}
      {parsed.tags.map((t, idx) => (
        <span key={idx} className="tg-chip-enter rounded-md bg-[var(--bg-surface-muted)] px-1.5 py-0.5 font-medium text-[var(--text-secondary)]">
          #{t}
        </span>
      ))}
    </div>
  );
}
