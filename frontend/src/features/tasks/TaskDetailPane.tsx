import { useEffect, useState, type FormEvent } from "react";
import { BellIcon, CheckIcon, CloseIcon, PlusIcon, TimerIcon, TrashIcon } from "../../components/Icons";
import {
  dateInputToMs,
  datetimeLocalToMs,
  endOfDayMs,
  localTimezone,
  msToDateInput,
  msToDatetimeLocal,
  parseRecurrenceRule,
  PRIORITY_LIST,
} from "../../lib/format";
import type { List, Priority, Tag, TaskDetail, TaskUpdateInput } from "../../mygo";

interface TaskDetailPaneProps {
  detail: TaskDetail | null;
  lists: List[];
  tags: Tag[];
  onClose: () => void;
  onUpdate: (id: string, patch: TaskUpdateInput) => Promise<void>;
  onToggleComplete: (id: string) => Promise<void>;
  onDelete: (id: string) => Promise<void>;
  onStartFocusTask: (taskId: string) => Promise<void>;
  onSetTags: (taskId: string, tagIds: string[]) => Promise<void>;
  onCreateSubtask: (taskId: string, title: string) => Promise<void>;
  onToggleSubtask: (subtaskId: string) => Promise<void>;
  onDeleteSubtask: (subtaskId: string) => Promise<void>;
}

export function TaskDetailPane({
  detail,
  lists,
  tags,
  onClose,
  onUpdate,
  onToggleComplete,
  onDelete,
  onStartFocusTask,
  onSetTags,
  onCreateSubtask,
  onToggleSubtask,
  onDeleteSubtask,
}: TaskDetailPaneProps) {
  const [title, setTitle] = useState("");
  const [notes, setNotes] = useState("");
  const [newSubtask, setNewSubtask] = useState("");

  useEffect(() => {
    setTitle(detail?.title ?? "");
    setNotes(detail?.notes ?? "");
    setNewSubtask("");
  }, [detail?.id, detail?.title, detail?.notes]);

  if (!detail) {
    return (
      <div className="flex h-full items-center justify-center bg-slate-50/60 p-6 text-center text-sm text-slate-400 dark:bg-slate-900/40">
        选择一个任务查看或编辑详情
      </div>
    );
  }

  const isDone = detail.status === "done";
  const currentRule = parseRecurrenceRule(detail.recurrenceRule);

  async function saveTitle() {
    if (!detail) return;
    const trimmed = title.trim();
    if (!trimmed) {
      setTitle(detail.title);
      return;
    }
    if (trimmed !== detail.title) {
      await onUpdate(detail.id, { title: trimmed });
    }
  }

  async function saveNotes() {
    if (!detail) return;
    if (notes !== (detail.notes ?? "")) {
      await onUpdate(detail.id, { notes });
    }
  }

  async function handleAddSubtask(e: FormEvent) {
    e.preventDefault();
    if (!detail || !newSubtask.trim()) return;
    await onCreateSubtask(detail.id, newSubtask.trim());
    setNewSubtask("");
  }

  async function toggleTag(tagId: string) {
    if (!detail) return;
    const has = detail.tagIds.includes(tagId);
    const next = has
      ? detail.tagIds.filter((id) => id !== tagId)
      : [...detail.tagIds, tagId];
    await onSetTags(detail.id, next);
  }

  async function setRecurrence(freq: "" | "daily" | "weekly" | "monthly" | "yearly", interval = 1) {
    if (!detail) return;
    const encoded = freq ? JSON.stringify({ freq, interval }) : "";
    const patch: TaskUpdateInput = { recurrenceRule: encoded, dueTz: localTimezone() };
    if (freq && !detail.dueAtMs) {
      patch.dueAtMs = endOfDayMs(0);
      patch.dueAllDay = true;
    }
    await onUpdate(detail.id, patch);
  }

  return (
    <div className="flex h-full flex-col bg-white dark:bg-slate-950">
      <div className="flex items-center justify-between border-b border-slate-200 px-4 py-3 dark:border-slate-800">
        <button
          type="button"
          onClick={() => void onToggleComplete(detail.id)}
          className={`inline-flex items-center gap-2 rounded-lg border px-2.5 py-1 text-xs font-medium ${
            isDone
              ? "border-emerald-500 bg-emerald-50 text-emerald-700 dark:bg-emerald-950/60 dark:text-emerald-300"
              : "border-slate-200 text-slate-600 hover:bg-slate-50 dark:border-slate-700 dark:text-slate-300"
          }`}
        >
          <CheckIcon className="h-3.5 w-3.5" />
          {isDone ? "已完成" : "标记完成"}
        </button>

        <div className="flex items-center gap-1">
          <button
            type="button"
            onClick={() => void onStartFocusTask(detail.id)}
            title="对此任务开始番茄专注"
            className="inline-flex items-center gap-1 rounded-lg px-2 py-1 text-xs font-medium text-indigo-600 hover:bg-indigo-50 dark:text-indigo-400 dark:hover:bg-indigo-950/60"
          >
            <TimerIcon className="h-3.5 w-3.5" />
            专注
          </button>
          <button
            type="button"
            onClick={() => void onDelete(detail.id)}
            title="删除任务"
            className="rounded-lg p-1.5 text-slate-400 hover:bg-rose-50 hover:text-rose-600 dark:hover:bg-rose-950/60"
          >
            <TrashIcon className="h-4 w-4" />
          </button>
          <button
            type="button"
            onClick={onClose}
            title="关闭详情"
            className="rounded-lg p-1.5 text-slate-400 hover:bg-slate-100 dark:hover:bg-slate-800"
          >
            <CloseIcon className="h-4 w-4" />
          </button>
        </div>
      </div>

      <div className="flex-1 space-y-5 overflow-y-auto p-4">
        <input
          type="text"
          value={title}
          onChange={(e) => setTitle(e.target.value)}
          onBlur={() => void saveTitle()}
          onKeyDown={(e) => {
            if (e.key === "Enter") {
              e.currentTarget.blur();
            }
          }}
          className="w-full bg-transparent text-base font-semibold outline-none"
        />

        <div className="grid grid-cols-2 gap-3 text-xs">
          <label className="space-y-1">
            <span className="block text-slate-400">所属清单</span>
            <select
              value={detail.listId ?? ""}
              onChange={(e) => {
                const val = e.target.value;
                void onUpdate(detail.id, val ? { listId: val } : { clearList: true });
              }}
              className="w-full rounded-lg border border-slate-200 bg-transparent px-2.5 py-1.5 text-sm outline-none focus:border-indigo-500 dark:border-slate-800 dark:bg-slate-900"
            >
              <option value="">收集箱</option>
              {lists.map((l) => (
                <option key={l.id} value={l.id}>
                  {l.name}
                </option>
              ))}
            </select>
          </label>

          <label className="space-y-1">
            <span className="block text-slate-400">截止日期</span>
            <input
              type="date"
              value={msToDateInput(detail.dueAtMs)}
              onChange={(e) => {
                const ms = dateInputToMs(e.target.value);
                void onUpdate(
                  detail.id,
                  ms
                    ? { dueAtMs: ms, dueAllDay: true, dueTz: localTimezone() }
                    : { clearDue: true },
                );
              }}
              className="w-full rounded-lg border border-slate-200 bg-transparent px-2.5 py-1.5 text-sm outline-none focus:border-indigo-500 dark:border-slate-800 dark:bg-slate-900"
            />
          </label>
        </div>

        <div className="flex flex-wrap gap-1.5">
          {[
            { label: "今天", offset: 0 },
            { label: "明天", offset: 1 },
            { label: "下周", offset: 7 },
          ].map((preset) => (
            <button
              key={preset.label}
              type="button"
              onClick={() =>
                void onUpdate(detail.id, {
                  dueAtMs: endOfDayMs(preset.offset),
                  dueAllDay: true,
                  dueTz: localTimezone(),
                })
              }
              className="rounded-md border border-slate-200 px-2 py-1 text-xs text-slate-600 hover:bg-slate-50 dark:border-slate-800 dark:text-slate-300 dark:hover:bg-slate-900"
            >
              {preset.label}
            </button>
          ))}
          {detail.dueAtMs && (
            <button
              type="button"
              onClick={() => void onUpdate(detail.id, { clearDue: true })}
              className="rounded-md border border-slate-200 px-2 py-1 text-xs text-slate-400 hover:text-rose-500 dark:border-slate-800"
            >
              清除日期
            </button>
          )}
        </div>

        <div className="space-y-1.5">
          <span className="block text-xs text-slate-400">优先级（对应四象限）</span>
          <div className="grid grid-cols-4 gap-1.5">
            {PRIORITY_LIST.map((p) => {
              const active = detail.priority === p.value;
              return (
                <button
                  key={p.value}
                  type="button"
                  onClick={() => void onUpdate(detail.id, { priority: p.value as Priority })}
                  className={`rounded-lg border px-2 py-1.5 text-xs font-medium transition ${
                    active
                      ? p.badgeClass
                      : "border-slate-200 text-slate-500 hover:bg-slate-50 dark:border-slate-800 dark:text-slate-400"
                  }`}
                >
                  {p.shortLabel}
                </button>
              );
            })}
          </div>
        </div>

        <div className="space-y-1.5">
          <span className="flex items-center gap-1 text-xs text-slate-400">
            <BellIcon className="h-3.5 w-3.5" />
            提醒时间
          </span>
          <div className="flex items-center gap-2">
            <input
              type="datetime-local"
              value={msToDatetimeLocal(detail.remindAtMs)}
              onChange={(e) => {
                const ms = datetimeLocalToMs(e.target.value);
                void onUpdate(detail.id, ms ? { remindAtMs: ms } : { clearRemind: true });
              }}
              className="min-w-0 flex-1 rounded-lg border border-slate-200 bg-transparent px-2.5 py-1.5 text-sm outline-none focus:border-indigo-500 dark:border-slate-800 dark:bg-slate-900"
            />
            {detail.remindAtMs && (
              <button
                type="button"
                onClick={() => void onUpdate(detail.id, { clearRemind: true })}
                className="rounded-lg border border-slate-200 px-2.5 py-1.5 text-xs text-slate-400 hover:text-rose-500 dark:border-slate-800"
              >
                清除
              </button>
            )}
          </div>
        </div>

        <div className="space-y-1.5">
          <span className="block text-xs text-slate-400">重复规则</span>
          <div className="flex gap-2">
            <select
              value={currentRule?.freq ?? ""}
              onChange={(e) =>
                void setRecurrence(
                  e.target.value as "" | "daily" | "weekly" | "monthly" | "yearly",
                  currentRule?.interval ?? 1,
                )
              }
              className="flex-1 rounded-lg border border-slate-200 bg-transparent px-2.5 py-1.5 text-sm outline-none focus:border-indigo-500 dark:border-slate-800 dark:bg-slate-900"
            >
              <option value="">不重复</option>
              <option value="daily">按天重复</option>
              <option value="weekly">按周重复</option>
              <option value="monthly">按月重复</option>
              <option value="yearly">按年重复</option>
            </select>
            {currentRule && (
              <input
                type="number"
                min={1}
                max={365}
                value={currentRule.interval}
                onChange={(e) =>
                  void setRecurrence(currentRule.freq, Math.max(1, Number(e.target.value) || 1))
                }
                aria-label="重复间隔"
                className="w-20 rounded-lg border border-slate-200 bg-transparent px-2.5 py-1.5 text-sm outline-none focus:border-indigo-500 dark:border-slate-800"
              />
            )}
          </div>
        </div>

        <div className="space-y-1.5">
          <span className="block text-xs text-slate-400">标签</span>
          {tags.length === 0 ? (
            <p className="text-xs text-slate-400">先在左侧边栏新建标签</p>
          ) : (
            <div className="flex flex-wrap gap-1.5">
              {tags.map((tag) => {
                const active = detail.tagIds.includes(tag.id);
                return (
                  <button
                    key={tag.id}
                    type="button"
                    onClick={() => void toggleTag(tag.id)}
                    className={`rounded-full border px-2.5 py-1 text-xs transition ${
                      active
                        ? "border-indigo-500 bg-indigo-600 text-white"
                        : "border-slate-200 text-slate-600 hover:border-indigo-300 dark:border-slate-700 dark:text-slate-300"
                    }`}
                  >
                    #{tag.name}
                  </button>
                );
              })}
            </div>
          )}
        </div>

        <div className="space-y-2">
          <span className="block text-xs text-slate-400">
            子任务 ({detail.subtaskDoneCount}/{detail.subtaskCount})
          </span>
          <ul className="space-y-1">
            {detail.subtasks.map((sub) => (
              <li
                key={sub.id}
                className="group flex items-center gap-2 rounded-lg px-1.5 py-1 hover:bg-slate-50 dark:hover:bg-slate-900"
              >
                <button
                  type="button"
                  onClick={() => void onToggleSubtask(sub.id)}
                  className={`flex h-4 w-4 shrink-0 items-center justify-center rounded border ${
                    sub.done
                      ? "border-emerald-500 bg-emerald-500 text-white"
                      : "border-slate-300 dark:border-slate-600"
                  }`}
                >
                  {sub.done && <CheckIcon className="h-3 w-3" />}
                </button>
                <span className={`min-w-0 flex-1 text-sm ${sub.done ? "text-slate-400 line-through" : ""}`}>
                  {sub.title}
                </span>
                <button
                  type="button"
                  onClick={() => void onDeleteSubtask(sub.id)}
                  className="inline-flex p-1 text-slate-400 hover:text-rose-500 md:hidden md:group-hover:inline-flex"
                  aria-label="删除子任务"
                >
                  <TrashIcon className="h-3.5 w-3.5" />
                </button>
              </li>
            ))}
          </ul>
          <form onSubmit={handleAddSubtask} className="flex gap-1.5">
            <input
              type="text"
              value={newSubtask}
              onChange={(e) => setNewSubtask(e.target.value)}
              placeholder="添加子任务..."
              className="min-w-0 flex-1 rounded-lg border border-slate-200 bg-transparent px-2.5 py-1.5 text-sm outline-none focus:border-indigo-500 dark:border-slate-800"
            />
            <button
              type="submit"
              className="inline-flex items-center rounded-lg border border-slate-200 px-2.5 text-slate-600 hover:bg-slate-50 dark:border-slate-800 dark:text-slate-300"
              aria-label="新增子任务"
            >
              <PlusIcon className="h-4 w-4" />
            </button>
          </form>
        </div>

        <div className="space-y-1.5">
          <span className="block text-xs text-slate-400">备注</span>
          <textarea
            value={notes}
            onChange={(e) => setNotes(e.target.value)}
            onBlur={() => void saveNotes()}
            rows={5}
            placeholder="补充描述、链接或清单笔记..."
            className="w-full resize-none rounded-lg border border-slate-200 bg-transparent p-2.5 text-sm outline-none focus:border-indigo-500 dark:border-slate-800"
          />
        </div>
      </div>
    </div>
  );
}
