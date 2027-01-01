import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  AppService,
  ListService,
  PomodoroService,
  SyncService,
  TagService,
  TaskService,
  events,
  type AppInfo,
  type FocusStats,
  type List,
  type SidebarCounts,
  type Snapshot,
  type Status as SyncStatus,
  type Tag,
  type TaskDetail,
  type TaskFilter,
  type TaskView,
} from "../generated/mygo";
import { formatUserError } from "../lib/errors";
import { localTimezone } from "../lib/date";
import type { NavMode, ToastMessage } from "../lib/types";

export interface WorkspaceState {
  navMode: NavMode;
  setNavMode: (mode: NavMode) => void;
  searchQuery: string;
  setSearchQuery: (q: string) => void;
  isSearching: boolean;
  searchLoading: boolean;
  searchTasks: TaskView[];
  includeCompleted: boolean;
  setIncludeCompleted: (v: boolean) => void;
  effectiveIncludeCompleted: boolean;
  lists: List[];
  tags: Tag[];
  counts: SidebarCounts | null;
  tasks: TaskView[];
  allActiveTasks: TaskView[];
  completingIds: ReadonlySet<string>;
  markCompleting: (taskId: string, active: boolean) => void;
  selectedTaskId: string | null;
  selectTask: (id: string | null) => void;
  detail: TaskDetail | null;
  pomodoro: Snapshot | null;
  pomodoroTaskDetail: TaskDetail | null;
  focusStats: FocusStats | null;
  syncStatus: SyncStatus | null;
  appInfo: AppInfo | null;
  loading: boolean;
  error: string | null;
  errorRetryable: boolean;
  setError: (msg: string | null, retryable?: boolean) => void;
  toast: ToastMessage | null;
  showToast: (msg: string | ToastMessage) => void;
  dismissToast: () => void;
  selectedTaskIdRef: React.RefObject<string | null>;
  scheduleRefresh: (delayMs?: number) => void;
  refreshNow: () => Promise<void>;
  refreshDetailIfSelected: (taskId: string) => Promise<void>;
  setPomodoro: React.Dispatch<React.SetStateAction<Snapshot | null>>;
  setSyncStatus: React.Dispatch<React.SetStateAction<SyncStatus | null>>;
}

interface WorkspaceData {
  lists: List[];
  tags: Tag[];
  counts: SidebarCounts | null;
  tasks: TaskView[];
  allActiveTasks: TaskView[];
  pomodoro: Snapshot | null;
  pomodoroTaskDetail: TaskDetail | null;
  focusStats: FocusStats | null;
  syncStatus: SyncStatus | null;
  appInfo: AppInfo | null;
}

const EMPTY_DATA: WorkspaceData = {
  lists: [],
  tags: [],
  counts: null,
  tasks: [],
  allActiveTasks: [],
  pomodoro: null,
  pomodoroTaskDetail: null,
  focusStats: null,
  syncStatus: null,
  appInfo: null,
};

export function buildTaskFilter(
  navMode: NavMode,
  searchQuery: string,
  includeCompleted: boolean,
  nowMs: number,
  tz: string
): TaskFilter {
  const trimmed = searchQuery.trim();
  const baseView = navMode.kind === "tasks" ? navMode.view : "all";
  const includeDone =
    baseView === "completed" || (!trimmed && navMode.kind === "pomodoro") ? true : includeCompleted;
  return {
    view: trimmed ? "all" : baseView,
    listId: !trimmed && navMode.kind === "tasks" ? navMode.listId : undefined,
    tagId: !trimmed && navMode.kind === "tasks" ? navMode.tagId : undefined,
    searchQuery: trimmed || undefined,
    includeCompleted: includeDone,
    nowMs,
    timezone: tz,
  };
}

function isSameAsAllActive(filter: TaskFilter): boolean {
  return (
    filter.view === "all" &&
    !filter.listId &&
    !filter.tagId &&
    !filter.searchQuery &&
    !filter.includeCompleted
  );
}

async function fetchWorkspaceSnapshot(
  filter: TaskFilter,
  nowMs: number,
  tz: string,
  navMode: NavMode
): Promise<WorkspaceData> {
  const allActivePromise = TaskService.query({ view: "all", includeCompleted: false, nowMs, timezone: tz });
  const tasksPromise = isSameAsAllActive(filter) ? allActivePromise : TaskService.query(filter);
  const [ls, ts, cnt, tlist, allActive, pomoSnap, fStats, sStatus, info] = await Promise.all([
    ListService.list(),
    TagService.list(),
    TaskService.sidebarCounts(nowMs, tz),
    tasksPromise,
    allActivePromise,
    PomodoroService.state(),
    PomodoroService.stats(nowMs, tz),
    SyncService.status(),
    AppService.info(),
  ]);
  const pomodoroTaskDetail =
    navMode.kind === "pomodoro" && pomoSnap?.taskId
      ? await TaskService.getDetail(pomoSnap.taskId).catch(() => null)
      : null;
  return {
    lists: ls ?? [],
    tags: ts ?? [],
    counts: cnt,
    tasks: tlist ?? [],
    allActiveTasks: allActive ?? [],
    pomodoro: pomoSnap,
    pomodoroTaskDetail,
    focusStats: fStats,
    syncStatus: sStatus,
    appInfo: info,
  };
}

function useToastMessage() {
  const [toast, setToast] = useState<ToastMessage | null>(null);
  const timerRef = useRef<number | null>(null);

  const dismissToast = useCallback(() => {
    if (timerRef.current !== null) {
      window.clearTimeout(timerRef.current);
      timerRef.current = null;
    }
    setToast(null);
  }, []);

  const showToast = useCallback((msg: string | ToastMessage) => {
    const normalized: ToastMessage = typeof msg === "string" ? { message: msg } : msg;
    setToast(normalized);
    if (timerRef.current !== null) window.clearTimeout(timerRef.current);
    const timeoutMs = normalized.actionLabel ? 4500 : 3500;
    timerRef.current = window.setTimeout(() => {
      setToast(null);
      timerRef.current = null;
    }, timeoutMs);
  }, []);

  useEffect(() => () => {
    if (timerRef.current !== null) window.clearTimeout(timerRef.current);
  }, []);

  return { toast, showToast, dismissToast };
}

function useDetailSelection() {
  const [selectedTaskId, setSelectedTaskId] = useState<string | null>(null);
  const [detail, setDetail] = useState<TaskDetail | null>(null);
  const selectedTaskIdRef = useRef<string | null>(null);
  const detailReqIdRef = useRef(0);

  const loadDetail = useCallback(async (taskId: string | null) => {
    const reqId = ++detailReqIdRef.current;
    if (!taskId) {
      setDetail(null);
      return;
    }
    try {
      const d = await TaskService.getDetail(taskId);
      if (reqId === detailReqIdRef.current && selectedTaskIdRef.current === taskId) {
        setDetail(d);
      }
    } catch {
      if (reqId === detailReqIdRef.current && selectedTaskIdRef.current === taskId) {
        setDetail(null);
        selectedTaskIdRef.current = null;
        setSelectedTaskId(null);
      }
    }
  }, []);

  const selectTask = useCallback(
    (id: string | null) => {
      selectedTaskIdRef.current = id;
      setSelectedTaskId(id);
      void loadDetail(id);
    },
    [loadDetail]
  );

  const refreshDetailIfSelected = useCallback(
    async (taskId: string) => {
      if (selectedTaskIdRef.current === taskId) await loadDetail(taskId);
    },
    [loadDetail]
  );

  return { selectedTaskId, detail, selectedTaskIdRef, loadDetail, selectTask, refreshDetailIfSelected };
}

function useDebouncedValue(value: string, delayMs: number): string {
  const [debounced, setDebounced] = useState(value);
  useEffect(() => {
    if (!value.trim()) {
      setDebounced("");
      return;
    }
    const timer = window.setTimeout(() => setDebounced(value), delayMs);
    return () => window.clearTimeout(timer);
  }, [value, delayMs]);
  return debounced;
}

function useWorkspaceSubscriptions(
  scheduleRefresh: () => void,
  setData: React.Dispatch<React.SetStateAction<WorkspaceData>>
) {
  useEffect(() => {
    const offData = events.dataChanged.on(() => scheduleRefresh());
    const offPomo = events.pomodoroTick.on((snap) =>
      setData((prev) => ({ ...prev, pomodoro: snap }))
    );
    const offSync = events.syncStatus.on((st) =>
      setData((prev) => ({ ...prev, syncStatus: st }))
    );
    return () => {
      offData();
      offPomo();
      offSync();
    };
  }, [scheduleRefresh, setData]);
}

function useSearchState(
  searchQuery: string,
  debouncedSearch: string,
  effectiveIncludeCompleted: boolean,
  navMode: NavMode,
  tz: string,
  setError: (msg: string | null, retryable?: boolean) => void
) {
  const [searchTasks, setSearchTasks] = useState<TaskView[]>([]);
  const [resolvedKey, setResolvedKey] = useState("");
  const [fetching, setFetching] = useState(false);
  const queryReqIdRef = useRef(0);
  const navModeRef = useRef(navMode);
  navModeRef.current = navMode;

  const trimmed = searchQuery.trim();
  const debouncedTrimmed = debouncedSearch.trim();
  const activeKey = trimmed ? `${trimmed}::${effectiveIncludeCompleted ? "1" : "0"}` : "";

  const runSearchQuery = useCallback(
    async (query: string, includeDone: boolean) => {
      const reqId = ++queryReqIdRef.current;
      const key = `${query}::${includeDone ? "1" : "0"}`;
      setFetching(true);
      try {
        const filter = buildTaskFilter(navModeRef.current, query, includeDone, Date.now(), tz);
        const res = await TaskService.query(filter);
        if (reqId !== queryReqIdRef.current) return;
        setSearchTasks(res ?? []);
        setResolvedKey(key);
        setError(null);
      } catch (err) {
        if (reqId !== queryReqIdRef.current) return;
        setSearchTasks([]);
        setResolvedKey(key);
        setError(formatUserError("搜索任务失败", err), true);
      } finally {
        if (reqId === queryReqIdRef.current) setFetching(false);
      }
    },
    [setError, tz]
  );

  useEffect(() => {
    if (!debouncedTrimmed) {
      queryReqIdRef.current += 1;
      setSearchTasks([]);
      setResolvedKey("");
      setFetching(false);
      return;
    }
    void runSearchQuery(debouncedTrimmed, effectiveIncludeCompleted);
  }, [debouncedTrimmed, effectiveIncludeCompleted, runSearchQuery]);

  const isSearching = trimmed.length > 0;
  const searchLoading = isSearching && (fetching || resolvedKey !== activeKey);
  const visibleSearchTasks = isSearching && resolvedKey === activeKey ? searchTasks : [];

  return {
    isSearching,
    searchLoading,
    searchTasks: visibleSearchTasks,
    refreshActiveSearch: useCallback(async () => {
      if (debouncedTrimmed) await runSearchQuery(debouncedTrimmed, effectiveIncludeCompleted);
    }, [debouncedTrimmed, effectiveIncludeCompleted, runSearchQuery]),
  };
}

function useCoalescedRefresh(
  loadWorkspace: () => Promise<void>,
  loadDetail: (id: string | null) => Promise<void>,
  selectedTaskIdRef: React.RefObject<string | null>,
  holdUntilRef: React.RefObject<number>
) {
  const wsRef = useRef(loadWorkspace);
  wsRef.current = loadWorkspace;
  const detailRef = useRef(loadDetail);
  detailRef.current = loadDetail;
  const timerRef = useRef<number | null>(null);
  const scheduledAtRef = useRef(0);

  const scheduleRefresh = useCallback((delayMs = 30) => {
    const now = Date.now();
    const holdRemaining = Math.max(0, holdUntilRef.current - now);
    const effectiveDelay = Math.max(delayMs, holdRemaining);
    const targetAt = now + effectiveDelay;
    if (timerRef.current !== null) {
      if (scheduledAtRef.current >= targetAt - 5 && effectiveDelay > 30) return;
      window.clearTimeout(timerRef.current);
    }
    scheduledAtRef.current = targetAt;
    timerRef.current = window.setTimeout(() => {
      timerRef.current = null;
      scheduledAtRef.current = 0;
      void wsRef.current();
      const activeId = selectedTaskIdRef.current;
      if (activeId) void detailRef.current(activeId);
    }, effectiveDelay);
  }, [holdUntilRef, selectedTaskIdRef]);

  useEffect(() => () => {
    if (timerRef.current !== null) window.clearTimeout(timerRef.current);
  }, []);

  return scheduleRefresh;
}

function useCompletingSet() {
  const [completingIds, setCompletingIds] = useState<Set<string>>(() => new Set());
  const holdUntilRef = useRef(0);
  const markCompleting = useCallback((taskId: string, active: boolean) => {
    holdUntilRef.current = active ? Math.max(holdUntilRef.current, Date.now() + 260) : 0;
    setCompletingIds((prev) => {
      const has = prev.has(taskId);
      if (active === has) return prev;
      const next = new Set(prev);
      if (active) next.add(taskId);
      else next.delete(taskId);
      return next;
    });
  }, []);
  const clearAllCompleting = useCallback(() => {
    holdUntilRef.current = 0;
    setCompletingIds((prev) => (prev.size === 0 ? prev : new Set()));
  }, []);
  return { completingIds, holdUntilRef, markCompleting, clearAllCompleting };
}

function useWorkspaceError() {
  const [state, setState] = useState<{ message: string | null; retryable: boolean }>({
    message: null,
    retryable: false,
  });
  const setError = useCallback((msg: string | null, retryable = false) => {
    setState({ message: msg, retryable: Boolean(msg && retryable) });
  }, []);
  return { error: state.message, errorRetryable: state.retryable, setError };
}

const INITIAL_NAV_MODE: NavMode = { kind: "tasks", view: "today" };

function useWorkspaceControls(selectTask: (id: string | null) => void) {
  const [navMode, setNavModeState] = useState<NavMode>(INITIAL_NAV_MODE);
  const navModeRef = useRef<NavMode>(INITIAL_NAV_MODE);
  const [searchQuery, setSearchQueryState] = useState("");
  const [includeCompleted, setIncludeCompletedState] = useState(false);
  const [searchIncludeOverride, setSearchIncludeOverride] = useState<boolean | null>(null);

  const setSearchQuery = useCallback(
    (q: string) => {
      setSearchQueryState(q);
      if (!q.trim()) {
        setSearchIncludeOverride(null);
        if (navModeRef.current.kind === "pomodoro") selectTask(null);
      }
    },
    [selectTask]
  );

  const isCompletedView = navMode.kind === "tasks" && navMode.view === "completed";
  const effectiveIncludeCompleted = searchQuery.trim()
    ? (searchIncludeOverride ?? (isCompletedView ? true : includeCompleted))
    : includeCompleted;

  const setIncludeCompleted = useCallback(
    (v: boolean) => {
      if (searchQuery.trim()) setSearchIncludeOverride(v);
      else setIncludeCompletedState(v);
    },
    [searchQuery]
  );

  const setNavMode = useCallback(
    (mode: NavMode) => {
      navModeRef.current = mode;
      setNavModeState(mode);
      setSearchQueryState("");
      setSearchIncludeOverride(null);
      selectTask(null);
    },
    [selectTask]
  );

  return {
    navMode, setNavMode, searchQuery, setSearchQuery,
    includeCompleted, setIncludeCompleted, effectiveIncludeCompleted,
  };
}

export function useWorkspace(): WorkspaceState {
  const sel = useDetailSelection();
  const ctrl = useWorkspaceControls(sel.selectTask);
  const debouncedSearch = useDebouncedValue(ctrl.searchQuery, 180);
  const [data, setData] = useState<WorkspaceData>(EMPTY_DATA);
  const [loading, setLoading] = useState(true);
  const { error, errorRetryable, setError } = useWorkspaceError();

  const tz = useMemo(() => localTimezone(), []);
  const { toast, showToast, dismissToast } = useToastMessage();
  const { completingIds, holdUntilRef, markCompleting, clearAllCompleting } = useCompletingSet();
  const workspaceReqIdRef = useRef(0);

  const search = useSearchState(ctrl.searchQuery, debouncedSearch, ctrl.effectiveIncludeCompleted, ctrl.navMode, tz, setError);
  const refreshSearchRef = useRef(search.refreshActiveSearch);
  refreshSearchRef.current = search.refreshActiveSearch;

  const loadWorkspace = useCallback(async () => {
    const reqId = ++workspaceReqIdRef.current;
    const nowMs = Date.now();
    try {
      const filter = buildTaskFilter(ctrl.navMode, "", ctrl.includeCompleted, nowMs, tz);
      const next = await fetchWorkspaceSnapshot(filter, nowMs, tz, ctrl.navMode);
      if (reqId !== workspaceReqIdRef.current) return;
      setData(next);
      setError(null);
      await refreshSearchRef.current();
      if (reqId === workspaceReqIdRef.current) clearAllCompleting();
    } catch (err) {
      if (reqId === workspaceReqIdRef.current) setError(formatUserError("加载工作区失败", err), true);
    } finally {
      if (reqId === workspaceReqIdRef.current) setLoading(false);
    }
  }, [clearAllCompleting, ctrl.includeCompleted, ctrl.navMode, setError, tz]);

  const scheduleRefresh = useCoalescedRefresh(loadWorkspace, sel.loadDetail, sel.selectedTaskIdRef, holdUntilRef);
  useEffect(() => { void loadWorkspace(); }, [loadWorkspace]);
  useWorkspaceSubscriptions(scheduleRefresh, setData);

  const setPomodoro: React.Dispatch<React.SetStateAction<Snapshot | null>> = useCallback((val) => {
    setData((prev) => ({ ...prev, pomodoro: typeof val === "function" ? val(prev.pomodoro) : val }));
  }, []);
  const setSyncStatus: React.Dispatch<React.SetStateAction<SyncStatus | null>> = useCallback((val) => {
    setData((prev) => ({ ...prev, syncStatus: typeof val === "function" ? val(prev.syncStatus) : val }));
  }, []);

  return {
    ...ctrl, isSearching: search.isSearching, searchLoading: search.searchLoading, searchTasks: search.searchTasks,
    ...data, completingIds, markCompleting,
    selectedTaskId: sel.selectedTaskId, selectTask: sel.selectTask, detail: sel.detail,
    loading, error, errorRetryable, setError,
    toast, showToast, dismissToast, selectedTaskIdRef: sel.selectedTaskIdRef,
    scheduleRefresh, refreshNow: loadWorkspace, refreshDetailIfSelected: sel.refreshDetailIfSelected,
    setPomodoro, setSyncStatus,
  };
}
