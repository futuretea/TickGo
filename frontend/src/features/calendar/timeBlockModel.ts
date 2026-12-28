import type { TaskView } from "../../generated/mygo";
import {
  DEFAULT_TIME_BLOCK_MINUTES,
  formatClockHM,
  formatTimeRange,
  hasTimeBlock,
} from "../../lib/timeBlock";

export {
  buildDemoteToAllDayPatch,
  buildTimeBlockPatch,
  clampSingleDayTimeBlock,
  DEFAULT_TIME_BLOCK_MINUTES,
  formatClockHM,
  formatDurationLabel,
  formatTimeRange,
  getTaskScheduleDateKey,
  hasTimeBlock,
} from "../../lib/timeBlock";

export const DEFAULT_TIMELINE_START_HOUR = 6;
export const TIMELINE_END_HOUR = 24;
export const HOUR_HEIGHT_PX = 52;
export const MIN_BLOCK_HEIGHT_PX = 28;

export interface SelectedTimeSlot {
  dateKey: string;
  hour: number;
  minute: number;
}

export interface PositionedTimeBlock {
  task: TaskView;
  topPx: number;
  heightPx: number;
  colIndex: number;
  colCount: number;
  shortStartLabel: string;
  timeRangeLabel: string;
}

export function splitDayTasks(tasks: TaskView[]): { allDay: TaskView[]; timed: TaskView[] } {
  const allDay: TaskView[] = [];
  const timed: TaskView[] = [];
  for (const t of tasks) {
    if (hasTimeBlock(t)) timed.push(t);
    else allDay.push(t);
  }
  timed.sort((a, b) => {
    const startDiff = (a.startAtMs ?? 0) - (b.startAtMs ?? 0);
    if (startDiff !== 0) return startDiff;
    return (b.durationMin ?? 0) - (a.durationMin ?? 0);
  });
  return { allDay, timed };
}

export function resolveTimelineStartHour(tasksByDate: Map<string, TaskView[]>, dateKeys: string[]): number {
  let startHour = DEFAULT_TIMELINE_START_HOUR;
  for (const key of dateKeys) {
    for (const task of tasksByDate.get(key) ?? []) {
      if (!hasTimeBlock(task) || !task.startAtMs) continue;
      const h = new Date(task.startAtMs).getHours();
      if (h < startHour) startHour = h;
    }
  }
  return Math.max(0, startHour);
}

interface ActiveSpan {
  task: TaskView;
  startMin: number;
  endMin: number;
  visualEndMin: number;
  colIndex: number;
}

function groupOverlapClusters(spans: ActiveSpan[]): ActiveSpan[][] {
  const clusters: ActiveSpan[][] = [];
  let current: ActiveSpan[] = [];
  let clusterEnd = -1;
  for (const span of spans) {
    if (current.length > 0 && span.startMin >= clusterEnd) {
      clusters.push(current);
      current = [];
      clusterEnd = -1;
    }
    current.push(span);
    clusterEnd = Math.max(clusterEnd, span.visualEndMin);
  }
  if (current.length > 0) clusters.push(current);
  return clusters;
}

function assignClusterColumns(cluster: ActiveSpan[]): number {
  const colEnds: number[] = [];
  for (const span of cluster) {
    const col = colEnds.findIndex((endMin) => endMin <= span.startMin);
    if (col >= 0) {
      colEnds[col] = span.visualEndMin;
      span.colIndex = col;
    } else {
      span.colIndex = colEnds.length;
      colEnds.push(span.visualEndMin);
    }
  }
  return Math.max(1, colEnds.length);
}

/**
 * Lays out single-day time blocks into side-by-side columns within each visually overlapping cluster.
 * Uses visual end minute (accounting for MIN_BLOCK_HEIGHT_PX) so consecutive 15m blocks never paint over each other.
 */
export function computeOverlapLayout(
  timedTasks: TaskView[],
  startHour: number,
  hourHeightPx = HOUR_HEIGHT_PX
): PositionedTimeBlock[] {
  const originMin = startHour * 60;
  const minVisualMin = Math.ceil(((MIN_BLOCK_HEIGHT_PX + 2) / hourHeightPx) * 60);
  const spans: ActiveSpan[] = timedTasks
    .filter((t) => hasTimeBlock(t) && t.startAtMs)
    .map((task) => {
      const d = new Date(task.startAtMs!);
      const startMin = d.getHours() * 60 + d.getMinutes();
      const dur = task.durationMin ?? DEFAULT_TIME_BLOCK_MINUTES;
      const endMin = Math.min(24 * 60, startMin + dur);
      return {
        task,
        startMin,
        endMin,
        visualEndMin: Math.min(24 * 60, Math.max(endMin, startMin + minVisualMin)),
        colIndex: 0,
      };
    })
    .sort((a, b) => (a.startMin !== b.startMin ? a.startMin - b.startMin : b.visualEndMin - a.visualEndMin));

  const positioned: PositionedTimeBlock[] = [];
  for (const cluster of groupOverlapClusters(spans)) {
    const colCount = assignClusterColumns(cluster);
    for (const span of cluster) {
      const d = new Date(span.task.startAtMs!);
      const topPx = Math.max(0, ((span.startMin - originMin) / 60) * hourHeightPx);
      const rawHeight = ((span.endMin - span.startMin) / 60) * hourHeightPx;
      positioned.push({
        task: span.task,
        topPx,
        heightPx: Math.max(MIN_BLOCK_HEIGHT_PX, rawHeight - 2),
        colIndex: span.colIndex,
        colCount,
        shortStartLabel: formatClockHM(d.getHours(), d.getMinutes()),
        timeRangeLabel: formatTimeRange(span.task.startAtMs!, span.task.durationMin ?? DEFAULT_TIME_BLOCK_MINUTES),
      });
    }
  }
  return positioned;
}
