import { useState } from "react";
import { MenuIcon } from "../../components/Icons";
import { formatClock, formatFocusMinutes } from "../../lib/format";
import type { FocusStats, Snapshot, TaskView } from "../../mygo";

interface PomodoroViewProps {
  snapshot: Snapshot | null;
  stats: FocusStats | null;
  tasks: TaskView[];
  onStartFocus: (taskId: string, durationMin: number) => Promise<void>;
  onStartBreak: (longBreak: boolean) => Promise<void>;
  onPause: () => Promise<void>;
  onResume: () => Promise<void>;
  onStop: () => Promise<void>;
  onOpenMobileDrawer: () => void;
}

const DURATION_PRESETS = [15, 25, 45] as const;

export function PomodoroView({
  snapshot,
  stats,
  tasks,
  onStartFocus,
  onStartBreak,
  onPause,
  onResume,
  onStop,
  onOpenMobileDrawer,
}: PomodoroViewProps) {
  const [selectedTaskId, setSelectedTaskId] = useState("");
  const [durationMin, setDurationMin] = useState<number>(25);

  const activeTasks = tasks.filter((t) => t.status !== "done");
  const state = snapshot?.state ?? "idle";
  const phase = snapshot?.phase ?? "focus";
  const plannedSec = snapshot?.plannedSec || durationMin * 60;
  const remainingSec = state === "idle" && phase === "focus" ? durationMin * 60 : (snapshot?.remainingSec ?? durationMin * 60);
  const progress = plannedSec > 0 ? Math.min(1, Math.max(0, 1 - remainingSec / plannedSec)) : 0;

  const radius = 104;
  const circumference = 2 * Math.PI * radius;
  const strokeOffset = circumference * (1 - progress);

  const phaseLabel =
    phase === "focus" ? "番茄专注" : phase === "short_break" ? "短休息" : "长休息";
  const ringColor =
    phase === "focus" ? "stroke-indigo-600 dark:stroke-indigo-400" : "stroke-emerald-500";

  return (
    <div className="flex h-full flex-col bg-slate-50/60 dark:bg-slate-950">
      <header className="flex items-center justify-between border-b border-slate-200 bg-white px-4 py-3 dark:border-slate-800 dark:bg-slate-950">
        <div className="flex items-center gap-2.5">
          <button
            type="button"
            onClick={onOpenMobileDrawer}
            className="rounded-lg p-1.5 text-slate-500 hover:bg-slate-100 md:hidden dark:hover:bg-slate-800"
            aria-label="打开侧边栏"
          >
            <MenuIcon className="h-5 w-5" />
          </button>
          <div>
            <h1 className="text-lg font-semibold tracking-tight">番茄专注</h1>
            <p className="text-xs text-slate-400">
              桌面菜单栏实时同步倒计时 · 已完成 {snapshot?.completedCycles ?? 0} 个循环
            </p>
          </div>
        </div>
      </header>

      <div className="mx-auto flex w-full max-w-3xl flex-1 flex-col gap-6 overflow-y-auto p-4 sm:p-6">
        <section className="flex flex-col items-center rounded-2xl border border-slate-200 bg-white p-6 shadow-xs dark:border-slate-800 dark:bg-slate-900">
          <span className="mb-4 rounded-full bg-slate-100 px-3 py-1 text-xs font-medium text-slate-600 dark:bg-slate-800 dark:text-slate-300">
            {phaseLabel}
            {snapshot?.taskTitle && state !== "idle" ? ` · ${snapshot.taskTitle}` : ""}
          </span>

          <div className="relative flex h-60 w-60 items-center justify-center">
            <svg className="-rotate-90 h-full w-full" viewBox="0 0 240 240">
              <circle
                cx="120"
                cy="120"
                r={radius}
                fill="none"
                strokeWidth="10"
                className="stroke-slate-100 dark:stroke-slate-800"
              />
              <circle
                cx="120"
                cy="120"
                r={radius}
                fill="none"
                strokeWidth="10"
                strokeLinecap="round"
                strokeDasharray={circumference}
                strokeDashoffset={strokeOffset}
                className={`transition-all duration-500 ${ringColor}`}
              />
            </svg>
            <div className="absolute flex flex-col items-center">
              <span className="font-mono text-5xl font-semibold tracking-tight tabular-nums">
                {formatClock(remainingSec)}
              </span>
              <span className="mt-1 text-xs text-slate-400">
                {state === "running" ? "计时进行中" : state === "paused" ? "已暂停" : "准备开始"}
              </span>
            </div>
          </div>

          {state === "idle" && (
            <div className="mt-5 flex w-full max-w-md flex-col gap-3">
              <div className="flex items-center justify-center gap-2">
                {DURATION_PRESETS.map((m) => (
                  <button
                    key={m}
                    type="button"
                    onClick={() => setDurationMin(m)}
                    className={`rounded-lg border px-3 py-1.5 text-xs font-medium transition ${
                      durationMin === m
                        ? "border-indigo-500 bg-indigo-50 text-indigo-700 dark:bg-indigo-950/60 dark:text-indigo-300"
                        : "border-slate-200 text-slate-500 hover:bg-slate-50 dark:border-slate-700 dark:text-slate-400"
                    }`}
                  >
                    {m} 分钟
                  </button>
                ))}
              </div>

              <select
                value={selectedTaskId}
                onChange={(e) => setSelectedTaskId(e.target.value)}
                className="w-full rounded-lg border border-slate-200 bg-transparent px-3 py-2 text-sm outline-none focus:border-indigo-500 dark:border-slate-700 dark:bg-slate-950"
              >
                <option value="">自由专注（不关联特定任务）</option>
                {activeTasks.map((t) => (
                  <option key={t.id} value={t.id}>
                    {t.title}
                  </option>
                ))}
              </select>
            </div>
          )}

          <div className="mt-6 flex flex-wrap items-center justify-center gap-3">
            {state === "idle" && (
              <>
                <button
                  type="button"
                  onClick={() => void onStartFocus(selectedTaskId, durationMin)}
                  className="rounded-xl bg-indigo-600 px-6 py-2.5 text-sm font-medium text-white hover:bg-indigo-500"
                >
                  开始专注
                </button>
                <button
                  type="button"
                  onClick={() => void onStartBreak(false)}
                  className="rounded-xl border border-slate-200 px-4 py-2.5 text-sm font-medium text-slate-600 hover:bg-slate-50 dark:border-slate-700 dark:text-slate-300"
                >
                  短休 5 分钟
                </button>
                <button
                  type="button"
                  onClick={() => void onStartBreak(true)}
                  className="rounded-xl border border-slate-200 px-4 py-2.5 text-sm font-medium text-slate-600 hover:bg-slate-50 dark:border-slate-700 dark:text-slate-300"
                >
                  长休 15 分钟
                </button>
              </>
            )}
            {state === "running" && (
              <>
                <button
                  type="button"
                  onClick={() => void onPause()}
                  className="rounded-xl bg-amber-500 px-6 py-2.5 text-sm font-medium text-white hover:bg-amber-400"
                >
                  暂停
                </button>
                <button
                  type="button"
                  onClick={() => void onStop()}
                  className="rounded-xl border border-rose-200 px-5 py-2.5 text-sm font-medium text-rose-600 hover:bg-rose-50 dark:border-rose-900 dark:text-rose-400"
                >
                  结束
                </button>
              </>
            )}
            {state === "paused" && (
              <>
                <button
                  type="button"
                  onClick={() => void onResume()}
                  className="rounded-xl bg-indigo-600 px-6 py-2.5 text-sm font-medium text-white hover:bg-indigo-500"
                >
                  继续
                </button>
                <button
                  type="button"
                  onClick={() => void onStop()}
                  className="rounded-xl border border-rose-200 px-5 py-2.5 text-sm font-medium text-rose-600 hover:bg-rose-50 dark:border-rose-900 dark:text-rose-400"
                >
                  结束并记录
                </button>
              </>
            )}
          </div>
        </section>

        <section className="grid grid-cols-3 gap-3">
          <div className="rounded-xl border border-slate-200 bg-white p-4 dark:border-slate-800 dark:bg-slate-900">
            <p className="text-xs text-slate-400">今日专注</p>
            <p className="mt-1 text-lg font-semibold tabular-nums">
              {formatFocusMinutes(stats?.todaySec ?? 0)}
            </p>
            <p className="text-xs text-slate-400">{stats?.todayCount ?? 0} 次</p>
          </div>
          <div className="rounded-xl border border-slate-200 bg-white p-4 dark:border-slate-800 dark:bg-slate-900">
            <p className="text-xs text-slate-400">近 7 天</p>
            <p className="mt-1 text-lg font-semibold tabular-nums">
              {formatFocusMinutes(stats?.weekSec ?? 0)}
            </p>
            <p className="text-xs text-slate-400">{stats?.weekCount ?? 0} 次</p>
          </div>
          <div className="rounded-xl border border-slate-200 bg-white p-4 dark:border-slate-800 dark:bg-slate-900">
            <p className="text-xs text-slate-400">累计专注</p>
            <p className="mt-1 text-lg font-semibold tabular-nums">
              {formatFocusMinutes(stats?.totalSec ?? 0)}
            </p>
            <p className="text-xs text-slate-400">{stats?.totalCount ?? 0} 次</p>
          </div>
        </section>

        {stats && stats.recentSessions.length > 0 && (
          <section className="rounded-xl border border-slate-200 bg-white p-4 dark:border-slate-800 dark:bg-slate-900">
            <h2 className="mb-2 text-xs font-semibold tracking-wider text-slate-400 uppercase">
              最近专注记录
            </h2>
            <ul className="divide-y divide-slate-100 text-sm dark:divide-slate-800">
              {stats.recentSessions.slice(0, 8).map((s) => (
                <li key={s.id} className="flex items-center justify-between py-2">
                  <span className="text-slate-700 dark:text-slate-200">
                    {s.status === "completed" ? "已完成番茄" : "中途结束"} · {formatFocusMinutes(s.actualSec)}
                  </span>
                  <span className="text-xs tabular-nums text-slate-400">
                    {new Date(s.startedAtMs).toLocaleString("zh-CN", {
                      month: "numeric",
                      day: "numeric",
                      hour: "2-digit",
                      minute: "2-digit",
                    })}
                  </span>
                </li>
              ))}
            </ul>
          </section>
        )}
      </div>
    </div>
  );
}
