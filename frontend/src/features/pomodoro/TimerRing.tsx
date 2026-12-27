import type { Phase, State } from "../../generated/mygo";
import { formatClock } from "../../lib/format";

interface TimerRingProps {
  phase: Phase;
  state: State;
  remainingSec: number;
  progress: number;
}

const DIAL_TICKS = Array.from({ length: 60 }, (_, i) => i);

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
      <svg aria-hidden="true" className="h-full w-full -rotate-90" viewBox="0 0 216 216">
        <g className="text-[var(--border-strong)]">
          {DIAL_TICKS.map((idx) => {
            const major = idx % 5 === 0;
            return (
              <line
                key={idx}
                x1="108"
                y1={major ? "4" : "6"}
                x2="108"
                y2={major ? "10" : "9"}
                stroke="currentColor"
                strokeWidth={major ? "1.5" : "1"}
                strokeLinecap="round"
                opacity={major ? 0.55 : 0.25}
                transform={`rotate(${idx * 6} 108 108)`}
              />
            );
          })}
        </g>
        <circle
          cx="108"
          cy="108"
          r={radius}
          fill="none"
          stroke="currentColor"
          strokeWidth="6"
          className="text-[var(--bg-surface-muted)]"
        />
        <circle
          cx="108"
          cy="108"
          r={radius}
          fill="none"
          stroke="currentColor"
          strokeWidth="6"
          strokeLinecap="round"
          strokeDasharray={circumference}
          strokeDashoffset={strokeDashoffset}
          data-testid="pomodoro-progress-circle"
          className={`transition-[stroke-dashoffset,stroke] duration-500 ${
            phase === "focus"
              ? "text-[var(--accent)]"
              : "text-[var(--status-success)]"
          }`}
        />
      </svg>
      <div className="absolute inset-0 flex flex-col items-center justify-center">
        <span className="font-mono text-[42px] leading-none font-semibold tracking-tight tabular-nums text-[var(--text-primary)]">
          {formatClock(remainingSec)}
        </span>
        <span className="mt-2 text-xs font-medium text-[var(--text-secondary)]">
          {statusText}
        </span>
      </div>
    </div>
  );
}
