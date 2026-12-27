import type { FocusStats, TaskView } from "../../generated/mygo";
import { formatFocusMinutes } from "../../lib/format";

interface FocusStatsSectionProps {
  stats: FocusStats | null;
  taskTitleMap: Map<string, string>;
}

export function FocusStatsSection({ stats, taskTitleMap }: FocusStatsSectionProps) {
  return (
    <>
      <div className="grid grid-cols-3 gap-3">
        <StatCard
          label="今日专注"
          value={formatFocusMinutes(stats?.todaySec ?? 0)}
          count={stats?.todayCount ?? 0}
        />
        <StatCard
          label="近 7 天"
          value={formatFocusMinutes(stats?.weekSec ?? 0)}
          count={stats?.weekCount ?? 0}
        />
        <StatCard
          label="累计专注"
          value={formatFocusMinutes(stats?.totalSec ?? 0)}
          count={stats?.totalCount ?? 0}
        />
      </div>

      {stats && stats.recentSessions.length > 0 && (
        <div className="rounded-2xl border border-slate-200 bg-white p-4 dark:border-slate-800 dark:bg-slate-900">
          <h2 className="mb-3 text-xs font-semibold tracking-wider text-slate-600 uppercase dark:text-slate-400">
            最近专注记录
          </h2>
          <ul className="divide-y divide-slate-100 dark:divide-slate-800">
            {stats.recentSessions.slice(0, 8).map((s) => {
              const linkedTitle = s.taskId ? taskTitleMap.get(s.taskId) : undefined;
              return (
                <li
                  key={s.id}
                  className="flex items-center justify-between gap-3 py-2 text-xs"
                >
                  <div className="min-w-0 flex-1">
                    <span className="font-medium text-slate-800 dark:text-slate-200">
                      {s.status === "completed" ? "已完成番茄" : "中途结束"} ·{" "}
                      <span className="tabular-nums">{formatFocusMinutes(s.actualSec)}</span>
                    </span>
                    {linkedTitle && (
                      <span className="ml-1.5 inline-block max-w-[180px] truncate align-bottom text-slate-600 dark:text-slate-400">
                        · {linkedTitle}
                      </span>
                    )}
                  </div>
                  <span className="shrink-0 tabular-nums text-slate-600 dark:text-slate-400">
                    {new Intl.DateTimeFormat("zh-CN", {
                      month: "numeric",
                      day: "numeric",
                      hour: "2-digit",
                      minute: "2-digit",
                    }).format(new Date(s.endedAtMs))}
                  </span>
                </li>
              );
            })}
          </ul>
        </div>
      )}
    </>
  );
}

function StatCard({ label, value, count }: { label: string; value: string; count: number }) {
  return (
    <div className="rounded-2xl border border-slate-200 bg-white p-3.5 sm:p-4 dark:border-slate-800 dark:bg-slate-900">
      <div className="text-xs text-slate-600 dark:text-slate-400">{label}</div>
      <div className="mt-1 text-base font-bold tabular-nums text-slate-900 sm:text-xl dark:text-slate-100">
        {value}
      </div>
      <div className="mt-0.5 text-xs tabular-nums text-slate-600 dark:text-slate-400">{count} 次</div>
    </div>
  );
}

export function buildTaskTitleMap(tasks: TaskView[]): Map<string, string> {
  return new Map(tasks.map((t) => [t.id, t.title]));
}
