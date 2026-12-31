import { useEffect, useRef, useState, type RefObject } from "react";
import type { Priority } from "../../generated/mygo";
import { endOfDayMs } from "../../lib/date";
import { PRIORITY_LIST, priorityMeta } from "../../lib/taskMeta";
import type { QuickAddContextDefaults } from "../../lib/types";

export type DraftDueMode = "default" | "today" | "tomorrow" | "nextWeek" | "none";

export function buildQuickAddOverrides(priority: Priority, dueMode: DraftDueMode): QuickAddContextDefaults {
  const overrides: QuickAddContextDefaults = { defaultPriority: priority };
  if (dueMode === "today") return { ...overrides, defaultDueAtMs: endOfDayMs(0), defaultDueAllDay: true };
  if (dueMode === "tomorrow") return { ...overrides, defaultDueAtMs: endOfDayMs(1), defaultDueAllDay: true };
  if (dueMode === "nextWeek") return { ...overrides, defaultDueAtMs: endOfDayMs(7), defaultDueAllDay: true };
  if (dueMode === "none") return { ...overrides, defaultDueAtMs: undefined, defaultDueAllDay: false };
  return overrides;
}

const PRIORITY_DOT: Record<Priority, string> = {
  3: "bg-rose-500",
  2: "bg-amber-500",
  1: "bg-sky-500",
  0: "bg-[var(--text-tertiary)]",
};

const DUE_OPTIONS: Array<{ mode: Exclude<DraftDueMode, "default">; label: string; hint?: string }> = [
  { mode: "today", label: "今天" },
  { mode: "tomorrow", label: "明天" },
  { mode: "nextWeek", label: "下周", hint: "7 天后" },
  { mode: "none", label: "不设日期" },
];

function resolveEffectiveDueMode(dueMode: DraftDueMode, isTodayView: boolean): Exclude<DraftDueMode, "default"> {
  if (dueMode !== "default") return dueMode;
  return isTodayView ? "today" : "none";
}

function resolveDueChip(dueMode: DraftDueMode, isTodayView: boolean): { label: string; active: boolean } {
  const effective = resolveEffectiveDueMode(dueMode, isTodayView);
  if (effective === "today") return { label: "今天", active: true };
  if (effective === "tomorrow") return { label: "明天", active: true };
  if (effective === "nextWeek") return { label: "下周", active: true };
  return { label: "日期", active: false };
}

function PriorityMenuPicker({
  draftPriority,
  open,
  triggerRef,
  onToggle,
  onSelect,
}: {
  draftPriority: Priority;
  open: boolean;
  triggerRef: RefObject<HTMLButtonElement | null>;
  onToggle: () => void;
  onSelect: (priority: Priority) => void;
}) {
  const prioMeta = priorityMeta(draftPriority);
  return (
    <div className="relative">
      <button
        ref={triggerRef}
        type="button"
        onClick={onToggle}
        aria-haspopup="menu"
        aria-expanded={open}
        aria-label={`优先级：${prioMeta.label}，点击选择`}
        title={`优先级：${prioMeta.label}（${prioMeta.quadrantLabel}）`}
        className={`tg-pressable inline-flex min-h-10 min-w-10 shrink-0 items-center gap-1 rounded-lg px-2.5 text-xs font-medium hover:brightness-95 dark:hover:brightness-110 ${prioMeta.badgeBg}`}
      >
        <span aria-hidden="true" className={`h-1.5 w-1.5 shrink-0 rounded-full ${PRIORITY_DOT[draftPriority]}`} />
        <span>{draftPriority === 0 ? "优先级" : prioMeta.shortLabel}</span>
        <span aria-hidden="true" className="text-[10px] opacity-70">▾</span>
      </button>
      {open && (
        <div
          role="menu"
          aria-label="选择优先级与象限"
          className="tg-panel-enter absolute top-full right-0 z-30 mt-1.5 w-52 rounded-xl border border-[var(--border-default)] bg-[var(--bg-surface)] p-1 shadow-[var(--shadow-floating)]"
        >
          {PRIORITY_LIST.map((p) => {
            const selected = draftPriority === p.value;
            return (
              <button
                key={p.value}
                type="button"
                role="menuitemradio"
                aria-checked={selected}
                onClick={() => onSelect(p.value)}
                className={`flex w-full items-center justify-between gap-2 rounded-lg px-2.5 py-2 text-left text-xs transition-colors ${
                  selected
                    ? "bg-[var(--accent-soft)] font-medium text-[var(--accent-text)]"
                    : "text-[var(--text-primary)] hover:bg-[var(--bg-hover)]"
                }`}
              >
                <span className="flex min-w-0 items-center gap-2">
                  <span aria-hidden="true" className={`h-2 w-2 shrink-0 rounded-full ${PRIORITY_DOT[p.value]}`} />
                  <span className="font-mono text-[11px] font-semibold">{p.shortLabel}</span>
                  <span className="truncate text-[11px] text-[var(--text-secondary)]">{p.quadrantLabel}</span>
                </span>
                {selected && <span aria-hidden="true" className="shrink-0 text-[11px]">✓</span>}
              </button>
            );
          })}
        </div>
      )}
    </div>
  );
}

function DueMenuPicker({
  draftDueMode,
  isTodayView,
  open,
  triggerRef,
  onToggle,
  onSelect,
}: {
  draftDueMode: DraftDueMode;
  isTodayView: boolean;
  open: boolean;
  triggerRef: RefObject<HTMLButtonElement | null>;
  onToggle: () => void;
  onSelect: (mode: DraftDueMode) => void;
}) {
  const dueChip = resolveDueChip(draftDueMode, isTodayView);
  const effectiveDue = resolveEffectiveDueMode(draftDueMode, isTodayView);
  return (
    <div className="relative">
      <button
        ref={triggerRef}
        type="button"
        onClick={onToggle}
        aria-haspopup="menu"
        aria-expanded={open}
        aria-label={`默认截止日期：${dueChip.label}，点击选择`}
        title="选择默认截止日期"
        className={`tg-pressable inline-flex min-h-10 min-w-10 shrink-0 items-center gap-1 rounded-lg px-2.5 text-xs font-medium ${
          dueChip.active
            ? "bg-[var(--accent-soft)] text-[var(--accent-text)] hover:bg-[var(--accent-soft-hover)]"
            : "bg-[var(--bg-surface-muted)] text-[var(--text-secondary)] hover:bg-[var(--bg-active)]"
        }`}
      >
        <span>{dueChip.label}</span>
        <span aria-hidden="true" className="text-[10px] opacity-70">▾</span>
      </button>
      {open && (
        <div
          role="menu"
          aria-label="选择默认截止日期"
          className="tg-panel-enter absolute top-full right-0 z-30 mt-1.5 w-44 rounded-xl border border-[var(--border-default)] bg-[var(--bg-surface)] p-1 shadow-[var(--shadow-floating)]"
        >
          {DUE_OPTIONS.map((opt) => {
            const selected = effectiveDue === opt.mode;
            return (
              <button
                key={opt.mode}
                type="button"
                role="menuitemradio"
                aria-checked={selected}
                onClick={() => onSelect(opt.mode)}
                className={`flex w-full items-center justify-between gap-2 rounded-lg px-2.5 py-2 text-left text-xs transition-colors ${
                  selected
                    ? "bg-[var(--accent-soft)] font-medium text-[var(--accent-text)]"
                    : "text-[var(--text-primary)] hover:bg-[var(--bg-hover)]"
                }`}
              >
                <span className="flex items-center gap-1.5">
                  <span>{opt.label}</span>
                  {opt.hint && <span className="text-[11px] text-[var(--text-tertiary)]">{opt.hint}</span>}
                </span>
                {selected && <span aria-hidden="true" className="shrink-0 text-[11px]">✓</span>}
              </button>
            );
          })}
        </div>
      )}
    </div>
  );
}

interface QuickAddPickersProps {
  draftPriority: Priority;
  draftDueMode: DraftDueMode;
  isTodayView: boolean;
  canSubmit: boolean;
  submitting: boolean;
  onSelectPriority: (priority: Priority) => void;
  onSelectDueMode: (mode: DraftDueMode) => void;
}

export function QuickAddPickers({
  draftPriority,
  draftDueMode,
  isTodayView,
  canSubmit,
  submitting,
  onSelectPriority,
  onSelectDueMode,
}: QuickAddPickersProps) {
  const [openMenu, setOpenMenu] = useState<"priority" | "due" | null>(null);
  const containerRef = useRef<HTMLDivElement>(null);
  const priorityBtnRef = useRef<HTMLButtonElement>(null);
  const dueBtnRef = useRef<HTMLButtonElement>(null);

  useEffect(() => {
    if (!openMenu) return;
    const onPointerDown = (e: MouseEvent) => {
      if (!containerRef.current?.contains(e.target as Node)) setOpenMenu(null);
    };
    document.addEventListener("mousedown", onPointerDown);
    return () => document.removeEventListener("mousedown", onPointerDown);
  }, [openMenu]);

  const handleMenuKeyDown = (e: React.KeyboardEvent) => {
    if (e.key === "Escape" && openMenu) {
      e.preventDefault();
      e.stopPropagation();
      const targetBtn = openMenu === "priority" ? priorityBtnRef.current : dueBtnRef.current;
      setOpenMenu(null);
      targetBtn?.focus();
    }
  };

  return (
    <div ref={containerRef} onKeyDown={handleMenuKeyDown} className="relative flex shrink-0 items-center gap-1.5">
      <PriorityMenuPicker
        draftPriority={draftPriority}
        open={openMenu === "priority"}
        triggerRef={priorityBtnRef}
        onToggle={() => setOpenMenu((m) => (m === "priority" ? null : "priority"))}
        onSelect={(p) => { onSelectPriority(p); setOpenMenu(null); }}
      />
      <DueMenuPicker
        draftDueMode={draftDueMode}
        isTodayView={isTodayView}
        open={openMenu === "due"}
        triggerRef={dueBtnRef}
        onToggle={() => setOpenMenu((m) => (m === "due" ? null : "due"))}
        onSelect={(mode) => { onSelectDueMode(mode); setOpenMenu(null); }}
      />
      {canSubmit && (
        <button type="submit" disabled={submitting} className="tg-btn-primary tg-chip-enter min-h-10 min-w-10 shrink-0 rounded-lg px-3.5 text-xs font-medium disabled:opacity-50">
          {submitting ? "添加中…" : "添加"}
        </button>
      )}
    </div>
  );
}
