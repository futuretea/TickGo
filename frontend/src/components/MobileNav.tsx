import type { Snapshot } from "../generated/mygo";
import type { NavMode } from "../lib/types";
import { CalendarIcon, ListIcon, QuadrantIcon, SunIcon, TimerIcon } from "./Icons";

interface MobileNavProps {
  navMode: NavMode;
  mobileDrawerOpen: boolean;
  isSearching?: boolean;
  pomodoro: Snapshot | null;
  onSelectToday: () => void;
  onSelectCalendar: () => void;
  onOpenDrawer: () => void;
  onSelectQuadrant: () => void;
  onSelectPomodoro: () => void;
}

function MobileNavTab({
  active,
  label,
  tabular,
  icon: Icon,
  onClick,
}: {
  active: boolean;
  label: string;
  tabular?: boolean;
  icon: typeof SunIcon;
  onClick: () => void;
}) {
  return (
    <button
      type="button"
      onClick={onClick}
      aria-current={active ? "page" : undefined}
      className={`group flex min-h-12 flex-col items-center justify-center gap-0.5 py-1.5 text-[11px] font-medium transition-colors duration-[var(--duration-fast)] active:bg-[var(--bg-active)] ${
        active ? "text-[var(--accent-text)]" : "text-[var(--text-secondary)] hover:text-[var(--text-primary)]"
      }`}
    >
      <span
        className={`flex h-7 w-11 items-center justify-center rounded-full transition-[background-color,scale] duration-[var(--duration-fast)] ease-[var(--ease-decelerate)] group-active:scale-95 ${
          active ? "bg-[var(--accent-soft)]" : "bg-transparent"
        }`}
      >
        <Icon className="h-5 w-5" />
      </span>
      <span className={tabular ? "tabular-nums" : undefined}>{label}</span>
    </button>
  );
}

export function MobileNav({
  navMode,
  mobileDrawerOpen,
  isSearching = false,
  pomodoro,
  onSelectToday,
  onSelectCalendar,
  onOpenDrawer,
  onSelectQuadrant,
  onSelectPomodoro,
}: MobileNavProps) {
  const active = !mobileDrawerOpen && !isSearching;
  const isTodayActive = active && navMode.kind === "tasks" && navMode.view === "today";
  const isCalendarActive = active && navMode.kind === "calendar";
  const isListsActive =
    mobileDrawerOpen || (active && navMode.kind === "tasks" && navMode.view !== "today");
  const isQuadrantActive = active && navMode.kind === "quadrant";
  const isPomodoroActive = active && navMode.kind === "pomodoro";

  return (
    <nav
      aria-label="底部主导航"
      className="safe-bottom grid grid-cols-5 border-t border-[var(--border-subtle)] bg-[var(--bg-surface)] md:hidden"
    >
      <MobileNavTab active={isTodayActive} label="今天" icon={SunIcon} onClick={onSelectToday} />
      <MobileNavTab active={isCalendarActive} label="日历" icon={CalendarIcon} onClick={onSelectCalendar} />
      <MobileNavTab active={isListsActive} label="清单" icon={ListIcon} onClick={onOpenDrawer} />
      <MobileNavTab active={isQuadrantActive} label="四象限" icon={QuadrantIcon} onClick={onSelectQuadrant} />
      <MobileNavTab
        active={isPomodoroActive}
        label={pomodoro?.trayText ? pomodoro.trayText : "番茄专注"}
        tabular={true}
        icon={TimerIcon}
        onClick={onSelectPomodoro}
      />
    </nav>
  );
}
