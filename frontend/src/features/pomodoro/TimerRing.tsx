import type { Phase, State } from "../../generated/mygo";
import { formatClock } from "../../lib/format";

interface TimerRingProps {
  phase: Phase;
  state: State;
  remainingSec: number;
  progress: number;
}

export function TimerRing({ phase, state, remainingSec, progress }: TimerRingProps) {
  const radius = 92;
  const circumference = 2 * Math.PI * radius;
  const strokeDashoffset = circumference * (1 - Math.min(1, Math.max(0, progress)));

  const statusText =
    state === "running"
      ? phase === "focus"
        ? "专注进行中"
        : "休息中"
      : state === "paused"
        ? "已暂停"
        : phase === "focus"
          ? "准备开始"
          : "准备好休息了吗";

  return (
    <div className="relative my-6 flex h-56 w-56 items-center justify-center">
      <svg aria-hidden="true" className="h-full w-full -rotate-90" viewBox="0 0 210 210">
        <circle
          cx="105"
          cy="105"
          r={radius}
          fill="none"
          stroke="currentColor"
          strokeWidth="8"
          className="text-slate-100 dark:text-slate-800"
        />
        <circle
          cx="105"
          cy="105"
          r={radius}
          fill="none"
          stroke="currentColor"
          strokeWidth="8"
          strokeLinecap="round"
          strokeDasharray={circumference}
          strokeDashoffset={strokeDashoffset}
          data-testid="pomodoro-progress-circle"
          className={`transition-[stroke-dashoffset,stroke] duration-500 ${
            phase === "focus"
              ? "text-indigo-600 dark:text-indigo-400"
              : "text-emerald-600 dark:text-emerald-400"
          }`}
        />
      </svg>
      <div className="absolute inset-0 flex flex-col items-center justify-center">
        <span className="font-mono text-4xl font-bold tracking-tight tabular-nums text-slate-900 dark:text-slate-100">
          {formatClock(remainingSec)}
        </span>
        <span className="mt-1 text-xs font-medium text-slate-600 dark:text-slate-400">
          {statusText}
        </span>
      </div>
    </div>
  );
}
