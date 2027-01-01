import { useEffect, useMemo, useState } from "react";
import type { FocusStats, Phase, Snapshot, State, Status as SyncStatus, TaskDetail, TaskView } from "../../generated/mygo";
import { SparklesIcon } from "../../components/Icons";
import { MobileSyncButton } from "../../components/MobileSyncButton";
import { SearchableTaskPicker, type SearchableTaskOption } from "../../components/SearchableTaskPicker";
import { SidebarToggleButton } from "../../components/SidebarToggleButton";
import { SlidingPill } from "../../components/SlidingIndicator";
import { useSlidingIndicator } from "../../hooks/useSlidingIndicator";
import { msToDateInput } from "../../lib/date";
import { getTaskScheduleDateKey } from "../../lib/timeBlock";
import { buildTaskTitleMap, FocusStatsSection } from "./FocusStatsSection";
import { LinkedFocusTaskCard } from "./LinkedFocusTaskCard";
import { TimerRing } from "./TimerRing";

interface PomodoroViewProps {
  snapshot: Snapshot | null;
  stats: FocusStats | null;
  tasks: TaskView[];
  knownTasks?: TaskView[];
  linkedDetail?: TaskDetail | null;
  syncStatus: SyncStatus | null;
  onStartFocus: (taskId: string, durationMin: number) => Promise<void>;
  onStartBreak: (longBreak: boolean) => Promise<void>;
  onPause: () => Promise<void>;
  onResume: () => Promise<void>;
  onStop: () => Promise<void>;
  onToggleComplete?: (id: string) => Promise<void>;
  onToggleSubtask?: (taskId: string, subtaskId: string) => Promise<void>;
  onOpenMobileDrawer: () => void;
  desktopSidebarCollapsed?: boolean;
  onExpandDesktopSidebar?: () => void;
  onOpenSync: () => void;
  aiEnabled?: boolean;
  onOpenAIReview?: () => void;
}

const PRESETS = [15, 25, 45];
const PHASE_LABELS: Record<Phase, string> = {
  focus: "番茄专注",
  short_break: "短休息",
  long_break: "长休息",
};

function computeTimerMetrics(snapshot: Snapshot | null, durationMin: number) {
  const state: State = snapshot?.state ?? "idle";
  const phase: Phase = snapshot?.phase ?? "focus";
  const isIdleFocus = state === "idle" && phase === "focus";
  const plannedSec = isIdleFocus ? durationMin * 60 : snapshot?.plannedSec || durationMin * 60;
  const remainingSec = isIdleFocus ? durationMin * 60 : snapshot?.remainingSec ?? durationMin * 60;
  const progress = state === "idle" ? 0 : plannedSec > 0 ? Math.min(1, Math.max(0, 1 - remainingSec / plannedSec)) : 0;
  const elapsedSec = Math.max(0, plannedSec - remainingSec);
  const stopLabel = phase !== "focus" ? "结束休息" : elapsedSec >= 60 ? "结束并记录" : "结束计时";
  return { state, phase, isBreakIdle: state === "idle" && phase !== "focus", remainingSec, progress, stopLabel };
}

function FocusTaskSelector({
  selectedTaskId,
  activeTodoTasks,
  onTaskChange,
}: {
  selectedTaskId: string;
  activeTodoTasks: TaskView[];
  onTaskChange: (id: string) => void;
}) {
  const [pickerOpen, setPickerOpen] = useState(false);
  const [query, setQuery] = useState("");
  const todayKey = msToDateInput(Date.now());
  const selectedTask = activeTodoTasks.find((t) => t.id === selectedTaskId);
  const options: SearchableTaskOption[] = useMemo(
    () =>
      activeTodoTasks.map((t) => {
        const key = getTaskScheduleDateKey(t);
        return {
          id: t.id,
          title: t.title,
          priority: t.priority,
          subtaskCount: t.subtaskCount,
          isToday: key === todayKey,
          isOverdue: Boolean(key && key < todayKey),
        };
      }),
    [activeTodoTasks, todayKey]
  );

  const closePicker = () => {
    setPickerOpen(false);
    setQuery("");
  };

  return (
    <div className="w-full space-y-2">
      <button
        type="button"
        aria-expanded={pickerOpen}
        aria-label={`关联专注任务：${selectedTask ? selectedTask.title : "自由专注"}`}
        onClick={() => setPickerOpen((v) => !v)}
        className="tg-input flex min-h-10 w-full items-center justify-between gap-2 rounded-xl px-3 py-2 text-left text-sm"
      >
        <span className={`truncate ${selectedTask ? "font-medium text-[var(--text-primary)]" : "text-[var(--text-secondary)]"}`}>
          {selectedTask ? selectedTask.title : "自由专注（不关联特定任务）"}
        </span>
        <span className="shrink-0 text-xs font-medium text-[var(--accent-text)]">
          {pickerOpen ? "收起" : selectedTask ? "更换" : "选择任务"}
        </span>
      </button>

      {pickerOpen && (
        <div className="tg-panel-enter rounded-xl border border-[var(--border-default)] bg-[var(--bg-canvas)] p-2.5">
          <SearchableTaskPicker
            options={options}
            selectedId={selectedTaskId}
            query={query}
            allowNone={true}
            noneLabel="自由专注（不关联特定任务）"
            canCancel={true}
            sortTodayFirst={true}
            searchPlaceholder="搜索任务标题（优先显示今日任务）…"
            searchAriaLabel="搜索专注任务"
            listboxAriaLabel="关联专注任务列表"
            onQueryChange={setQuery}
            onSelect={(id) => { onTaskChange(id); closePicker(); }}
            onSelectNone={() => { onTaskChange(""); closePicker(); }}
            onCancel={closePicker}
          />
        </div>
      )}
    </div>
  );
}

function FocusPresetSelector({
  durationMin,
  selectedTaskId,
  activeTodoTasks,
  onDurationChange,
  onTaskChange,
}: {
  durationMin: number;
  selectedTaskId: string;
  activeTodoTasks: TaskView[];
  onDurationChange: (m: number) => void;
  onTaskChange: (id: string) => void;
}) {
  const slider = useSlidingIndicator(String(durationMin));
  return (
    <div className="mb-5 flex w-full max-w-md flex-col items-center gap-3">
      <div ref={slider.containerRef} className="relative inline-flex rounded-xl bg-[var(--bg-surface-muted)] p-1" role="group" aria-label="选择专注时长">
        <SlidingPill ready={slider.ready} style={slider.style} className="rounded-lg" />
        {PRESETS.map((m) => {
          const active = durationMin === m;
          return (
            <button
              key={m}
              type="button"
              data-segment-key={String(m)}
              aria-pressed={active}
              onClick={() => onDurationChange(m)}
              className={`relative z-10 min-h-10 rounded-lg px-4 py-1.5 text-xs font-medium tabular-nums transition-colors duration-[var(--duration-fast)] md:min-h-9 ${
                active
                  ? `text-[var(--accent-text)] ${slider.ready ? "" : "bg-[var(--bg-surface)] shadow-[var(--shadow-control)]"}`
                  : "text-[var(--text-secondary)] hover:text-[var(--text-primary)]"
              }`}
            >
              {m} 分钟
            </button>
          );
        })}
      </div>
      <FocusTaskSelector selectedTaskId={selectedTaskId} activeTodoTasks={activeTodoTasks} onTaskChange={onTaskChange} />
    </div>
  );
}

function PomodoroActionControls({
  state,
  phase,
  isBreakIdle,
  busy,
  stopLabel,
  onStartFocus,
  onStartBreak,
  onPause,
  onResume,
  onStop,
}: {
  state: State;
  phase: Phase;
  isBreakIdle: boolean;
  busy: boolean;
  stopLabel: string;
  onStartFocus: () => void;
  onStartBreak: (longBreak: boolean) => void;
  onPause: () => void;
  onResume: () => void;
  onStop: () => void;
}) {
  const secondaryBtn = "tg-btn-secondary min-h-11 rounded-xl px-4 py-2.5 text-sm font-medium disabled:opacity-50";
  const stopBtn = "tg-pressable min-h-11 rounded-xl border border-[var(--status-danger-border)] bg-[var(--bg-surface)] px-5 py-2.5 text-sm font-medium text-[var(--status-danger-text)] hover:bg-[var(--status-danger-soft)] disabled:opacity-50";

  if (isBreakIdle) {
    return (
      <div className="flex w-full max-w-md flex-col gap-2.5 sm:flex-row sm:justify-center">
        <button type="button" disabled={busy} onClick={() => onStartBreak(phase === "long_break")} className="tg-pressable min-h-11 rounded-xl bg-emerald-700 px-6 py-2.5 text-sm font-semibold text-white shadow-[var(--shadow-control)] hover:bg-emerald-800 active:bg-emerald-900 disabled:opacity-50">
          {phase === "long_break" ? "开始长休 15 分钟" : "开始短休 5 分钟"}
        </button>
        <button type="button" disabled={busy} onClick={onStartFocus} className={secondaryBtn}>跳过休息，开始专注</button>
      </div>
    );
  }
  if (state === "idle") {
    return (
      <div className="flex w-full max-w-md flex-col gap-2.5 sm:flex-row sm:justify-center">
        <button type="button" disabled={busy} onClick={onStartFocus} className="tg-btn-primary min-h-11 rounded-xl px-6 py-2.5 text-sm font-semibold disabled:opacity-50">
          开始专注
        </button>
        <div className="grid grid-cols-2 gap-2 sm:flex">
          <button type="button" disabled={busy} onClick={() => onStartBreak(false)} className={secondaryBtn}>立即短休 5 分钟</button>
          <button type="button" disabled={busy} onClick={() => onStartBreak(true)} className={secondaryBtn}>立即长休 15 分钟</button>
        </div>
      </div>
    );
  }
  return (
    <div className="flex flex-wrap items-center justify-center gap-2.5">
      {state === "running" ? (
        <button type="button" disabled={busy} onClick={onPause} className="tg-pressable min-h-11 rounded-xl bg-amber-700 px-6 py-2.5 text-sm font-semibold text-white shadow-[var(--shadow-control)] hover:bg-amber-800 active:bg-amber-900 disabled:opacity-50">
          暂停
        </button>
      ) : (
        <button type="button" disabled={busy} onClick={onResume} className="tg-btn-primary min-h-11 rounded-xl px-6 py-2.5 text-sm font-semibold disabled:opacity-50">
          继续
        </button>
      )}
      <button type="button" disabled={busy} onClick={onStop} className={stopBtn}>{stopLabel}</button>
    </div>
  );
}

function usePomodoroSelection(tasks: TaskView[], snapshot: Snapshot | null) {
  const [selectedTaskOverride, setSelectedTaskOverride] = useState<string | null>(null);
  const [durationMin, setDurationMin] = useState(25);
  const [lastFocusDurationMin, setLastFocusDurationMin] = useState<number | null>(null);

  const snapPhase = snapshot?.phase;
  const snapState = snapshot?.state;
  const snapTaskId = snapshot?.taskId ?? "";
  const snapPlannedSec = snapshot?.plannedSec ?? 0;

  useEffect(() => {
    if (snapPhase === "focus" && snapState && snapState !== "idle") {
      setSelectedTaskOverride(null);
      if (snapPlannedSec >= 60) {
        setLastFocusDurationMin(Math.round(snapPlannedSec / 60));
      }
    }
  }, [snapPhase, snapState, snapTaskId, snapPlannedSec]);

  const activeTodoTasks = tasks.filter((t) => t.status === "todo");
  const candidateTaskId = selectedTaskOverride ?? snapTaskId;
  const effectiveTask = activeTodoTasks.find((t) => t.id === candidateTaskId);
  const effectiveTaskId = effectiveTask?.id ?? "";
  const setDuration = (min: number) => {
    setDurationMin(min);
    setLastFocusDurationMin(null);
  };

  return {
    activeTodoTasks,
    effectiveTask,
    effectiveTaskId,
    selectedTaskOverride,
    durationMin,
    lastFocusDurationMin,
    setDuration,
    setSelectedTaskOverride,
  };
}

function PomodoroHeader({
  todayCount,
  syncStatus,
  aiEnabled,
  onOpenAIReview,
  onOpenMobileDrawer,
  desktopSidebarCollapsed,
  onExpandDesktopSidebar,
  onOpenSync,
}: {
  todayCount: number;
  syncStatus: SyncStatus | null;
  aiEnabled?: boolean;
  onOpenAIReview?: () => void;
  onOpenMobileDrawer: () => void;
  desktopSidebarCollapsed?: boolean;
  onExpandDesktopSidebar?: () => void;
  onOpenSync: () => void;
}) {
  return (
    <header className="flex items-center justify-between gap-2 border-b border-[var(--border-subtle)] bg-[var(--bg-surface)] px-3 py-2.5 md:min-h-[70px] md:px-6 md:py-3">
      <div className="flex min-w-0 items-center gap-2">
        <SidebarToggleButton
          onOpenMobileDrawer={onOpenMobileDrawer}
          desktopSidebarCollapsed={desktopSidebarCollapsed}
          onExpandDesktopSidebar={onExpandDesktopSidebar}
        />
        <div className="min-w-0">
          <h1 className="truncate text-[17px] font-semibold tracking-tight text-[var(--text-primary)] text-balance">番茄专注</h1>
          <p className="truncate text-xs text-[var(--text-secondary)]">
            <span className="hidden md:inline">桌面菜单栏实时同步倒计时 · </span>
            今日已完成 <span className="tabular-nums">{todayCount}</span> 次专注
          </p>
        </div>
      </div>
      <div className="flex shrink-0 items-center gap-1.5">
        {aiEnabled && onOpenAIReview && (
          <button
            type="button"
            onClick={onOpenAIReview}
            className="tg-btn-secondary inline-flex min-h-10 items-center gap-1 rounded-lg px-2.5 py-1.5 text-xs font-medium text-[var(--accent-text)]"
          >
            <SparklesIcon className="h-3.5 w-3.5 shrink-0 text-[var(--accent)]" />
            <span>AI 复盘</span>
          </button>
        )}
        <MobileSyncButton syncStatus={syncStatus} onClick={onOpenSync} />
      </div>
    </header>
  );
}

interface LinkedTaskDisplay {
  labelPrefix: string;
  fallbackTitle?: string;
  detail?: TaskDetail | null;
}

function makeLinkedDisplay(
  labelPrefix: string,
  targetId: string | undefined,
  fallbackTitle: string | undefined,
  linkedDetail: TaskDetail | null | undefined
): LinkedTaskDisplay | null {
  const detail = targetId && linkedDetail?.id === targetId ? linkedDetail : null;
  const title = detail?.title ?? fallbackTitle;
  return detail || title ? { labelPrefix, fallbackTitle: title, detail } : null;
}

function resolveLinkedTaskDisplay(
  m: ReturnType<typeof computeTimerMetrics>,
  snapshot: Snapshot | null,
  effectiveTask: TaskView | undefined,
  selectedTaskOverride: string | null,
  linkedDetail: TaskDetail | null | undefined
): LinkedTaskDisplay | null {
  const snapTaskId = snapshot?.taskId || "";
  if (m.state !== "idle" && m.phase === "focus") {
    return makeLinkedDisplay("关联任务", snapTaskId, snapshot?.taskTitle, linkedDetail);
  }
  if (m.isBreakIdle) {
    return makeLinkedDisplay("继续关联任务", snapTaskId || effectiveTask?.id, effectiveTask?.title, linkedDetail);
  }
  if (m.state === "idle" && selectedTaskOverride !== "" && snapTaskId) {
    const targetId = selectedTaskOverride ?? snapTaskId;
    return linkedDetail?.id === targetId ? { labelPrefix: "关联任务", fallbackTitle: linkedDetail.title, detail: linkedDetail } : null;
  }
  return null;
}

export function PomodoroView(props: PomodoroViewProps) {
  const sel = usePomodoroSelection(props.tasks, props.snapshot);
  const [busy, setBusy] = useState(false);

  const m = computeTimerMetrics(props.snapshot, sel.durationMin);
  const linkedDisplay = resolveLinkedTaskDisplay(m, props.snapshot, sel.effectiveTask, sel.selectedTaskOverride, props.linkedDetail);
  const nextFocusDuration = m.isBreakIdle && sel.lastFocusDurationMin ? sel.lastFocusDurationMin : sel.durationMin;

  const runAction = async (fn: () => Promise<void>) => {
    if (busy) return;
    setBusy(true);
    try {
      await fn();
    } finally {
      setBusy(false);
    }
  };

  return (
    <section className="flex h-full min-w-0 flex-1 flex-col bg-[var(--bg-canvas)]">
      <PomodoroHeader
        todayCount={props.stats?.todayCount ?? 0}
        syncStatus={props.syncStatus}
        aiEnabled={props.aiEnabled}
        onOpenAIReview={props.onOpenAIReview}
        onOpenMobileDrawer={props.onOpenMobileDrawer}
        desktopSidebarCollapsed={props.desktopSidebarCollapsed}
        onExpandDesktopSidebar={props.onExpandDesktopSidebar}
        onOpenSync={props.onOpenSync}
      />

      <div className="flex-1 overflow-y-auto p-4 md:p-6">
        <div className="mx-auto max-w-xl space-y-4">
          <div className="flex flex-col items-center rounded-2xl border border-[var(--border-default)] bg-[var(--bg-surface)] p-5 shadow-[var(--shadow-card)] md:p-6">
            {(m.phase !== "focus" || m.state !== "idle") && (
              <span className="rounded-md bg-[var(--bg-surface-muted)] px-2.5 py-1 text-xs font-medium text-[var(--text-secondary)]">
                {PHASE_LABELS[m.phase]}
              </span>
            )}
            <TimerRing phase={m.phase} state={m.state} remainingSec={m.remainingSec} progress={m.progress} />
            {m.state === "idle" && !m.isBreakIdle && (
              <FocusPresetSelector durationMin={sel.durationMin} selectedTaskId={sel.effectiveTaskId} activeTodoTasks={sel.activeTodoTasks} onDurationChange={sel.setDuration} onTaskChange={sel.setSelectedTaskOverride} />
            )}
            <PomodoroActionControls
              state={m.state}
              phase={m.phase}
              isBreakIdle={m.isBreakIdle}
              busy={busy}
              stopLabel={m.stopLabel}
              onStartFocus={() => void runAction(() => props.onStartFocus(sel.effectiveTaskId, nextFocusDuration))}
              onStartBreak={(long) => void runAction(() => props.onStartBreak(long))}
              onPause={() => void runAction(() => props.onPause())}
              onResume={() => void runAction(() => props.onResume())}
              onStop={() => void runAction(() => props.onStop())}
            />
            {linkedDisplay && (
              <LinkedFocusTaskCard
                labelPrefix={linkedDisplay.labelPrefix}
                fallbackTitle={linkedDisplay.fallbackTitle}
                detail={linkedDisplay.detail}
                onToggleComplete={props.onToggleComplete}
                onToggleSubtask={props.onToggleSubtask}
              />
            )}
            {m.state === "idle" && !m.isBreakIdle && (
              <p className="mt-3 text-center text-[11px] text-[var(--text-tertiary)]">
                点击按钮立即开始倒计时；专注不足 1 分钟结束不计入统计。
              </p>
            )}
          </div>
          <FocusStatsSection stats={props.stats} taskTitleMap={buildTaskTitleMap(props.tasks, props.knownTasks)} />
        </div>
      </div>
    </section>
  );
}
