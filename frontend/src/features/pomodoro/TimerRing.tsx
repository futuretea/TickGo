import type { Phase, State } from "../../generated/mygo";
import { formatClock } from "../../lib/date";

interface TimerRingProps {
  phase: Phase;
  state: State;
  remainingSec: number;
  progress: number;
}

const DIAL_TICKS = Array.from({ length: 60 }, (_, i) => i);

const PHASE_TONE: Record<string, { text: string; bg: string; border: string }> = {
  focus: { text: "text-[var(--accent)]", bg: "bg-[var(--accent)]", border: "border-[var(--accent)]" },
  break: { text: "text-[var(--status-success)]", bg: "bg-[var(--status-success)]", border: "border-[var(--status-success)]" },
};

function resolveStatusText(phase: Phase, state: State): string {
  if (state === "running") return phase === "focus" ? "专注进行中" : "休息中";
  if (state === "paused") return "已暂停";
  return phase === "focus" ? "准备开始" : "准备好休息了吗";
}

function DialTicks() {
  return (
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
  );
}

export function TimerRing({ phase, state, remainingSec, progress }: TimerRingProps) {
  const radius = 92;
  const circumference = 2 * Math.PI * radius;
  const strokeDashoffset = circumference * (1 - Math.min(1, Math.max(0, progress)));
  const isRunning = state === "running";
  const isPaused = state === "paused";
  const tone = phase === "focus" ? PHASE_TONE.focus : PHASE_TONE.break;
  const statusText = resolveStatusText(phase, state);

  return (
    <div className="relative my-6 flex h-56 w-56 items-center justify-center">
      {isRunning && (
        <span
          aria-hidden="true"
          className={`tg-timer-breathe pointer-events-none absolute inset-3 rounded-full border-2 ${tone.border}`}
        />
      )}
      <svg aria-hidden="true" className="relative h-full w-full -rotate-90" viewBox="0 0 216 216">
        <DialTicks />
        <circle cx="108" cy="108" r={radius} fill="none" stroke="currentColor" strokeWidth="6" className="text-[var(--bg-surface-muted)]" />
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
          className={`transition-[stroke-dashoffset,stroke] ${
            isRunning ? "duration-700 ease-linear" : "duration-300 ease-[var(--ease-decelerate)]"
          } ${tone.text}`}
        />
      </svg>
      <div className="absolute inset-0 flex flex-col items-center justify-center">
        <span className="font-mono text-[42px] leading-none font-semibold tracking-tight tabular-nums text-[var(--text-primary)]">
          {formatClock(remainingSec)}
        </span>
        <span
          className={`mt-2 inline-flex items-center gap-1.5 text-xs font-medium text-[var(--text-secondary)] ${
            isPaused ? "tg-paused-pulse" : ""
          }`}
        >
          {isRunning && <span aria-hidden="true" className={`h-1.5 w-1.5 rounded-full motion-safe:animate-pulse ${tone.bg}`} />}
          <span>{statusText}</span>
        </span>
      </div>
    </div>
  );
}
