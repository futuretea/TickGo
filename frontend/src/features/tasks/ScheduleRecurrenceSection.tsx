import { useEffect, useId, useState } from "react";
import type { TaskDetail, TaskUpdateInput } from "../../generated/mygo";
import { ClockIcon, RepeatIcon } from "../../components/Icons";
import { SlidingPill } from "../../components/SlidingIndicator";
import { useSlidingIndicator } from "../../hooks/useSlidingIndicator";
import {
  dateInputToMs,
  endOfDayMs,
  msToDateInput,
  msToDateTimeLocal,
} from "../../lib/date";
import {
  encodeRecurrenceRule,
  formatRecurrenceLabel,
  parseRecurrenceRule,
  type RecurrenceRuleObj,
} from "../../lib/recurrence";
import {
  buildTimeBlockPatch,
  DEFAULT_TIME_BLOCK_MINUTES,
  formatDurationLabel,
  hasTimeBlock,
  msToTimeInput,
  TIME_BLOCK_DURATION_OPTIONS,
} from "../../lib/timeBlock";

interface ScheduleRecurrenceSectionProps {
  detail: TaskDetail;
  onUpdateTask: (id: string, patch: TaskUpdateInput) => Promise<boolean>;
}

const QUICK_DATES = [
  { label: "今天", offset: 0 },
  { label: "明天", offset: 1 },
  { label: "下周", offset: 7 },
];

function DueDateField({ detail, onUpdateTask }: ScheduleRecurrenceSectionProps) {
  const dueDateId = useId();
  const activeBlock = hasTimeBlock(detail);
  const activeDateStr = msToDateInput(activeBlock ? detail.startAtMs : detail.dueAtMs);
  const activeQuick = QUICK_DATES.find((btn) => activeDateStr === msToDateInput(endOfDayMs(btn.offset)))?.label ?? null;
  const slider = useSlidingIndicator(activeQuick, detail.id);

  return (
    <div className="space-y-1.5">
      <div className="flex items-center justify-between">
        <label htmlFor={dueDateId} className="text-[11px] font-medium text-[var(--text-secondary)]">
          截止日期
        </label>
        {(detail.dueAtMs || activeBlock) && (
          <button type="button" onClick={() => void onUpdateTask(detail.id, { clearDue: true })} className="tg-pressable min-h-10 rounded-md px-2.5 text-xs font-medium text-[var(--text-secondary)] hover:bg-[var(--status-danger-soft)] hover:text-[var(--status-danger-text)] lg:min-h-8 lg:px-2">
            清除
          </button>
        )}
      </div>
      <div className="flex flex-wrap items-center gap-1.5">
        <div ref={slider.containerRef} role="group" aria-label="快捷截止日期" className="relative inline-flex rounded-lg bg-[var(--bg-surface-muted)] p-0.5">
          <SlidingPill ready={slider.ready} style={slider.style} className="rounded-md" />
          {QUICK_DATES.map((btn) => {
            const selected = activeQuick === btn.label;
            return (
              <button
                key={btn.label}
                type="button"
                data-segment-key={btn.label}
                aria-pressed={selected}
                onClick={() => {
                  const targetKey = msToDateInput(endOfDayMs(btn.offset));
                  void onUpdateTask(detail.id, buildDueDateChangePatch(detail, targetKey));
                }}
                className={`relative z-10 min-h-10 rounded-md px-3 py-1 text-xs font-medium transition-colors duration-[var(--duration-fast)] lg:min-h-8 lg:px-2.5 ${
                  selected
                    ? `text-[var(--accent-text)] ${slider.ready ? "" : "bg-[var(--bg-surface)] shadow-[var(--shadow-control)]"}`
                    : "text-[var(--text-secondary)] hover:text-[var(--text-primary)]"
                }`}
              >
                {btn.label}
              </button>
            );
          })}
        </div>
        <input
          id={dueDateId}
          type="date"
          name="dueDate"
          value={activeDateStr}
          onChange={(e) => {
            void onUpdateTask(detail.id, e.target.value ? buildDueDateChangePatch(detail, e.target.value) : { clearDue: true });
          }}
          className="tg-input min-h-10 min-w-0 flex-1 rounded-lg px-2 py-1 text-xs tabular-nums lg:min-h-9"
        />
      </div>
    </div>
  );
}

function RemindField({ detail, onUpdateTask }: ScheduleRecurrenceSectionProps) {
  const remindId = useId();
  return (
    <div className="space-y-1.5">
      <div className="flex items-center justify-between">
        <label htmlFor={remindId} className="text-[11px] font-medium text-[var(--text-secondary)]">
          本地提醒时间
        </label>
        {detail.remindAtMs && (
          <button type="button" onClick={() => void onUpdateTask(detail.id, { clearRemind: true })} className="min-h-10 rounded-md px-2.5 text-xs font-medium text-[var(--text-secondary)] transition-colors hover:bg-[var(--status-danger-soft)] hover:text-[var(--status-danger-text)] lg:min-h-8 lg:px-2">
            清除
          </button>
        )}
      </div>
      <input
        id={remindId}
        type="datetime-local"
        name="remindAt"
        value={msToDateTimeLocal(detail.remindAtMs)}
        onChange={(e) => {
          if (!e.target.value) {
            void onUpdateTask(detail.id, { clearRemind: true });
            return;
          }
          const ms = new Date(e.target.value).getTime();
          if (!Number.isNaN(ms)) void onUpdateTask(detail.id, { remindAtMs: ms });
        }}
        className="tg-input min-h-10 w-full rounded-lg px-2.5 py-1.5 text-xs tabular-nums lg:min-h-9"
      />
    </div>
  );
}

function buildFreqPatch(detail: TaskDetail, current: RecurrenceRuleObj | null, freq: string): TaskUpdateInput {
  if (!freq) return { recurrenceRule: "" };
  const nextRule: RecurrenceRuleObj = {
    freq: freq as RecurrenceRuleObj["freq"],
    interval: current?.interval ?? 1,
    weekdays: freq === "weekly" ? current?.weekdays : undefined,
    untilMs: current?.untilMs,
  };
  const patch: TaskUpdateInput = { recurrenceRule: encodeRecurrenceRule(nextRule) };
  if (!detail.dueAtMs) {
    patch.dueAtMs = endOfDayMs(0);
    patch.dueAllDay = true;
  }
  return patch;
}

function RecurrenceField({ detail, onUpdateTask }: ScheduleRecurrenceSectionProps) {
  const recurrenceId = useId();
  const intervalId = useId();
  const recurrence = parseRecurrenceRule(detail.recurrenceRule);
  const recurrenceLabel = formatRecurrenceLabel(detail.recurrenceRule);
  const [intervalDraft, setIntervalDraft] = useState(String(recurrence?.interval ?? 1));

  useEffect(() => {
    setIntervalDraft(String(recurrence?.interval ?? 1));
  }, [detail.id, recurrence?.interval]);

  const commitInterval = () => {
    if (!recurrence) return;
    const parsed = Number.parseInt(intervalDraft, 10);
    const clamped = Number.isFinite(parsed) ? Math.min(365, Math.max(1, parsed)) : 1;
    setIntervalDraft(String(clamped));
    if (clamped !== recurrence.interval) {
      void onUpdateTask(detail.id, { recurrenceRule: encodeRecurrenceRule({ ...recurrence, interval: clamped }) });
    }
  };

  return (
    <div className="space-y-1.5">
      <div className="flex items-center justify-between">
        <label htmlFor={recurrenceId} className="inline-flex items-center gap-1 text-[11px] font-medium text-[var(--text-secondary)]">
          <RepeatIcon className="h-3.5 w-3.5" />
          <span>重复规则</span>
        </label>
        {recurrenceLabel && <span className="text-xs font-medium text-[var(--accent-text)]">{recurrenceLabel}</span>}
      </div>
      <div className="flex flex-wrap items-center gap-2">
        <select
          id={recurrenceId}
          name="recurrenceFreq"
          value={recurrence?.freq ?? ""}
          onChange={(e) => void onUpdateTask(detail.id, buildFreqPatch(detail, recurrence, e.target.value))}
          className="tg-input min-h-10 min-w-0 flex-1 rounded-lg px-2.5 py-1.5 text-xs lg:min-h-9"
        >
          <option value="">不重复</option>
          <option value="daily">按天重复</option>
          <option value="weekly">按周重复</option>
          <option value="monthly">按月重复</option>
          <option value="yearly">按年重复</option>
        </select>
        {recurrence && (
          <label htmlFor={intervalId} className="tg-chip-enter inline-flex items-center gap-1.5 text-xs text-[var(--text-secondary)]">
            <span>间隔</span>
            <input
              id={intervalId}
              type="number"
              name="recurrenceInterval"
              inputMode="numeric"
              min={1}
              max={365}
              value={intervalDraft}
              onChange={(e) => setIntervalDraft(e.target.value)}
              onBlur={commitInterval}
              onKeyDown={(e) => {
                if (e.key === "Enter") {
                  e.preventDefault();
                  e.currentTarget.blur();
                }
              }}
              className="tg-input min-h-10 w-16 rounded-lg px-2 py-1 text-xs tabular-nums lg:min-h-9"
            />
          </label>
        )}
      </div>
    </div>
  );
}

function buildDetailTimeBlockPatch(dateKey: string, timeStr: string, durationMin: number): TaskUpdateInput | null {
  const [hStr, mStr] = timeStr.split(":");
  const h = Number(hStr);
  const m = Number(mStr);
  if (!Number.isFinite(h) || !Number.isFinite(m)) return null;
  return buildTimeBlockPatch(dateKey, h, m, durationMin);
}

function buildDueDateChangePatch(detail: TaskDetail, targetDateKey: string): TaskUpdateInput {
  if (hasTimeBlock(detail) && detail.startAtMs) {
    const shifted = buildDetailTimeBlockPatch(targetDateKey, msToTimeInput(detail.startAtMs), detail.durationMin ?? DEFAULT_TIME_BLOCK_MINUTES);
    if (shifted) return shifted;
  }
  const ms = dateInputToMs(targetDateKey);
  return ms ? { dueAtMs: ms, dueAllDay: true } : { clearDue: true };
}

function buildClearTimeBlockPatch(dateKey: string): TaskUpdateInput {
  const dueAtMs = dateInputToMs(dateKey);
  return dueAtMs ? { clearTimeBlock: true, dueAtMs, dueAllDay: true } : { clearTimeBlock: true };
}

function TimeBlockField({ detail, onUpdateTask }: ScheduleRecurrenceSectionProps) {
  const startId = useId();
  const durId = useId();
  const activeBlock = hasTimeBlock(detail);
  const dateKey = msToDateInput(activeBlock ? detail.startAtMs : detail.dueAtMs) || msToDateInput(endOfDayMs(0));
  const timeValue = activeBlock ? msToTimeInput(detail.startAtMs) : "";
  const currentDur = detail.durationMin || DEFAULT_TIME_BLOCK_MINUTES;
  const hasCustomDur = activeBlock && !TIME_BLOCK_DURATION_OPTIONS.some((o) => o.minutes === currentDur);
  const clearTimeBlock = () => void onUpdateTask(detail.id, buildClearTimeBlockPatch(dateKey));

  const handleTimeChange = (raw: string) => {
    if (!raw) {
      if (activeBlock) clearTimeBlock();
      return;
    }
    const patch = buildDetailTimeBlockPatch(dateKey, raw, currentDur);
    if (patch) void onUpdateTask(detail.id, patch);
  };

  const handleDurationChange = (raw: string) => {
    const nextDur = Number(raw);
    if (!detail.startAtMs || !Number.isFinite(nextDur)) return;
    const patch = buildDetailTimeBlockPatch(dateKey, msToTimeInput(detail.startAtMs), nextDur);
    if (patch) void onUpdateTask(detail.id, patch);
  };

  return (
    <div className="space-y-1.5">
      <div className="flex items-center justify-between">
        <label htmlFor={startId} className="inline-flex items-center gap-1 text-[11px] font-medium text-[var(--text-secondary)]">
          <ClockIcon className="h-3.5 w-3.5" />
          <span>日历时间块</span>
        </label>
        {activeBlock && (
          <button
            type="button"
            onClick={clearTimeBlock}
            className="tg-pressable min-h-10 rounded-md px-2.5 text-xs font-medium text-[var(--text-secondary)] hover:bg-[var(--status-danger-soft)] hover:text-[var(--status-danger-text)] lg:min-h-8 lg:px-2"
          >
            清除时段
          </button>
        )}
      </div>
      <div className="grid grid-cols-2 gap-2">
        <input
          id={startId}
          type="time"
          name="timeBlockStart"
          aria-label="时间块开始时间"
          value={timeValue}
          onChange={(e) => handleTimeChange(e.target.value)}
          className="tg-input min-h-10 w-full rounded-lg px-2.5 py-1.5 text-xs tabular-nums lg:min-h-9"
        />
        <select
          id={durId}
          name="timeBlockDuration"
          aria-label="时间块时长"
          value={String(currentDur)}
          disabled={!activeBlock}
          onChange={(e) => handleDurationChange(e.target.value)}
          className="tg-input min-h-10 w-full rounded-lg px-2.5 py-1.5 text-xs disabled:opacity-50 lg:min-h-9"
        >
          {TIME_BLOCK_DURATION_OPTIONS.map((opt) => (
            <option key={opt.minutes} value={String(opt.minutes)}>{opt.label}</option>
          ))}
          {hasCustomDur && <option value={String(currentDur)}>{formatDurationLabel(currentDur)}</option>}
        </select>
      </div>
      {!activeBlock && (
        <p className="text-[11px] text-[var(--text-tertiary)]">
          先选择开始时间即可调整时长；未设截止日期时将默认排入今天。
        </p>
      )}
    </div>
  );
}

export function ScheduleRecurrenceSection({ detail, onUpdateTask }: ScheduleRecurrenceSectionProps) {
  return (
    <div className="space-y-2.5">
      <DueDateField detail={detail} onUpdateTask={onUpdateTask} />
      <TimeBlockField detail={detail} onUpdateTask={onUpdateTask} />
      <RemindField detail={detail} onUpdateTask={onUpdateTask} />
      <RecurrenceField detail={detail} onUpdateTask={onUpdateTask} />
    </div>
  );
}
