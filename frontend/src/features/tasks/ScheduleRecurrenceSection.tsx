import { useEffect, useId, useState } from "react";
import type { TaskDetail, TaskUpdateInput } from "../../generated/mygo";
import { ClockIcon, RepeatIcon } from "../../components/Icons";
import { SlidingPill } from "../../components/SlidingIndicator";
import { useBufferedTemporalInput } from "../../hooks/useBufferedTemporalInput";
import { useSlidingIndicator } from "../../hooks/useSlidingIndicator";
import {
  dateInputToMs,
  dateTimeLocalToMs,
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
  applySameDayReminderShift,
  buildReminderQuickPresets,
  computeReminderSyncState,
  formatReminderShiftToast,
} from "../../lib/schedulePatch";
import {
  buildTimeBlockPatch,
  DEFAULT_TIME_BLOCK_MINUTES,
  formatDurationLabel,
  hasTimeBlock,
  msToTimeInput,
  TIME_BLOCK_DURATION_OPTIONS,
} from "../../lib/timeBlock";

type UpdateTaskFn = (id: string, patch: TaskUpdateInput, opts?: { successToast?: string }) => Promise<boolean>;

interface ScheduleRecurrenceSectionProps {
  detail: TaskDetail;
  onUpdateTask: UpdateTaskFn;
}

function submitWithSameDayReminder(
  detail: TaskDetail,
  basePatch: TaskUpdateInput,
  onUpdateTask: UpdateTaskFn
): Promise<boolean> {
  const shifted = applySameDayReminderShift(detail, basePatch);
  if (shifted.reminderShiftedToMs) {
    return onUpdateTask(detail.id, shifted.patch, {
      successToast: formatReminderShiftToast(shifted.reminderShiftedToMs),
    });
  }
  return onUpdateTask(detail.id, shifted.patch);
}

const QUICK_DATES = [
  { label: "今天", offset: 0, title: "设为今天" },
  { label: "明天", offset: 1, title: "设为明天" },
  { label: "下周", offset: 7, title: "设为 7 天后" },
];

const WEEKDAYS_ZH = ["周日", "周一", "周二", "周三", "周四", "周五", "周六"] as const;

function formatReadableDateLabel(dateKey: string): string | null {
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(dateKey);
  if (!m) return null;
  const d = new Date(Number(m[1]), Number(m[2]) - 1, Number(m[3]));
  if (Number.isNaN(d.getTime())) return null;
  return `${m[1]}年${Number(m[2])}月${Number(m[3])}日 ${WEEKDAYS_ZH[d.getDay()]}`;
}

function QuickDateButtons({
  detailId,
  activeQuick,
  onPickOffset,
}: {
  detailId: string;
  activeQuick: string | null;
  onPickOffset: (offset: number) => void;
}) {
  const slider = useSlidingIndicator(activeQuick, detailId);
  return (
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
            title={btn.title}
            onClick={() => onPickOffset(btn.offset)}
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
  );
}

function DueDateField({ detail, onUpdateTask }: ScheduleRecurrenceSectionProps) {
  const dueDateId = useId();
  const activeBlock = hasTimeBlock(detail);
  const sourceMs = activeBlock ? detail.startAtMs : detail.dueAtMs;
  const activeDateStr = msToDateInput(sourceMs);
  const readableDate = formatReadableDateLabel(activeDateStr);
  const activeQuick = QUICK_DATES.find((btn) => activeDateStr === msToDateInput(endOfDayMs(btn.offset)))?.label ?? null;
  const dueInput = useBufferedTemporalInput({
    committedValue: activeDateStr,
    syncKey: `${detail.id}:${sourceMs ?? ""}`,
    isValid: (raw) => buildDueDateChangePatch(detail, raw) !== null,
    onCommit: (raw) => {
      if (!raw) return onUpdateTask(detail.id, { clearDue: true });
      const patch = buildDueDateChangePatch(detail, raw);
      return patch ? submitWithSameDayReminder(detail, patch, onUpdateTask) : false;
    },
  });

  const handlePickOffset = (offset: number) => {
    dueInput.reset();
    const patch = buildDueDateChangePatch(detail, msToDateInput(endOfDayMs(offset)));
    if (patch) void submitWithSameDayReminder(detail, patch, onUpdateTask);
  };

  return (
    <div className="space-y-1.5">
      <div className="flex items-center justify-between gap-2">
        <div className="flex min-w-0 items-center gap-2">
          <label htmlFor={dueDateId} className="shrink-0 text-[11px] font-medium text-[var(--text-secondary)]">
            截止日期
          </label>
          {readableDate && (
            <span className="truncate text-[11px] font-medium tabular-nums text-[var(--text-tertiary)]">
              {readableDate}
            </span>
          )}
        </div>
        {(detail.dueAtMs || activeBlock) && (
          <button
            type="button"
            onClick={() => {
              dueInput.reset();
              void onUpdateTask(detail.id, { clearDue: true });
            }}
            className="tg-pressable min-h-10 rounded-md px-2.5 text-xs font-medium text-[var(--text-secondary)] hover:bg-[var(--status-danger-soft)] hover:text-[var(--status-danger-text)] lg:min-h-8 lg:px-2"
          >
            清除
          </button>
        )}
      </div>
      <div className="flex flex-wrap items-center gap-1.5">
        <QuickDateButtons detailId={detail.id} activeQuick={activeQuick} onPickOffset={handlePickOffset} />
        <input
          id={dueDateId}
          type="date"
          name="dueDate"
          min="1970-01-01"
          max="9999-12-31"
          value={dueInput.value}
          onChange={dueInput.onChange}
          onBlur={dueInput.onBlur}
          className="tg-input min-h-10 min-w-0 flex-1 rounded-lg px-2 py-1 text-xs tabular-nums lg:min-h-9"
        />
      </div>
    </div>
  );
}

function ReminderPresetChips({
  presets,
  onPick,
}: {
  presets: ReturnType<typeof buildReminderQuickPresets>;
  onPick: (ms: number) => void;
}) {
  return (
    <div className="flex flex-wrap items-center gap-1.5">
      {presets.map((preset) => (
        <button
          key={preset.id}
          type="button"
          onClick={() => onPick(preset.remindAtMs)}
          className="tg-btn-secondary min-h-10 rounded-lg px-2.5 py-1 text-[11px] font-medium lg:min-h-7 lg:px-2"
        >
          {preset.label}
        </button>
      ))}
    </div>
  );
}

function ReminderSyncNotice({
  syncState,
  onSync,
}: {
  syncState: ReturnType<typeof computeReminderSyncState>;
  onSync: (ms: number) => void;
}) {
  if (syncState.status === "out_of_sync") {
    return (
      <div
        role="status"
        className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-amber-500/30 bg-[var(--status-warning-soft)] px-2.5 py-1.5 text-[11px] text-[var(--status-warning-text)]"
      >
        <span>{syncState.isExpired ? "提醒日期与当前排期不一致（该提醒时间已过）" : "提醒日期与当前排期不一致"}</span>
        {syncState.suggestedMs && syncState.suggestedLabel && (
          <button
            type="button"
            onClick={() => onSync(syncState.suggestedMs!)}
            className="min-h-10 rounded-md bg-[var(--bg-surface)] px-2.5 py-0.5 font-medium text-[var(--accent-text)] shadow-[var(--shadow-control)] hover:bg-[var(--bg-hover)] lg:min-h-8 lg:px-2"
          >
            同步至 {syncState.suggestedLabel}
          </button>
        )}
      </div>
    );
  }
  if (syncState.status === "expired") {
    return <p className="text-[11px] text-[var(--status-warning-text)]">该提醒时间已过，可点击上方预设重新设定。</p>;
  }
  return (
    <p className="text-[11px] text-[var(--text-tertiary)]">
      应用运行时按本机时间触发系统通知，独立于日历时间块。
    </p>
  );
}

function RemindField({ detail, onUpdateTask }: ScheduleRecurrenceSectionProps) {
  const remindId = useId();
  const presets = buildReminderQuickPresets(detail);
  const syncState = computeReminderSyncState(detail);
  const remindInput = useBufferedTemporalInput({
    committedValue: msToDateTimeLocal(detail.remindAtMs),
    syncKey: `${detail.id}:${detail.remindAtMs ?? ""}`,
    isValid: (raw) => dateTimeLocalToMs(raw) !== undefined,
    onCommit: (raw) => {
      if (!raw) return onUpdateTask(detail.id, { clearRemind: true });
      const ms = dateTimeLocalToMs(raw);
      return ms !== undefined ? onUpdateTask(detail.id, { remindAtMs: ms }) : false;
    },
  });

  const applyReminderMs = (ms: number) => {
    remindInput.reset();
    void onUpdateTask(detail.id, { remindAtMs: ms });
  };

  return (
    <div className="space-y-1.5">
      <div className="flex items-center justify-between">
        <label htmlFor={remindId} className="text-[11px] font-medium text-[var(--text-secondary)]">
          本地提醒时间
        </label>
        {detail.remindAtMs && (
          <button
            type="button"
            onClick={() => {
              remindInput.reset();
              void onUpdateTask(detail.id, { clearRemind: true });
            }}
            className="min-h-10 rounded-md px-2.5 text-xs font-medium text-[var(--text-secondary)] transition-colors hover:bg-[var(--status-danger-soft)] hover:text-[var(--status-danger-text)] lg:min-h-8 lg:px-2"
          >
            清除
          </button>
        )}
      </div>
      <ReminderPresetChips presets={presets} onPick={applyReminderMs} />
      <input
        id={remindId}
        type="datetime-local"
        name="remindAt"
        min="1970-01-01T00:00"
        max="9999-12-31T23:59"
        value={remindInput.value}
        onChange={remindInput.onChange}
        onBlur={remindInput.onBlur}
        className="tg-input min-h-10 w-full rounded-lg px-2.5 py-1.5 text-xs tabular-nums lg:min-h-9"
      />
      <ReminderSyncNotice syncState={syncState} onSync={applyReminderMs} />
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

const TIME_INPUT_RE = /^([01]\d|2[0-3]):([0-5]\d)(?::[0-5]\d)?$/;

export function buildDetailTimeBlockPatch(dateKey: string, timeStr: string, durationMin: number): TaskUpdateInput | null {
  const m = TIME_INPUT_RE.exec(timeStr.trim());
  if (!m) return null;
  return buildTimeBlockPatch(dateKey, Number(m[1]), Number(m[2]), durationMin);
}

export function buildDueDateChangePatch(detail: TaskDetail, targetDateKey: string): TaskUpdateInput | null {
  if (hasTimeBlock(detail) && detail.startAtMs) {
    return buildDetailTimeBlockPatch(targetDateKey, msToTimeInput(detail.startAtMs), detail.durationMin ?? DEFAULT_TIME_BLOCK_MINUTES);
  }
  const ms = dateInputToMs(targetDateKey);
  return ms !== undefined ? { dueAtMs: ms, dueAllDay: true } : null;
}

function buildClearTimeBlockPatch(dateKey: string): TaskUpdateInput {
  const dueAtMs = dateInputToMs(dateKey);
  return dueAtMs ? { clearTimeBlock: true, dueAtMs, dueAllDay: true } : { clearTimeBlock: true };
}

function commitTimeBlockChange(
  detail: TaskDetail,
  activeBlock: boolean,
  dateKey: string,
  durationMin: number,
  raw: string,
  onUpdateTask: UpdateTaskFn
): Promise<boolean> | boolean {
  if (!raw) {
    return activeBlock ? onUpdateTask(detail.id, buildClearTimeBlockPatch(dateKey)) : true;
  }
  const patch = buildDetailTimeBlockPatch(dateKey, raw, durationMin);
  return patch ? submitWithSameDayReminder(detail, patch, onUpdateTask) : false;
}

function TimeBlockField({ detail, onUpdateTask }: ScheduleRecurrenceSectionProps) {
  const startId = useId();
  const durId = useId();
  const activeBlock = hasTimeBlock(detail);
  const dateKey = msToDateInput(activeBlock ? detail.startAtMs : detail.dueAtMs) || msToDateInput(endOfDayMs(0));
  const timeValue = activeBlock ? msToTimeInput(detail.startAtMs) : "";
  const currentDur = detail.durationMin || DEFAULT_TIME_BLOCK_MINUTES;
  const hasCustomDur = activeBlock && !TIME_BLOCK_DURATION_OPTIONS.some((o) => o.minutes === currentDur);
  const timeInput = useBufferedTemporalInput({
    committedValue: timeValue,
    syncKey: `${detail.id}:${activeBlock ? (detail.startAtMs ?? "") : ""}`,
    isValid: (raw) => buildDetailTimeBlockPatch(dateKey, raw, currentDur) !== null,
    onCommit: (raw) => commitTimeBlockChange(detail, activeBlock, dateKey, currentDur, raw, onUpdateTask),
  });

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
            onClick={() => {
              timeInput.reset();
              void onUpdateTask(detail.id, buildClearTimeBlockPatch(dateKey));
            }}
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
          value={timeInput.value}
          onChange={timeInput.onChange}
          onBlur={timeInput.onBlur}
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
      <p className="text-[11px] text-[var(--text-tertiary)]">
        {activeBlock
          ? "点击上方「清除」截止日期会同时清除时间块；「清除时段」仅退回全天。"
          : "先选择开始时间即可调整时长并排入日历周时间轴；未设截止日期时默认排入今天。"}
      </p>
    </div>
  );
}

type DisclosureField = "timeBlock" | "remind" | "recurrence";

const DISCLOSURE_TRIGGERS: Array<{ key: DisclosureField; label: string }> = [
  { key: "timeBlock", label: "+ 时间块" },
  { key: "remind", label: "+ 提醒" },
  { key: "recurrence", label: "+ 重复" },
];

function CollapsedScheduleTriggers({
  visible,
  onOpen,
}: {
  visible: Record<DisclosureField, boolean>;
  onOpen: (field: DisclosureField) => void;
}) {
  const collapsed = DISCLOSURE_TRIGGERS.filter((item) => !visible[item.key]);
  if (collapsed.length === 0) return null;
  return (
    <div className="flex flex-wrap items-center gap-1.5 pt-0.5">
      {collapsed.map((item) => (
        <button
          key={item.key}
          type="button"
          onClick={() => onOpen(item.key)}
          className="tg-btn-secondary min-h-10 rounded-lg px-2.5 py-1 text-xs font-medium text-[var(--text-secondary)] lg:min-h-7"
        >
          {item.label}
        </button>
      ))}
    </div>
  );
}

export function ScheduleRecurrenceSection({ detail, onUpdateTask }: ScheduleRecurrenceSectionProps) {
  const [expanded, setExpanded] = useState<{ taskId: string; fields: Record<DisclosureField, boolean> }>({
    taskId: detail.id,
    fields: { timeBlock: false, remind: false, recurrence: false },
  });
  const activeExpanded = expanded.taskId === detail.id ? expanded.fields : null;
  const visible: Record<DisclosureField, boolean> = {
    timeBlock: hasTimeBlock(detail) || Boolean(activeExpanded?.timeBlock),
    remind: Boolean(detail.remindAtMs) || Boolean(activeExpanded?.remind),
    recurrence: Boolean(detail.recurrenceRule) || Boolean(activeExpanded?.recurrence),
  };

  const openField = (field: DisclosureField) => {
    setExpanded((prev) => {
      const base = prev.taskId === detail.id ? prev.fields : { timeBlock: false, remind: false, recurrence: false };
      return { taskId: detail.id, fields: { ...base, [field]: true } };
    });
  };

  return (
    <div className="space-y-2.5">
      <DueDateField detail={detail} onUpdateTask={onUpdateTask} />
      <CollapsedScheduleTriggers visible={visible} onOpen={openField} />
      {visible.timeBlock && <TimeBlockField detail={detail} onUpdateTask={onUpdateTask} />}
      {visible.remind && <RemindField detail={detail} onUpdateTask={onUpdateTask} />}
      {visible.recurrence && <RecurrenceField detail={detail} onUpdateTask={onUpdateTask} />}
    </div>
  );
}
