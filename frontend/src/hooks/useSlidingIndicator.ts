import { useEffect, useLayoutEffect, useRef, useState, type CSSProperties } from "react";

interface IndicatorMetrics {
  left: number;
  width: number;
  top: number;
  height: number;
}

interface IndicatorState {
  metrics: IndicatorMetrics | null;
  animated: boolean;
  widthChanged: boolean;
}

export interface SlidingIndicatorResult {
  containerRef: React.RefObject<HTMLDivElement | null>;
  ready: boolean;
  style: CSSProperties;
}

function measureActiveItem(container: HTMLDivElement | null, activeKey: string | null): IndicatorMetrics | null {
  if (!container || activeKey === null) return null;
  const items = container.querySelectorAll<HTMLElement>("[data-segment-key]");
  for (const el of items) {
    if (el.dataset.segmentKey === activeKey) {
      if (el.offsetWidth <= 0 || el.offsetHeight <= 0) return null;
      return { left: el.offsetLeft, width: el.offsetWidth, top: el.offsetTop, height: el.offsetHeight };
    }
  }
  return null;
}

function sameMetrics(a: IndicatorMetrics | null, b: IndicatorMetrics | null): boolean {
  if (a === b) return true;
  if (!a || !b) return false;
  return a.left === b.left && a.width === b.width && a.top === b.top && a.height === b.height;
}

function buildTransition(animated: boolean, widthChanged: boolean): string {
  if (!animated) return "none";
  if (widthChanged) {
    return "transform var(--duration-base) var(--ease-decelerate), width var(--duration-base) var(--ease-decelerate)";
  }
  return "transform var(--duration-base) var(--ease-decelerate)";
}

function nextIndicatorState(cur: IndicatorState, next: IndicatorMetrics | null, animate: boolean): IndicatorState {
  const shouldAnimate = Boolean(next && animate);
  if (sameMetrics(cur.metrics, next) && cur.animated === shouldAnimate) return cur;
  const widthChanged = Boolean(cur.metrics && next && cur.metrics.width !== next.width);
  return { metrics: next, animated: shouldAnimate, widthChanged };
}

function useContainerResizeSnap(
  enabled: boolean,
  containerRef: React.RefObject<HTMLDivElement | null>,
  activeKeyRef: React.RefObject<string | null>,
  setState: React.Dispatch<React.SetStateAction<IndicatorState>>
) {
  useEffect(() => {
    const el = containerRef.current;
    if (!enabled || !el || typeof ResizeObserver !== "function") return;
    let skipInitial = true;
    const ro = new ResizeObserver(() => {
      if (skipInitial) {
        skipInitial = false;
        return;
      }
      const next = measureActiveItem(containerRef.current, activeKeyRef.current);
      setState((cur) => nextIndicatorState(cur, next, false));
    });
    ro.observe(el);
    return () => ro.disconnect();
  }, [enabled, containerRef, activeKeyRef, setState]);
}

function buildIndicatorStyle(state: IndicatorState): CSSProperties {
  if (!state.metrics) return { opacity: 0 };
  return {
    width: `${state.metrics.width}px`,
    height: `${state.metrics.height}px`,
    transform: `translate3d(${state.metrics.left}px, ${state.metrics.top}px, 0)`,
    transition: buildTransition(state.animated, state.widthChanged),
  };
}

/**
 * Tracks the active button inside a segmented control or tab bar via `translate3d`
 * (and only transitions `width` when segment widths actually differ). Suppresses
 * animation on initial mount, container resize, and `scopeKey` switches, and falls
 * back cleanly when layout measurements are unavailable (e.g., happy-dom tests).
 */
export function useSlidingIndicator(
  activeKey: string | null,
  scopeKey?: string,
  layoutKey?: string | null
): SlidingIndicatorResult {
  const containerRef = useRef<HTMLDivElement>(null);
  const activeKeyRef = useRef<string | null>(activeKey);
  const prevRef = useRef<{ key: string | null; scope: string | undefined }>({ key: activeKey, scope: scopeKey });
  activeKeyRef.current = activeKey;

  const [state, setState] = useState<IndicatorState>({ metrics: null, animated: false, widthChanged: false });

  useLayoutEffect(() => {
    const prev = prevRef.current;
    const changed = prev.scope === scopeKey && prev.key !== null && activeKey !== null && prev.key !== activeKey;
    prevRef.current = { key: activeKey, scope: scopeKey };
    const next = measureActiveItem(containerRef.current, activeKey);
    setState((cur) => nextIndicatorState(cur, next, changed));
  }, [activeKey, scopeKey, layoutKey]);

  useContainerResizeSnap(activeKey !== null, containerRef, activeKeyRef, setState);

  return { containerRef, ready: state.metrics !== null, style: buildIndicatorStyle(state) };
}

/**
 * Synchronously returns true on the first render where `key` differs from its
 * initial mount value, preventing both initial-load replay and post-paint flashes.
 */
export function useAnimateOnKeyChange(key: string): boolean {
  const [state, setState] = useState({ initialKey: key, changed: false });
  if (!state.changed && key !== state.initialKey) {
    setState({ initialKey: state.initialKey, changed: true });
  }
  return state.changed || key !== state.initialKey;
}
