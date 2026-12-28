import { useEffect, useState } from "react";

type CheckVariant = "circle" | "square";
type CheckSize = "md" | "sm" | "xs";

interface TaskCheckButtonProps {
  itemId: string;
  done: boolean;
  ariaLabel: string;
  onToggle: () => void;
  variant?: CheckVariant;
  size?: CheckSize;
  borderClass?: string;
  buttonClassName?: string;
  roleCheckbox?: boolean;
}

const INDICATOR_SIZE: Record<CheckSize, { box: string; icon: string }> = {
  md: { box: "h-[19px] w-[19px]", icon: "h-3 w-3" },
  sm: { box: "h-[18px] w-[18px]", icon: "h-3 w-3" },
  xs: { box: "h-2.5 w-2.5", icon: "h-2 w-2" },
};

const SQUARE_INDICATOR = { box: "h-4 w-4", icon: "h-2.5 w-2.5" };

function useJustCompleted(itemId: string, done: boolean): boolean {
  const [state, setState] = useState({ id: itemId, done, burst: false });

  let burst = state.burst;
  if (state.id !== itemId || state.done !== done) {
    const transitioned = state.id === itemId && !state.done && done;
    burst = transitioned;
    setState({ id: itemId, done, burst: transitioned });
  }

  useEffect(() => {
    if (!state.burst) return;
    const timer = window.setTimeout(() => {
      setState((cur) => (cur.burst ? { ...cur, burst: false } : cur));
    }, 360);
    return () => window.clearTimeout(timer);
  }, [state.burst, state.id]);

  return burst;
}

export function TaskCheckButton({
  itemId,
  done,
  ariaLabel,
  onToggle,
  variant = "circle",
  size = "md",
  borderClass = "border-[var(--border-control)]",
  buttonClassName = "flex h-10 w-10 shrink-0 items-center justify-center rounded-lg hover:bg-[var(--bg-hover)]",
  roleCheckbox = false,
}: TaskCheckButtonProps) {
  const justCompleted = useJustCompleted(itemId, done);
  const shape = variant === "square" ? "rounded" : "rounded-full";
  const dims = variant === "square" ? SQUARE_INDICATOR : INDICATOR_SIZE[size];
  const strokeWidth = size === "xs" ? "2.6" : "2.2";
  const showHoverPreview = !done && size !== "xs";

  return (
    <button
      type="button"
      role={roleCheckbox ? "checkbox" : undefined}
      aria-checked={roleCheckbox ? done : undefined}
      aria-pressed={roleCheckbox ? undefined : done}
      aria-label={ariaLabel}
      onClick={onToggle}
      className={`group/check transition-[background-color,scale] duration-[var(--duration-instant)] ease-[var(--ease-standard)] active:scale-95 ${buttonClassName}`}
    >
      <span className="relative flex items-center justify-center">
        {justCompleted && size !== "xs" && (
          <span
            aria-hidden="true"
            className={`tg-check-burst pointer-events-none absolute inset-0 border-2 border-[var(--status-success)] ${shape}`}
          />
        )}
        <span
          className={`flex items-center justify-center border-[1.75px] transition-[background-color,border-color,color] duration-[var(--duration-fast)] ease-[var(--ease-standard)] ${shape} ${dims.box} ${
            done
              ? "border-[var(--status-success)] bg-[var(--status-success)] text-[var(--status-success-fg)]"
              : `${borderClass} bg-[var(--bg-surface)] group-hover/check:border-[var(--status-success)]`
          } ${justCompleted ? "tg-check-pop" : ""}`}
        >
          {done ? (
            <svg
              viewBox="0 0 12 12"
              className={dims.icon}
              fill="none"
              stroke="currentColor"
              strokeWidth={strokeWidth}
              aria-hidden="true"
            >
              <path
                d="M2.5 6.2 5 8.7 9.5 3.5"
                strokeLinecap="round"
                strokeLinejoin="round"
                className={justCompleted ? "tg-check-draw" : undefined}
              />
            </svg>
          ) : showHoverPreview ? (
            <svg
              viewBox="0 0 12 12"
              className={`${dims.icon} text-[var(--status-success)] opacity-0 transition-opacity duration-[var(--duration-fast)] group-hover/check:opacity-45`}
              fill="none"
              stroke="currentColor"
              strokeWidth={strokeWidth}
              aria-hidden="true"
            >
              <path d="M2.5 6.2 5 8.7 9.5 3.5" strokeLinecap="round" strokeLinejoin="round" />
            </svg>
          ) : null}
        </span>
      </span>
    </button>
  );
}
