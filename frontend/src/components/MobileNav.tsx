import type { Snapshot } from "../mygo";
import { ListIcon, QuadrantIcon, SunIcon, TimerIcon } from "./Icons";
import type { NavMode } from "../features/sidebar/Sidebar";

interface MobileNavProps {
  navMode: NavMode;
  mobileDrawerOpen: boolean;
  pomodoro: Snapshot | null;
  onSelectToday: () => void;
  onOpenDrawer: () => void;
  onSelectQuadrant: () => void;
  onSelectPomodoro: () => void;
}

export function MobileNav({
  navMode,
  mobileDrawerOpen,
  pomodoro,
  onSelectToday,
  onOpenDrawer,
  onSelectQuadrant,
  onSelectPomodoro,
}: MobileNavProps) {
  const isTodayActive = !mobileDrawerOpen && navMode.kind === "tasks" && navMode.view === "today";
  const isListsActive =
    mobileDrawerOpen || (navMode.kind === "tasks" && navMode.view !== "today");
  const isQuadrantActive = !mobileDrawerOpen && navMode.kind === "quadrant";
  const isPomodoroActive = !mobileDrawerOpen && navMode.kind === "pomodoro";

  const tabClass = (active: boolean) =>
    `flex min-h-12 flex-col items-center justify-center gap-0.5 py-1.5 text-[11px] font-medium transition-colors active:bg-slate-100 dark:active:bg-slate-800 ${
      active
        ? "text-indigo-700 dark:text-indigo-400"
        : "text-slate-600 hover:text-slate-900 dark:text-slate-400 dark:hover:text-slate-200"
    }`;

  return (
    <nav
      aria-label="底部主导航"
      className="safe-bottom grid grid-cols-4 border-t border-slate-200 bg-white md:hidden dark:border-slate-800 dark:bg-slate-950"
    >
      <button
        type="button"
        onClick={onSelectToday}
        aria-current={isTodayActive ? "page" : undefined}
        className={tabClass(isTodayActive)}
      >
        <SunIcon className="h-5 w-5" />
        <span>今天</span>
      </button>
      <button
        type="button"
        onClick={onOpenDrawer}
        aria-current={isListsActive ? "page" : undefined}
        className={tabClass(isListsActive)}
      >
        <ListIcon className="h-5 w-5" />
        <span>清单</span>
      </button>
      <button
        type="button"
        onClick={onSelectQuadrant}
        aria-current={isQuadrantActive ? "page" : undefined}
        className={tabClass(isQuadrantActive)}
      >
        <QuadrantIcon className="h-5 w-5" />
        <span>四象限</span>
      </button>
      <button
        type="button"
        onClick={onSelectPomodoro}
        aria-current={isPomodoroActive ? "page" : undefined}
        className={tabClass(isPomodoroActive)}
      >
        <TimerIcon className="h-5 w-5" />
        <span className="tabular-nums">
          {pomodoro?.trayText ? pomodoro.trayText : "番茄专注"}
        </span>
      </button>
    </nav>
  );
}
