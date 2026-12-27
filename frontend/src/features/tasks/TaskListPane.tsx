import { useState, type FormEvent } from "react";
import {
  CheckIcon,
  CloudIcon,
  MenuIcon,
  PlusIcon,
  RepeatIcon,
} from "../../components/Icons";
import {
  endOfDayMs,
  formatDueBadge,
  formatRecurrenceLabel,
  getPriorityMeta,
} from "../../lib/format";
import type { List, Priority, Status as SyncStatus, Tag, TaskView } from "../../mygo";

interface TaskListPaneProps {
  title: string;
  subtitle?: string;
  tasks: TaskView[];
  selectedTaskId: string | null;
  onSelectTask: (id: string) => void;
  onToggleComplete: (id: string) => Promise<void>;
  onQuickCreate: (payload: { title: string; priority: Priority; dueAtMs?: number }) => Promise<void>;
  includeCompleted: boolean;
  onToggleIncludeCompleted: () => void;
  showCompletedToggle: boolean;
  listsById: Map<string, List>;
  tagsById: Map<string, Tag>;
  syncStatus: SyncStatus | null;
  onOpenSync: () => void;
  onOpenMobileDrawer: () => void;
}

export function TaskListPane({
  title,
  subtitle,
  tasks,
  selectedTaskId,
  onSelectTask,
  onToggleComplete,
  onQuickCreate,
  includeCompleted,
  onToggleIncludeCompleted,
  showCompletedToggle,
  listsById,
  tagsById,
  syncStatus,
  onOpenSync,
  onOpenMobileDrawer,
}: TaskListPaneProps) {
  const [draftTitle, setDraftTitle] = useState("");
  const [draftPriority, setDraftPriority] = useState<Priority>(0);
  const [draftDueMode, setDraftDueMode] = useState<"none" | "today" | "tomorrow">("none");

  async function handleSubmit(e: FormEvent) {
    e.preventDefault();
    if (!draftTitle.trim()) return;
    const dueAtMs =
      draftDueMode === "today"
        ? endOfDayMs(0)
        : draftDueMode === "tomorrow"
          ? endOfDayMs(1)
          : undefined;
    await onQuickCreate({
      title: draftTitle.trim(),
      priority: draftPriority,
      dueAtMs,
    });
    setDraftTitle("");
  }

  function cyclePriority() {
    setDraftPriority((p) => ((p + 1) % 4) as Priority);
  }

  const draftPriorityMeta = getPriorityMeta(draftPriority);

  return (
    <div className="flex h-full flex-col bg-white dark:bg-slate-950">
      <header className="flex items-center justify-between gap-3 border-b border-slate-200 px-4 py-3 dark:border-slate-800">
        <div className="flex min-w-0 items-center gap-2.5">
          <button
            type="button"
            onClick={onOpenMobileDrawer}
            className="rounded-lg p-1.5 text-slate-500 hover:bg-slate-100 md:hidden dark:hover:bg-slate-800"
            aria-label="打开侧边栏"
          >
            <MenuIcon className="h-5 w-5" />
          </button>
          <div className="min-w-0">
            <h1 className="truncate text-lg font-semibold tracking-tight">{title}</h1>
            {subtitle && (
              <p className="truncate text-xs text-slate-400">{subtitle}</p>
            )}
          </div>
        </div>
        <div className="flex shrink-0 items-center gap-1.5">
          {showCompletedToggle && (
            <button
              type="button"
              onClick={onToggleIncludeCompleted}
              className={`rounded-lg border px-2.5 py-1 text-xs font-medium transition ${
                includeCompleted
                  ? "border-indigo-500 bg-indigo-50 text-indigo-700 dark:bg-indigo-950/60 dark:text-indigo-300"
                  : "border-slate-200 text-slate-500 hover:bg-slate-50 dark:border-slate-800 dark:text-slate-400 dark:hover:bg-slate-900"
              }`}
            >
              {includeCompleted ? "隐藏已完成" : "显示已完成"}
            </button>
          )}
          <button
            type="button"
            onClick={onOpenSync}
            aria-label="同步状态"
            className="relative flex h-9 w-9 items-center justify-center rounded-lg text-slate-500 hover:bg-slate-100 md:hidden dark:hover:bg-slate-800"
          >
            <CloudIcon
              className={`h-5 w-5 ${
                syncStatus?.state === "auth_expired" || syncStatus?.state === "error"
                  ? "text-rose-500"
                  : syncStatus?.loggedIn
                    ? "text-emerald-500"
                    : "text-slate-400"
              }`}
            />
            {(syncStatus?.pendingCount ?? 0) > 0 && (
              <span className="absolute top-1 right-1 h-2 w-2 rounded-full bg-indigo-500" />
            )}
          </button>
        </div>
      </header>

      {showCompletedToggle && (
        <form
          onSubmit={handleSubmit}
          className="border-b border-slate-100 px-4 py-3 dark:border-slate-900"
        >
          <div className="flex items-center gap-2 rounded-xl border border-slate-200 bg-slate-50/70 px-3 py-2 focus-within:border-indigo-500 focus-within:bg-white dark:border-slate-800 dark:bg-slate-900/70 dark:focus-within:bg-slate-950">
            <PlusIcon className="h-4 w-4 shrink-0 text-slate-400" />
            <input
              type="text"
              value={draftTitle}
              onChange={(e) => setDraftTitle(e.target.value)}
              placeholder={`添加任务到「${title}」，按回车保存...`}
              className="min-w-0 flex-1 bg-transparent text-sm outline-none placeholder:text-slate-400"
            />
            <button
              type="button"
              onClick={cyclePriority}
              title="切换优先级"
              className={`shrink-0 rounded-md border px-2 py-0.5 text-xs font-medium ${draftPriorityMeta.badgeClass}`}
            >
              !{draftPriorityMeta.shortLabel}
            </button>
            <button
              type="button"
              onClick={() =>
                setDraftDueMode((m) =>
                  m === "none" ? "today" : m === "today" ? "tomorrow" : "none",
                )
              }
              title="切换快捷日期"
              className={`shrink-0 rounded-md border px-2 py-0.5 text-xs font-medium ${
                draftDueMode !== "none"
                  ? "border-indigo-300 bg-indigo-50 text-indigo-700 dark:border-indigo-700 dark:bg-indigo-950/60 dark:text-indigo-300"
                  : "border-slate-200 text-slate-500 dark:border-slate-700 dark:text-slate-400"
              }`}
            >
              {draftDueMode === "none" ? "日期" : draftDueMode === "today" ? "今天" : "明天"}
            </button>
          </div>
        </form>
      )}

      <div className="flex-1 overflow-y-auto px-2 py-2">
        {tasks.length === 0 ? (
          <div className="flex h-48 flex-col items-center justify-center text-center text-sm text-slate-400">
            <p>这里还没有任务</p>
            <p className="mt-1 text-xs">在上方输入框按回车即可快速新建</p>
          </div>
        ) : (
          <ul className="space-y-1">
            {tasks.map((task) => {
              const isDone = task.status === "done";
              const isSelected = selectedTaskId === task.id;
              const pMeta = getPriorityMeta(task.priority);
              const due = formatDueBadge(task.dueAtMs);
              const repeatLabel = formatRecurrenceLabel(task.recurrenceRule);
              const list = task.listId ? listsById.get(task.listId) : undefined;

              return (
                <li key={task.id}>
                  <div
                    onClick={() => onSelectTask(task.id)}
                    role="button"
                    tabIndex={0}
                    onKeyDown={(e) => {
                      if (e.key === "Enter" || e.key === " ") {
                        e.preventDefault();
                        onSelectTask(task.id);
                      }
                    }}
                    className={`flex min-h-11 cursor-pointer items-start gap-3 rounded-xl px-3 py-2.5 transition ${
                      isSelected
                        ? "bg-indigo-50/90 ring-1 ring-indigo-200 dark:bg-indigo-950/40 dark:ring-indigo-800"
                        : "hover:bg-slate-50 dark:hover:bg-slate-900/70"
                    }`}
                  >
                    <button
                      type="button"
                      onClick={(e) => {
                        e.stopPropagation();
                        void onToggleComplete(task.id);
                      }}
                      aria-label={isDone ? "标记为未完成" : "标记为已完成"}
                      className={`mt-0.5 flex h-5 w-5 shrink-0 items-center justify-center rounded-full border-2 transition ${
                        isDone
                          ? "border-emerald-500 bg-emerald-500 text-white"
                          : `${pMeta.ringClass} hover:bg-slate-100 dark:hover:bg-slate-800`
                      }`}
                    >
                      {isDone && <CheckIcon className="h-3 w-3" />}
                    </button>

                    <div className="min-w-0 flex-1">
                      <p
                        className={`text-sm leading-snug ${
                          isDone ? "text-slate-400 line-through" : "font-medium text-slate-800 dark:text-slate-100"
                        }`}
                      >
                        {task.title}
                      </p>

                      <div className="mt-1 flex flex-wrap items-center gap-x-2.5 gap-y-1 text-xs">
                        {due && (
                          <span
                            className={
                              due.overdue && !isDone
                                ? "font-medium text-rose-600 dark:text-rose-400"
                                : due.isToday
                                  ? "font-medium text-indigo-600 dark:text-indigo-400"
                                  : "text-slate-500 dark:text-slate-400"
                            }
                          >
                            {due.text}
                          </span>
                        )}
                        {repeatLabel && (
                          <span className="inline-flex items-center gap-1 text-slate-400">
                            <RepeatIcon className="h-3 w-3" />
                            {repeatLabel}
                          </span>
                        )}
                        {task.subtaskCount > 0 && (
                          <span className="tabular-nums text-slate-400">
                            子任务 {task.subtaskDoneCount}/{task.subtaskCount}
                          </span>
                        )}
                        {list && (
                          <span className="inline-flex items-center gap-1 text-slate-500 dark:text-slate-400">
                            <span
                              className="h-2 w-2 rounded-full"
                              style={{ backgroundColor: list.color || "#6366f1" }}
                            />
                            {list.name}
                          </span>
                        )}
                        {task.tagIds.map((tid) => {
                          const tag = tagsById.get(tid);
                          if (!tag) return null;
                          return (
                            <span
                              key={tid}
                              className="rounded bg-slate-100 px-1.5 py-0.5 text-[11px] text-slate-600 dark:bg-slate-800 dark:text-slate-300"
                            >
                              #{tag.name}
                            </span>
                          );
                        })}
                      </div>
                    </div>
                  </div>
                </li>
              );
            })}
          </ul>
        )}
      </div>
    </div>
  );
}
