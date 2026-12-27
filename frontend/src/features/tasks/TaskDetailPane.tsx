import { useCallback, useEffect, useId, useRef, useState } from "react";
import type { List, Priority, Tag, TaskDetail, TaskUpdateInput } from "../../generated/mygo";
import { CloseIcon, TimerIcon, TrashIcon } from "../../components/Icons";
import { isIMEComposing, PRIORITY_LIST } from "../../lib/format";
import { ScheduleRecurrenceSection } from "./ScheduleRecurrenceSection";
import { SubtaskSection } from "./SubtaskSection";
import { TagPickerSection } from "./TagPickerSection";

interface TaskDetailPaneProps {
  detail: TaskDetail | null;
  lists: List[];
  tags: Tag[];
  onClose: () => void;
  onUpdateTask: (id: string, patch: TaskUpdateInput) => Promise<boolean>;
  onToggleComplete: (id: string) => Promise<void>;
  onRequestDeleteTask: (id: string, title: string, subtaskCount: number) => void;
  onSetTags: (taskId: string, tagIds: string[]) => Promise<void>;
  onCreateTag: (name: string) => Promise<Tag | undefined>;
  onCreateSubtask: (taskId: string, title: string) => Promise<boolean>;
  onToggleSubtask: (taskId: string, subtaskId: string) => Promise<void>;
  onUpdateSubtaskTitle: (taskId: string, subtaskId: string, title: string) => Promise<boolean>;
  onRequestDeleteSubtask: (taskId: string, subtaskId: string, title: string) => void;
  onStartFocus: (taskId: string, taskTitle: string) => void;
}

interface DraftSnapshot {
  id: string;
  serverTitle: string;
  serverNotes: string;
  title: string;
  notes: string;
}

interface PendingPatch {
  patch: TaskUpdateInput;
  sentTitle?: string;
  sentNotes?: string;
}

function computeDirtyPatch(cur: DraftSnapshot): PendingPatch | null {
  if (!cur.id) return null;
  const patch: TaskUpdateInput = {};
  const trimmed = cur.title.trim();
  let sentTitle: string | undefined;
  let sentNotes: string | undefined;
  if (trimmed && trimmed !== cur.serverTitle) {
    patch.title = trimmed;
    sentTitle = trimmed;
  }
  if (cur.notes !== cur.serverNotes) {
    patch.notes = cur.notes;
    sentNotes = cur.notes;
  }
  return sentTitle !== undefined || sentNotes !== undefined ? { patch, sentTitle, sentNotes } : null;
}

function syncSameTaskProps(
  prev: DraftSnapshot,
  nextTitle: string,
  nextNotes: string,
  setTitleState: (v: string) => void,
  setNotesState: (v: string) => void
) {
  const titleClean = prev.title === prev.serverTitle || prev.title.trim() === prev.serverTitle;
  const notesClean = prev.notes === prev.serverNotes;
  prev.serverTitle = nextTitle;
  prev.serverNotes = nextNotes;
  if (titleClean && prev.title !== nextTitle) {
    prev.title = nextTitle;
    setTitleState(nextTitle);
  }
  if (notesClean && prev.notes !== nextNotes) {
    prev.notes = nextNotes;
    setNotesState(nextNotes);
  }
}

interface InFlightSave {
  id: string;
  sentTitle?: string;
  sentNotes?: string;
}

function isSameInFlight(active: InFlightSave | null, id: string, pending: PendingPatch): boolean {
  return Boolean(
    active && active.id === id && active.sentTitle === pending.sentTitle && active.sentNotes === pending.sentNotes
  );
}

function applyConfirmedSave(cur: DraftSnapshot, pending: PendingPatch): boolean {
  if (pending.sentTitle !== undefined) cur.serverTitle = pending.sentTitle;
  if (pending.sentNotes !== undefined) cur.serverNotes = pending.sentNotes;
  return !computeDirtyPatch(cur);
}

function useSavedNotice(mountedRef: React.RefObject<boolean>) {
  const [savedNotice, setSavedNotice] = useState(false);
  const timerRef = useRef<number | null>(null);

  const clearSavedNotice = useCallback(() => setSavedNotice(false), []);
  const markSaved = useCallback(() => {
    if (!mountedRef.current) return;
    setSavedNotice(true);
    if (timerRef.current !== null) window.clearTimeout(timerRef.current);
    timerRef.current = window.setTimeout(() => {
      if (mountedRef.current) setSavedNotice(false);
    }, 1800);
  }, [mountedRef]);

  useEffect(() => () => {
    if (timerRef.current !== null) window.clearTimeout(timerRef.current);
  }, []);

  return { savedNotice, markSaved, clearSavedNotice };
}

function readDetailFields(detail: TaskDetail | null): { id: string; title: string; notes: string } {
  return { id: detail?.id ?? "", title: detail?.title ?? "", notes: detail?.notes ?? "" };
}

function useTaskDraftSync(
  detail: TaskDetail | null,
  onUpdateTask: (id: string, patch: TaskUpdateInput) => Promise<boolean>
) {
  const [title, setTitleState] = useState("");
  const [notes, setNotesState] = useState("");
  const latestRef = useRef<DraftSnapshot>({ id: "", serverTitle: "", serverNotes: "", title: "", notes: "" });
  const inFlightRef = useRef<InFlightSave | null>(null);
  const mountedRef = useRef(true);
  const onUpdateRef = useRef(onUpdateTask);
  onUpdateRef.current = onUpdateTask;
  const { savedNotice, markSaved, clearSavedNotice } = useSavedNotice(mountedRef);

  const flushDirty = useCallback(() => {
    const targetId = latestRef.current.id;
    const pending = computeDirtyPatch(latestRef.current);
    if (!pending || isSameInFlight(inFlightRef.current, targetId, pending)) return;
    const flight: InFlightSave = { id: targetId, sentTitle: pending.sentTitle, sentNotes: pending.sentNotes };
    inFlightRef.current = flight;
    void onUpdateRef.current(targetId, pending.patch)
      .then((ok) => {
        const active = ok && mountedRef.current && latestRef.current.id === targetId;
        if (active && applyConfirmedSave(latestRef.current, pending)) markSaved();
      })
      .catch(() => {})
      .finally(() => {
        if (inFlightRef.current === flight) inFlightRef.current = null;
      });
  }, [markSaved]);

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
      flushDirty();
    };
  }, [flushDirty]);

  const { id: detailId, title: detailTitle, notes: detailNotes } = readDetailFields(detail);

  useEffect(() => {
    if (latestRef.current.id !== detailId) {
      if (latestRef.current.id) flushDirty();
      inFlightRef.current = null;
      setTitleState(detailTitle);
      setNotesState(detailNotes);
      clearSavedNotice();
      latestRef.current = { id: detailId, serverTitle: detailTitle, serverNotes: detailNotes, title: detailTitle, notes: detailNotes };
      return;
    }
    syncSameTaskProps(latestRef.current, detailTitle, detailNotes, setTitleState, setNotesState);
  }, [detailId, detailTitle, detailNotes, flushDirty, clearSavedNotice]);

  useEffect(() => {
    if (!detailId || notes === latestRef.current.serverNotes) return;
    const timer = window.setTimeout(flushDirty, 600);
    return () => window.clearTimeout(timer);
  }, [detailId, notes, flushDirty]);

  const handleTitleBlur = () => {
    if (!latestRef.current.title.trim()) {
      latestRef.current.title = latestRef.current.serverTitle;
      setTitleState(latestRef.current.serverTitle);
      return;
    }
    flushDirty();
  };

  return {
    title,
    notes,
    savedNotice,
    setTitle: (v: string) => { setTitleState(v); latestRef.current.title = v; },
    setNotes: (v: string) => { setNotesState(v); latestRef.current.notes = v; },
    handleTitleBlur,
    flushDirty,
  };
}

function DetailHeader({
  done,
  savedNotice,
  onToggleComplete,
  onStartFocus,
  onClose,
}: {
  done: boolean;
  savedNotice: boolean;
  onToggleComplete: () => void;
  onStartFocus: () => void;
  onClose: () => void;
}) {
  return (
    <div className="flex items-center justify-between gap-2 border-b border-slate-200 px-3 py-2.5 md:px-4 dark:border-slate-800">
      <button
        type="button"
        onClick={onToggleComplete}
        className={`min-h-10 rounded-lg border px-3 py-1.5 text-xs font-medium transition-colors ${
          done
            ? "border-emerald-300 bg-emerald-50 text-emerald-800 hover:bg-emerald-100 dark:border-emerald-800 dark:bg-emerald-950/50 dark:text-emerald-300 dark:hover:bg-emerald-950"
            : "border-slate-200 bg-white text-slate-700 hover:bg-slate-100 active:bg-slate-200 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-200 dark:hover:bg-slate-800"
        }`}
      >
        {done ? "已完成（点击撤销）" : "标记完成"}
      </button>

      <div className="flex items-center gap-1.5">
        {savedNotice && (
          <span role="status" aria-live="polite" className="text-xs font-medium text-emerald-700 dark:text-emerald-400">
            已保存
          </span>
        )}
        <button type="button" onClick={onStartFocus} className="inline-flex min-h-10 items-center gap-1 rounded-lg bg-indigo-50 px-3 py-1.5 text-xs font-medium text-indigo-800 transition-colors hover:bg-indigo-100 active:bg-indigo-200 dark:bg-indigo-950/60 dark:text-indigo-200 dark:hover:bg-indigo-950">
          <TimerIcon className="h-4 w-4" />
          <span>专注</span>
        </button>
        <button type="button" onClick={onClose} aria-label="关闭详情" title="关闭详情" className="flex h-10 w-10 items-center justify-center rounded-lg text-slate-600 transition-colors hover:bg-slate-100 hover:text-slate-900 active:bg-slate-200 dark:text-slate-300 dark:hover:bg-slate-800 dark:hover:text-slate-100">
          <CloseIcon className="h-4 w-4" />
        </button>
      </div>
    </div>
  );
}

function ListAndPriorityRow({
  detail,
  lists,
  onUpdateTask,
}: {
  detail: TaskDetail;
  lists: List[];
  onUpdateTask: (id: string, patch: TaskUpdateInput) => Promise<boolean>;
}) {
  const listSelectId = useId();
  return (
    <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
      <div className="space-y-1">
        <label htmlFor={listSelectId} className="block text-xs font-medium text-slate-600 dark:text-slate-400">清单</label>
        <select
          id={listSelectId}
          name="taskList"
          value={detail.listId ?? ""}
          onChange={(e) => {
            const v = e.target.value;
            void onUpdateTask(detail.id, v ? { listId: v } : { clearList: true });
          }}
          className="min-h-10 w-full rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 text-xs text-slate-900 focus-visible:ring-2 focus-visible:ring-indigo-500 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-100"
        >
          <option value="">收集箱</option>
          {lists.map((l) => (
            <option key={l.id} value={l.id}>{l.name}</option>
          ))}
        </select>
      </div>
      <div className="space-y-1">
        <span className="block text-xs font-medium text-slate-600 dark:text-slate-400">优先级 / 象限</span>
        <div className="grid grid-cols-4 gap-1" role="group" aria-label="优先级">
          {PRIORITY_LIST.map((p) => {
            const active = detail.priority === p.value;
            return (
              <button
                key={p.value}
                type="button"
                aria-pressed={active}
                aria-label={p.label}
                onClick={() => void onUpdateTask(detail.id, { priority: p.value as Priority })}
                className={`min-h-10 rounded-lg border text-xs font-medium transition-colors ${
                  active ? `${p.badgeBg} border-current` : "border-slate-200 bg-white text-slate-700 hover:bg-slate-100 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-300 dark:hover:bg-slate-800"
                }`}
              >
                {p.shortLabel}
              </button>
            );
          })}
        </div>
      </div>
    </div>
  );
}

export function TaskDetailPane(props: TaskDetailPaneProps) {
  const { detail } = props;
  const draft = useTaskDraftSync(detail, props.onUpdateTask);
  const notesId = useId();

  if (!detail) {
    return (
      <aside className="hidden h-full w-96 shrink-0 flex-col items-center justify-center border-l border-slate-200 bg-slate-50/70 p-6 text-center text-sm text-slate-600 lg:flex dark:border-slate-800 dark:bg-slate-900/40 dark:text-slate-400">
        选择一个任务查看或编辑详情
      </aside>
    );
  }

  return (
    <aside className="flex h-full w-full shrink-0 flex-col border-l border-slate-200 bg-white lg:w-96 dark:border-slate-800 dark:bg-slate-950">
      <DetailHeader
        done={detail.status === "done"}
        savedNotice={draft.savedNotice}
        onToggleComplete={() => void props.onToggleComplete(detail.id)}
        onStartFocus={() => props.onStartFocus(detail.id, detail.title)}
        onClose={() => {
          draft.flushDirty();
          props.onClose();
        }}
      />

      <div className="flex-1 space-y-5 overflow-y-auto overscroll-contain p-4">
        <input
          type="text"
          name="taskTitle"
          autoComplete="off"
          aria-label="任务标题"
          value={draft.title}
          placeholder="输入任务标题…"
          onChange={(e) => draft.setTitle(e.target.value)}
          onBlur={draft.handleTitleBlur}
          onKeyDown={(e) => {
            if (e.key === "Enter" && !isIMEComposing(e)) {
              e.preventDefault();
              e.currentTarget.blur();
            }
          }}
          className="w-full rounded-lg border border-transparent bg-transparent px-2 py-1.5 text-base font-semibold text-slate-900 transition-colors hover:border-slate-200 focus:border-indigo-500 focus:bg-white focus-visible:ring-2 focus-visible:ring-indigo-500 dark:text-slate-100 dark:hover:border-slate-700 dark:focus:bg-slate-900"
        />

        <ListAndPriorityRow detail={detail} lists={props.lists} onUpdateTask={props.onUpdateTask} />
        <ScheduleRecurrenceSection detail={detail} onUpdateTask={props.onUpdateTask} />
        <TagPickerSection key={`tags-${detail.id}`} taskId={detail.id} tags={props.tags} assignedTagIds={detail.tagIds ?? []} onSetTags={props.onSetTags} onCreateTag={props.onCreateTag} />
        <SubtaskSection key={`subtasks-${detail.id}`} taskId={detail.id} subtasks={detail.subtasks ?? []} doneCount={detail.subtaskDoneCount} onCreateSubtask={props.onCreateSubtask} onToggleSubtask={props.onToggleSubtask} onUpdateSubtaskTitle={props.onUpdateSubtaskTitle} onRequestDeleteSubtask={props.onRequestDeleteSubtask} />

        <div className="space-y-1.5">
          <label htmlFor={notesId} className="block text-xs font-medium text-slate-600 dark:text-slate-400">备注</label>
          <textarea
            id={notesId}
            name="taskNotes"
            rows={4}
            value={draft.notes}
            onChange={(e) => draft.setNotes(e.target.value)}
            onBlur={draft.flushDirty}
            placeholder="补充背景说明、链接或会议纪要…"
            className="w-full resize-y rounded-lg border border-slate-200 bg-white p-2.5 text-sm leading-relaxed text-slate-900 placeholder:text-slate-500 focus-visible:ring-2 focus-visible:ring-indigo-500 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-100 dark:placeholder:text-slate-400"
          />
        </div>
      </div>

      <div className="border-t border-slate-200 px-4 py-2.5 dark:border-slate-800">
        <button type="button" onClick={() => props.onRequestDeleteTask(detail.id, detail.title, detail.subtaskCount)} className="flex min-h-10 w-full items-center justify-center gap-1.5 rounded-xl border border-rose-200 bg-rose-50/70 px-3 py-2 text-xs font-medium text-rose-700 transition-colors hover:bg-rose-100 active:bg-rose-200 dark:border-rose-900/60 dark:bg-rose-950/40 dark:text-rose-300 dark:hover:bg-rose-950/70">
          <TrashIcon className="h-4 w-4" />
          <span>删除任务</span>
        </button>
      </div>
    </aside>
  );
}
