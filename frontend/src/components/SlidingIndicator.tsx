import type { CSSProperties } from "react";

interface SlidingPillProps {
  ready: boolean;
  style: CSSProperties;
  className?: string;
}

export function SlidingPill({ ready, style, className = "rounded-md" }: SlidingPillProps) {
  if (!ready) return null;
  return (
    <span
      aria-hidden="true"
      style={style}
      className={`pointer-events-none absolute top-0 left-0 z-0 bg-[var(--bg-surface)] shadow-[var(--shadow-control)] ${className}`}
    />
  );
}
