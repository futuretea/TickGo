import { useCallback, useEffect, useState, type FormEvent } from "react";
import {
  AppService,
  events,
  type AppInfo,
  type HealthResponse,
  type Task,
} from "./mygo";

export function App() {
  const [info, setInfo] = useState<AppInfo | null>(null);
  const [tasks, setTasks] = useState<Task[]>([]);
  const [title, setTitle] = useState("");
  const [serverURL, setServerURL] = useState("http://127.0.0.1:8080");
  const [health, setHealth] = useState<HealthResponse | null>(null);
  const [healthError, setHealthError] = useState<string | null>(null);
  const [checkingHealth, setCheckingHealth] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const loadLocalState = useCallback(async () => {
    try {
      const [appInfo, list] = await Promise.all([
        AppService.info(),
        AppService.listSmokeTasks(),
      ]);
      setInfo(appInfo);
      setTasks(list);
      setError(null);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    }
  }, []);

  useEffect(() => {
    void loadLocalState();
    const off = events.tasksChanged.on(() => {
      void loadLocalState();
    });
    return off;
  }, [loadLocalState]);

  async function handleCreateTask(e: FormEvent) {
    e.preventDefault();
    if (!title.trim()) return;
    try {
      await AppService.createSmokeTask(title);
      setTitle("");
      await loadLocalState();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    }
  }

  async function handleCheckServer(e: FormEvent) {
    e.preventDefault();
    setCheckingHealth(true);
    setHealthError(null);
    try {
      const res = await AppService.checkServerHealth(serverURL);
      setHealth(res);
    } catch (err) {
      setHealth(null);
      setHealthError(err instanceof Error ? err.message : String(err));
    } finally {
      setCheckingHealth(false);
    }
  }

  return (
    <div className="safe-top safe-bottom min-h-full bg-slate-50 text-slate-900 dark:bg-slate-950 dark:text-slate-100">
      <div className="mx-auto flex max-w-4xl flex-col gap-6 px-4 py-6 sm:px-6">
        <header className="flex flex-wrap items-center justify-between gap-3 border-b border-slate-200 pb-4 dark:border-slate-800">
          <div>
            <h1 className="text-2xl font-semibold tracking-tight">TickGo</h1>
            <p className="text-sm text-slate-500 dark:text-slate-400">
              Slice 0 Skeleton · Local SQLite + Typed IPC + Sync Server Check
            </p>
          </div>
          {info && (
            <span className="rounded-full bg-indigo-50 px-3 py-1 text-xs font-medium text-indigo-700 dark:bg-indigo-950 dark:text-indigo-300">
              v{info.version} · {info.os}/{info.arch}
            </span>
          )}
        </header>

        {error && (
          <div className="rounded-lg border border-rose-200 bg-rose-50 px-4 py-3 text-sm text-rose-700 dark:border-rose-900 dark:bg-rose-950/60 dark:text-rose-300">
            {error}
          </div>
        )}

        <div className="grid gap-6 md:grid-cols-2">
          <section className="rounded-xl border border-slate-200 bg-white p-5 shadow-xs dark:border-slate-800 dark:bg-slate-900">
            <h2 className="mb-3 text-sm font-semibold uppercase tracking-wide text-slate-500 dark:text-slate-400">
              Local Runtime &amp; SQLite
            </h2>
            {info ? (
              <dl className="space-y-2 text-sm">
                <div className="flex justify-between gap-4">
                  <dt className="text-slate-500 dark:text-slate-400">Go</dt>
                  <dd className="font-mono">{info.goVersion}</dd>
                </div>
                <div className="flex justify-between gap-4">
                  <dt className="text-slate-500 dark:text-slate-400">Schema</dt>
                  <dd className="font-mono">v{info.schemaVersion}</dd>
                </div>
                <div className="flex justify-between gap-4">
                  <dt className="text-slate-500 dark:text-slate-400">Tasks / Outbox</dt>
                  <dd className="font-mono">
                    {info.stats.tasksCount} / {info.stats.pendingOutbox}
                  </dd>
                </div>
                <div className="pt-1">
                  <dt className="text-xs text-slate-500 dark:text-slate-400">Device ID</dt>
                  <dd className="truncate font-mono text-xs">{info.deviceId}</dd>
                </div>
                <div>
                  <dt className="text-xs text-slate-500 dark:text-slate-400">Database Path</dt>
                  <dd className="break-all font-mono text-xs text-slate-600 dark:text-slate-300">
                    {info.dbPath}
                  </dd>
                </div>
              </dl>
            ) : (
              <p className="text-sm text-slate-500">Connecting to Go runtime...</p>
            )}
          </section>

          <section className="rounded-xl border border-slate-200 bg-white p-5 shadow-xs dark:border-slate-800 dark:bg-slate-900">
            <h2 className="mb-3 text-sm font-semibold uppercase tracking-wide text-slate-500 dark:text-slate-400">
              Sync Server Health
            </h2>
            <form onSubmit={handleCheckServer} className="flex gap-2">
              <input
                type="url"
                value={serverURL}
                onChange={(e) => setServerURL(e.target.value)}
                placeholder="http://127.0.0.1:8080"
                className="min-w-0 flex-1 rounded-lg border border-slate-300 bg-transparent px-3 py-2 text-sm outline-none focus:border-indigo-500 dark:border-slate-700"
              />
              <button
                type="submit"
                disabled={checkingHealth}
                className="rounded-lg bg-indigo-600 px-3.5 py-2 text-sm font-medium text-white hover:bg-indigo-500 disabled:opacity-50"
              >
                {checkingHealth ? "..." : "Ping"}
              </button>
            </form>
            {health && (
              <div className="mt-3 rounded-lg bg-emerald-50 px-3 py-2 font-mono text-xs text-emerald-700 dark:bg-emerald-950/60 dark:text-emerald-300">
                status={health.status} db={health.db} v={health.version}
              </div>
            )}
            {healthError && (
              <div className="mt-3 rounded-lg bg-amber-50 px-3 py-2 text-xs text-amber-800 dark:bg-amber-950/60 dark:text-amber-300">
                {healthError}
              </div>
            )}
          </section>
        </div>

        <section className="rounded-xl border border-slate-200 bg-white p-5 shadow-xs dark:border-slate-800 dark:bg-slate-900">
          <h2 className="mb-3 text-sm font-semibold uppercase tracking-wide text-slate-500 dark:text-slate-400">
            Local SQLite Smoke Tasks ({tasks.length})
          </h2>
          <form onSubmit={handleCreateTask} className="mb-4 flex gap-2">
            <input
              type="text"
              value={title}
              onChange={(e) => setTitle(e.target.value)}
              placeholder="Add a local task to verify IPC + SQLite + Outbox..."
              className="min-w-0 flex-1 rounded-lg border border-slate-300 bg-transparent px-3 py-2 text-sm outline-none focus:border-indigo-500 dark:border-slate-700"
            />
            <button
              type="submit"
              className="rounded-lg bg-slate-900 px-4 py-2 text-sm font-medium text-white hover:bg-slate-700 dark:bg-slate-100 dark:text-slate-900 dark:hover:bg-slate-300"
            >
              Add
            </button>
          </form>
          {tasks.length === 0 ? (
            <p className="text-sm text-slate-500 dark:text-slate-400">
              No local tasks yet.
            </p>
          ) : (
            <ul className="divide-y divide-slate-100 dark:divide-slate-800">
              {tasks.map((task) => (
                <li
                  key={task.id}
                  className="flex items-center justify-between gap-4 py-2.5 text-sm"
                >
                  <span className="truncate font-medium">{task.title}</span>
                  <span className="shrink-0 font-mono text-xs text-slate-400">
                    {task.id.slice(0, 8)}
                  </span>
                </li>
              ))}
            </ul>
          )}
        </section>
      </div>
    </div>
  );
}
