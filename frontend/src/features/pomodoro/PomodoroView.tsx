import { useState } from "react";
import type { FocusStats, Phase, Snapshot, State, Status as SyncStatus, TaskView } from "../../generated/mygo";
import { MenuIcon } from "../../components/Icons";
import { MobileSyncButton } from "../../components/MobileSyncButton";
import { buildTaskTitleMap, FocusStatsSection } from "./FocusStatsSection";
import { TimerRing } from "./TimerRing";

interface PomodoroViewProps {
  snapshot: Snapshot | null;
  stats: FocusStats | null;
  tasks: TaskView[];
  syncStatus: SyncStatus | null;
  onStartFocus: (taskId: string, durationMin: number) => Promise<void>;
  onStartBreak: (longBreak: boolean) => Promise<void>;
  onPause: () => Promise<void>;
  onResume: () => Promise<void>;
  onStop: () => Promise<void>;
  onOpenMobileDrawer: () => void;
  onOpenSync: () => void;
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
  return (
    <div className="mb-5 flex w-full max-w-md flex-col items-center gap-3">
      <div className="flex items-center gap-2" role="group" aria-label="选择专注时长">
        {PRESETS.map((m) => (
          <button
            key={m}
            type="button"
            aria-pressed={durationMin === m}
            onClick={() => onDurationChange(m)}
            className={`min-h-10 rounded-lg border px-3.5 py-1.5 text-xs font-medium tabular-nums transition-colors ${
              durationMin === m
                ? "border-indigo-600 bg-indigo-50 text-indigo-800 hover:bg-indigo-100 dark:border-indigo-400 dark:bg-indigo-950/60 dark:text-indigo-200"
                : "border-slate-200 bg-white text-slate-700 hover:bg-slate-100 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-200 dark:hover:bg-slate-800"
            }`}
          >
            {m} 分钟
          </button>
        ))}
      </div>
      <select aria-label="关联专注任务" name="pomodoroTask" value={selectedTaskId} onChange={(e) => onTaskChange(e.target.value)} className="min-h-10 w-full rounded-xl border border-slate-200 bg-white px-3 py-2 text-sm text-slate-900 focus-visible:ring-2 focus-visible:ring-indigo-500 dark:border-slate-700 dark:bg-slate-950 dark:text-slate-100">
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
  const secondaryBtn = "min-h-11 rounded-xl border border-slate-200 bg-white px-4 py-2.5 text-sm font-medium text-slate-700 transition-colors hover:bg-slate-100 active:bg-slate-200 disabled:opacity-50 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-200 dark:hover:bg-slate-800";
  const stopBtn = "min-h-11 rounded-xl border border-rose-200 bg-white px-5 py-2.5 text-sm font-medium text-rose-700 transition-colors hover:bg-rose-50 active:bg-rose-100 disabled:opacity-50 dark:border-rose-900/60 dark:bg-slate-900 dark:text-rose-300 dark:hover:bg-rose-950/60";

  if (isBreakIdle) {
    return (
      <div className="flex w-full max-w-md flex-col gap-2.5 sm:flex-row sm:justify-center">
        <button type="button" disabled={busy} onClick={() => onStartBreak(phase === "long_break")} className="min-h-11 rounded-xl bg-emerald-700 px-6 py-2.5 text-sm font-semibold text-white shadow-xs transition-colors hover:bg-emerald-800 active:bg-emerald-900 disabled:opacity-50">
          {phase === "long_break" ? "开始长休 15 分钟" : "开始短休 5 分钟"}
        </button>
        <button type="button" disabled={busy} onClick={onStartFocus} className={secondaryBtn}>跳过休息，开始专注</button>
      </div>
    );
  }
  if (state === "idle") {
    return (
      <div className="flex w-full max-w-md flex-col gap-2.5 sm:flex-row sm:justify-center">
        <button type="button" disabled={busy} onClick={onStartFocus} className="min-h-11 rounded-xl bg-indigo-600 px-6 py-2.5 text-sm font-semibold text-white shadow-xs transition-colors hover:bg-indigo-700 active:bg-indigo-800 disabled:opacity-50">
          开始专注
        </button>
        <div className="grid grid-cols-2 gap-2 sm:flex">
          <button type="button" disabled={busy} onClick={() => onStartBreak(false)} className={secondaryBtn}>短休 5 分钟</button>
          <button type="button" disabled={busy} onClick={() => onStartBreak(true)} className={secondaryBtn}>长休 15 分钟</button>
        </div>
      </div>
    );
  }
  return (
    <div className="flex flex-wrap items-center justify-center gap-2.5">
      {state === "running" ? (
        <button type="button" disabled={busy} onClick={onPause} className="min-h-11 rounded-xl bg-amber-700 px-6 py-2.5 text-sm font-semibold text-white transition-colors hover:bg-amber-800 active:bg-amber-900 disabled:opacity-50">
          暂停
        </button>
      ) : (
        <button type="button" disabled={busy} onClick={onResume} className="min-h-11 rounded-xl bg-indigo-600 px-6 py-2.5 text-sm font-semibold text-white transition-colors hover:bg-indigo-700 active:bg-indigo-800 disabled:opacity-50">
          继续
        </button>
      )}
      <button type="button" disabled={busy} onClick={onStop} className={stopBtn}>{stopLabel}</button>
    </div>
  );
}

export function PomodoroView(props: PomodoroViewProps) {
  const [selectedTaskId, setSelectedTaskId] = useState("");
  const [durationMin, setDurationMin] = useState(25);
  const [busy, setBusy] = useState(false);

  const activeTodoTasks = props.tasks.filter((t) => t.status === "todo");
  const effectiveTaskId = activeTodoTasks.some((t) => t.id === selectedTaskId) ? selectedTaskId : "";
  const m = computeTimerMetrics(props.snapshot, durationMin);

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
    <section className="flex h-full min-w-0 flex-1 flex-col bg-slate-50/70 dark:bg-slate-950">
      <header className="flex items-center justify-between gap-2 border-b border-slate-200 bg-white px-3 py-2.5 md:px-5 md:py-3.5 dark:border-slate-800 dark:bg-slate-950">
        <div className="flex min-w-0 items-center gap-2">
          <button type="button" onClick={props.onOpenMobileDrawer} aria-label="打开侧边栏" className="flex h-10 w-10 shrink-0 items-center justify-center rounded-lg text-slate-700 transition-colors hover:bg-slate-100 active:bg-slate-200 md:hidden dark:text-slate-200 dark:hover:bg-slate-800">
            <MenuIcon className="h-5 w-5" />
          </button>
          <div className="min-w-0">
            <h1 className="truncate text-lg font-semibold tracking-tight text-slate-900 text-balance dark:text-slate-100">番茄专注</h1>
            <p className="truncate text-xs text-slate-600 dark:text-slate-400">
              <span className="hidden md:inline">桌面菜单栏实时同步倒计时 · </span>
              已完成 <span className="tabular-nums">{props.snapshot?.completedCycles ?? 0}</span> 个循环
            </p>
          </div>
        </div>
        <MobileSyncButton syncStatus={props.syncStatus} onClick={props.onOpenSync} />
      </header>

      <div className="flex-1 overflow-y-auto p-4 md:p-8">
        <div className="mx-auto max-w-2xl space-y-6">
          <div className="flex flex-col items-center rounded-3xl border border-slate-200 bg-white p-6 shadow-xs md:p-8 dark:border-slate-800 dark:bg-slate-900">
            <span className="rounded-full bg-slate-100 px-3 py-1 text-xs font-medium text-slate-700 dark:bg-slate-800 dark:text-slate-200">
              {PHASE_LABELS[m.phase]}
            </span>
            {props.snapshot?.taskTitle && (
              <p className="mt-2 max-w-full truncate rounded-full bg-indigo-50 px-3 py-1 text-xs font-medium text-indigo-800 dark:bg-indigo-950/60 dark:text-indigo-200">
                关联任务：{props.snapshot.taskTitle}
              </p>
            )}
            <TimerRing phase={m.phase} state={m.state} remainingSec={m.remainingSec} progress={m.progress} />
            {m.state === "idle" && !m.isBreakIdle && (
              <FocusPresetSelector durationMin={durationMin} selectedTaskId={effectiveTaskId} activeTodoTasks={activeTodoTasks} onDurationChange={setDurationMin} onTaskChange={setSelectedTaskId} />
            )}
            <PomodoroActionControls
              state={m.state}
              phase={m.phase}
              isBreakIdle={m.isBreakIdle}
              busy={busy}
              stopLabel={m.stopLabel}
              onStartFocus={() => void runAction(() => props.onStartFocus(effectiveTaskId, durationMin))}
              onStartBreak={(long) => void runAction(() => props.onStartBreak(long))}
              onPause={() => void runAction(props.onPause)}
              onResume={() => void runAction(props.onResume)}
              onStop={() => void runAction(props.onStop)}
            />
          </div>
          <FocusStatsSection stats={props.stats} taskTitleMap={buildTaskTitleMap(props.tasks)} />
        </div>
      </div>
    </section>
  );
}
