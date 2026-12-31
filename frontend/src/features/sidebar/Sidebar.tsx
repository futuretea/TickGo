import { useEffect, useRef, useState, type FormEvent } from "react";
import type { List, SidebarCounts, SmartView, Snapshot, Status as SyncStatus, Tag } from "../../generated/mygo";
import {
  ArchiveBoxIcon,
  CalendarIcon,
  CheckCircleIcon,
  CloseIcon,
  CloudIcon,
  InboxIcon,
  ListIcon,
  QuadrantIcon,
  SearchIcon,
  SettingsIcon,
  SparklesIcon,
  SunIcon,
  TimerIcon,
} from "../../components/Icons";
import { preventIMEFormSubmit } from "../../lib/keyboard";
import { syncIconColorClass } from "../../lib/syncDisplay";
import type { NavMode } from "../../lib/types";
import { ListSection } from "./ListSection";
import { TagSection } from "./TagSection";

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
  onOpenSettings?: () => void;
  onOpenBackup?: () => void;
  aiEnabled?: boolean;
  aiOpen?: boolean;
  onOpenAI?: () => void;
  onCreateList: (name: string, color: string) => Promise<boolean>;
  onUpdateList: (id: string, name: string, color: string) => Promise<boolean>;
  onRequestDeleteList: (id: string, name: string, count: number) => void;
  onCreateTag: (name: string) => Promise<Tag | undefined>;
  onUpdateTag: (id: string, name: string) => Promise<boolean>;
  onRequestDeleteTag: (id: string, name: string, count: number) => void;
  onCloseMobile?: () => void;
}

const SYNC_PILL_BY_STATE: Record<string, { text: string; tone: string }> = {
  syncing: { text: "同步中", tone: "bg-[var(--accent-soft)] text-[var(--accent-text)]" },
  auth_expired: { text: "需重登", tone: "bg-[var(--status-danger-soft)] text-[var(--status-danger-text)]" },
  error: { text: "同步异常", tone: "bg-[var(--status-danger-soft)] text-[var(--status-danger-text)]" },
  offline: { text: "离线", tone: "bg-[var(--status-warning-soft)] text-[var(--status-warning-text)]" },
};

const SYNC_FOOTER_BY_STATE: Record<string, string> = {
  syncing: "正在同步…",
  auth_expired: "登录已过期，点击重登",
  offline: "已登录（离线）",
  error: "同步异常",
};

function resolveStatusPill(syncStatus: SyncStatus | null): { text: string; tone: string } {
  if (!syncStatus?.loggedIn) {
    return { text: "本地", tone: "bg-[var(--bg-active)] text-[var(--text-secondary)]" };
  }
  return (
    SYNC_PILL_BY_STATE[syncStatus.state] ?? {
      text: "已同步",
      tone: "bg-[var(--status-success-soft)] text-[var(--status-success-text)]",
    }
  );
}

function resolveSyncFooterLabel(syncStatus: SyncStatus | null): string {
  if (!syncStatus?.loggedIn) return "自建云同步";
  return SYNC_FOOTER_BY_STATE[syncStatus.state] ?? (syncStatus.userEmail || "已开启云同步");
}

function navItemClass(active: boolean): string {
  return `relative flex min-h-10 w-full items-center justify-between rounded-lg px-2.5 py-1.5 text-sm transition-[background-color,color,scale] duration-[var(--duration-fast)] ease-[var(--ease-standard)] active:scale-[0.985] md:min-h-[34px] md:py-1 ${
    active
      ? "bg-[var(--accent-soft)] font-medium text-[var(--accent-text)]"
      : "text-[var(--text-primary)] hover:bg-[var(--bg-hover)] active:bg-[var(--bg-active)]"
  }`;
}

function ActiveNavRail({ active }: { active: boolean }) {
  return (
    <span
      aria-hidden="true"
      className={`pointer-events-none absolute top-2 bottom-2 left-0 w-[2.5px] rounded-full bg-[var(--accent)] transition-[opacity,scale] duration-[var(--duration-fast)] ease-[var(--ease-decelerate)] ${
        active ? "scale-y-100 opacity-100" : "scale-y-50 opacity-0"
      }`}
    />
  );
}

function SidebarHeader({
  syncStatus,
  onClickStatus,
  onCloseMobile,
}: {
  syncStatus: SyncStatus | null;
  onClickStatus?: () => void;
  onCloseMobile?: () => void;
}) {
  const pill = resolveStatusPill(syncStatus);
  const statusTitle = syncStatus?.loggedIn
    ? "查看云同步状态"
    : "当前为纯本地离线模式，点击查看本地备份与数据路径";
  return (
    <div className="flex items-center justify-between px-3.5 pt-3 pb-1.5">
      <div className="flex min-w-0 items-center gap-2.5">
        <span
          aria-hidden="true"
          className="flex h-7 w-7 shrink-0 items-center justify-center rounded-lg bg-[var(--accent)] text-white shadow-[var(--shadow-control)]"
        >
          <svg viewBox="0 0 16 16" className="h-4 w-4" fill="none" stroke="currentColor" strokeWidth="2.2">
            <path d="M3.5 8.5 6.6 11.5 12.7 4.8" strokeLinecap="round" strokeLinejoin="round" />
          </svg>
        </span>
        <span translate="no" className="truncate text-sm font-semibold tracking-tight text-[var(--text-primary)]">
          TickGo
        </span>
      </div>
      <div className="flex shrink-0 items-center gap-1.5">
        {onClickStatus ? (
          <button
            type="button"
            onClick={onClickStatus}
            title={statusTitle}
            className={`min-h-10 min-w-10 rounded-md px-2.5 py-1 text-[11px] font-medium transition-opacity hover:opacity-85 md:min-h-0 md:min-w-0 md:px-1.5 md:py-0.5 ${pill.tone}`}
          >
            {pill.text}
          </button>
        ) : (
          <span className={`rounded-md px-1.5 py-0.5 text-[11px] font-medium ${pill.tone}`}>{pill.text}</span>
        )}
        {onCloseMobile && (
          <button
            type="button"
            onClick={onCloseMobile}
            aria-label="关闭侧边栏"
            className="tg-btn-ghost flex h-10 w-10 items-center justify-center rounded-lg md:hidden"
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
    <form onSubmit={onSubmit} className="px-3 py-1.5" role="search">
      <div className="relative flex items-center">
        <SearchIcon className="pointer-events-none absolute left-2.5 h-4 w-4 text-[var(--text-tertiary)]" />
        <input
          type="search"
          name="search"
          autoComplete="off"
          aria-label="搜索任务"
          value={value}
          onChange={(e) => onChange(e.target.value)}
          onKeyDown={preventIMEFormSubmit}
          placeholder="搜索任务…"
          className="tg-input min-h-10 w-full rounded-lg py-1.5 pr-10 pl-8 text-sm md:min-h-9 md:pr-8"
        />
        {value && (
          <button
            type="button"
            onClick={() => onChange("")}
            aria-label="清空搜索"
            className="tg-btn-ghost absolute right-0.5 flex h-10 w-10 items-center justify-center rounded-md md:right-1 md:h-8 md:w-8"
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
      <ActiveNavRail active={active} />
      <span className="flex min-w-0 items-center gap-2.5">
        <Icon className={`h-4 w-4 shrink-0 transition-colors duration-[var(--duration-fast)] ${active ? "text-[var(--accent-text)]" : color}`} />
        <span className="truncate">{label}</span>
      </span>
      {count > 0 && (
        <span className={`shrink-0 text-xs tabular-nums transition-colors duration-[var(--duration-fast)] ${active ? "text-[var(--accent-text)]" : "text-[var(--text-tertiary)]"}`}>
          {count}
        </span>
      )}
    </button>
  );
}

function ToolViewsSection({
  activeKind,
  pomodoro,
  onSelect,
}: {
  activeKind: NavMode["kind"] | null;
  pomodoro: Snapshot | null;
  onSelect: (mode: NavMode) => void;
}) {
  const calendarActive = activeKind === "calendar";
  const quadrantActive = activeKind === "quadrant";
  const pomodoroActive = activeKind === "pomodoro";

  return (
    <div className="space-y-0.5 border-t border-[var(--border-subtle)] pt-2.5">
      <button type="button" onClick={() => onSelect({ kind: "calendar" })} aria-current={calendarActive ? "page" : undefined} className={navItemClass(calendarActive)}>
        <ActiveNavRail active={calendarActive} />
        <span className="flex items-center gap-2.5">
          <CalendarIcon className={`h-4 w-4 shrink-0 transition-colors duration-[var(--duration-fast)] ${calendarActive ? "text-[var(--accent-text)]" : "text-sky-600 dark:text-sky-400"}`} />
          <span>日历</span>
        </span>
      </button>
      <button type="button" onClick={() => onSelect({ kind: "quadrant" })} aria-current={quadrantActive ? "page" : undefined} className={navItemClass(quadrantActive)}>
        <ActiveNavRail active={quadrantActive} />
        <span className="flex items-center gap-2.5">
          <QuadrantIcon className={`h-4 w-4 shrink-0 transition-colors duration-[var(--duration-fast)] ${quadrantActive ? "text-[var(--accent-text)]" : "text-rose-600 dark:text-rose-400"}`} />
          <span>四象限</span>
        </span>
      </button>
      <button type="button" onClick={() => onSelect({ kind: "pomodoro" })} aria-current={pomodoroActive ? "page" : undefined} className={navItemClass(pomodoroActive)}>
        <ActiveNavRail active={pomodoroActive} />
        <span className="flex items-center gap-2.5">
          <TimerIcon className={`h-4 w-4 shrink-0 transition-colors duration-[var(--duration-fast)] ${pomodoroActive ? "text-[var(--accent-text)]" : "text-[var(--accent)]"}`} />
          <span>番茄专注</span>
        </span>
        {pomodoro?.trayText && (
          <span className="rounded-md bg-[var(--accent-soft)] px-1.5 py-0.5 font-mono text-[11px] font-medium tabular-nums text-[var(--accent-text)]">
            {pomodoro.trayText}
          </span>
        )}
      </button>
    </div>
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
    { view: "next7", label: "最近 7 天", count: counts?.next7Days ?? 0, icon: CalendarIcon, color: "text-[var(--accent)]" },
    { view: "inbox", label: "收集箱", count: counts?.inbox ?? 0, icon: InboxIcon, color: "text-sky-600 dark:text-sky-400" },
    { view: "all", label: "全部", count: counts?.all ?? 0, icon: ListIcon, color: "text-[var(--text-secondary)]" },
    { view: "completed", label: "已完成", count: counts?.completed ?? 0, icon: CheckCircleIcon, color: "text-emerald-600 dark:text-emerald-400" },
  ];

  const hasSearch = searchQuery.trim().length > 0;
  const activeTaskView = !hasSearch && navMode.kind === "tasks" ? navMode.view : null;
  const activeKind = hasSearch ? null : navMode.kind;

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
      <ToolViewsSection activeKind={activeKind} pomodoro={pomodoro} onSelect={onSelect} />
    </>
  );
}

function SidebarAIButton({
  aiEnabled,
  aiOpen,
  onClick,
}: {
  aiEnabled?: boolean;
  aiOpen?: boolean;
  onClick: () => void;
}) {
  return (
    <button
      type="button"
      onClick={onClick}
      aria-pressed={aiOpen}
      title="打开 AI 助手 (⌘J / Ctrl+J)"
      className={`flex min-h-10 w-full items-center justify-between gap-2 rounded-lg px-2.5 py-1.5 text-xs font-medium transition-colors md:min-h-9 ${
        aiOpen
          ? "bg-[var(--accent-soft)] text-[var(--accent-text)]"
          : "tg-btn-ghost text-[var(--text-primary)]"
      }`}
    >
      <span className="flex min-w-0 items-center gap-2">
        <SparklesIcon className={`h-4 w-4 shrink-0 ${aiEnabled || aiOpen ? "text-[var(--accent)]" : "text-[var(--text-tertiary)]"}`} />
        <span className="truncate">AI 助手</span>
      </span>
      <span className="flex shrink-0 items-center gap-1.5">
        {!aiEnabled && !aiOpen && (
          <span className="rounded bg-[var(--bg-active)] px-1.5 py-0.5 text-[10px] font-medium text-[var(--text-tertiary)]">
            未开启
          </span>
        )}
        <kbd className="hidden rounded border border-[var(--border-subtle)] bg-[var(--bg-surface)] px-1 py-0.5 font-mono text-[11px] leading-none font-medium text-[var(--text-secondary)] md:inline">
          ⌘J
        </kbd>
        {aiEnabled && !aiOpen && (
          <span className="h-1.5 w-1.5 rounded-full bg-[var(--accent)]" aria-hidden="true" />
        )}
      </span>
    </button>
  );
}

function SidebarSyncFooter({
  syncStatus,
  aiEnabled,
  aiOpen,
  onOpenAI,
  onOpenBackup,
  onOpenSettings,
  onClick,
}: {
  syncStatus: SyncStatus | null;
  aiEnabled?: boolean;
  aiOpen?: boolean;
  onOpenAI?: () => void;
  onOpenBackup?: () => void;
  onOpenSettings?: () => void;
  onClick: () => void;
}) {
  const showPending = Boolean(syncStatus?.loggedIn && syncStatus.pendingCount > 0);
  return (
    <div className="space-y-1 border-t border-[var(--border-subtle)] p-2">
      {onOpenAI && <SidebarAIButton aiEnabled={aiEnabled} aiOpen={aiOpen} onClick={onOpenAI} />}
      {onOpenBackup && (
        <button
          type="button"
          onClick={onOpenBackup}
          className="tg-btn-ghost flex min-h-10 w-full items-center justify-between gap-2 rounded-lg px-2.5 py-1.5 text-xs font-medium text-[var(--text-primary)] md:min-h-9"
        >
          <span className="flex min-w-0 items-center gap-2">
            <ArchiveBoxIcon className="h-4 w-4 shrink-0 text-[var(--text-tertiary)]" />
            <span className="truncate">本地备份</span>
          </span>
          <span className="shrink-0 text-[11px] text-[var(--text-tertiary)]">JSON</span>
        </button>
      )}
      <div className="flex items-center gap-1">
        <button
          type="button"
          onClick={onClick}
          className="tg-btn-ghost flex min-h-10 min-w-0 flex-1 items-center justify-between gap-2 rounded-lg px-2.5 py-1.5 text-xs font-medium text-[var(--text-primary)] md:min-h-9"
        >
          <span className="flex min-w-0 items-center gap-2">
            <CloudIcon className={`h-4 w-4 shrink-0 ${syncIconColorClass(syncStatus)} ${syncStatus?.state === "syncing" ? "tg-sync-breathe" : ""}`} />
            <span className="truncate">{resolveSyncFooterLabel(syncStatus)}</span>
          </span>
          {showPending && syncStatus && (
            <span className="shrink-0 rounded-full bg-[var(--accent-soft)] px-1.5 py-0.5 text-[11px] font-semibold tabular-nums text-[var(--accent-text)]">
              {syncStatus.pendingCount}
            </span>
          )}
        </button>
        {onOpenSettings && (
          <button
            type="button"
            onClick={onOpenSettings}
            aria-label="打开设置"
            title="设置（云同步、AI 模型、外部 Agent、本地备份）"
            className="tg-btn-ghost flex h-10 w-10 shrink-0 items-center justify-center rounded-lg text-[var(--text-secondary)] md:h-9 md:w-9"
          >
            <SettingsIcon className="h-4 w-4" />
          </button>
        )}
      </div>
    </div>
  );
}

function useScrollOverflowCue(depKey: string) {
  const navRef = useRef<HTMLElement>(null);
  const [hasMoreBelow, setHasMoreBelow] = useState(false);

  useEffect(() => {
    const el = navRef.current;
    if (!el) return;
    const check = () => {
      const overflow = el.scrollHeight > el.clientHeight + 2;
      const atBottom = el.scrollTop + el.clientHeight >= el.scrollHeight - 4;
      setHasMoreBelow(overflow && !atBottom);
    };
    check();
    el.addEventListener("scroll", check, { passive: true });
    const ro = typeof ResizeObserver !== "undefined" ? new ResizeObserver(check) : null;
    ro?.observe(el);
    return () => {
      el.removeEventListener("scroll", check);
      ro?.disconnect();
    };
  }, [depKey]);

  const scrollDown = () => {
    const el = navRef.current;
    if (!el) return;
    if (typeof el.scrollBy === "function") {
      el.scrollBy({ top: 160, behavior: "smooth" });
    } else {
      el.scrollTop += 160;
    }
  };
  return { navRef, hasMoreBelow, scrollDown };
}

function SidebarNavBody({
  props,
  selectAndClose,
}: {
  props: SidebarProps;
  selectAndClose: (mode: NavMode) => void;
}) {
  const { navRef, hasMoreBelow, scrollDown } = useScrollOverflowCue(
    `${props.lists.length}:${props.tags.length}`
  );
  const hasSearch = props.searchQuery.trim().length > 0;
  const activeListId = !hasSearch && props.navMode.kind === "tasks" && props.navMode.view === "list" ? props.navMode.listId : undefined;
  const activeTagId = !hasSearch && props.navMode.kind === "tasks" && props.navMode.view === "tag" ? props.navMode.tagId : undefined;

  return (
    <div className="relative flex min-h-0 flex-1 flex-col">
      <nav ref={navRef} aria-label="主导航" className="flex-1 space-y-3.5 overflow-y-auto overscroll-contain px-2.5 pt-1 pb-3">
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
      {hasMoreBelow && (
        <div className="pointer-events-none absolute inset-x-0 bottom-0 flex justify-center bg-gradient-to-t from-[var(--bg-sidebar)] via-[var(--bg-sidebar)]/85 to-transparent pt-5 pb-1.5">
          <button
            type="button"
            onClick={scrollDown}
            className="pointer-events-auto min-h-10 rounded-full border border-[var(--border-subtle)] bg-[var(--bg-surface)] px-3 py-1 text-[11px] font-medium text-[var(--text-secondary)] shadow-[var(--shadow-control)] transition-colors hover:bg-[var(--bg-hover)] hover:text-[var(--text-primary)] md:min-h-0 md:px-2.5 md:py-0.5"
          >
            ↓ 更多内容
          </button>
        </div>
      )}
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

  const handleStatusPillClick = () => {
    if (!props.syncStatus?.loggedIn && props.onOpenBackup) {
      props.onOpenBackup();
    } else {
      props.onOpenSync();
    }
    props.onCloseMobile?.();
  };

  const closeAndCall = (fn?: () => void) =>
    fn
      ? () => {
          fn();
          props.onCloseMobile?.();
        }
      : undefined;

  return (
    <aside aria-label="侧边导航栏" className="flex h-full w-full shrink-0 flex-col border-r border-[var(--border-subtle)] bg-[var(--bg-sidebar)] md:w-64">
      <SidebarHeader syncStatus={props.syncStatus} onClickStatus={handleStatusPillClick} onCloseMobile={props.onCloseMobile} />
      <SidebarSearchBox value={props.searchQuery} onChange={props.onSearchChange} onSubmit={handleSearchSubmit} />
      <SidebarNavBody props={props} selectAndClose={selectAndClose} />
      <SidebarSyncFooter
        syncStatus={props.syncStatus}
        aiEnabled={props.aiEnabled}
        aiOpen={props.aiOpen}
        onOpenAI={closeAndCall(props.onOpenAI)}
        onOpenBackup={closeAndCall(props.onOpenBackup)}
        onOpenSettings={closeAndCall(props.onOpenSettings)}
        onClick={() => {
          props.onOpenSync();
          props.onCloseMobile?.();
        }}
      />
    </aside>
  );
}
