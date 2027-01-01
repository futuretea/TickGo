import { useEffect, useState, type FormEvent } from "react";
import type { List, Priority, Status as SyncStatus, Tag, TaskView } from "../../generated/mygo";
import { CheckCircleIcon, CloseIcon, PlusIcon } from "../../components/Icons";
import { MobileSyncButton } from "../../components/MobileSyncButton";
import { QuickAddPreviewStrip } from "../../components/QuickAddPreviewStrip";
import { SidebarToggleButton } from "../../components/SidebarToggleButton";
import { msToDateInput } from "../../lib/date";
import { preventIMEFormSubmit } from "../../lib/keyboard";
import { groupTasksForView, type GroupedTaskView, type TaskGroup } from "../../lib/taskGrouping";
import type { QuickAddContextDefaults } from "../../lib/types";
import { buildQuickAddOverrides, QuickAddPickers, type DraftDueMode } from "./QuickAddPickers";
import { TaskRowList } from "./TaskRow";

interface TaskListPaneProps {
  viewKey?: string;
  title: string;
  subtitle?: string;
  groupView?: GroupedTaskView | null;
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
  onPostponeOverdue?: (overdueTasks: TaskView[]) => Promise<boolean>;
  onOpenMobileDrawer: () => void;
  desktopSidebarCollapsed?: boolean;
  onExpandDesktopSidebar?: () => void;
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
  desktopSidebarCollapsed,
  onExpandDesktopSidebar,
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
  desktopSidebarCollapsed?: boolean;
  onExpandDesktopSidebar?: () => void;
  onClearSearch: () => void;
  onToggleIncludeCompleted: () => void;
  onOpenSync: () => void;
}) {
  return (
    <header className="flex items-center border-b border-[var(--border-subtle)] bg-[var(--bg-surface)] px-3 py-2.5 md:min-h-[70px] md:px-6 md:py-3">
      <div className="mx-auto flex w-full max-w-3xl items-center justify-between gap-2">
        <div className="flex min-w-0 items-center gap-2">
          <SidebarToggleButton
            onOpenMobileDrawer={onOpenMobileDrawer}
            desktopSidebarCollapsed={desktopSidebarCollapsed}
            onExpandDesktopSidebar={onExpandDesktopSidebar}
          />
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

  const targetName = viewKey?.startsWith("all:") ? "收集箱" : title;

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
    <form onSubmit={handleCreate} className="hidden px-3 pt-3 pb-2 md:block md:px-6">
      <div className="mx-auto max-w-3xl">
        <div className="flex items-center gap-1.5 rounded-xl border border-[var(--border-default)] bg-[var(--bg-canvas)] px-2.5 py-1 transition-[border-color,background-color,box-shadow] focus-within:border-[var(--accent-focus)] focus-within:bg-[var(--bg-surface)] focus-within:ring-2 focus-within:ring-[var(--accent-soft-hover)]">
          <PlusIcon className="h-4 w-4 shrink-0 text-[var(--text-tertiary)]" />
          <input
            type="text"
            name="quickTaskTitle"
            autoComplete="off"
            aria-label={`添加任务到${targetName}`}
            value={draftTitle}
            onChange={(e) => setDraftTitle(e.target.value)}
            onKeyDown={preventIMEFormSubmit}
            placeholder={`添加到「${targetName}」，支持 !高 #标签 明天`}
            className="min-h-10 min-w-0 flex-1 bg-transparent text-sm text-[var(--text-primary)] placeholder:text-[var(--text-tertiary)] focus:outline-none"
          />
          <QuickAddPickers
            draftPriority={draftPriority}
            draftDueMode={draftDueMode}
            isTodayView={isTodayView}
            canSubmit={draftTitle.trim().length > 0}
            submitting={submitting}
            onSelectPriority={setDraftPriority}
            onSelectDueMode={setDraftDueMode}
          />
        </div>
        <QuickAddPreviewStrip raw={draftTitle} />
      </div>
    </form>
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
        <span className="hidden md:inline">
          在上方输入框直接录入（支持 <span translate="no" className="font-medium text-[var(--text-primary)]">!高 #标签 明天</span>）按回车创建
        </span>
        <span className="md:hidden">
          点击右下角「+」快速录入（支持 <span translate="no" className="font-medium text-[var(--text-primary)]">!高 #标签 明天</span>）
        </span>
      </p>
    </div>
  );
}

function GroupedTaskSections({
  groups,
  showPostpone,
  postponing,
  listMap,
  tagMap,
  selectedTaskId,
  completingIds,
  onSelectTask,
  onToggleComplete,
  onPostponeOverdue,
}: {
  groups: TaskGroup[];
  showPostpone: boolean;
  postponing: boolean;
  listMap: Map<string, List>;
  tagMap: Map<string, Tag>;
  selectedTaskId: string | null;
  completingIds?: ReadonlySet<string>;
  onSelectTask: (id: string) => void;
  onToggleComplete: (id: string) => Promise<void>;
  onPostponeOverdue?: (overdueTasks: TaskView[]) => void;
}) {
  return (
    <div className="space-y-4">
      {groups.map((group) => (
        <section key={group.key} aria-label={group.label} className="space-y-1">
          <div className="flex items-center justify-between gap-2 px-2 pt-1.5">
            <div className="flex items-center gap-1.5">
              <h2
                className={`text-xs font-semibold ${
                  group.kind === "overdue"
                    ? "text-[var(--status-danger-text)]"
                    : group.kind === "completed"
                      ? "text-[var(--text-tertiary)]"
                      : "text-[var(--text-secondary)]"
                }`}
              >
                {group.label}
              </h2>
              <span className="text-[11px] font-medium tabular-nums text-[var(--text-tertiary)]">
                {group.tasks.length}
              </span>
            </div>
            {group.kind === "overdue" && showPostpone && onPostponeOverdue && (
              <button
                type="button"
                disabled={postponing}
                onClick={() => onPostponeOverdue(group.tasks)}
                className="tg-btn-secondary min-h-10 rounded-lg px-2.5 py-1 text-xs font-medium text-[var(--accent-text)] disabled:opacity-50 md:min-h-8"
              >
                {postponing ? "顺延中…" : "全部顺延到今天"}
              </button>
            )}
          </div>
          <TaskRowList
            tasks={group.tasks}
            listMap={listMap}
            tagMap={tagMap}
            selectedTaskId={selectedTaskId}
            completingIds={completingIds}
            onSelectTask={onSelectTask}
            onToggleComplete={onToggleComplete}
          />
        </section>
      ))}
    </div>
  );
}

function TaskListBody({
  props,
  isSearching,
  activeGroupView,
  postponing,
  listMap,
  tagMap,
  onPostpone,
}: {
  props: TaskListPaneProps;
  isSearching: boolean;
  activeGroupView: GroupedTaskView | null;
  postponing: boolean;
  listMap: Map<string, List>;
  tagMap: Map<string, Tag>;
  onPostpone: (overdueTasks: TaskView[]) => void;
}) {
  if (props.loading && props.tasks.length === 0) {
    return (
      <div role="status" aria-live="polite" className="py-16 text-center text-sm text-[var(--text-secondary)]">
        {isSearching ? "正在搜索…" : "正在加载任务…"}
      </div>
    );
  }
  if (props.tasks.length === 0) {
    return (
      <EmptyTasksState
        isSearching={isSearching}
        searchQuery={props.searchQuery}
        isCompletedView={props.isCompletedView}
        includeCompleted={props.includeCompleted}
        onClearSearch={props.onClearSearch}
        onIncludeCompleted={props.showCompletedToggle ? props.onToggleIncludeCompleted : undefined}
      />
    );
  }
  if (activeGroupView) {
    const groups = groupTasksForView(activeGroupView, props.tasks, msToDateInput(Date.now()));
    return (
      <GroupedTaskSections
        groups={groups}
        showPostpone={activeGroupView === "today" && Boolean(props.onPostponeOverdue)}
        postponing={postponing}
        listMap={listMap}
        tagMap={tagMap}
        selectedTaskId={props.selectedTaskId}
        completingIds={props.completingIds}
        onSelectTask={props.onSelectTask}
        onToggleComplete={props.onToggleComplete}
        onPostponeOverdue={onPostpone}
      />
    );
  }
  return (
    <TaskRowList
      tasks={props.tasks}
      listMap={listMap}
      tagMap={tagMap}
      selectedTaskId={props.selectedTaskId}
      completingIds={props.completingIds}
      onSelectTask={props.onSelectTask}
      onToggleComplete={props.onToggleComplete}
    />
  );
}

export function TaskListPane(props: TaskListPaneProps) {
  const [postponing, setPostponing] = useState(false);
  const listMap = new Map(props.lists.map((l) => [l.id, l]));
  const tagMap = new Map(props.tags.map((t) => [t.id, t]));
  const isSearching = props.searchQuery.trim().length > 0;
  const showQuickAdd = props.showInlineQuickAdd ?? (!isSearching && props.showCompletedToggle);
  const activeGroupView = !isSearching && (props.groupView === "today" || props.groupView === "next7") ? props.groupView : null;

  const handlePostpone = async (overdueTasks: TaskView[]) => {
    if (!props.onPostponeOverdue || postponing) return;
    setPostponing(true);
    try {
      await props.onPostponeOverdue(overdueTasks);
    } finally {
      setPostponing(false);
    }
  };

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
        desktopSidebarCollapsed={props.desktopSidebarCollapsed}
        onExpandDesktopSidebar={props.onExpandDesktopSidebar}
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
          <TaskListBody
            props={props}
            isSearching={isSearching}
            activeGroupView={activeGroupView}
            postponing={postponing}
            listMap={listMap}
            tagMap={tagMap}
            onPostpone={(items) => void handlePostpone(items)}
          />
        </div>
      </div>
    </section>
  );
}
