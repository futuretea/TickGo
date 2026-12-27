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
import { localTimezone } from "../lib/format";
import type { NavMode } from "../lib/types";

export interface WorkspaceState {
  navMode: NavMode;
  setNavMode: (mode: NavMode) => void;
  searchQuery: string;
  setSearchQuery: (q: string) => void;
  includeCompleted: boolean;
  setIncludeCompleted: (v: boolean) => void;
  lists: List[];
  tags: Tag[];
  counts: SidebarCounts | null;
  tasks: TaskView[];
  allActiveTasks: TaskView[];
  selectedTaskId: string | null;
  selectTask: (id: string | null) => void;
  detail: TaskDetail | null;
  pomodoro: Snapshot | null;
  focusStats: FocusStats | null;
  syncStatus: SyncStatus | null;
  appInfo: AppInfo | null;
  loading: boolean;
  error: string | null;
  errorRetryable: boolean;
  setError: (msg: string | null, retryable?: boolean) => void;
  toast: string | null;
  showToast: (msg: string) => void;
  dismissToast: () => void;
  selectedTaskIdRef: React.RefObject<string | null>;
  scheduleRefresh: () => void;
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
  focusStats: null,
  syncStatus: null,
  appInfo: null,
};

function buildTaskFilter(
  navMode: NavMode,
  searchQuery: string,
  includeCompleted: boolean,
  nowMs: number,
  tz: string
): TaskFilter {
  const trimmed = searchQuery.trim();
  const baseView = navMode.kind === "tasks" ? navMode.view : "all";
  return {
    view: trimmed ? "all" : baseView,
    listId: !trimmed && navMode.kind === "tasks" ? navMode.listId : undefined,
    tagId: !trimmed && navMode.kind === "tasks" ? navMode.tagId : undefined,
    searchQuery: trimmed || undefined,
    includeCompleted: !trimmed && baseView === "completed" ? true : includeCompleted,
    nowMs,
    timezone: tz,
  };
}

async function fetchWorkspaceSnapshot(filter: TaskFilter, nowMs: number, tz: string): Promise<WorkspaceData> {
  const [ls, ts, cnt, tlist, allActive, pomoSnap, fStats, sStatus, info] = await Promise.all([
    ListService.list(),
    TagService.list(),
    TaskService.sidebarCounts(nowMs, tz),
    TaskService.query(filter),
    TaskService.query({ view: "all", includeCompleted: false, nowMs, timezone: tz }),
    PomodoroService.state(),
    PomodoroService.stats(nowMs, tz),
    SyncService.status(),
    AppService.info(),
  ]);
  return {
    lists: ls ?? [],
    tags: ts ?? [],
    counts: cnt,
    tasks: tlist ?? [],
    allActiveTasks: allActive ?? [],
    pomodoro: pomoSnap,
    focusStats: fStats,
    syncStatus: sStatus,
    appInfo: info,
  };
}

function useToastMessage() {
  const [toast, setToast] = useState<string | null>(null);
  const timerRef = useRef<number | null>(null);

  const dismissToast = useCallback(() => {
    if (timerRef.current !== null) {
      window.clearTimeout(timerRef.current);
      timerRef.current = null;
    }
    setToast(null);
  }, []);

  const showToast = useCallback((msg: string) => {
    setToast(msg);
    if (timerRef.current !== null) window.clearTimeout(timerRef.current);
    timerRef.current = window.setTimeout(() => {
      setToast(null);
      timerRef.current = null;
    }, 3500);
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
    if (!value) {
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

function useSearchEffect(
  readyRef: React.RefObject<boolean>,
  queryReqIdRef: React.RefObject<number>,
  navModeRef: React.RefObject<NavMode>,
  includeCompletedRef: React.RefObject<boolean>,
  debouncedSearch: string,
  tz: string,
  setData: React.Dispatch<React.SetStateAction<WorkspaceData>>,
  setError: (msg: string | null, retryable?: boolean) => void
) {
  useEffect(() => {
    if (!readyRef.current) return;
    const reqId = ++queryReqIdRef.current;
    const filter = buildTaskFilter(navModeRef.current, debouncedSearch, includeCompletedRef.current, Date.now(), tz);
    void TaskService.query(filter)
      .then((res) => {
        if (reqId !== queryReqIdRef.current) return;
        setData((prev) => ({ ...prev, tasks: res ?? [] }));
        setError(null);
      })
      .catch((err) => {
        if (reqId !== queryReqIdRef.current) return;
        setError(formatUserError("搜索任务失败", err), true);
      });
  }, [readyRef, queryReqIdRef, navModeRef, includeCompletedRef, debouncedSearch, tz, setData, setError]);
}

function useCoalescedRefresh(
  loadWorkspace: () => Promise<void>,
  loadDetail: (id: string | null) => Promise<void>,
  selectedTaskIdRef: React.RefObject<string | null>
) {
  const wsRef = useRef(loadWorkspace);
  wsRef.current = loadWorkspace;
  const detailRef = useRef(loadDetail);
  detailRef.current = loadDetail;
  const timerRef = useRef<number | null>(null);

  const scheduleRefresh = useCallback(() => {
    if (timerRef.current !== null) return;
    timerRef.current = window.setTimeout(() => {
      timerRef.current = null;
      void wsRef.current();
      const activeId = selectedTaskIdRef.current;
      if (activeId) void detailRef.current(activeId);
    }, 30);
  }, [selectedTaskIdRef]);

  useEffect(() => () => {
    if (timerRef.current !== null) window.clearTimeout(timerRef.current);
  }, []);

  return scheduleRefresh;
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

export function useWorkspace(): WorkspaceState {
  const [navMode, setNavModeState] = useState<NavMode>({ kind: "tasks", view: "today" });
  const [searchQuery, setSearchQuery] = useState("");
  const debouncedSearch = useDebouncedValue(searchQuery, 180);
  const [includeCompleted, setIncludeCompleted] = useState(false);
  const [data, setData] = useState<WorkspaceData>(EMPTY_DATA);
  const [loading, setLoading] = useState(true);
  const { error, errorRetryable, setError } = useWorkspaceError();

  const tz = useMemo(() => localTimezone(), []);
  const { toast, showToast, dismissToast } = useToastMessage();
  const sel = useDetailSelection();
  const workspaceReqIdRef = useRef(0);
  const queryReqIdRef = useRef(0);
  const initialLoadedRef = useRef(false);
  const navModeRef = useRef(navMode);
  navModeRef.current = navMode;
  const includeCompletedRef = useRef(includeCompleted);
  includeCompletedRef.current = includeCompleted;
  const searchQueryRef = useRef(searchQuery);
  searchQueryRef.current = searchQuery;

  const setNavMode = useCallback(
    (mode: NavMode) => {
      setNavModeState(mode);
      setSearchQuery("");
      sel.selectTask(null);
    },
    [sel.selectTask]
  );

  const loadWorkspace = useCallback(async () => {
    const reqId = ++workspaceReqIdRef.current;
    const queryReqId = ++queryReqIdRef.current;
    const nowMs = Date.now();
    try {
      const filter = buildTaskFilter(navMode, searchQueryRef.current, includeCompleted, nowMs, tz);
      const next = await fetchWorkspaceSnapshot(filter, nowMs, tz);
      if (reqId !== workspaceReqIdRef.current) return;
      setData((prev) => ({
        ...next,
        tasks: queryReqId === queryReqIdRef.current ? next.tasks : prev.tasks,
      }));
      setError(null);
      initialLoadedRef.current = true;
    } catch (err) {
      if (reqId === workspaceReqIdRef.current) setError(formatUserError("加载工作区失败", err), true);
    } finally {
      if (reqId === workspaceReqIdRef.current) setLoading(false);
    }
  }, [includeCompleted, navMode, setError, tz]);

  const scheduleRefresh = useCoalescedRefresh(loadWorkspace, sel.loadDetail, sel.selectedTaskIdRef);
  useEffect(() => { void loadWorkspace(); }, [loadWorkspace]);
  useSearchEffect(initialLoadedRef, queryReqIdRef, navModeRef, includeCompletedRef, debouncedSearch, tz, setData, setError);
  useWorkspaceSubscriptions(scheduleRefresh, setData);

  const setPomodoro: React.Dispatch<React.SetStateAction<Snapshot | null>> = useCallback((val) => {
    setData((prev) => ({ ...prev, pomodoro: typeof val === "function" ? val(prev.pomodoro) : val }));
  }, []);
  const setSyncStatus: React.Dispatch<React.SetStateAction<SyncStatus | null>> = useCallback((val) => {
    setData((prev) => ({ ...prev, syncStatus: typeof val === "function" ? val(prev.syncStatus) : val }));
  }, []);

  return {
    navMode, setNavMode, searchQuery, setSearchQuery, includeCompleted, setIncludeCompleted,
    ...data, selectedTaskId: sel.selectedTaskId, selectTask: sel.selectTask, detail: sel.detail,
    loading, error, errorRetryable, setError,
    toast, showToast, dismissToast, selectedTaskIdRef: sel.selectedTaskIdRef,
    scheduleRefresh, refreshNow: loadWorkspace, refreshDetailIfSelected: sel.refreshDetailIfSelected,
    setPomodoro, setSyncStatus,
  };
}
