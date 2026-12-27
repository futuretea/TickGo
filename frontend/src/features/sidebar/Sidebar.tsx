import type { FormEvent } from "react";
import type { List, SidebarCounts, SmartView, Snapshot, Status as SyncStatus, Tag } from "../../mygo";
import {
  CalendarIcon,
  CheckCircleIcon,
  CloseIcon,
  CloudIcon,
  InboxIcon,
  ListIcon,
  QuadrantIcon,
  SearchIcon,
  SunIcon,
  TimerIcon,
} from "../../components/Icons";
import { syncIconColorClass } from "../../components/MobileSyncButton";
import { ListSection } from "./ListSection";
import { TagSection } from "./TagSection";

export type NavMode =
  | { kind: "tasks"; view: SmartView; listId?: string; tagId?: string }
  | { kind: "quadrant" }
  | { kind: "pomodoro" };

interface SidebarProps {
  navMode: NavMode;
  onSelectNav: (mode: NavMode) => void;
  searchQuery: string;
  onSearchChange: (q: string) => void;
  counts: SidebarCounts | null;
  lists: List[];
  tags: Tag[];
  pomodoro: Snapshot | null;
  syncStatus: SyncStatus | null;
  onOpenSync: () => void;
  onCreateList: (name: string, color: string) => Promise<boolean>;
  onUpdateList: (id: string, name: string, color: string) => Promise<boolean>;
  onRequestDeleteList: (id: string, name: string, count: number) => void;
  onCreateTag: (name: string) => Promise<Tag | undefined>;
  onUpdateTag: (id: string, name: string) => Promise<boolean>;
  onRequestDeleteTag: (id: string, name: string, count: number) => void;
  onCloseMobile?: () => void;
}

const SYNC_PILL_BY_STATE: Record<string, { text: string; tone: string }> = {
  syncing: { text: "同步中", tone: "bg-indigo-100 text-indigo-800 dark:bg-indigo-950 dark:text-indigo-300" },
  auth_expired: { text: "需重登", tone: "bg-rose-100 text-rose-800 dark:bg-rose-950 dark:text-rose-300" },
  error: { text: "同步异常", tone: "bg-rose-100 text-rose-800 dark:bg-rose-950 dark:text-rose-300" },
  offline: { text: "离线", tone: "bg-amber-100 text-amber-800 dark:bg-amber-950 dark:text-amber-300" },
};

const SYNC_FOOTER_BY_STATE: Record<string, string> = {
  syncing: "正在同步…",
  auth_expired: "登录已过期，点击重登",
  offline: "已登录（离线）",
  error: "同步异常",
};

function resolveStatusPill(syncStatus: SyncStatus | null): { text: string; tone: string } {
  if (!syncStatus?.loggedIn) {
    return { text: "本地", tone: "bg-slate-200/80 text-slate-700 dark:bg-slate-800 dark:text-slate-300" };
  }
  return (
    SYNC_PILL_BY_STATE[syncStatus.state] ?? {
      text: "已同步",
      tone: "bg-emerald-100 text-emerald-800 dark:bg-emerald-950 dark:text-emerald-300",
    }
  );
}

function resolveSyncFooterLabel(syncStatus: SyncStatus | null): string {
  if (!syncStatus?.loggedIn) return "登录云同步";
  return SYNC_FOOTER_BY_STATE[syncStatus.state] ?? (syncStatus.userEmail || "已开启云同步");
}

function navItemClass(active: boolean): string {
  return `flex min-h-10 w-full items-center justify-between rounded-lg px-2.5 py-1.5 text-sm transition-colors ${
    active
      ? "bg-indigo-600/12 font-medium text-indigo-700 dark:bg-indigo-500/20 dark:text-indigo-300"
      : "text-slate-700 hover:bg-slate-200/70 active:bg-slate-200 dark:text-slate-200 dark:hover:bg-slate-800/80"
  }`;
}

function SidebarHeader({
  syncStatus,
  onCloseMobile,
}: {
  syncStatus: SyncStatus | null;
  onCloseMobile?: () => void;
}) {
  const pill = resolveStatusPill(syncStatus);
  return (
    <div className="flex items-center justify-between px-4 pt-4 pb-2">
      <div className="flex min-w-0 items-center gap-2">
        <span aria-hidden="true" className="flex h-7 w-7 shrink-0 items-center justify-center rounded-lg bg-indigo-600 text-xs font-bold text-white shadow-xs">
          T
        </span>
        <span translate="no" className="truncate text-sm font-semibold tracking-tight text-slate-900 dark:text-slate-100">
          TickGo
        </span>
      </div>
      <div className="flex shrink-0 items-center gap-1.5">
        <span className={`rounded px-1.5 py-0.5 text-[11px] font-medium ${pill.tone}`}>{pill.text}</span>
        {onCloseMobile && (
          <button
            type="button"
            onClick={onCloseMobile}
            aria-label="关闭侧边栏"
            className="flex h-9 w-9 items-center justify-center rounded-lg text-slate-600 transition-colors hover:bg-slate-200 dark:text-slate-300 dark:hover:bg-slate-800 md:hidden"
          >
            <CloseIcon className="h-4 w-4" />
          </button>
        )}
      </div>
    </div>
  );
}

function SidebarSearchBox({
  value,
  onChange,
  onSubmit,
}: {
  value: string;
  onChange: (q: string) => void;
  onSubmit: (e: FormEvent) => void;
}) {
  return (
    <form onSubmit={onSubmit} className="px-3 py-2" role="search">
      <div className="relative flex items-center">
        <SearchIcon className="pointer-events-none absolute left-2.5 h-4 w-4 text-slate-500 dark:text-slate-400" />
        <input
          type="search"
          name="search"
          autoComplete="off"
          aria-label="搜索任务"
          value={value}
          onChange={(e) => onChange(e.target.value)}
          placeholder="搜索任务…"
          className="min-h-10 w-full rounded-lg border border-slate-200 bg-white py-1.5 pr-8 pl-8 text-sm text-slate-900 placeholder:text-slate-500 focus-visible:ring-2 focus-visible:ring-indigo-500 dark:border-slate-700 dark:bg-slate-950 dark:text-slate-100 dark:placeholder:text-slate-400"
        />
        {value && (
          <button
            type="button"
            onClick={() => onChange("")}
            aria-label="清空搜索"
            className="absolute right-1 flex h-8 w-8 items-center justify-center rounded-md text-slate-500 transition-colors hover:bg-slate-100 hover:text-slate-800 dark:text-slate-400 dark:hover:bg-slate-800 dark:hover:text-slate-200"
          >
            <CloseIcon className="h-3.5 w-3.5" />
          </button>
        )}
      </div>
    </form>
  );
}

function SmartViewRow({
  label,
  count,
  active,
  icon: Icon,
  color,
  onClick,
}: {
  label: string;
  count: number;
  active: boolean;
  icon: typeof SunIcon;
  color: string;
  onClick: () => void;
}) {
  return (
    <button type="button" onClick={onClick} aria-current={active ? "page" : undefined} className={navItemClass(active)}>
      <span className="flex min-w-0 items-center gap-2.5">
        <Icon className={`h-4 w-4 shrink-0 ${active ? "text-indigo-700 dark:text-indigo-300" : color}`} />
        <span className="truncate">{label}</span>
      </span>
      {count > 0 && <span className="shrink-0 text-xs tabular-nums text-slate-600 dark:text-slate-400">{count}</span>}
    </button>
  );
}

function SmartViewsNav({
  navMode,
  searchQuery,
  counts,
  pomodoro,
  onSelect,
}: {
  navMode: NavMode;
  searchQuery: string;
  counts: SidebarCounts | null;
  pomodoro: Snapshot | null;
  onSelect: (mode: NavMode) => void;
}) {
  const smartItems: Array<{ view: SmartView; label: string; count: number; icon: typeof SunIcon; color: string }> = [
    { view: "today", label: "今天", count: counts?.today ?? 0, icon: SunIcon, color: "text-amber-600 dark:text-amber-400" },
    { view: "next7", label: "最近 7 天", count: counts?.next7Days ?? 0, icon: CalendarIcon, color: "text-indigo-600 dark:text-indigo-400" },
    { view: "inbox", label: "收集箱", count: counts?.inbox ?? 0, icon: InboxIcon, color: "text-sky-600 dark:text-sky-400" },
    { view: "all", label: "全部", count: counts?.all ?? 0, icon: ListIcon, color: "text-slate-600 dark:text-slate-400" },
    { view: "completed", label: "已完成", count: counts?.completed ?? 0, icon: CheckCircleIcon, color: "text-emerald-600 dark:text-emerald-400" },
  ];

  const hasSearch = searchQuery.trim().length > 0;
  const activeTaskView = !hasSearch && navMode.kind === "tasks" ? navMode.view : null;
  const quadrantActive = !hasSearch && navMode.kind === "quadrant";
  const pomodoroActive = !hasSearch && navMode.kind === "pomodoro";

  return (
    <>
      <div className="space-y-0.5">
        {smartItems.map((item) => (
          <SmartViewRow
            key={item.view}
            label={item.label}
            count={item.count}
            active={activeTaskView === item.view}
            icon={item.icon}
            color={item.color}
            onClick={() => onSelect({ kind: "tasks", view: item.view })}
          />
        ))}
      </div>

      <div className="space-y-0.5 border-t border-slate-200 pt-3 dark:border-slate-800">
        <button type="button" onClick={() => onSelect({ kind: "quadrant" })} aria-current={quadrantActive ? "page" : undefined} className={navItemClass(quadrantActive)}>
          <span className="flex items-center gap-2.5">
            <QuadrantIcon className="h-4 w-4 shrink-0 text-rose-600 dark:text-rose-400" />
            <span>四象限</span>
          </span>
        </button>
        <button type="button" onClick={() => onSelect({ kind: "pomodoro" })} aria-current={pomodoroActive ? "page" : undefined} className={navItemClass(pomodoroActive)}>
          <span className="flex items-center gap-2.5">
            <TimerIcon className="h-4 w-4 shrink-0 text-indigo-600 dark:text-indigo-400" />
            <span>番茄专注</span>
          </span>
          {pomodoro?.trayText && (
            <span className="rounded bg-indigo-100 px-1.5 py-0.5 text-[11px] font-mono tabular-nums text-indigo-800 dark:bg-indigo-950 dark:text-indigo-200">
              {pomodoro.trayText}
            </span>
          )}
        </button>
      </div>
    </>
  );
}

function SidebarSyncFooter({
  syncStatus,
  onClick,
}: {
  syncStatus: SyncStatus | null;
  onClick: () => void;
}) {
  const showPending = Boolean(syncStatus?.loggedIn && syncStatus.pendingCount > 0);
  return (
    <div className="border-t border-slate-200 p-2.5 dark:border-slate-800">
      <button
        type="button"
        onClick={onClick}
        className="flex min-h-10 w-full items-center justify-between gap-2 rounded-lg px-2.5 py-2 text-xs font-medium text-slate-700 transition-colors hover:bg-slate-200/80 active:bg-slate-200 dark:text-slate-200 dark:hover:bg-slate-800"
      >
        <span className="flex min-w-0 items-center gap-2">
          <CloudIcon className={`h-4 w-4 shrink-0 ${syncIconColorClass(syncStatus)}`} />
          <span className="truncate">{resolveSyncFooterLabel(syncStatus)}</span>
        </span>
        {showPending && syncStatus && (
          <span className="shrink-0 rounded-full bg-indigo-100 px-1.5 py-0.5 text-[11px] font-semibold tabular-nums text-indigo-800 dark:bg-indigo-950 dark:text-indigo-200">
            {syncStatus.pendingCount}
          </span>
        )}
      </button>
    </div>
  );
}

export function Sidebar(props: SidebarProps) {
  const selectAndClose = (mode: NavMode) => {
    props.onSelectNav(mode);
    props.onCloseMobile?.();
  };

  const handleSearchSubmit = (e: FormEvent) => {
    e.preventDefault();
    props.onCloseMobile?.();
  };

  const hasSearch = props.searchQuery.trim().length > 0;
  const activeListId = !hasSearch && props.navMode.kind === "tasks" && props.navMode.view === "list" ? props.navMode.listId : undefined;
  const activeTagId = !hasSearch && props.navMode.kind === "tasks" && props.navMode.view === "tag" ? props.navMode.tagId : undefined;

  return (
    <aside className="flex h-full w-full shrink-0 flex-col border-r border-slate-200 bg-slate-100 md:w-64 dark:border-slate-800 dark:bg-slate-900">
      <SidebarHeader syncStatus={props.syncStatus} onCloseMobile={props.onCloseMobile} />
      <SidebarSearchBox value={props.searchQuery} onChange={props.onSearchChange} onSubmit={handleSearchSubmit} />
      <nav aria-label="主导航" className="flex-1 space-y-5 overflow-y-auto overscroll-contain px-2.5 pb-4">
        <SmartViewsNav navMode={props.navMode} searchQuery={props.searchQuery} counts={props.counts} pomodoro={props.pomodoro} onSelect={selectAndClose} />
        <ListSection
          lists={props.lists}
          counts={props.counts}
          activeListId={activeListId}
          onSelectList={(id) => selectAndClose({ kind: "tasks", view: "list", listId: id })}
          onCreateList={props.onCreateList}
          onUpdateList={props.onUpdateList}
          onRequestDeleteList={props.onRequestDeleteList}
        />
        <TagSection
          tags={props.tags}
          counts={props.counts}
          activeTagId={activeTagId}
          onSelectTag={(id) => selectAndClose({ kind: "tasks", view: "tag", tagId: id })}
          onCreateTag={props.onCreateTag}
          onUpdateTag={props.onUpdateTag}
          onRequestDeleteTag={props.onRequestDeleteTag}
        />
      </nav>
      <SidebarSyncFooter
        syncStatus={props.syncStatus}
        onClick={() => {
          props.onOpenSync();
          props.onCloseMobile?.();
        }}
      />
    </aside>
  );
}
