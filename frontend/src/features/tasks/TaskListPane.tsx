import { useState, type FormEvent } from "react";
import type { List, Priority, Status as SyncStatus, Tag, TaskView } from "../../mygo";
import { CloseIcon, MenuIcon, PlusIcon, RepeatIcon } from "../../components/Icons";
import { MobileSyncButton } from "../../components/MobileSyncButton";
import type { QuickAddContextDefaults } from "../../hooks/useWorkspaceMutations";
import { endOfDayMs, formatDueBadge, priorityMeta } from "../../lib/format";

interface TaskListPaneProps {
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
  includeCompleted: boolean;
  showCompletedToggle: boolean;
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
    <header className="flex items-center justify-between gap-2 border-b border-slate-200 px-3 py-2.5 md:px-5 md:py-3.5 dark:border-slate-800">
      <div className="flex min-w-0 items-center gap-2">
        <button type="button" onClick={onOpenMobileDrawer} aria-label="打开侧边栏" className="flex h-10 w-10 shrink-0 items-center justify-center rounded-lg text-slate-700 transition-colors hover:bg-slate-100 active:bg-slate-200 md:hidden dark:text-slate-200 dark:hover:bg-slate-800">
          <MenuIcon className="h-5 w-5" />
        </button>
        <div className="min-w-0">
          <h1 className="truncate text-lg font-semibold tracking-tight text-slate-900 text-balance dark:text-slate-100">{title}</h1>
          {subtitle && <p className="truncate text-xs text-slate-600 dark:text-slate-400">{subtitle}</p>}
        </div>
      </div>

      <div className="flex shrink-0 items-center gap-1.5">
        {isSearching && (
          <button type="button" onClick={onClearSearch} className="flex min-h-10 items-center gap-1 rounded-lg border border-slate-200 px-2.5 py-1.5 text-xs font-medium text-slate-700 transition-colors hover:bg-slate-100 active:bg-slate-200 dark:border-slate-700 dark:text-slate-200 dark:hover:bg-slate-800">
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
                ? "border-indigo-300 bg-indigo-50 text-indigo-800 hover:bg-indigo-100 dark:border-indigo-700 dark:bg-indigo-950/60 dark:text-indigo-200 dark:hover:bg-indigo-950"
                : "border-slate-200 text-slate-700 hover:bg-slate-100 active:bg-slate-200 dark:border-slate-700 dark:text-slate-300 dark:hover:bg-slate-800"
            }`}
          >
            {includeCompleted ? "隐藏已完成" : "显示已完成"}
          </button>
        )}
        <MobileSyncButton syncStatus={syncStatus} onClick={onOpenSync} />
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

function InlineQuickAddBar({
  title,
  isTodayView,
  onQuickAddTask,
}: {
  title: string;
  isTodayView: boolean;
  onQuickAddTask: (rawText: string, overrides?: QuickAddContextDefaults) => Promise<boolean>;
}) {
  const [draftTitle, setDraftTitle] = useState("");
  const [draftPriority, setDraftPriority] = useState<Priority>(0);
  const [draftDueMode, setDraftDueMode] = useState<DraftDueMode>("default");
  const [submitting, setSubmitting] = useState(false);

  const dueChip = resolveDueChip(draftDueMode, isTodayView);
  const prioMeta = priorityMeta(draftPriority);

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
    <form onSubmit={handleCreate} className="border-b border-slate-100 px-3 py-2.5 md:px-5 md:py-3 dark:border-slate-800/80">
      <div className="flex items-center gap-1.5 rounded-xl border border-slate-200 bg-slate-50 px-2.5 py-1 transition-colors focus-within:border-indigo-500 focus-within:bg-white focus-within:ring-2 focus-within:ring-indigo-500/30 dark:border-slate-700 dark:bg-slate-900 dark:focus-within:bg-slate-950">
        <PlusIcon className="h-4 w-4 shrink-0 text-slate-600 dark:text-slate-400" />
        <input
          type="text"
          name="quickTaskTitle"
          autoComplete="off"
          aria-label={`添加任务到${title}`}
          value={draftTitle}
          onChange={(e) => setDraftTitle(e.target.value)}
          placeholder={`添加到「${title}」（支持 !高 #标签 明天）…`}
          className="min-h-10 min-w-0 flex-1 bg-transparent text-sm text-slate-900 placeholder:text-slate-500 focus:outline-none dark:text-slate-100 dark:placeholder:text-slate-400"
        />
        <button type="button" onClick={() => setDraftPriority(((draftPriority + 1) % 4) as Priority)} aria-label={`优先级：${prioMeta.label}，点击切换`} title={`优先级：${prioMeta.label}`} className={`min-h-10 min-w-10 shrink-0 rounded-md px-2.5 text-xs font-medium transition-colors hover:brightness-95 dark:hover:brightness-110 ${prioMeta.badgeBg}`}>
          {prioMeta.shortLabel}
        </button>
        <button
          type="button"
          onClick={() => setDraftDueMode((m) => nextDueMode(m, isTodayView))}
          aria-label={`默认截止日期：${dueChip.label}，点击切换`}
          title="切换默认截止日期"
          className={`min-h-10 min-w-10 shrink-0 rounded-md px-2.5 text-xs font-medium transition-colors ${
            dueChip.active
              ? "bg-indigo-100 text-indigo-800 hover:bg-indigo-200 dark:bg-indigo-950 dark:text-indigo-200 dark:hover:bg-indigo-900"
              : "bg-slate-200/80 text-slate-700 hover:bg-slate-300/80 dark:bg-slate-800 dark:text-slate-300 dark:hover:bg-slate-700"
          }`}
        >
          {dueChip.label}
        </button>
        {draftTitle.trim().length > 0 && (
          <button type="submit" disabled={submitting} className="min-h-10 min-w-10 shrink-0 rounded-lg bg-indigo-600 px-3 text-xs font-medium text-white transition-colors hover:bg-indigo-700 active:bg-indigo-800 disabled:opacity-50">
            {submitting ? "添加中…" : "添加"}
          </button>
        )}
      </div>
    </form>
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
  const due = formatDueBadge(task.dueAtMs, done);
  return (
    <div className="mt-1 flex flex-wrap items-center gap-x-2.5 gap-y-1 text-xs">
      {due && (
        <span className={due.overdue ? "font-medium text-rose-700 dark:text-rose-400" : "text-slate-600 dark:text-slate-400"}>
          {due.text}
        </span>
      )}
      {task.recurrenceRule && (
        <span className="inline-flex items-center gap-0.5 text-slate-600 dark:text-slate-400">
          <RepeatIcon className="h-3 w-3" />
          <span>重复</span>
        </span>
      )}
      {task.subtaskCount > 0 && (
        <span className="tabular-nums text-slate-600 dark:text-slate-400">
          {task.subtaskDoneCount}/{task.subtaskCount} 子任务
        </span>
      )}
      {list && (
        <span className="inline-flex max-w-[140px] items-center gap-1 text-slate-600 dark:text-slate-400">
          <span aria-hidden="true" className="h-2 w-2 shrink-0 rounded-full" style={{ backgroundColor: list.color || "#6366f1" }} />
          <span className="truncate">{list.name}</span>
        </span>
      )}
      {taskTags.map((tag) => (
        <span key={tag.id} className="max-w-[120px] truncate rounded bg-slate-100 px-1.5 py-0.5 text-[11px] font-medium text-slate-700 dark:bg-slate-800 dark:text-slate-300">
          #{tag.name}
        </span>
      ))}
    </div>
  );
}

function TaskRow({
  task,
  selected,
  list,
  taskTags,
  onSelect,
  onToggleComplete,
}: {
  task: TaskView;
  selected: boolean;
  list?: List;
  taskTags: Tag[];
  onSelect: () => void;
  onToggleComplete: () => void;
}) {
  const done = task.status === "done";
  const pMeta = priorityMeta(task.priority);

  return (
    <li
      style={{ contentVisibility: "auto", containIntrinsicSize: "64px" }}
      className={`flex items-start gap-1 rounded-xl border px-1.5 py-1 transition-colors ${
        selected
          ? "border-indigo-300 bg-indigo-50/80 dark:border-indigo-700 dark:bg-indigo-950/40"
          : "border-transparent hover:bg-slate-100/80 dark:hover:bg-slate-900"
      }`}
    >
      <button
        type="button"
        onClick={onToggleComplete}
        aria-label={done ? `标记「${task.title}」为未完成` : `完成任务「${task.title}」`}
        aria-pressed={done}
        className="flex h-10 w-10 shrink-0 items-center justify-center rounded-lg transition-colors hover:bg-slate-200/70 active:bg-slate-200 dark:hover:bg-slate-800"
      >
        <span className={`flex h-5 w-5 items-center justify-center rounded-full border-2 transition-colors ${done ? "border-emerald-600 bg-emerald-600 text-white" : `${pMeta.border} bg-white dark:bg-slate-950`}`}>
          {done && (
            <svg viewBox="0 0 12 12" className="h-3 w-3" fill="none" stroke="currentColor" strokeWidth="2.2" aria-hidden="true">
              <path d="M2.5 6.2 5 8.7 9.5 3.5" strokeLinecap="round" strokeLinejoin="round" />
            </svg>
          )}
        </span>
      </button>

      <button type="button" onClick={onSelect} className="min-h-10 min-w-0 flex-1 rounded-lg px-1.5 py-1.5 text-left transition-colors">
        <div className={`text-sm leading-snug break-words ${done ? "text-slate-600 line-through dark:text-slate-400" : "font-medium text-slate-900 dark:text-slate-100"}`}>
          {task.title}
        </div>
        <TaskMetaRow task={task} done={done} list={list} taskTags={taskTags} />
      </button>
    </li>
  );
}

function EmptyTasksState({
  isSearching,
  searchQuery,
  isCompletedView,
  onClearSearch,
}: {
  isSearching: boolean;
  searchQuery: string;
  isCompletedView: boolean;
  onClearSearch: () => void;
}) {
  if (isSearching) {
    return (
      <div className="flex flex-col items-center justify-center gap-2 py-16 text-center">
        <p className="text-sm font-medium text-slate-700 break-words dark:text-slate-300">没有找到匹配「{searchQuery.trim()}」的任务</p>
        <button type="button" onClick={onClearSearch} className="min-h-10 rounded-lg border border-slate-200 px-3.5 py-1.5 text-xs font-medium text-slate-700 transition-colors hover:bg-slate-100 dark:border-slate-700 dark:text-slate-200 dark:hover:bg-slate-800">
          清除搜索条件
        </button>
      </div>
    );
  }
  if (isCompletedView) {
    return (
      <div className="flex flex-col items-center justify-center py-16 text-center">
        <p className="text-sm font-medium text-slate-700 dark:text-slate-300">还没有已完成的任务</p>
        <p className="mt-1 text-xs text-slate-600 dark:text-slate-400">勾选完成任务后，它们会集中记录在这里</p>
      </div>
    );
  }
  return (
    <div className="flex flex-col items-center justify-center py-16 text-center">
      <p className="text-sm font-medium text-slate-700 dark:text-slate-300">这里还没有任务</p>
      <p className="mt-1 text-xs text-slate-600 dark:text-slate-400">
        在上方输入框输入内容（支持 <span translate="no">!高 #标签 明天</span>）按回车即可新建
      </p>
    </div>
  );
}

export function TaskListPane(props: TaskListPaneProps) {
  const listMap = new Map(props.lists.map((l) => [l.id, l]));
  const tagMap = new Map(props.tags.map((t) => [t.id, t]));
  const isSearching = props.searchQuery.trim().length > 0;

  return (
    <section className="flex h-full min-w-0 flex-1 flex-col bg-white dark:bg-slate-950">
      <TaskListHeader
        title={props.title}
        subtitle={props.subtitle}
        isSearching={isSearching}
        showCompletedToggle={props.showCompletedToggle}
        includeCompleted={props.includeCompleted}
        syncStatus={props.syncStatus}
        onOpenMobileDrawer={props.onOpenMobileDrawer}
        onClearSearch={props.onClearSearch}
        onToggleIncludeCompleted={props.onToggleIncludeCompleted}
        onOpenSync={props.onOpenSync}
      />

      {props.showCompletedToggle && (
        <InlineQuickAddBar title={props.title} isTodayView={props.isTodayView} onQuickAddTask={props.onQuickAddTask} />
      )}

      <div className="flex-1 overflow-y-auto px-2 py-2 pb-24 md:px-4 md:pb-4">
        {props.loading && props.tasks.length === 0 ? (
          <div className="py-12 text-center text-sm text-slate-600 dark:text-slate-400">正在加载任务…</div>
        ) : props.tasks.length === 0 ? (
          <EmptyTasksState isSearching={isSearching} searchQuery={props.searchQuery} isCompletedView={props.isCompletedView} onClearSearch={props.onClearSearch} />
        ) : (
          <ul className="space-y-1">
            {props.tasks.map((task) => (
              <TaskRow
                key={task.id}
                task={task}
                selected={task.id === props.selectedTaskId}
                list={task.listId ? listMap.get(task.listId) : undefined}
                taskTags={(task.tagIds ?? []).map((id) => tagMap.get(id)).filter((t): t is Tag => Boolean(t))}
                onSelect={() => props.onSelectTask(task.id)}
                onToggleComplete={() => void props.onToggleComplete(task.id)}
              />
            ))}
          </ul>
        )}
      </div>
    </section>
  );
}
