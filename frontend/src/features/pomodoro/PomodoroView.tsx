import { useEffect, useState } from "react";
import type { FocusStats, Phase, Snapshot, State, Status as SyncStatus, TaskView } from "../../generated/mygo";
import { MenuIcon, SparklesIcon } from "../../components/Icons";
import { MobileSyncButton } from "../../components/MobileSyncButton";
import { SlidingPill } from "../../components/SlidingIndicator";
import { useSlidingIndicator } from "../../hooks/useSlidingIndicator";
import { buildTaskTitleMap, FocusStatsSection } from "./FocusStatsSection";
import { TimerRing } from "./TimerRing";

interface PomodoroViewProps {
  snapshot: Snapshot | null;
  stats: FocusStats | null;
  tasks: TaskView[];
  knownTasks?: TaskView[];
  syncStatus: SyncStatus | null;
  onStartFocus: (taskId: string, durationMin: number) => Promise<void>;
  onStartBreak: (longBreak: boolean) => Promise<void>;
  onPause: () => Promise<void>;
  onResume: () => Promise<void>;
  onStop: () => Promise<void>;
  onOpenMobileDrawer: () => void;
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
      <select
        aria-label="关联专注任务"
        name="pomodoroTask"
        value={selectedTaskId}
        onChange={(e) => onTaskChange(e.target.value)}
        className="tg-input min-h-10 w-full rounded-xl px-3 py-2 text-sm"
      >
        <option value="">自由专注（不关联特定任务）</option>
        {activeTodoTasks.map((t) => (
          <option key={t.id} value={t.id}>{t.title}</option>
        ))}
      </select>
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
  const snapPlannedSec = snapshot?.plannedSec ?? 0;

  useEffect(() => {
    if (snapPhase === "focus" && snapState && snapState !== "idle" && snapPlannedSec >= 60) {
      setLastFocusDurationMin(Math.round(snapPlannedSec / 60));
    }
  }, [snapPhase, snapState, snapPlannedSec]);

  const activeTodoTasks = tasks.filter((t) => t.status === "todo");
  const candidateTaskId = selectedTaskOverride ?? snapshot?.taskId ?? "";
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
    durationMin,
    lastFocusDurationMin,
    setDuration,
    setSelectedTaskOverride,
  };
}

function PomodoroHeader({
  completedCycles,
  syncStatus,
  aiEnabled,
  onOpenAIReview,
  onOpenMobileDrawer,
  onOpenSync,
}: {
  completedCycles: number;
  syncStatus: SyncStatus | null;
  aiEnabled?: boolean;
  onOpenAIReview?: () => void;
  onOpenMobileDrawer: () => void;
  onOpenSync: () => void;
}) {
  return (
    <header className="flex items-center justify-between gap-2 border-b border-[var(--border-subtle)] bg-[var(--bg-surface)] px-3 py-2.5 md:min-h-[70px] md:px-6 md:py-3">
      <div className="flex min-w-0 items-center gap-2">
        <button type="button" onClick={onOpenMobileDrawer} aria-label="打开侧边栏" className="tg-btn-ghost flex h-10 w-10 shrink-0 items-center justify-center rounded-lg md:hidden">
          <MenuIcon className="h-5 w-5" />
        </button>
        <div className="min-w-0">
          <h1 className="truncate text-[17px] font-semibold tracking-tight text-[var(--text-primary)] text-balance">番茄专注</h1>
          <p className="truncate text-xs text-[var(--text-secondary)]">
            <span className="hidden md:inline">桌面菜单栏实时同步倒计时 · </span>
            本次运行已完成 <span className="tabular-nums">{completedCycles}</span> 次专注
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

function resolveTaskContextPill(
  m: ReturnType<typeof computeTimerMetrics>,
  snapshot: Snapshot | null,
  effectiveTask: TaskView | undefined
): string | null {
  if (m.state !== "idle" && m.phase === "focus" && snapshot?.taskTitle) {
    return `关联任务：${snapshot.taskTitle}`;
  }
  if (m.isBreakIdle && effectiveTask) {
    return `继续关联任务：${effectiveTask.title}`;
  }
  return null;
}

export function PomodoroView(props: PomodoroViewProps) {
  const sel = usePomodoroSelection(props.tasks, props.snapshot);
  const [busy, setBusy] = useState(false);

  const m = computeTimerMetrics(props.snapshot, sel.durationMin);
  const contextPill = resolveTaskContextPill(m, props.snapshot, sel.effectiveTask);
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
        completedCycles={props.snapshot?.completedCycles ?? 0}
        syncStatus={props.syncStatus}
        aiEnabled={props.aiEnabled}
        onOpenAIReview={props.onOpenAIReview}
        onOpenMobileDrawer={props.onOpenMobileDrawer}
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
            {contextPill && (
              <p className="mt-2 max-w-full truncate rounded-lg bg-[var(--accent-soft)] px-3 py-1 text-xs font-medium text-[var(--accent-text)]">
                {contextPill}
              </p>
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
              onPause={() => void runAction(props.onPause)}
              onResume={() => void runAction(props.onResume)}
              onStop={() => void runAction(props.onStop)}
            />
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
