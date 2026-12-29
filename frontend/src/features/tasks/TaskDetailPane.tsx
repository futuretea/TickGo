import { useCallback, useEffect, useId, useLayoutEffect, useRef, useState } from "react";
import type { List, Priority, Tag, TaskDetail, TaskStatus, TaskUpdateInput } from "../../generated/mygo";
import { CloseIcon, SparklesIcon, TimerIcon, TrashIcon } from "../../components/Icons";
import { SlidingPill } from "../../components/SlidingIndicator";
import { useSlidingIndicator } from "../../hooks/useSlidingIndicator";
import { isIMEComposing } from "../../lib/keyboard";
import { PRIORITY_LIST } from "../../lib/taskMeta";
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
  onSetTags: (taskId: string, tagIds: string[]) => Promise<boolean>;
  onCreateTag: (name: string) => Promise<Tag | undefined>;
  onCreateSubtask: (taskId: string, title: string) => Promise<boolean>;
  onToggleSubtask: (taskId: string, subtaskId: string) => Promise<void>;
  onUpdateSubtaskTitle: (taskId: string, subtaskId: string, title: string) => Promise<boolean>;
  onRequestDeleteSubtask: (taskId: string, subtaskId: string, title: string) => void;
  onStartFocus: (taskId: string, taskTitle: string) => void;
  aiEnabled?: boolean;
  onBreakdownTask?: (taskId: string, taskTitle: string) => void;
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

function AutoSizeTitleField({
  value,
  onChange,
  onBlur,
}: {
  value: string;
  onChange: (v: string) => void;
  onBlur: () => void;
}) {
  const ref = useRef<HTMLTextAreaElement>(null);
  useLayoutEffect(() => {
    const el = ref.current;
    if (!el) return;
    el.style.height = "auto";
    el.style.height = `${Math.max(36, el.scrollHeight)}px`;
  }, [value]);

  return (
    <textarea
      ref={ref}
      rows={1}
      name="taskTitle"
      autoComplete="off"
      aria-label="任务标题"
      value={value}
      placeholder="输入任务标题…"
      onChange={(e) => onChange(e.target.value)}
      onBlur={onBlur}
      onKeyDown={(e) => {
        if (e.key === "Enter" && !isIMEComposing(e)) {
          e.preventDefault();
          e.currentTarget.blur();
        }
      }}
      className="w-full resize-none overflow-hidden rounded-lg border border-transparent bg-transparent px-1.5 py-1 text-base leading-snug font-semibold tracking-tight text-[var(--text-primary)] break-words placeholder:text-[var(--text-tertiary)] transition-colors hover:border-[var(--border-default)] focus:border-[var(--accent-focus)] focus:bg-[var(--bg-canvas)]"
    />
  );
}

function DetailStatusButton({
  status,
  onToggleComplete,
  onRestoreTodo,
}: {
  status: TaskStatus;
  onToggleComplete: () => void;
  onRestoreTodo: () => void;
}) {
  if (status === "wont_do") {
    return (
      <button
        type="button"
        onClick={onRestoreTodo}
        className="tg-pressable min-h-10 shrink-0 whitespace-nowrap rounded-lg border border-amber-500/30 bg-[var(--status-warning-soft)] px-3 py-1.5 text-xs font-medium text-[var(--status-warning-text)] hover:brightness-95"
      >
        不做了（恢复待办）
      </button>
    );
  }
  const isDone = status === "done";
  return (
    <button
      type="button"
      onClick={onToggleComplete}
      className={`tg-pressable min-h-10 shrink-0 whitespace-nowrap rounded-lg border px-3 py-1.5 text-xs font-medium ${
        isDone
          ? "border-[var(--status-success)]/30 bg-[var(--status-success-soft)] text-[var(--status-success-text)] hover:brightness-95"
          : "tg-btn-secondary"
      }`}
    >
      {isDone ? "已完成（点击撤销）" : "标记完成"}
    </button>
  );
}

function DetailHeader({
  status,
  savedNotice,
  showAIBreakdown,
  onToggleComplete,
  onRestoreTodo,
  onStartFocus,
  onBreakdown,
  onClose,
}: {
  status: TaskStatus;
  savedNotice: boolean;
  showAIBreakdown?: boolean;
  onToggleComplete: () => void;
  onRestoreTodo: () => void;
  onStartFocus: () => void;
  onBreakdown?: () => void;
  onClose: () => void;
}) {
  const isTodo = status === "todo";
  return (
    <div className="flex items-center justify-between gap-2 border-b border-[var(--border-subtle)] px-4 py-2.5 lg:min-h-[70px]">
      <DetailStatusButton status={status} onToggleComplete={onToggleComplete} onRestoreTodo={onRestoreTodo} />
      <div className="flex items-center gap-1.5">
        {savedNotice && (
          <span role="status" aria-live="polite" className="tg-chip-enter inline-flex items-center gap-1 text-xs font-medium text-[var(--status-success-text)]">
            <span aria-hidden="true" className="h-1.5 w-1.5 rounded-full bg-[var(--status-success)]" />
            已保存
          </span>
        )}
        {isTodo && showAIBreakdown && onBreakdown && (
          <button
            type="button"
            onClick={onBreakdown}
            className="tg-btn-secondary inline-flex min-h-10 shrink-0 items-center gap-1.5 whitespace-nowrap rounded-lg px-2.5 py-1.5 text-xs font-medium"
          >
            <SparklesIcon className="h-4 w-4 text-[var(--accent)]" />
            <span>AI 拆解</span>
          </button>
        )}
        {isTodo && (
          <button
            type="button"
            onClick={onStartFocus}
            className="tg-pressable inline-flex min-h-10 shrink-0 items-center gap-1.5 whitespace-nowrap rounded-lg bg-[var(--accent-soft)] px-3 py-1.5 text-xs font-medium text-[var(--accent-text)] hover:bg-[var(--accent-soft-hover)]"
          >
            <TimerIcon className="h-4 w-4" />
            <span>专注</span>
          </button>
        )}
        <button
          type="button"
          onClick={onClose}
          aria-label="关闭详情"
          title="关闭详情"
          className="tg-btn-ghost flex h-10 w-10 items-center justify-center rounded-lg"
        >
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
  const slider = useSlidingIndicator(String(detail.priority), detail.id);
  return (
    <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
      <div className="space-y-1.5">
        <label htmlFor={listSelectId} className="block text-[11px] font-medium text-[var(--text-secondary)]">清单</label>
        <select
          id={listSelectId}
          name="taskList"
          value={detail.listId ?? ""}
          onChange={(e) => {
            const v = e.target.value;
            void onUpdateTask(detail.id, v ? { listId: v } : { clearList: true });
          }}
          className="tg-input min-h-10 w-full rounded-lg px-2.5 py-1.5 text-xs lg:min-h-9"
        >
          <option value="">收集箱</option>
          {lists.map((l) => (
            <option key={l.id} value={l.id}>{l.name}</option>
          ))}
        </select>
      </div>
      <div className="space-y-1.5">
        <span className="block text-[11px] font-medium text-[var(--text-secondary)]">优先级 / 象限</span>
        <div ref={slider.containerRef} className="relative grid grid-cols-4 gap-0.5 rounded-lg bg-[var(--bg-surface-muted)] p-0.5" role="group" aria-label="优先级">
          <SlidingPill ready={slider.ready} style={slider.style} className="rounded-md" />
          {PRIORITY_LIST.map((p) => {
            const active = detail.priority === p.value;
            return (
              <button
                key={p.value}
                type="button"
                data-segment-key={String(p.value)}
                aria-pressed={active}
                aria-label={p.label}
                onClick={() => void onUpdateTask(detail.id, { priority: p.value as Priority })}
                className={`relative z-10 min-h-10 rounded-md text-xs font-medium transition-colors duration-[var(--duration-fast)] lg:min-h-8 ${
                  active
                    ? `${p.value === 0 ? "text-[var(--text-primary)]" : p.color} ${slider.ready ? "" : "bg-[var(--bg-surface)] shadow-[var(--shadow-control)]"}`
                    : "text-[var(--text-secondary)] hover:text-[var(--text-primary)]"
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

function DetailFooter({
  status,
  onMarkWontDo,
  onRequestDelete,
}: {
  status: TaskStatus;
  onMarkWontDo: () => void;
  onRequestDelete: () => void;
}) {
  const canMarkWontDo = status === "todo";
  return (
    <div className={`border-t border-[var(--border-subtle)] px-4 py-2.5 ${canMarkWontDo ? "flex items-center gap-2" : ""}`}>
      {canMarkWontDo && (
        <button
          type="button"
          onClick={onMarkWontDo}
          className="tg-btn-secondary tg-pressable flex min-h-10 flex-1 items-center justify-center whitespace-nowrap rounded-xl px-3 py-2 text-xs font-medium"
        >
          不做了
        </button>
      )}
      <button
        type="button"
        onClick={onRequestDelete}
        className={`tg-pressable flex min-h-10 items-center justify-center gap-1.5 whitespace-nowrap rounded-xl border border-[var(--status-danger-border)] bg-[var(--status-danger-soft)] px-3 py-2 text-xs font-medium text-[var(--status-danger-text)] hover:bg-[var(--status-danger)] hover:text-white ${
          canMarkWontDo ? "flex-1" : "w-full"
        }`}
      >
        <TrashIcon className="h-4 w-4 shrink-0" />
        <span>删除任务</span>
      </button>
    </div>
  );
}

export function TaskDetailPane(props: TaskDetailPaneProps) {
  const { detail } = props;
  const draft = useTaskDraftSync(detail, props.onUpdateTask);
  const notesId = useId();

  if (!detail) return null;

  return (
    <aside aria-label="任务详情面板" className="flex h-full w-full shrink-0 flex-col border-l border-[var(--border-subtle)] bg-[var(--bg-surface)] lg:w-[400px]">
      <DetailHeader
        status={detail.status}
        savedNotice={draft.savedNotice}
        showAIBreakdown={Boolean(props.aiEnabled && props.onBreakdownTask && detail.status === "todo")}
        onToggleComplete={() => void props.onToggleComplete(detail.id)}
        onRestoreTodo={() => void props.onUpdateTask(detail.id, { status: "todo" })}
        onStartFocus={() => props.onStartFocus(detail.id, detail.title)}
        onBreakdown={
          props.onBreakdownTask ? () => props.onBreakdownTask?.(detail.id, detail.title) : undefined
        }
        onClose={() => {
          draft.flushDirty();
          props.onClose();
        }}
      />

      <div className="flex-1 space-y-3.5 overflow-y-auto overscroll-contain p-4 pb-6">
        <AutoSizeTitleField value={draft.title} onChange={draft.setTitle} onBlur={draft.handleTitleBlur} />

        <div className="space-y-3 rounded-xl border border-[var(--border-subtle)] bg-[var(--bg-canvas)]/75 p-3">
          <ListAndPriorityRow detail={detail} lists={props.lists} onUpdateTask={props.onUpdateTask} />
          <div className="border-t border-[var(--border-subtle)] pt-2.5">
            <ScheduleRecurrenceSection detail={detail} onUpdateTask={props.onUpdateTask} />
          </div>
        </div>

        <TagPickerSection key={`tags-${detail.id}`} taskId={detail.id} tags={props.tags} assignedTagIds={detail.tagIds ?? []} onSetTags={props.onSetTags} onCreateTag={props.onCreateTag} />
        <SubtaskSection key={`subtasks-${detail.id}`} taskId={detail.id} subtasks={detail.subtasks ?? []} doneCount={detail.subtaskDoneCount} onCreateSubtask={props.onCreateSubtask} onToggleSubtask={props.onToggleSubtask} onUpdateSubtaskTitle={props.onUpdateSubtaskTitle} onRequestDeleteSubtask={props.onRequestDeleteSubtask} />

        <div className="space-y-1.5">
          <label htmlFor={notesId} className="block text-[11px] font-medium text-[var(--text-secondary)]">备注</label>
          <textarea
            id={notesId}
            name="taskNotes"
            rows={4}
            value={draft.notes}
            onChange={(e) => draft.setNotes(e.target.value)}
            onBlur={draft.flushDirty}
            placeholder="补充背景说明、链接或会议纪要…"
            className="tg-input w-full resize-y rounded-xl p-2.5 text-sm leading-relaxed"
          />
        </div>
      </div>

      <DetailFooter
        status={detail.status}
        onMarkWontDo={() => void props.onUpdateTask(detail.id, { status: "wont_do" })}
        onRequestDelete={() => props.onRequestDeleteTask(detail.id, detail.title, detail.subtaskCount)}
      />
    </aside>
  );
}
