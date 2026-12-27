import type { FocusStats, TaskView } from "../../generated/mygo";
import { formatFocusMinutes } from "../../lib/format";

interface FocusStatsSectionProps {
  stats: FocusStats | null;
  taskTitleMap: Map<string, string>;
}

export function FocusStatsSection({ stats, taskTitleMap }: FocusStatsSectionProps) {
  return (
    <>
      <div className="grid grid-cols-3 divide-x divide-[var(--border-subtle)] overflow-hidden rounded-2xl border border-[var(--border-default)] bg-[var(--bg-surface)] shadow-[var(--shadow-card)]">
        <StatCell
          label="今日专注"
          value={formatFocusMinutes(stats?.todaySec ?? 0)}
          count={stats?.todayCount ?? 0}
        />
        <StatCell
          label="近 7 天"
          value={formatFocusMinutes(stats?.weekSec ?? 0)}
          count={stats?.weekCount ?? 0}
        />
        <StatCell
          label="累计专注"
          value={formatFocusMinutes(stats?.totalSec ?? 0)}
          count={stats?.totalCount ?? 0}
        />
      </div>

      {stats && stats.recentSessions.length > 0 && (
        <div className="rounded-2xl border border-[var(--border-default)] bg-[var(--bg-surface)] p-4 shadow-[var(--shadow-card)]">
          <h2 className="mb-2.5 text-[11px] font-semibold tracking-wider text-[var(--text-tertiary)] uppercase">
            最近专注记录
          </h2>
          <ul className="divide-y divide-[var(--border-subtle)]">
            {stats.recentSessions.slice(0, 8).map((s) => {
              const linkedTitle = s.taskId ? taskTitleMap.get(s.taskId) : undefined;
              return (
                <li
                  key={s.id}
                  className="flex items-center justify-between gap-3 py-2 text-xs"
                >
                  <div className="min-w-0 flex-1">
                    <span className="font-medium text-[var(--text-primary)]">
                      {s.status === "completed" ? "已完成番茄" : "中途结束"} ·{" "}
                      <span className="tabular-nums">{formatFocusMinutes(s.actualSec)}</span>
                    </span>
                    {linkedTitle && (
                      <span className="ml-1.5 inline-block max-w-[180px] truncate align-bottom text-[var(--text-secondary)]">
                        · {linkedTitle}
                      </span>
                    )}
                  </div>
                  <span className="shrink-0 tabular-nums text-[var(--text-tertiary)]">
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

function StatCell({ label, value, count }: { label: string; value: string; count: number }) {
  return (
    <div className="px-3.5 py-3.5 sm:px-5 sm:py-4">
      <div className="text-[11px] font-medium text-[var(--text-tertiary)]">{label}</div>
      <div className="mt-1 text-base font-semibold tracking-tight tabular-nums text-[var(--text-primary)] sm:text-lg">
        {value}
      </div>
      <div className="mt-0.5 text-xs tabular-nums text-[var(--text-secondary)]">{count} 次</div>
    </div>
  );
}

export function buildTaskTitleMap(tasks: TaskView[], extraTasks: TaskView[] = []): Map<string, string> {
  const map = new Map<string, string>();
  for (const t of extraTasks) map.set(t.id, t.title);
  for (const t of tasks) map.set(t.id, t.title);
  return map;
}
