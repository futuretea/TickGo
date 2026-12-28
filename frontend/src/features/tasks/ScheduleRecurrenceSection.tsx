import { useEffect, useId, useState } from "react";
import type { TaskDetail, TaskUpdateInput } from "../../generated/mygo";
import { RepeatIcon } from "../../components/Icons";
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
  const activeDateStr = msToDateInput(detail.dueAtMs);
  return (
    <div className="space-y-1.5">
      <div className="flex items-center justify-between">
        <label htmlFor={dueDateId} className="text-[11px] font-medium text-[var(--text-secondary)]">
          截止日期
        </label>
        {detail.dueAtMs && (
          <button type="button" onClick={() => void onUpdateTask(detail.id, { clearDue: true })} className="min-h-8 rounded-md px-2 text-xs font-medium text-[var(--text-secondary)] transition-colors hover:bg-[var(--status-danger-soft)] hover:text-[var(--status-danger-text)]">
            清除
          </button>
        )}
      </div>
      <div className="flex flex-wrap items-center gap-1.5">
        <div className="inline-flex rounded-lg bg-[var(--bg-surface-muted)] p-0.5">
          {QUICK_DATES.map((btn) => {
            const target = msToDateInput(endOfDayMs(btn.offset));
            const selected = activeDateStr === target;
            return (
              <button
                key={btn.label}
                type="button"
                aria-pressed={selected}
                onClick={() => void onUpdateTask(detail.id, { dueAtMs: endOfDayMs(btn.offset), dueAllDay: true })}
                className={`min-h-8 rounded-md px-2.5 py-1 text-xs font-medium transition-colors ${
                  selected
                    ? "bg-[var(--bg-surface)] text-[var(--accent-text)] shadow-[var(--shadow-control)]"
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
            const ms = dateInputToMs(e.target.value);
            void onUpdateTask(detail.id, ms ? { dueAtMs: ms, dueAllDay: true } : { clearDue: true });
          }}
          className="tg-input min-h-9 min-w-0 flex-1 rounded-lg px-2 py-1 text-xs tabular-nums"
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
          <button type="button" onClick={() => void onUpdateTask(detail.id, { clearRemind: true })} className="min-h-8 rounded-md px-2 text-xs font-medium text-[var(--text-secondary)] transition-colors hover:bg-[var(--status-danger-soft)] hover:text-[var(--status-danger-text)]">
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
        className="tg-input min-h-10 w-full rounded-lg px-2.5 py-1.5 text-xs tabular-nums"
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
          className="tg-input min-h-9 min-w-0 flex-1 rounded-lg px-2.5 py-1.5 text-xs"
        >
          <option value="">不重复</option>
          <option value="daily">按天重复</option>
          <option value="weekly">按周重复</option>
          <option value="monthly">按月重复</option>
          <option value="yearly">按年重复</option>
        </select>
        {recurrence && (
          <label htmlFor={intervalId} className="inline-flex items-center gap-1.5 text-xs text-[var(--text-secondary)]">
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
              className="tg-input min-h-9 w-16 rounded-lg px-2 py-1 text-xs tabular-nums"
            />
          </label>
        )}
      </div>
    </div>
  );
}

export function ScheduleRecurrenceSection({ detail, onUpdateTask }: ScheduleRecurrenceSectionProps) {
  return (
    <div className="space-y-3">
      <DueDateField detail={detail} onUpdateTask={onUpdateTask} />
      <RemindField detail={detail} onUpdateTask={onUpdateTask} />
      <RecurrenceField detail={detail} onUpdateTask={onUpdateTask} />
    </div>
  );
}
