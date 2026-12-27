import { useState, type DragEvent, type FormEvent } from "react";
import { CheckIcon, MenuIcon, PlusIcon } from "../../components/Icons";
import { formatDueBadge, PRIORITY_LIST } from "../../lib/format";
import type { List, Priority, TaskView } from "../../mygo";

interface QuadrantViewProps {
  tasks: TaskView[];
  lists: List[];
  selectedTaskId: string | null;
  onSelectTask: (id: string) => void;
  onToggleComplete: (id: string) => Promise<void>;
  onMovePriority: (taskId: string, priority: Priority) => Promise<void>;
  onQuickAddInQuadrant: (title: string, priority: Priority, listId?: string) => Promise<void>;
  onOpenMobileDrawer: () => void;
}

const QUADRANT_CONFIG: Array<{
  priority: Priority;
  code: string;
  title: string;
  subtitle: string;
  headerBg: string;
  borderAccent: string;
}> = [
  {
    priority: 3,
    code: "I",
    title: "重要且紧急",
    subtitle: "高优先级 · 立即处理",
    headerBg: "bg-rose-50/90 text-rose-700 dark:bg-rose-950/40 dark:text-rose-300",
    borderAccent: "border-rose-200 dark:border-rose-900/60",
  },
  {
    priority: 2,
    code: "II",
    title: "重要不紧急",
    subtitle: "中优先级 · 计划推进",
    headerBg: "bg-amber-50/90 text-amber-700 dark:bg-amber-950/40 dark:text-amber-300",
    borderAccent: "border-amber-200 dark:border-amber-900/60",
  },
  {
    priority: 1,
    code: "III",
    title: "不重要但紧急",
    subtitle: "低优先级 · 尽快收口",
    headerBg: "bg-sky-50/90 text-sky-700 dark:bg-sky-950/40 dark:text-sky-300",
    borderAccent: "border-sky-200 dark:border-sky-900/60",
  },
  {
    priority: 0,
    code: "IV",
    title: "不重要不紧急",
    subtitle: "无优先级 · 有空再看",
    headerBg: "bg-slate-100/90 text-slate-600 dark:bg-slate-900 dark:text-slate-300",
    borderAccent: "border-slate-200 dark:border-slate-800",
  },
];

export function QuadrantView({
  tasks,
  lists,
  selectedTaskId,
  onSelectTask,
  onToggleComplete,
  onMovePriority,
  onQuickAddInQuadrant,
  onOpenMobileDrawer,
}: QuadrantViewProps) {
  const [listFilter, setListFilter] = useState<string>("all");
  const [dragOverPriority, setDragOverPriority] = useState<Priority | null>(null);
  const [drafts, setDrafts] = useState<Record<number, string>>({});

  const activeTasks = tasks.filter((t) => {
    if (t.status === "done") return false;
    if (listFilter === "all") return true;
    if (listFilter === "inbox") return !t.listId;
    return t.listId === listFilter;
  });

  function handleDragStart(e: DragEvent, taskId: string) {
    e.dataTransfer.setData("text/tickgo-task-id", taskId);
    e.dataTransfer.effectAllowed = "move";
  }

  async function handleDrop(e: DragEvent, targetPriority: Priority) {
    e.preventDefault();
    setDragOverPriority(null);
    const taskId = e.dataTransfer.getData("text/tickgo-task-id");
    if (!taskId) return;
    await onMovePriority(taskId, targetPriority);
  }

  async function submitQuadrantAdd(e: FormEvent, priority: Priority) {
    e.preventDefault();
    const raw = (drafts[priority] ?? "").trim();
    if (!raw) return;
    const targetListId = listFilter !== "all" && listFilter !== "inbox" ? listFilter : undefined;
    await onQuickAddInQuadrant(raw, priority, targetListId);
    setDrafts((prev) => ({ ...prev, [priority]: "" }));
  }

  return (
    <div className="flex h-full flex-col bg-slate-50/70 dark:bg-slate-950">
      <header className="flex items-center justify-between gap-3 border-b border-slate-200 bg-white px-4 py-3 dark:border-slate-800 dark:bg-slate-950">
        <div className="flex items-center gap-2.5">
          <button
            type="button"
            onClick={onOpenMobileDrawer}
            className="rounded-lg p-1.5 text-slate-500 hover:bg-slate-100 md:hidden dark:hover:bg-slate-800"
            aria-label="打开侧边栏"
          >
            <MenuIcon className="h-5 w-5" />
          </button>
          <div>
            <h1 className="text-lg font-semibold tracking-tight">四象限</h1>
            <p className="text-xs text-slate-400">拖拽任务卡片即可跨象限调整优先级</p>
          </div>
        </div>

        <select
          value={listFilter}
          onChange={(e) => setListFilter(e.target.value)}
          className="rounded-lg border border-slate-200 bg-transparent px-2.5 py-1.5 text-xs font-medium outline-none focus:border-indigo-500 dark:border-slate-800 dark:bg-slate-900"
        >
          <option value="all">全部清单</option>
          <option value="inbox">仅收集箱</option>
          {lists.map((l) => (
            <option key={l.id} value={l.id}>
              {l.name}
            </option>
          ))}
        </select>
      </header>

      <div className="grid min-h-0 flex-1 grid-cols-1 gap-3 overflow-y-auto p-3 sm:grid-cols-2">
        {QUADRANT_CONFIG.map((q) => {
          const items = activeTasks.filter((t) => t.priority === q.priority);
          const isOver = dragOverPriority === q.priority;
          const pMeta = PRIORITY_LIST.find((p) => p.value === q.priority)!;

          return (
            <section
              key={q.priority}
              onDragOver={(e) => {
                e.preventDefault();
                setDragOverPriority(q.priority);
              }}
              onDragLeave={() => setDragOverPriority(null)}
              onDrop={(e) => void handleDrop(e, q.priority)}
              className={`flex min-h-56 flex-col overflow-hidden rounded-xl border bg-white transition dark:bg-slate-900/70 ${
                isOver
                  ? "border-indigo-500 ring-2 ring-indigo-500/30"
                  : q.borderAccent
              }`}
            >
              <div className={`flex items-center justify-between px-3.5 py-2.5 ${q.headerBg}`}>
                <div className="flex items-center gap-2">
                  <span className="flex h-5 w-5 items-center justify-center rounded-full bg-white/70 text-[11px] font-bold dark:bg-slate-950/60">
                    {q.code}
                  </span>
                  <div>
                    <h2 className="text-sm font-semibold">{q.title}</h2>
                    <p className="text-[11px] opacity-75">{q.subtitle}</p>
                  </div>
                </div>
                <span className="text-xs font-semibold tabular-nums opacity-75">{items.length}</span>
              </div>

              <div className="flex-1 space-y-1 overflow-y-auto p-2">
                {items.length === 0 ? (
                  <div className="flex h-20 items-center justify-center text-xs text-slate-400">
                    拖入任务或下方快速新建
                  </div>
                ) : (
                  items.map((task) => {
                    const due = formatDueBadge(task.dueAtMs);
                    const selected = selectedTaskId === task.id;
                    return (
                      <div
                        key={task.id}
                        draggable
                        onDragStart={(e) => handleDragStart(e, task.id)}
                        onClick={() => onSelectTask(task.id)}
                        className={`group flex min-h-11 cursor-grab items-center gap-2.5 rounded-lg px-2.5 py-2 text-sm active:cursor-grabbing ${
                          selected
                            ? "bg-indigo-50 ring-1 ring-indigo-200 dark:bg-indigo-950/50 dark:ring-indigo-800"
                            : "hover:bg-slate-50 dark:hover:bg-slate-800/60"
                        }`}
                      >
                        <button
                          type="button"
                          onClick={(e) => {
                            e.stopPropagation();
                            void onToggleComplete(task.id);
                          }}
                          aria-label="完成任务"
                          className={`flex h-5 w-5 shrink-0 items-center justify-center rounded-full border-2 ${pMeta.ringClass}`}
                        >
                          <CheckIcon className="h-3 w-3 opacity-0 hover:opacity-50" />
                        </button>
                        <span className="min-w-0 flex-1 truncate">{task.title}</span>
                        {due && (
                          <span
                            className={`shrink-0 text-[11px] ${
                              due.overdue ? "text-rose-500" : "text-slate-400"
                            }`}
                          >
                            {due.text}
                          </span>
                        )}
                        <select
                          aria-label="切换象限"
                          value={task.priority}
                          onClick={(e) => e.stopPropagation()}
                          onChange={(e) => {
                            e.stopPropagation();
                            void onMovePriority(task.id, Number(e.target.value) as Priority);
                          }}
                          className="shrink-0 rounded border border-slate-200 bg-transparent px-1 py-0.5 text-[11px] text-slate-500 md:hidden md:group-hover:inline-block dark:border-slate-700 dark:bg-slate-900 dark:text-slate-300"
                        >
                          <option value={3}>I</option>
                          <option value={2}>II</option>
                          <option value={1}>III</option>
                          <option value={0}>IV</option>
                        </select>
                      </div>
                    );
                  })
                )}
              </div>

              <form
                onSubmit={(e) => void submitQuadrantAdd(e, q.priority)}
                className="flex items-center gap-1.5 border-t border-slate-100 px-2.5 py-1.5 dark:border-slate-800"
              >
                <PlusIcon className="h-3.5 w-3.5 shrink-0 text-slate-400" />
                <input
                  type="text"
                  value={drafts[q.priority] ?? ""}
                  onChange={(e) => setDrafts((prev) => ({ ...prev, [q.priority]: e.target.value }))}
                  placeholder={`添加到${q.title}...`}
                  className="min-w-0 flex-1 bg-transparent text-xs outline-none placeholder:text-slate-400"
                />
              </form>
            </section>
          );
        })}
      </div>
    </div>
  );
}
