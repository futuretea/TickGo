import { useEffect, useMemo, useRef, useState } from "react";
import type { List, TaskView } from "../../generated/mygo";
import { TaskCheckButton } from "../../components/TaskCheckButton";
import { priorityMeta } from "../../lib/taskMeta";
import { WEEKDAY_HEADERS, type CalendarCell } from "./calendarModel";
import {
  computeOverlapLayout,
  formatClockHM,
  HOUR_HEIGHT_PX,
  resolveTimelineStartHour,
  splitDayTasks,
  TIMELINE_END_HOUR,
  type PositionedTimeBlock,
  type SelectedTimeSlot,
} from "./timeBlockModel";

export interface WeekTimeGridProps {
  cells: CalendarCell[];
  byDate: Map<string, TaskView[]>;
  listMap: Map<string, List>;
  selectedDateKey: string;
  selectedSlot: SelectedTimeSlot | null;
  selectedTaskId: string | null;
  completingIds?: ReadonlySet<string>;
  todayKey: string;
  dragOverDateKey: string | null;
  draggingId?: string | null;
  onSelectDate: (dateKey: string) => void;
  onSelectSlot: (slot: SelectedTimeSlot) => void;
  onSelectTask: (id: string) => void;
  onToggleComplete: (id: string) => void;
  onDragStartTask: (taskId: string) => void;
  onDragEndTask: () => void;
  onDragOverDate: (dateKey: string) => void;
  onDragLeaveDate: (dateKey: string) => void;
  onDropOnDate: (taskId: string, dateKey: string) => void;
  onDropOnTimeSlot: (taskId: string, dateKey: string, hour: number, minute: number) => void;
}

interface AllDayCellProps {
  cell: CalendarCell;
  weekdayLabel: string;
  allDayItems: TaskView[];
  totalCount: number;
  listMap: Map<string, List>;
  selected: boolean;
  selectedTaskId: string | null;
  completingIds?: ReadonlySet<string>;
  todayKey: string;
  isDragOver: boolean;
  draggingId?: string | null;
  onSelectDate: () => void;
  onSelectTask: (id: string) => void;
  onToggleComplete: (id: string) => void;
  onDragStartTask: (id: string) => void;
  onDragEndTask: () => void;
  onDragOverDate: () => void;
  onDragLeaveDate: () => void;
  onDropOnDate: (taskId: string) => void;
}

function resolveTaskTitleClass(done: boolean, wontDo: boolean, overdue: boolean): string {
  if (done || wontDo) return "text-[var(--text-tertiary)] line-through";
  return overdue ? "font-medium text-[var(--status-danger-text)]" : "font-medium text-[var(--text-primary)]";
}

function AllDayChip(p: {
  task: TaskView;
  list?: List;
  selected: boolean;
  optimisticDone: boolean;
  dragging: boolean;
  overdue: boolean;
  onSelect: () => void;
  onToggleComplete: () => void;
  onDragStart: () => void;
  onDragEnd: () => void;
}) {
  const done = p.task.status === "done" || p.optimisticDone;
  const wontDo = !done && p.task.status === "wont_do";
  const pMeta = priorityMeta(p.task.priority);
  const frame = p.selected
    ? "border-[var(--accent-border)] bg-[var(--accent-soft)]"
    : "border-[var(--border-subtle)] bg-[var(--bg-canvas)]/80 hover:border-[var(--border-default)]";
  return (
    <div
      draggable
      onDragStart={(e) => { e.dataTransfer.setData("text/plain", p.task.id); e.dataTransfer.effectAllowed = "move"; p.onDragStart(); }}
      onDragEnd={p.onDragEnd}
      className={`flex items-start gap-1 rounded-lg border px-1 py-0.5 transition-[background-color,border-color,opacity,scale] duration-[var(--duration-fast)] ${p.dragging ? "scale-[0.98] opacity-45" : ""} ${frame}`}
    >
      <TaskCheckButton
        itemId={p.task.id} done={done} size="sm"
        ariaLabel={done ? `标记「${p.task.title}」为未完成` : `完成任务「${p.task.title}」`}
        borderClass={pMeta.border}
        buttonClassName="flex h-7 w-7 shrink-0 items-center justify-center rounded-md hover:bg-[var(--bg-hover)]"
        onToggle={p.onToggleComplete}
      />
      <button type="button" onClick={p.onSelect} title={p.task.title} aria-current={p.selected ? "true" : undefined} className="min-h-7 min-w-0 flex-1 py-0.5 text-left">
        <div className={`line-clamp-2 text-[11px] leading-snug break-words ${resolveTaskTitleClass(done, wontDo, p.overdue)}`}>{p.task.title}</div>
        {wontDo && <span className="mt-0.5 inline-block rounded bg-[var(--bg-surface-muted)] px-1 py-0.5 text-[11px] font-medium text-[var(--text-secondary)]">不做了</span>}
        {p.list && (
          <div className="mt-0.5 flex items-center gap-1 text-[11px] text-[var(--text-tertiary)]">
            <span aria-hidden="true" className="h-1.5 w-1.5 shrink-0 rounded-full" style={{ backgroundColor: p.list.color || "#1f5fe0" }} />
            <span className="truncate">{p.list.name}</span>
          </div>
        )}
      </button>
    </div>
  );
}

const ALL_DAY_PREVIEW_LIMIT = 2;

function AllDayDayCell(p: AllDayCellProps) {
  const [expanded, setExpanded] = useState(false);
  const hasOverflow = p.allDayItems.length > ALL_DAY_PREVIEW_LIMIT;
  const visibleItems = expanded || !hasOverflow ? p.allDayItems : p.allDayItems.slice(0, ALL_DAY_PREVIEW_LIMIT);
  const hiddenCount = p.allDayItems.length - ALL_DAY_PREVIEW_LIMIT;
  const frame = p.isDragOver
    ? "bg-[var(--accent-soft)] ring-2 ring-inset ring-[var(--accent-focus)]"
    : p.selected ? "bg-[var(--accent-soft)]/30" : "";
  return (
    <div
      data-date-key={p.cell.dateKey}
      onClick={(e) => { if (!(e.target as HTMLElement).closest("button, a, input, select")) p.onSelectDate(); }}
      onDragOver={(e) => { e.preventDefault(); p.onDragOverDate(); }}
      onDragLeave={(e) => { if (!e.currentTarget.contains(e.relatedTarget as Node | null)) p.onDragLeaveDate(); }}
      onDrop={(e) => { e.preventDefault(); p.onDragLeaveDate(); const tid = e.dataTransfer.getData("text/plain"); if (tid) p.onDropOnDate(tid); }}
      className={`flex min-h-[72px] min-w-0 cursor-pointer flex-col border-r border-[var(--border-subtle)] last:border-r-0 ${frame}`}
    >
      <button type="button" onClick={p.onSelectDate} aria-label={`选择 ${p.cell.dateKey}`} aria-pressed={p.selected} className="flex items-center justify-between border-b border-[var(--border-subtle)]/70 px-2 py-1.5 text-left hover:bg-[var(--bg-hover)]">
        <span className="flex items-center gap-1">
          <span className="text-[11px] font-medium text-[var(--text-tertiary)]">周{p.weekdayLabel}</span>
          <span className={`flex h-6 min-w-6 items-center justify-center rounded-full px-1 text-xs font-semibold tabular-nums ${p.cell.isToday ? "bg-[var(--accent)] text-white" : "text-[var(--text-primary)]"}`}>
            {p.cell.dayNumber}
          </span>
        </span>
        {p.totalCount > 0 && <span className="text-[11px] tabular-nums text-[var(--text-tertiary)]">{p.totalCount}</span>}
      </button>
      <div className="p-1">
        <div
          data-allday-list={p.cell.dateKey}
          className={`space-y-1 ${expanded ? "max-h-52 overflow-y-auto overscroll-contain pr-0.5" : ""}`}
        >
          {visibleItems.map((task) => (
            <AllDayChip
              key={task.id} task={task} list={task.listId ? p.listMap.get(task.listId) : undefined}
              selected={task.id === p.selectedTaskId} optimisticDone={Boolean(p.completingIds?.has(task.id))}
              dragging={task.id === p.draggingId} overdue={p.cell.dateKey < p.todayKey}
              onSelect={() => p.onSelectTask(task.id)} onToggleComplete={() => p.onToggleComplete(task.id)}
              onDragStart={() => p.onDragStartTask(task.id)} onDragEnd={p.onDragEndTask}
            />
          ))}
        </div>
        {hasOverflow && (
          <button
            type="button"
            onClick={() => setExpanded((v) => !v)}
            aria-expanded={expanded}
            className="mt-1 w-full rounded-md px-1.5 py-0.5 text-left text-[11px] font-medium text-[var(--accent-text)] transition-colors hover:bg-[var(--accent-soft)]"
          >
            {expanded ? "收起" : `+${hiddenCount} 更多`}
          </button>
        )}
      </div>
    </div>
  );
}

function AllDayHeaderRow(p: WeekTimeGridProps & { allDayByDate: Map<string, TaskView[]>; timedCountByDate: Map<string, number> }) {
  return (
    <div className="grid shrink-0 grid-cols-[54px_repeat(7,minmax(0,1fr))] border-b border-[var(--border-default)] bg-[var(--bg-surface)]">
      <div className="flex items-center justify-end border-r border-[var(--border-subtle)] px-1.5 py-2 text-[11px] font-medium text-[var(--text-tertiary)]">
        全天
      </div>
      {p.cells.map((cell, idx) => {
        const allDayItems = p.allDayByDate.get(cell.dateKey) ?? [];
        const totalCount = allDayItems.length + (p.timedCountByDate.get(cell.dateKey) ?? 0);
        return (
          <AllDayDayCell
            key={cell.dateKey} cell={cell} weekdayLabel={WEEKDAY_HEADERS[idx]}
            allDayItems={allDayItems} totalCount={totalCount} listMap={p.listMap}
            selected={cell.dateKey === p.selectedDateKey} selectedTaskId={p.selectedTaskId}
            completingIds={p.completingIds} todayKey={p.todayKey}
            isDragOver={p.dragOverDateKey === cell.dateKey} draggingId={p.draggingId}
            onSelectDate={() => p.onSelectDate(cell.dateKey)} onSelectTask={p.onSelectTask}
            onToggleComplete={p.onToggleComplete} onDragStartTask={p.onDragStartTask}
            onDragEndTask={p.onDragEndTask} onDragOverDate={() => p.onDragOverDate(cell.dateKey)}
            onDragLeaveDate={() => p.onDragLeaveDate(cell.dateKey)} onDropOnDate={(tid) => p.onDropOnDate(tid, cell.dateKey)}
          />
        );
      })}
    </div>
  );
}

function computeBlockPositionStyle(block: PositionedTimeBlock) {
  const widthPct = 100 / block.colCount;
  return {
    top: `${block.topPx}px`,
    height: `${block.heightPx}px`,
    left: `calc(${block.colIndex * widthPct}% + 2px)`,
    width: `calc(${widthPct}% - 4px)`,
  };
}

function TimeBlockLabel({
  block,
  list,
  titleCls,
  isSingleLine,
  isNarrow,
}: {
  block: PositionedTimeBlock;
  list?: List;
  titleCls: string;
  isSingleLine: boolean;
  isNarrow: boolean;
}) {
  if (isSingleLine) {
    return (
      <div className="flex min-w-0 items-center gap-1">
        {!isNarrow && (
          <span className="shrink-0 font-mono text-[11px] font-medium tabular-nums text-[var(--accent-text)]">
            {block.shortStartLabel}
          </span>
        )}
        <span className={`min-w-0 truncate text-[11px] ${titleCls}`}>{block.task.title}</span>
      </div>
    );
  }
  const hideTimeInTightCol = block.colCount >= 3;
  const timeText = isNarrow ? block.shortStartLabel : block.timeRangeLabel;
  return (
    <>
      {!hideTimeInTightCol && (
        <div className="truncate font-mono text-[11px] leading-tight font-medium tabular-nums text-[var(--accent-text)]">
          {timeText}
        </div>
      )}
      <div className={`${hideTimeInTightCol ? "line-clamp-3 break-words" : isNarrow ? "line-clamp-2 break-words" : "truncate"} text-[11px] leading-tight ${titleCls}`}>
        {block.task.title}
      </div>
      {!isNarrow && block.heightPx >= 64 && list && (
        <div className="mt-0.5 truncate text-[11px] leading-tight text-[var(--text-tertiary)]">{list.name}</div>
      )}
    </>
  );
}

function TimeBlockCard(p: {
  block: PositionedTimeBlock;
  list?: List;
  selected: boolean;
  optimisticDone: boolean;
  dragging: boolean;
  passThroughPointer: boolean;
  overdue: boolean;
  onSelect: () => void;
  onToggleComplete: () => void;
  onDragStart: () => void;
  onDragEnd: () => void;
}) {
  const { task } = p.block;
  const done = task.status === "done" || p.optimisticDone;
  const wontDo = !done && task.status === "wont_do";
  const isSingleLine = p.block.heightPx < 38;
  const isNarrow = p.block.colCount >= 2;
  const frame = p.selected
    ? "border-[var(--accent-focus)] bg-[var(--accent-soft)] ring-1 ring-[var(--accent-focus)]"
    : "border-[var(--accent-border)]/70 bg-[var(--bg-surface)] hover:border-[var(--accent-border)]";
  const titleCls = resolveTaskTitleClass(done, wontDo, p.overdue);
  const fullTooltip = `${p.block.timeRangeLabel} ${task.title}${p.list ? ` · ${p.list.name}` : ""}`;
  const checkBtnCls = isNarrow
    ? "absolute top-0.5 right-0.5 z-10 flex h-5 w-5 items-center justify-center rounded bg-[var(--bg-surface)]/95 opacity-0 shadow-xs transition-opacity group-hover/block:opacity-100 group-focus-within/block:opacity-100 hover:bg-[var(--bg-hover)] focus-visible:opacity-100 focus-visible:-outline-offset-2"
    : "flex h-5 w-5 shrink-0 items-center justify-center rounded hover:bg-[var(--bg-hover)] focus-visible:-outline-offset-2";

  return (
    <div
      draggable data-time-block-id={task.id} style={computeBlockPositionStyle(p.block)}
      onDragStart={(e) => { e.dataTransfer.setData("text/plain", task.id); e.dataTransfer.effectAllowed = "move"; p.onDragStart(); }}
      onDragEnd={p.onDragEnd}
      className={`group/block absolute z-10 flex ${isSingleLine ? "items-center" : "items-start"} gap-1 overflow-hidden rounded-lg border px-1 py-0.5 shadow-xs transition-[opacity,border-color,background-color] duration-[var(--duration-fast)] ${p.dragging ? "opacity-40" : ""} ${p.passThroughPointer ? "pointer-events-none" : ""} ${frame}`}
    >
      <span aria-hidden="true" className="my-0.5 w-[3px] shrink-0 self-stretch rounded-full" style={{ backgroundColor: p.list?.color || "var(--accent)" }} />
      <TaskCheckButton
        itemId={task.id} done={done} size="xs"
        ariaLabel={done ? `标记「${task.title}」为未完成` : `完成任务「${task.title}」`}
        borderClass={priorityMeta(task.priority).border}
        buttonClassName={checkBtnCls}
        onToggle={p.onToggleComplete}
      />
      <button
        type="button"
        title={fullTooltip}
        onClick={p.onSelect}
        aria-current={p.selected ? "true" : undefined}
        className="min-w-0 flex-1 overflow-hidden text-left leading-tight focus-visible:-outline-offset-2"
      >
        <TimeBlockLabel block={p.block} list={p.list} titleCls={titleCls} isSingleLine={isSingleLine} isNarrow={isNarrow} />
      </button>
    </div>
  );
}

function TimelineHourSlot(p: {
  dateKey: string;
  hour: number;
  isWeekend: boolean;
  isSelected: boolean;
  isOver: boolean;
  onSelect: () => void;
  onDragOver: () => void;
  onDragLeave: () => void;
  onDrop: (taskId: string) => void;
}) {
  const label = formatClockHM(p.hour, 0);
  const tone = p.isOver
    ? "bg-[var(--accent-soft)] ring-1 ring-inset ring-[var(--accent-focus)]"
    : p.isSelected
      ? "bg-[var(--accent-soft)]/45"
      : p.isWeekend ? "bg-[var(--bg-canvas)]/40 hover:bg-[var(--bg-hover)]/60" : "hover:bg-[var(--bg-hover)]/60";
  return (
    <div
      data-slot-date={p.dateKey} data-slot-hour={p.hour} style={{ height: `${HOUR_HEIGHT_PX}px` }}
      onDragOver={(e) => { e.preventDefault(); p.onDragOver(); }}
      onDragLeave={(e) => { if (!e.currentTarget.contains(e.relatedTarget as Node | null)) p.onDragLeave(); }}
      onDrop={(e) => { e.preventDefault(); p.onDragLeave(); const tid = e.dataTransfer.getData("text/plain"); if (tid) p.onDrop(tid); }}
      className={`group relative border-b border-[var(--border-subtle)]/70 transition-colors ${tone}`}
    >
      <button
        type="button" onClick={p.onSelect} aria-pressed={p.isSelected} aria-label={`选择 ${p.dateKey} ${label} 时段`}
        title="点击选中此时段，可在顶部快捷录入或排入待排期任务"
        className="h-full w-full text-left focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-[var(--accent-focus)]"
      >
        {(p.isOver || p.isSelected) && (
          <span className="pointer-events-none ml-1 rounded bg-[var(--accent)] px-1 py-0.5 font-mono text-[11px] font-medium text-white">{label}</span>
        )}
      </button>
    </div>
  );
}

function DayTimelineColumn(p: {
  cell: CalendarCell;
  hours: number[];
  blocks: PositionedTimeBlock[];
  listMap: Map<string, List>;
  selectedSlot: SelectedTimeSlot | null;
  selectedTaskId: string | null;
  completingIds?: ReadonlySet<string>;
  todayKey: string;
  draggingId?: string | null;
  dragOverSlotKey: string | null;
  onSelectSlot: (hour: number) => void;
  onSelectTask: (id: string) => void;
  onToggleComplete: (id: string) => void;
  onDragStartTask: (id: string) => void;
  onDragEndTask: () => void;
  onDragOverSlot: (slotKey: string) => void;
  onDragLeaveSlot: (slotKey: string) => void;
  onDropOnSlot: (taskId: string, hour: number) => void;
}) {
  const overdue = p.cell.dateKey < p.todayKey;
  return (
    <div className="relative border-r border-[var(--border-subtle)] last:border-r-0">
      {p.hours.map((hour) => {
        const slotKey = `${p.cell.dateKey}@${hour}`;
        return (
          <TimelineHourSlot
            key={hour} dateKey={p.cell.dateKey} hour={hour} isWeekend={p.cell.isWeekend}
            isSelected={p.selectedSlot?.dateKey === p.cell.dateKey && p.selectedSlot.hour === hour}
            isOver={p.dragOverSlotKey === slotKey}
            onSelect={() => p.onSelectSlot(hour)} onDragOver={() => p.onDragOverSlot(slotKey)}
            onDragLeave={() => p.onDragLeaveSlot(slotKey)} onDrop={(tid) => p.onDropOnSlot(tid, hour)}
          />
        );
      })}
      {p.blocks.map((block) => (
        <TimeBlockCard
          key={block.task.id} block={block} list={block.task.listId ? p.listMap.get(block.task.listId) : undefined}
          selected={block.task.id === p.selectedTaskId} optimisticDone={Boolean(p.completingIds?.has(block.task.id))}
          dragging={block.task.id === p.draggingId} passThroughPointer={Boolean(p.draggingId)} overdue={overdue}
          onSelect={() => p.onSelectTask(block.task.id)} onToggleComplete={() => p.onToggleComplete(block.task.id)}
          onDragStart={() => p.onDragStartTask(block.task.id)} onDragEnd={p.onDragEndTask}
        />
      ))}
    </div>
  );
}

function buildWeekTimelineData(cells: CalendarCell[], byDate: Map<string, TaskView[]>) {
  const dateKeys = cells.map((c) => c.dateKey);
  const startHour = resolveTimelineStartHour(byDate, dateKeys);
  const hours = Array.from({ length: TIMELINE_END_HOUR - startHour }, (_, i) => startHour + i);
  const allDayByDate = new Map<string, TaskView[]>();
  const blocksByDate = new Map<string, PositionedTimeBlock[]>();
  const timedCountByDate = new Map<string, number>();
  let earliestBlockTopPx: number | null = null;
  for (const cell of cells) {
    const split = splitDayTasks(byDate.get(cell.dateKey) ?? []);
    const blocks = computeOverlapLayout(split.timed, startHour, HOUR_HEIGHT_PX);
    allDayByDate.set(cell.dateKey, split.allDay);
    blocksByDate.set(cell.dateKey, blocks);
    timedCountByDate.set(cell.dateKey, split.timed.length);
    for (const b of blocks) {
      if (earliestBlockTopPx === null || b.topPx < earliestBlockTopPx) {
        earliestBlockTopPx = b.topPx;
      }
    }
  }
  return { startHour, hours, allDayByDate, blocksByDate, timedCountByDate, earliestBlockTopPx };
}

export function WeekTimeGrid(props: WeekTimeGridProps) {
  const [dragOverSlotKey, setDragOverSlotKey] = useState<string | null>(null);
  const scrollRef = useRef<HTMLDivElement>(null);
  const lastScrolledRef = useRef<{ weekKey: string; hadBlocks: boolean } | null>(null);
  const data = useMemo(() => buildWeekTimelineData(props.cells, props.byDate), [props.cells, props.byDate]);
  const weekKey = props.cells.map((c) => c.dateKey).join(",");

  useEffect(() => {
    if (!props.draggingId) setDragOverSlotKey(null);
  }, [props.draggingId]);

  useEffect(() => {
    const el = scrollRef.current;
    if (!el) return;
    const hasBlocks = data.earliestBlockTopPx !== null;
    const prev = lastScrolledRef.current;
    if (prev && prev.weekKey === weekKey && (prev.hadBlocks || !hasBlocks)) return;
    lastScrolledRef.current = { weekKey, hadBlocks: hasBlocks };
    const defaultTop = Math.max(0, (8 - data.startHour) * HOUR_HEIGHT_PX);
    const targetTop = data.earliestBlockTopPx !== null
      ? Math.max(0, data.earliestBlockTopPx - HOUR_HEIGHT_PX)
      : defaultTop;
    el.scrollTop = targetTop;
  }, [weekKey, data.startHour, data.earliestBlockTopPx]);

  return (
    <div className="hidden min-h-0 flex-1 flex-col overflow-hidden rounded-2xl border border-[var(--border-default)] bg-[var(--bg-surface)] shadow-[var(--shadow-card)] @[640px]:flex">
      <AllDayHeaderRow {...props} allDayByDate={data.allDayByDate} timedCountByDate={data.timedCountByDate} />
      <div ref={scrollRef} className="flex-1 overflow-y-auto overscroll-contain">
        <div className="grid grid-cols-[54px_repeat(7,minmax(0,1fr))]">
          <div className="border-r border-[var(--border-subtle)] bg-[var(--bg-canvas)]/50">
            {data.hours.map((hour) => (
              <div key={hour} style={{ height: `${HOUR_HEIGHT_PX}px` }} className="flex items-start justify-end border-b border-[var(--border-subtle)]/70 px-1.5 pt-1 font-mono text-[11px] tabular-nums text-[var(--text-tertiary)]">
                {formatClockHM(hour, 0)}
              </div>
            ))}
          </div>
          {props.cells.map((cell) => (
            <DayTimelineColumn
              key={cell.dateKey} cell={cell} hours={data.hours} blocks={data.blocksByDate.get(cell.dateKey) ?? []}
              listMap={props.listMap} selectedSlot={props.selectedSlot} selectedTaskId={props.selectedTaskId}
              completingIds={props.completingIds} todayKey={props.todayKey} draggingId={props.draggingId}
              dragOverSlotKey={dragOverSlotKey}
              onSelectSlot={(hour) => props.onSelectSlot({ dateKey: cell.dateKey, hour, minute: 0 })}
              onSelectTask={props.onSelectTask} onToggleComplete={props.onToggleComplete}
              onDragStartTask={props.onDragStartTask} onDragEndTask={props.onDragEndTask}
              onDragOverSlot={setDragOverSlotKey}
              onDragLeaveSlot={(key) => setDragOverSlotKey((cur) => (cur === key ? null : cur))}
              onDropOnSlot={(tid, hour) => { setDragOverSlotKey(null); props.onDropOnTimeSlot(tid, cell.dateKey, hour, 0); }}
            />
          ))}
        </div>
      </div>
    </div>
  );
}
