import type { Snapshot } from "../generated/mygo";
import type { NavMode } from "../lib/types";
import { CalendarIcon, ListIcon, QuadrantIcon, SunIcon, TimerIcon } from "./Icons";

interface MobileNavProps {
  navMode: NavMode;
  mobileDrawerOpen: boolean;
  pomodoro: Snapshot | null;
  onSelectToday: () => void;
  onSelectCalendar: () => void;
  onOpenDrawer: () => void;
  onSelectQuadrant: () => void;
  onSelectPomodoro: () => void;
}

export function MobileNav({
  navMode,
  mobileDrawerOpen,
  pomodoro,
  onSelectToday,
  onSelectCalendar,
  onOpenDrawer,
  onSelectQuadrant,
  onSelectPomodoro,
}: MobileNavProps) {
  const isTodayActive = !mobileDrawerOpen && navMode.kind === "tasks" && navMode.view === "today";
  const isCalendarActive = !mobileDrawerOpen && navMode.kind === "calendar";
  const isListsActive =
    mobileDrawerOpen || (navMode.kind === "tasks" && navMode.view !== "today");
  const isQuadrantActive = !mobileDrawerOpen && navMode.kind === "quadrant";
  const isPomodoroActive = !mobileDrawerOpen && navMode.kind === "pomodoro";

  const tabClass = (active: boolean) =>
    `flex min-h-12 flex-col items-center justify-center gap-0.5 py-1.5 text-[11px] font-medium transition-colors active:bg-[var(--bg-active)] ${
      active
        ? "text-[var(--accent-text)]"
        : "text-[var(--text-secondary)] hover:text-[var(--text-primary)]"
    }`;

  return (
    <nav
      aria-label="底部主导航"
      className="safe-bottom grid grid-cols-5 border-t border-[var(--border-subtle)] bg-[var(--bg-surface)] md:hidden"
    >
      <button type="button" onClick={onSelectToday} aria-current={isTodayActive ? "page" : undefined} className={tabClass(isTodayActive)}>
        <SunIcon className="h-5 w-5" />
        <span>今天</span>
      </button>
      <button type="button" onClick={onSelectCalendar} aria-current={isCalendarActive ? "page" : undefined} className={tabClass(isCalendarActive)}>
        <CalendarIcon className="h-5 w-5" />
        <span>日历</span>
      </button>
      <button type="button" onClick={onOpenDrawer} aria-current={isListsActive ? "page" : undefined} className={tabClass(isListsActive)}>
        <ListIcon className="h-5 w-5" />
        <span>清单</span>
      </button>
      <button type="button" onClick={onSelectQuadrant} aria-current={isQuadrantActive ? "page" : undefined} className={tabClass(isQuadrantActive)}>
        <QuadrantIcon className="h-5 w-5" />
        <span>四象限</span>
      </button>
      <button type="button" onClick={onSelectPomodoro} aria-current={isPomodoroActive ? "page" : undefined} className={tabClass(isPomodoroActive)}>
        <TimerIcon className="h-5 w-5" />
        <span className="tabular-nums">
          {pomodoro?.trayText ? pomodoro.trayText : "番茄专注"}
        </span>
      </button>
    </nav>
  );
}
