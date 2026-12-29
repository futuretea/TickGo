import { useEffect, useState, type FormEvent } from "react";
import type { List, Priority, Status as SyncStatus, Tag, TaskView } from "../../generated/mygo";
import { CheckCircleIcon, ClockIcon, CloseIcon, MenuIcon, PlusIcon, RepeatIcon } from "../../components/Icons";
import { MobileSyncButton } from "../../components/MobileSyncButton";
import { TaskCheckButton } from "../../components/TaskCheckButton";
import { endOfDayMs, formatDueBadge } from "../../lib/date";
import { formatRecurrenceLabel } from "../../lib/recurrence";
import { preventIMEFormSubmit } from "../../lib/keyboard";
import { priorityMeta } from "../../lib/taskMeta";
import { DEFAULT_TIME_BLOCK_MINUTES, formatClockHM, formatTimeRange, hasTimeBlock } from "../../lib/timeBlock";
import { parseQuickAddPreview } from "../../lib/quickaddPreview";
import type { QuickAddContextDefaults } from "../../lib/types";

interface TaskListPaneProps {
  viewKey?: string;
  title: string;
  subtitle?: string;
  isTodayView: boolean;
  isCompletedView: boolean;
  searchQuery: string;
  onClearSearch: () => void;
  tasks: TaskView[];
  lists: List[];
  tags: Tag[];
  selectedTaskId: string | null;
  completingIds?: ReadonlySet<string>;
  includeCompleted: boolean;
  showCompletedToggle: boolean;
  showInlineQuickAdd?: boolean;
  loading: boolean;
  syncStatus: SyncStatus | null;
  onToggleIncludeCompleted: () => void;
  onSelectTask: (id: string) => void;
  onToggleComplete: (id: string) => Promise<void>;
  onQuickAddTask: (rawText: string, overrides?: QuickAddContextDefaults) => Promise<boolean>;
  onOpenMobileDrawer: () => void;
  onOpenSync: () => void;
}

function TaskListHeader({
  title,
  subtitle,
  taskCount,
  isSearching,
  showCompletedToggle,
  includeCompleted,
  syncStatus,
  onOpenMobileDrawer,
  onClearSearch,
  onToggleIncludeCompleted,
  onOpenSync,
}: {
  title: string;
  subtitle?: string;
  taskCount: number;
  isSearching: boolean;
  showCompletedToggle: boolean;
  includeCompleted: boolean;
  syncStatus: SyncStatus | null;
  onOpenMobileDrawer: () => void;
  onClearSearch: () => void;
  onToggleIncludeCompleted: () => void;
  onOpenSync: () => void;
}) {
  return (
    <header className="flex items-center border-b border-[var(--border-subtle)] bg-[var(--bg-surface)] px-3 py-2.5 md:min-h-[70px] md:px-6 md:py-3">
      <div className="mx-auto flex w-full max-w-3xl items-center justify-between gap-2">
        <div className="flex min-w-0 items-center gap-2">
          <button type="button" onClick={onOpenMobileDrawer} aria-label="打开侧边栏" className="tg-btn-ghost flex h-10 w-10 shrink-0 items-center justify-center rounded-lg md:hidden">
            <MenuIcon className="h-5 w-5" />
          </button>
          <div className="min-w-0">
            <div className="flex items-baseline gap-2">
              <h1 className="truncate text-[17px] font-semibold tracking-tight text-[var(--text-primary)] text-balance">{title}</h1>
              {taskCount > 0 && <span className="shrink-0 text-xs font-medium tabular-nums text-[var(--text-tertiary)]">{taskCount}</span>}
            </div>
            {subtitle && <p className="truncate text-xs text-[var(--text-secondary)]">{subtitle}</p>}
          </div>
        </div>

        <div className="flex shrink-0 items-center gap-1.5">
          {isSearching && (
            <button type="button" onClick={onClearSearch} className="tg-btn-secondary flex min-h-10 items-center gap-1 rounded-lg px-2.5 py-1.5 text-xs font-medium">
              <CloseIcon className="h-3.5 w-3.5" />
              <span>清除搜索</span>
            </button>
          )}
          {showCompletedToggle && (
            <button
              type="button"
              onClick={onToggleIncludeCompleted}
              aria-pressed={includeCompleted}
              className={`min-h-10 rounded-lg border px-3 py-1.5 text-xs font-medium transition-colors ${
                includeCompleted
                  ? "border-[var(--accent-border)] bg-[var(--accent-soft)] text-[var(--accent-text)] hover:bg-[var(--accent-soft-hover)]"
                  : "tg-btn-secondary"
              }`}
            >
              {includeCompleted ? "隐藏已完成" : "显示已完成"}
            </button>
          )}
          <MobileSyncButton syncStatus={syncStatus} onClick={onOpenSync} />
        </div>
      </div>
    </header>
  );
}

type DraftDueMode = "default" | "today" | "tomorrow" | "none";

function buildQuickAddOverrides(priority: Priority, dueMode: DraftDueMode): QuickAddContextDefaults {
  const overrides: QuickAddContextDefaults = { defaultPriority: priority };
  if (dueMode === "today") return { ...overrides, defaultDueAtMs: endOfDayMs(0), defaultDueAllDay: true };
  if (dueMode === "tomorrow") return { ...overrides, defaultDueAtMs: endOfDayMs(1), defaultDueAllDay: true };
  if (dueMode === "none") return { ...overrides, defaultDueAtMs: undefined, defaultDueAllDay: false };
  return overrides;
}

function nextDueMode(current: DraftDueMode, isTodayView: boolean): DraftDueMode {
  if (isTodayView) return current === "default" ? "tomorrow" : current === "tomorrow" ? "none" : "default";
  return current === "default" ? "today" : current === "today" ? "tomorrow" : "default";
}

function resolveDueChip(dueMode: DraftDueMode, isTodayView: boolean): { label: string; active: boolean } {
  if (dueMode === "tomorrow") return { label: "明天", active: true };
  if (dueMode === "today" || (dueMode === "default" && isTodayView)) return { label: "今天", active: true };
  return { label: "日期", active: false };
}

function QuickAddPreviewStrip({ raw }: { raw: string }) {
  const parsed = parseQuickAddPreview(raw);
  const hasAny = parsed.priorityLabel || parsed.dueLabel || parsed.tags.length > 0;
  if (!hasAny) return null;
  return (
    <div className="mt-1.5 flex flex-wrap items-center gap-1.5 px-1 text-[11px] text-[var(--text-secondary)]">
      <span className="text-[var(--text-tertiary)]">识别：</span>
      {parsed.priorityLabel && (
        <span className="tg-chip-enter rounded-md bg-[var(--bg-surface-muted)] px-1.5 py-0.5 font-medium text-[var(--text-primary)]">
          {parsed.priorityLabel}
        </span>
      )}
      {parsed.dueLabel && (
        <span className="tg-chip-enter rounded-md bg-[var(--accent-soft)] px-1.5 py-0.5 font-medium text-[var(--accent-text)]">
          {parsed.dueLabel}
        </span>
      )}
      {parsed.tags.map((t, idx) => (
        <span key={idx} className="tg-chip-enter rounded-md bg-[var(--bg-surface-muted)] px-1.5 py-0.5 font-medium text-[var(--text-secondary)]">
          #{t}
        </span>
      ))}
    </div>
  );
}

function QuickAddActionChips({
  draftPriority,
  dueChip,
  canSubmit,
  submitting,
  onCyclePriority,
  onCycleDue,
}: {
  draftPriority: Priority;
  dueChip: { label: string; active: boolean };
  canSubmit: boolean;
  submitting: boolean;
  onCyclePriority: () => void;
  onCycleDue: () => void;
}) {
  const prioMeta = priorityMeta(draftPriority);
  return (
    <>
      <button
        type="button"
        onClick={onCyclePriority}
        aria-label={`优先级：${prioMeta.label}，点击切换`}
        title={`优先级：${prioMeta.label}`}
        className={`tg-pressable min-h-10 min-w-10 shrink-0 rounded-lg px-2.5 text-xs font-medium hover:brightness-95 dark:hover:brightness-110 ${prioMeta.badgeBg}`}
      >
        {prioMeta.shortLabel}
      </button>
      <button
        type="button"
        onClick={onCycleDue}
        aria-label={`默认截止日期：${dueChip.label}，点击切换`}
        title="切换默认截止日期"
        className={`tg-pressable min-h-10 min-w-10 shrink-0 rounded-lg px-2.5 text-xs font-medium ${
          dueChip.active
            ? "bg-[var(--accent-soft)] text-[var(--accent-text)] hover:bg-[var(--accent-soft-hover)]"
            : "bg-[var(--bg-surface-muted)] text-[var(--text-secondary)] hover:bg-[var(--bg-active)]"
        }`}
      >
        {dueChip.label}
      </button>
      {canSubmit && (
        <button type="submit" disabled={submitting} className="tg-btn-primary tg-chip-enter min-h-10 min-w-10 shrink-0 rounded-lg px-3.5 text-xs font-medium disabled:opacity-50">
          {submitting ? "添加中…" : "添加"}
        </button>
      )}
    </>
  );
}

function InlineQuickAddBar({
  viewKey,
  title,
  isTodayView,
  onQuickAddTask,
}: {
  viewKey?: string;
  title: string;
  isTodayView: boolean;
  onQuickAddTask: (rawText: string, overrides?: QuickAddContextDefaults) => Promise<boolean>;
}) {
  const [draftTitle, setDraftTitle] = useState("");
  const [draftPriority, setDraftPriority] = useState<Priority>(0);
  const [draftDueMode, setDraftDueMode] = useState<DraftDueMode>("default");
  const [submitting, setSubmitting] = useState(false);

  useEffect(() => {
    setDraftDueMode("default");
  }, [viewKey]);

  const dueChip = resolveDueChip(draftDueMode, isTodayView);

  const handleCreate = async (e: FormEvent) => {
    e.preventDefault();
    const trimmed = draftTitle.trim();
    if (!trimmed || submitting) return;
    setSubmitting(true);
    try {
      if (await onQuickAddTask(trimmed, buildQuickAddOverrides(draftPriority, draftDueMode))) {
        setDraftTitle("");
        setDraftPriority(0);
        setDraftDueMode("default");
      }
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <form onSubmit={handleCreate} className="px-3 pt-3 pb-2 md:px-6">
      <div className="mx-auto max-w-3xl">
        <div className="flex items-center gap-1.5 rounded-xl border border-[var(--border-default)] bg-[var(--bg-canvas)] px-2.5 py-1 transition-[border-color,background-color,box-shadow] focus-within:border-[var(--accent-focus)] focus-within:bg-[var(--bg-surface)] focus-within:ring-2 focus-within:ring-[var(--accent-soft-hover)]">
          <PlusIcon className="h-4 w-4 shrink-0 text-[var(--text-tertiary)]" />
          <input
            type="text"
            name="quickTaskTitle"
            autoComplete="off"
            aria-label={`添加任务到${title}`}
            value={draftTitle}
            onChange={(e) => setDraftTitle(e.target.value)}
            onKeyDown={preventIMEFormSubmit}
            placeholder={`添加到「${title}」，支持 !高 #标签 明天`}
            className="min-h-10 min-w-0 flex-1 bg-transparent text-sm text-[var(--text-primary)] placeholder:text-[var(--text-tertiary)] focus:outline-none"
          />
          <QuickAddActionChips
            draftPriority={draftPriority}
            dueChip={dueChip}
            canSubmit={draftTitle.trim().length > 0}
            submitting={submitting}
            onCyclePriority={() => setDraftPriority(((draftPriority + 1) % 4) as Priority)}
            onCycleDue={() => setDraftDueMode((m) => nextDueMode(m, isTodayView))}
          />
        </div>
        <QuickAddPreviewStrip raw={draftTitle} />
      </div>
    </form>
  );
}

function formatRemindLabel(remindAtMs?: number): string | null {
  if (!remindAtMs) return null;
  const d = new Date(remindAtMs);
  if (Number.isNaN(d.getTime())) return null;
  return `提醒 ${formatClockHM(d.getHours(), d.getMinutes())}`;
}

function formatTaskTimeRange(task: TaskView): string | null {
  if (!hasTimeBlock(task) || !task.startAtMs) return null;
  return formatTimeRange(task.startAtMs, task.durationMin ?? DEFAULT_TIME_BLOCK_MINUTES);
}

function TaskScheduleMeta({ task, done }: { task: TaskView; done: boolean }) {
  const due = formatDueBadge(task.dueAtMs, done);
  const timeRange = formatTaskTimeRange(task);
  const remindLabel = done ? null : formatRemindLabel(task.remindAtMs);
  const recurrenceLabel = formatRecurrenceLabel(task.recurrenceRule);
  return (
    <>
      {due && (
        <span className={due.overdue ? "font-medium text-[var(--status-danger-text)]" : "text-[var(--text-secondary)]"}>
          {due.text}
        </span>
      )}
      {timeRange && (
        <span className="inline-flex items-center gap-1 rounded-md bg-[var(--accent-soft)] px-1.5 py-0.5 font-mono text-[11px] font-medium tabular-nums text-[var(--accent-text)]">
          <ClockIcon className="h-3 w-3 shrink-0" />
          <span>{timeRange}</span>
        </span>
      )}
      {remindLabel && <span className="tabular-nums text-[var(--text-secondary)]">{remindLabel}</span>}
      {recurrenceLabel && (
        <span className="inline-flex items-center gap-1 text-[var(--text-secondary)]">
          <RepeatIcon className="h-3 w-3" />
          <span>{recurrenceLabel}</span>
        </span>
      )}
    </>
  );
}

function TaskMetaRow({
  task,
  done,
  list,
  taskTags,
}: {
  task: TaskView;
  done: boolean;
  list?: List;
  taskTags: Tag[];
}) {
  const hasSchedule = Boolean(task.dueAtMs || hasTimeBlock(task) || (!done && task.remindAtMs) || task.recurrenceRule);
  if (!hasSchedule && task.subtaskCount <= 0 && !list && taskTags.length === 0) return null;
  return (
    <div className="mt-1 flex flex-wrap items-center gap-x-2.5 gap-y-1 text-xs">
      <TaskScheduleMeta task={task} done={done} />
      {task.subtaskCount > 0 && (
        <span className="tabular-nums text-[var(--text-secondary)]">
          {task.subtaskDoneCount}/{task.subtaskCount} 子任务
        </span>
      )}
      {list && (
        <span className="inline-flex max-w-[140px] items-center gap-1.5 text-[var(--text-secondary)]">
          <span aria-hidden="true" className="h-2 w-2 shrink-0 rounded-full" style={{ backgroundColor: list.color || "#1f5fe0" }} />
          <span className="truncate">{list.name}</span>
        </span>
      )}
      {taskTags.map((tag) => (
        <span key={tag.id} className="max-w-[120px] truncate rounded-md bg-[var(--bg-surface-muted)] px-1.5 py-0.5 text-[11px] font-medium text-[var(--text-secondary)]">
          #{tag.name}
        </span>
      ))}
    </div>
  );
}

function TaskRow({
  task,
  selected,
  optimisticDone,
  list,
  taskTags,
  onSelect,
  onToggleComplete,
}: {
  task: TaskView;
  selected: boolean;
  optimisticDone: boolean;
  list?: List;
  taskTags: Tag[];
  onSelect: () => void;
  onToggleComplete: () => void;
}) {
  const done = task.status === "done" || optimisticDone;
  const wontDo = !done && task.status === "wont_do";
  const pMeta = priorityMeta(task.priority);

  return (
    <li
      style={{ contentVisibility: "auto", containIntrinsicSize: "58px" }}
      className={`flex items-start gap-1 rounded-xl border px-1.5 py-1 transition-[background-color,border-color] duration-[var(--duration-fast)] ease-[var(--ease-standard)] ${
        selected
          ? "border-[var(--accent-border)] bg-[var(--accent-soft)]"
          : "border-transparent hover:bg-[var(--bg-hover)]"
      }`}
    >
      <TaskCheckButton
        itemId={task.id}
        done={done}
        ariaLabel={done ? `标记「${task.title}」为未完成` : `完成任务「${task.title}」`}
        borderClass={pMeta.border}
        onToggle={onToggleComplete}
      />

      <button
        type="button"
        onClick={onSelect}
        aria-current={selected ? "true" : undefined}
        className="min-h-10 min-w-0 flex-1 rounded-lg px-1.5 py-1.5 text-left transition-colors duration-[var(--duration-fast)]"
      >
        <div className="flex min-w-0 flex-wrap items-baseline gap-1.5">
          <span
            className={`min-w-0 max-w-full text-sm leading-snug break-words transition-colors duration-[var(--duration-fast)] ${
              done || wontDo ? "text-[var(--text-tertiary)] line-through" : "font-medium text-[var(--text-primary)]"
            }`}
          >
            {task.title}
          </span>
          {wontDo && (
            <span className="shrink-0 rounded-md bg-[var(--bg-surface-muted)] px-1.5 py-0.5 text-[11px] font-medium text-[var(--text-secondary)]">
              不做了
            </span>
          )}
        </div>
        <TaskMetaRow task={task} done={done || wontDo} list={list} taskTags={taskTags} />
      </button>
    </li>
  );
}

function EmptyTasksState({
  isSearching,
  searchQuery,
  isCompletedView,
  includeCompleted,
  onClearSearch,
  onIncludeCompleted,
}: {
  isSearching: boolean;
  searchQuery: string;
  isCompletedView: boolean;
  includeCompleted: boolean;
  onClearSearch: () => void;
  onIncludeCompleted?: () => void;
}) {
  if (isSearching) {
    return (
      <div className="flex flex-col items-center justify-center gap-3 py-20 text-center">
        <p className="text-sm font-medium text-[var(--text-primary)] break-words">没有找到匹配「{searchQuery.trim()}」的任务</p>
        {!includeCompleted && (
          <p className="text-xs text-[var(--text-secondary)]">当前搜索未包含已完成任务</p>
        )}
        <div className="flex flex-wrap items-center justify-center gap-2">
          {!includeCompleted && onIncludeCompleted && (
            <button type="button" onClick={onIncludeCompleted} className="tg-btn-primary min-h-10 rounded-lg px-3.5 py-1.5 text-xs font-medium">
              包含已完成任务
            </button>
          )}
          <button type="button" onClick={onClearSearch} className="tg-btn-secondary min-h-10 rounded-lg px-3.5 py-1.5 text-xs font-medium">
            清除搜索条件
          </button>
        </div>
      </div>
    );
  }
  if (isCompletedView) {
    return (
      <div className="flex flex-col items-center justify-center gap-2 py-20 text-center">
        <CheckCircleIcon className="h-8 w-8 text-[var(--text-tertiary)]/60" />
        <p className="text-sm font-medium text-[var(--text-primary)]">还没有已完成的任务</p>
        <p className="text-xs text-[var(--text-secondary)]">勾选完成或标为不做的任务，会按归档时间集中记录在这里</p>
      </div>
    );
  }
  return (
    <div className="flex flex-col items-center justify-center gap-2 py-20 text-center">
      <CheckCircleIcon className="h-8 w-8 text-[var(--text-tertiary)]/55" />
      <p className="text-sm font-medium text-[var(--text-primary)]">这里还没有任务</p>
      <p className="text-xs text-[var(--text-secondary)]">
        在上方输入框直接录入（支持 <span translate="no" className="font-medium text-[var(--text-primary)]">!高 #标签 明天</span>）按回车创建
      </p>
    </div>
  );
}

export function TaskListPane(props: TaskListPaneProps) {
  const listMap = new Map(props.lists.map((l) => [l.id, l]));
  const tagMap = new Map(props.tags.map((t) => [t.id, t]));
  const isSearching = props.searchQuery.trim().length > 0;
  const showQuickAdd = props.showInlineQuickAdd ?? (!isSearching && props.showCompletedToggle);

  return (
    <section className="flex h-full min-w-0 flex-1 flex-col bg-[var(--bg-surface)]">
      <TaskListHeader
        title={props.title}
        subtitle={props.subtitle}
        taskCount={props.tasks.length}
        isSearching={isSearching}
        showCompletedToggle={props.showCompletedToggle}
        includeCompleted={props.includeCompleted}
        syncStatus={props.syncStatus}
        onOpenMobileDrawer={props.onOpenMobileDrawer}
        onClearSearch={props.onClearSearch}
        onToggleIncludeCompleted={props.onToggleIncludeCompleted}
        onOpenSync={props.onOpenSync}
      />

      {showQuickAdd && (
        <InlineQuickAddBar
          viewKey={props.viewKey}
          title={props.title}
          isTodayView={props.isTodayView}
          onQuickAddTask={props.onQuickAddTask}
        />
      )}

      <div className="flex-1 overflow-y-auto px-2 py-1.5 pb-24 md:px-6 md:pb-6">
        <div className="mx-auto max-w-3xl">
          {props.loading && props.tasks.length === 0 ? (
            <div role="status" aria-live="polite" className="py-16 text-center text-sm text-[var(--text-secondary)]">
              {isSearching ? "正在搜索…" : "正在加载任务…"}
            </div>
          ) : props.tasks.length === 0 ? (
            <EmptyTasksState
              isSearching={isSearching}
              searchQuery={props.searchQuery}
              isCompletedView={props.isCompletedView}
              includeCompleted={props.includeCompleted}
              onClearSearch={props.onClearSearch}
              onIncludeCompleted={props.showCompletedToggle ? props.onToggleIncludeCompleted : undefined}
            />
          ) : (
            <ul className="divide-y divide-[var(--border-subtle)]">
              {props.tasks.map((task) => (
                <TaskRow
                  key={task.id}
                  task={task}
                  selected={task.id === props.selectedTaskId}
                  optimisticDone={Boolean(props.completingIds?.has(task.id))}
                  list={task.listId ? listMap.get(task.listId) : undefined}
                  taskTags={(task.tagIds ?? []).map((id) => tagMap.get(id)).filter((t): t is Tag => Boolean(t))}
                  onSelect={() => props.onSelectTask(task.id)}
                  onToggleComplete={() => void props.onToggleComplete(task.id)}
                />
              ))}
            </ul>
          )}
        </div>
      </div>
    </section>
  );
}
