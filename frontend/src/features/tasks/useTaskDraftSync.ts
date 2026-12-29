import { useCallback, useEffect, useRef, useState } from "react";
import type { TaskDetail, TaskUpdateInput } from "../../generated/mygo";

interface InFlightSave {
  sentTitle?: string;
  sentNotes?: string;
}

interface PendingPatch {
  patch: TaskUpdateInput;
  sentTitle?: string;
  sentNotes?: string;
}

interface TaskDraftQueue {
  id: string;
  lastPropTitle: string;
  lastPropNotes: string;
  serverTitle: string;
  serverNotes: string;
  staleTitles: Set<string>;
  staleNotes: Set<string>;
  title: string;
  notes: string;
  inFlight: InFlightSave | null;
  pendingFlush: boolean;
}

interface DraftHostRefs {
  queuesRef: React.RefObject<Map<string, TaskDraftQueue>>;
  activeIdRef: React.RefObject<string>;
  mountedRef: React.RefObject<boolean>;
  onUpdateRef: React.RefObject<(id: string, patch: TaskUpdateInput) => Promise<boolean>>;
  markSaved: () => void;
}

function effectiveTitle(q: TaskDraftQueue): string {
  return q.inFlight?.sentTitle ?? q.serverTitle;
}

function effectiveNotes(q: TaskDraftQueue): string {
  return q.inFlight?.sentNotes ?? q.serverNotes;
}

function hasEffectiveDirty(q: TaskDraftQueue): boolean {
  const trimmed = q.title.trim();
  return (trimmed !== "" && trimmed !== effectiveTitle(q)) || q.notes !== effectiveNotes(q);
}

function computeDirtyPatch(q: TaskDraftQueue): PendingPatch | null {
  const patch: TaskUpdateInput = {};
  const trimmed = q.title.trim();
  let sentTitle: string | undefined;
  let sentNotes: string | undefined;
  if (trimmed && trimmed !== q.serverTitle) {
    patch.title = trimmed;
    sentTitle = trimmed;
  }
  if (q.notes !== q.serverNotes) {
    patch.notes = q.notes;
    sentNotes = q.notes;
  }
  return sentTitle !== undefined || sentNotes !== undefined ? { patch, sentTitle, sentNotes } : null;
}

function isSamePatch(a: PendingPatch, b: PendingPatch): boolean {
  return a.sentTitle === b.sentTitle && a.sentNotes === b.sentNotes;
}

function isFullyClean(q: TaskDraftQueue): boolean {
  return q.title.trim() === q.serverTitle && q.notes === q.serverNotes;
}

function clearMatchingStale(
  next: string,
  lastProp: string,
  server: string,
  inFlightSent: string | undefined,
  stale: Set<string>
): boolean {
  if (next !== lastProp) return false;
  if ((inFlightSent === undefined && next === server) || inFlightSent === next) {
    stale.clear();
  }
  return true;
}

function reconcileInFlightStale(next: string, inFlightSent: string | undefined, stale: Set<string>): boolean {
  if (inFlightSent === undefined) return false;
  if (next === inFlightSent) stale.clear();
  else stale.delete(next);
  return true;
}

function syncTitleProp(q: TaskDraftQueue, nextTitle: string, setTitleState?: (v: string) => void) {
  if (clearMatchingStale(nextTitle, q.lastPropTitle, q.serverTitle, q.inFlight?.sentTitle, q.staleTitles)) {
    return;
  }
  q.lastPropTitle = nextTitle;
  if (reconcileInFlightStale(nextTitle, q.inFlight?.sentTitle, q.staleTitles)) return;
  if (nextTitle === q.serverTitle) {
    q.staleTitles.clear();
    return;
  }
  if (q.staleTitles.delete(nextTitle)) return;
  q.staleTitles.clear();
  const prevServerTitle = q.serverTitle;
  q.serverTitle = nextTitle;
  const titleClean = q.title === prevServerTitle || q.title.trim() === prevServerTitle;
  if (titleClean && q.title !== nextTitle) {
    q.title = nextTitle;
    setTitleState?.(nextTitle);
  }
}

function syncNotesProp(q: TaskDraftQueue, nextNotes: string, setNotesState?: (v: string) => void) {
  if (clearMatchingStale(nextNotes, q.lastPropNotes, q.serverNotes, q.inFlight?.sentNotes, q.staleNotes)) {
    return;
  }
  q.lastPropNotes = nextNotes;
  if (reconcileInFlightStale(nextNotes, q.inFlight?.sentNotes, q.staleNotes)) return;
  if (nextNotes === q.serverNotes) {
    q.staleNotes.clear();
    return;
  }
  if (q.staleNotes.delete(nextNotes)) return;
  q.staleNotes.clear();
  const prevServerNotes = q.serverNotes;
  q.serverNotes = nextNotes;
  if (q.notes === prevServerNotes && q.notes !== nextNotes) {
    q.notes = nextNotes;
    setNotesState?.(nextNotes);
  }
}

function syncSameTaskProps(
  q: TaskDraftQueue,
  nextTitle: string,
  nextNotes: string,
  setTitleState?: (v: string) => void,
  setNotesState?: (v: string) => void
) {
  syncTitleProp(q, nextTitle, setTitleState);
  syncNotesProp(q, nextNotes, setNotesState);
}

function recordSupersededStale(q: TaskDraftQueue, pending: PendingPatch, followUp: PendingPatch) {
  if (pending.sentTitle !== undefined && followUp.sentTitle !== undefined && q.lastPropTitle !== pending.sentTitle) {
    q.staleTitles.add(pending.sentTitle);
  }
  if (pending.sentNotes !== undefined && followUp.sentNotes !== undefined && q.lastPropNotes !== pending.sentNotes) {
    q.staleNotes.add(pending.sentNotes);
  }
}

function settleSaveSuccess(q: TaskDraftQueue, pending: PendingPatch, host: DraftHostRefs): boolean {
  if (pending.sentTitle !== undefined) {
    q.serverTitle = pending.sentTitle;
    q.staleTitles.delete(pending.sentTitle);
  }
  if (pending.sentNotes !== undefined) {
    q.serverNotes = pending.sentNotes;
    q.staleNotes.delete(pending.sentNotes);
  }
  const followUp = q.pendingFlush ? computeDirtyPatch(q) : null;
  if (followUp) {
    recordSupersededStale(q, pending, followUp);
    return true;
  }
  q.pendingFlush = false;
  q.inFlight = null;
  if (host.mountedRef.current && host.activeIdRef.current === q.id && isFullyClean(q)) {
    host.markSaved();
  }
  return false;
}

function settleSaveFailure(q: TaskDraftQueue, pending: PendingPatch): boolean {
  const next = q.pendingFlush ? computeDirtyPatch(q) : null;
  q.pendingFlush = false;
  return Boolean(next && !isSamePatch(next, pending));
}

async function drainTaskQueue(q: TaskDraftQueue, host: DraftHostRefs): Promise<void> {
  if (q.inFlight) {
    if (hasEffectiveDirty(q)) q.pendingFlush = true;
    return;
  }
  try {
    while (true) {
      const pending = computeDirtyPatch(q);
      if (!pending) {
        q.pendingFlush = false;
        break;
      }
      q.inFlight = { sentTitle: pending.sentTitle, sentNotes: pending.sentNotes };
      q.pendingFlush = false;
      let ok = false;
      try {
        ok = await host.onUpdateRef.current(q.id, pending.patch);
      } catch {
        ok = false;
      }
      const shouldContinue = ok ? settleSaveSuccess(q, pending, host) : settleSaveFailure(q, pending);
      if (!shouldContinue) break;
    }
  } finally {
    q.inFlight = null;
    if (!q.pendingFlush && host.activeIdRef.current !== q.id) {
      host.queuesRef.current.delete(q.id);
    }
  }
}

function useSavedNotice(mountedRef: React.RefObject<boolean>) {
  const [savedNotice, setSavedNotice] = useState(false);
  const timerRef = useRef<number | null>(null);

  const clearSavedNotice = useCallback(() => {
    if (timerRef.current !== null) {
      window.clearTimeout(timerRef.current);
      timerRef.current = null;
    }
    setSavedNotice(false);
  }, []);

  const markSaved = useCallback(() => {
    if (!mountedRef.current) return;
    setSavedNotice(true);
    if (timerRef.current !== null) window.clearTimeout(timerRef.current);
    timerRef.current = window.setTimeout(() => {
      timerRef.current = null;
      if (mountedRef.current) setSavedNotice(false);
    }, 1800);
  }, [mountedRef]);

  useEffect(() => clearSavedNotice, [clearSavedNotice]);
  return { savedNotice, markSaved, clearSavedNotice };
}

function activateTaskQueue(
  queues: Map<string, TaskDraftQueue>,
  detailId: string,
  detailTitle: string,
  detailNotes: string,
  setTitleState: (v: string) => void,
  setNotesState: (v: string) => void
) {
  if (!detailId) {
    setTitleState("");
    setNotesState("");
    return;
  }
  const existing = queues.get(detailId);
  if (existing) {
    syncSameTaskProps(existing, detailTitle, detailNotes);
    setTitleState(existing.title);
    setNotesState(existing.notes);
    return;
  }
  queues.set(detailId, {
    id: detailId,
    lastPropTitle: detailTitle,
    lastPropNotes: detailNotes,
    serverTitle: detailTitle,
    serverNotes: detailNotes,
    staleTitles: new Set(),
    staleNotes: new Set(),
    title: detailTitle,
    notes: detailNotes,
    inFlight: null,
    pendingFlush: false,
  });
  setTitleState(detailTitle);
  setNotesState(detailNotes);
}

interface DraftEffectArgs {
  detail: TaskDetail | null;
  notes: string;
  queuesRef: React.RefObject<Map<string, TaskDraftQueue>>;
  activeIdRef: React.RefObject<string>;
  debounceTimerRef: React.RefObject<number | null>;
  mountedRef: React.RefObject<boolean>;
  cancelDebounce: () => void;
  flushTask: (taskId: string) => void;
  flushDirty: () => void;
  clearSavedNotice: () => void;
  setTitleState: (v: string) => void;
  setNotesState: (v: string) => void;
}

function useDraftSyncEffects(args: DraftEffectArgs) {
  const {
    detail,
    notes,
    queuesRef,
    activeIdRef,
    debounceTimerRef,
    mountedRef,
    cancelDebounce,
    flushTask,
    flushDirty,
    clearSavedNotice,
    setTitleState,
    setNotesState,
  } = args;
  const detailId = detail?.id ?? "";
  const detailTitle = detail?.title ?? "";
  const detailNotes = detail?.notes ?? "";

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
      flushDirty();
    };
  }, [mountedRef, flushDirty]);

  useEffect(() => {
    if (activeIdRef.current !== detailId) {
      const prevId = activeIdRef.current;
      activeIdRef.current = detailId;
      if (prevId) flushTask(prevId);
      clearSavedNotice();
      activateTaskQueue(queuesRef.current, detailId, detailTitle, detailNotes, setTitleState, setNotesState);
      return;
    }
    const q = detailId ? queuesRef.current.get(detailId) : undefined;
    if (q) syncSameTaskProps(q, detailTitle, detailNotes, setTitleState, setNotesState);
  }, [detail, detailId, detailTitle, detailNotes, activeIdRef, queuesRef, flushTask, clearSavedNotice, setTitleState, setNotesState]);

  useEffect(() => {
    cancelDebounce();
    const q = detailId ? queuesRef.current.get(detailId) : undefined;
    if (!q || q.notes === effectiveNotes(q)) return;
    debounceTimerRef.current = window.setTimeout(() => {
      debounceTimerRef.current = null;
      flushTask(detailId);
    }, 600);
    return cancelDebounce;
  }, [detailId, notes, queuesRef, debounceTimerRef, cancelDebounce, flushTask]);
}

function createDraftHandlers(
  queuesRef: React.RefObject<Map<string, TaskDraftQueue>>,
  activeIdRef: React.RefObject<string>,
  clearSavedNotice: () => void,
  setTitleState: (v: string) => void,
  setNotesState: (v: string) => void,
  flushDirty: () => void
) {
  const setTitle = (value: string) => {
    const q = queuesRef.current.get(activeIdRef.current);
    if (q) q.title = value;
    clearSavedNotice();
    setTitleState(value);
  };

  const setNotes = (value: string) => {
    const q = queuesRef.current.get(activeIdRef.current);
    if (q) q.notes = value;
    clearSavedNotice();
    setNotesState(value);
  };

  const handleTitleBlur = () => {
    const q = queuesRef.current.get(activeIdRef.current);
    if (!q) return;
    if (!q.title.trim()) {
      const restored = effectiveTitle(q);
      q.title = restored;
      setTitleState(restored);
      return;
    }
    flushDirty();
  };

  return { setTitle, setNotes, handleTitleBlur };
}

export function useTaskDraftSync(
  detail: TaskDetail | null,
  onUpdateTask: (id: string, patch: TaskUpdateInput) => Promise<boolean>
) {
  const [title, setTitleState] = useState(() => detail?.title ?? "");
  const [notes, setNotesState] = useState(() => detail?.notes ?? "");
  const queuesRef = useRef<Map<string, TaskDraftQueue>>(new Map());
  const activeIdRef = useRef("");
  const debounceTimerRef = useRef<number | null>(null);
  const mountedRef = useRef(true);
  const onUpdateRef = useRef(onUpdateTask);
  onUpdateRef.current = onUpdateTask;
  const { savedNotice, markSaved, clearSavedNotice } = useSavedNotice(mountedRef);

  const cancelDebounce = useCallback(() => {
    if (debounceTimerRef.current !== null) {
      window.clearTimeout(debounceTimerRef.current);
      debounceTimerRef.current = null;
    }
  }, []);

  const flushTask = useCallback(
    (taskId: string) => {
      cancelDebounce();
      const q = taskId ? queuesRef.current.get(taskId) : undefined;
      if (q) void drainTaskQueue(q, { queuesRef, activeIdRef, mountedRef, onUpdateRef, markSaved });
    },
    [cancelDebounce, markSaved]
  );

  const flushDirty = useCallback(() => flushTask(activeIdRef.current), [flushTask]);

  useDraftSyncEffects({
    detail,
    notes,
    queuesRef,
    activeIdRef,
    debounceTimerRef,
    mountedRef,
    cancelDebounce,
    flushTask,
    flushDirty,
    clearSavedNotice,
    setTitleState,
    setNotesState,
  });

  const { setTitle, setNotes, handleTitleBlur } = createDraftHandlers(
    queuesRef,
    activeIdRef,
    clearSavedNotice,
    setTitleState,
    setNotesState,
    flushDirty
  );

  return { title, notes, savedNotice, setTitle, setNotes, handleTitleBlur, flushDirty };
}
