import { useEffect, useId, useState } from "react";
import type { TaskDetail, TaskUpdateInput } from "../../generated/mygo";
import { RepeatIcon } from "../../components/Icons";
import {
  dateInputToMs,
  encodeRecurrenceRule,
  endOfDayMs,
  formatRecurrenceLabel,
  msToDateInput,
  msToDateTimeLocal,
  parseRecurrenceRule,
  type RecurrenceRuleObj,
} from "../../lib/format";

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
  return (
    <div className="space-y-2">
      <div className="flex items-center justify-between">
        <label htmlFor={dueDateId} className="text-xs font-medium text-slate-600 dark:text-slate-400">
          截止日期
        </label>
        {detail.dueAtMs && (
          <button type="button" onClick={() => void onUpdateTask(detail.id, { clearDue: true })} className="min-h-8 rounded-md px-2 text-xs font-medium text-slate-600 transition-colors hover:bg-slate-100 hover:text-rose-700 dark:text-slate-400 dark:hover:bg-slate-800 dark:hover:text-rose-300">
            清除
          </button>
        )}
      </div>
      <div className="flex flex-wrap items-center gap-1.5">
        {QUICK_DATES.map((btn) => (
          <button key={btn.label} type="button" onClick={() => void onUpdateTask(detail.id, { dueAtMs: endOfDayMs(btn.offset), dueAllDay: true })} className="min-h-9 rounded-lg border border-slate-200 bg-white px-2.5 py-1 text-xs font-medium text-slate-700 transition-colors hover:bg-slate-100 active:bg-slate-200 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-200 dark:hover:bg-slate-800">
            {btn.label}
          </button>
        ))}
        <input
          id={dueDateId}
          type="date"
          name="dueDate"
          value={msToDateInput(detail.dueAtMs)}
          onChange={(e) => {
            const ms = dateInputToMs(e.target.value);
            void onUpdateTask(detail.id, ms ? { dueAtMs: ms, dueAllDay: true } : { clearDue: true });
          }}
          className="min-h-9 rounded-lg border border-slate-200 bg-white px-2 py-1 text-xs text-slate-900 focus-visible:ring-2 focus-visible:ring-indigo-500 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-100"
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
        <label htmlFor={remindId} className="text-xs font-medium text-slate-600 dark:text-slate-400">
          本地提醒时间
        </label>
        {detail.remindAtMs && (
          <button type="button" onClick={() => void onUpdateTask(detail.id, { clearRemind: true })} className="min-h-8 rounded-md px-2 text-xs font-medium text-slate-600 transition-colors hover:bg-slate-100 hover:text-rose-700 dark:text-slate-400 dark:hover:bg-slate-800 dark:hover:text-rose-300">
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
        className="min-h-10 w-full rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 text-xs text-slate-900 focus-visible:ring-2 focus-visible:ring-indigo-500 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-100"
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
        <label htmlFor={recurrenceId} className="inline-flex items-center gap-1 text-xs font-medium text-slate-600 dark:text-slate-400">
          <RepeatIcon className="h-3.5 w-3.5" />
          <span>重复规则</span>
        </label>
        {recurrenceLabel && <span className="text-xs font-medium text-indigo-700 dark:text-indigo-300">{recurrenceLabel}</span>}
      </div>
      <div className="flex flex-wrap items-center gap-2">
        <select id={recurrenceId} name="recurrenceFreq" value={recurrence?.freq ?? ""} onChange={(e) => void onUpdateTask(detail.id, buildFreqPatch(detail, recurrence, e.target.value))} className="min-h-9 min-w-0 flex-1 rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 text-xs text-slate-900 focus-visible:ring-2 focus-visible:ring-indigo-500 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-100">
          <option value="">不重复</option>
          <option value="daily">按天重复</option>
          <option value="weekly">按周重复</option>
          <option value="monthly">按月重复</option>
          <option value="yearly">按年重复</option>
        </select>
        {recurrence && (
          <label htmlFor={intervalId} className="inline-flex items-center gap-1.5 text-xs text-slate-600 dark:text-slate-400">
            <span>间隔</span>
            <input id={intervalId} type="number" name="recurrenceInterval" inputMode="numeric" min={1} max={365} value={intervalDraft} onChange={(e) => setIntervalDraft(e.target.value)} onBlur={commitInterval} onKeyDown={(e) => { if (e.key === "Enter") { e.preventDefault(); e.currentTarget.blur(); } }} className="min-h-9 w-16 rounded-lg border border-slate-200 bg-white px-2 py-1 text-xs tabular-nums text-slate-900 focus-visible:ring-2 focus-visible:ring-indigo-500 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-100" />
          </label>
        )}
      </div>
    </div>
  );
}

export function ScheduleRecurrenceSection({ detail, onUpdateTask }: ScheduleRecurrenceSectionProps) {
  return (
    <div className="space-y-4">
      <DueDateField detail={detail} onUpdateTask={onUpdateTask} />
      <RemindField detail={detail} onUpdateTask={onUpdateTask} />
      <RecurrenceField detail={detail} onUpdateTask={onUpdateTask} />
    </div>
  );
}
