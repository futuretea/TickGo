import { useState, type FormEvent } from "react";
import {
  CalendarIcon,
  CheckCircleIcon,
  CloudIcon,
  GridIcon,
  InboxIcon,
  ListIcon,
  PlusIcon,
  SearchIcon,
  SunIcon,
  TimerIcon,
  TrashIcon,
} from "../../components/Icons";
import { LIST_COLORS } from "../../lib/format";
import type { List, SidebarCounts, SmartView, Snapshot, Status as SyncStatus, Tag } from "../../mygo";

export type AppView = SmartView | "quadrant" | "pomodoro";

export interface NavSelection {
  view: AppView;
  listId?: string;
  tagId?: string;
}

interface SidebarProps {
  selection: NavSelection;
  onSelect: (next: NavSelection) => void;
  searchQuery: string;
  onSearchChange: (q: string) => void;
  lists: List[];
  tags: Tag[];
  counts: SidebarCounts | null;
  pendingOutbox: number;
  pomodoro: Snapshot | null;
  syncStatus: SyncStatus | null;
  onOpenSync: () => void;
  onCreateList: (name: string, color: string) => Promise<void>;
  onDeleteList: (id: string) => Promise<void>;
  onCreateTag: (name: string) => Promise<void>;
  onDeleteTag: (id: string) => Promise<void>;
}

export function Sidebar({
  selection,
  onSelect,
  searchQuery,
  onSearchChange,
  lists,
  tags,
  counts,
  pendingOutbox,
  pomodoro,
  syncStatus,
  onOpenSync,
  onCreateList,
  onDeleteList,
  onCreateTag,
  onDeleteTag,
}: SidebarProps) {
  const [addingList, setAddingList] = useState(false);
  const [listName, setListName] = useState("");
  const [listColor, setListColor] = useState<string>(LIST_COLORS[0]);
  const [addingTag, setAddingTag] = useState(false);
  const [tagName, setTagName] = useState("");

  async function submitList(e: FormEvent) {
    e.preventDefault();
    if (!listName.trim()) return;
    await onCreateList(listName.trim(), listColor);
    setListName("");
    setAddingList(false);
  }

  async function submitTag(e: FormEvent) {
    e.preventDefault();
    if (!tagName.trim()) return;
    await onCreateTag(tagName.trim());
    setTagName("");
    setAddingTag(false);
  }

  const smartItems: Array<{
    view: SmartView;
    label: string;
    count: number;
    icon: typeof InboxIcon;
    accent: string;
  }> = [
    { view: "today", label: "今天", count: counts?.today ?? 0, icon: SunIcon, accent: "text-amber-500" },
    { view: "next7", label: "最近 7 天", count: counts?.next7Days ?? 0, icon: CalendarIcon, accent: "text-indigo-500" },
    { view: "inbox", label: "收集箱", count: counts?.inbox ?? 0, icon: InboxIcon, accent: "text-sky-500" },
    { view: "all", label: "全部", count: counts?.all ?? 0, icon: ListIcon, accent: "text-slate-500" },
    { view: "completed", label: "已完成", count: counts?.completed ?? 0, icon: CheckCircleIcon, accent: "text-emerald-500" },
  ];

  return (
    <div className="flex h-full flex-col bg-slate-100/80 dark:bg-slate-900/90">
      <div className="p-3">
        <div className="mb-3 flex items-center justify-between px-1">
          <div className="flex items-center gap-2">
            <span className="flex h-6 w-6 items-center justify-center rounded-md bg-indigo-600 text-xs font-bold text-white">
              T
            </span>
            <span className="text-sm font-semibold tracking-tight">TickGo</span>
          </div>
          <span className="rounded bg-slate-200/80 px-1.5 py-0.5 text-[10px] font-medium text-slate-600 dark:bg-slate-800 dark:text-slate-400">
            本地
          </span>
        </div>

        <label className="relative block">
          <SearchIcon className="pointer-events-none absolute top-2.5 left-2.5 h-4 w-4 text-slate-400" />
          <input
            type="search"
            value={searchQuery}
            onChange={(e) => onSearchChange(e.target.value)}
            placeholder="搜索任务..."
            className="w-full rounded-lg border border-slate-200 bg-white py-1.5 pr-3 pl-8 text-sm outline-none focus:border-indigo-500 dark:border-slate-800 dark:bg-slate-950"
          />
        </label>
      </div>

      <nav className="flex-1 space-y-5 overflow-y-auto px-2 pb-4">
        <ul className="space-y-0.5">
          {smartItems.map((item) => {
            const Icon = item.icon;
            const active = selection.view === item.view && !searchQuery.trim();
            return (
              <li key={item.view}>
                <button
                  type="button"
                  onClick={() => onSelect({ view: item.view })}
                  className={`flex w-full items-center justify-between rounded-lg px-2.5 py-2 text-sm transition ${
                    active
                      ? "bg-indigo-600/10 font-medium text-indigo-700 dark:bg-indigo-500/20 dark:text-indigo-300"
                      : "text-slate-700 hover:bg-slate-200/60 dark:text-slate-300 dark:hover:bg-slate-800/70"
                  }`}
                >
                  <span className="flex items-center gap-2.5">
                    <Icon className={`h-4 w-4 ${active ? "text-indigo-600 dark:text-indigo-300" : item.accent}`} />
                    {item.label}
                  </span>
                  {item.count > 0 && (
                    <span className="text-xs tabular-nums text-slate-400">{item.count}</span>
                  )}
                </button>
              </li>
            );
          })}
        </ul>

        <ul className="space-y-0.5 border-t border-slate-200/70 pt-3 dark:border-slate-800/70">
          <li>
            <button
              type="button"
              onClick={() => onSelect({ view: "quadrant" })}
              className={`flex w-full items-center justify-between rounded-lg px-2.5 py-2 text-sm transition ${
                selection.view === "quadrant" && !searchQuery.trim()
                  ? "bg-indigo-600/10 font-medium text-indigo-700 dark:bg-indigo-500/20 dark:text-indigo-300"
                  : "text-slate-700 hover:bg-slate-200/60 dark:text-slate-300 dark:hover:bg-slate-800/70"
              }`}
            >
              <span className="flex items-center gap-2.5">
                <GridIcon className="h-4 w-4 text-rose-500" />
                四象限
              </span>
            </button>
          </li>
          <li>
            <button
              type="button"
              onClick={() => onSelect({ view: "pomodoro" })}
              className={`flex w-full items-center justify-between rounded-lg px-2.5 py-2 text-sm transition ${
                selection.view === "pomodoro" && !searchQuery.trim()
                  ? "bg-indigo-600/10 font-medium text-indigo-700 dark:bg-indigo-500/20 dark:text-indigo-300"
                  : "text-slate-700 hover:bg-slate-200/60 dark:text-slate-300 dark:hover:bg-slate-800/70"
              }`}
            >
              <span className="flex items-center gap-2.5">
                <TimerIcon className="h-4 w-4 text-indigo-500" />
                番茄专注
              </span>
              {pomodoro && pomodoro.state !== "idle" && (
                <span className="rounded bg-indigo-600 px-1.5 py-0.5 font-mono text-[11px] font-medium text-white tabular-nums">
                  {pomodoro.trayText}
                </span>
              )}
            </button>
          </li>
        </ul>

        <div>
          <div className="mb-1 flex items-center justify-between px-2.5">
            <span className="text-xs font-semibold tracking-wider text-slate-400 uppercase">清单</span>
            <button
              type="button"
              onClick={() => setAddingList((v) => !v)}
              title="新建清单"
              className="rounded p-1 text-slate-400 hover:bg-slate-200 hover:text-slate-700 dark:hover:bg-slate-800 dark:hover:text-slate-200"
            >
              <PlusIcon className="h-3.5 w-3.5" />
            </button>
          </div>

          {addingList && (
            <form onSubmit={submitList} className="mb-2 space-y-2 rounded-lg bg-white p-2.5 shadow-xs dark:bg-slate-950">
              <input
                type="text"
                value={listName}
                onChange={(e) => setListName(e.target.value)}
                placeholder="清单名称"
                autoFocus
                className="w-full rounded border border-slate-200 bg-transparent px-2 py-1 text-sm outline-none focus:border-indigo-500 dark:border-slate-700"
              />
              <div className="flex items-center justify-between gap-2">
                <div className="flex gap-1.5">
                  {LIST_COLORS.map((c) => (
                    <button
                      key={c}
                      type="button"
                      onClick={() => setListColor(c)}
                      style={{ backgroundColor: c }}
                      className={`h-4 w-4 rounded-full ${listColor === c ? "ring-2 ring-slate-900 ring-offset-1 dark:ring-white" : ""}`}
                    />
                  ))}
                </div>
                <button type="submit" className="rounded bg-indigo-600 px-2 py-0.5 text-xs font-medium text-white">
                  添加
                </button>
              </div>
            </form>
          )}

          <ul className="space-y-0.5">
            {lists.map((list) => {
              const active = selection.view === "list" && selection.listId === list.id;
              const count = counts?.byList[list.id] ?? 0;
              return (
                <li key={list.id} className="group flex items-center">
                  <button
                    type="button"
                    onClick={() => onSelect({ view: "list", listId: list.id })}
                    className={`flex min-w-0 flex-1 items-center justify-between rounded-lg px-2.5 py-2 text-sm transition ${
                      active
                        ? "bg-indigo-600/10 font-medium text-indigo-700 dark:bg-indigo-500/20 dark:text-indigo-300"
                        : "text-slate-700 hover:bg-slate-200/60 dark:text-slate-300 dark:hover:bg-slate-800/70"
                    }`}
                  >
                    <span className="flex min-w-0 items-center gap-2.5">
                      <span
                        className="h-2.5 w-2.5 shrink-0 rounded-full"
                        style={{ backgroundColor: list.color || "#6366f1" }}
                      />
                      <span className="truncate">{list.name}</span>
                    </span>
                    {count > 0 && <span className="ml-2 text-xs tabular-nums text-slate-400">{count}</span>}
                  </button>
                  <button
                    type="button"
                    onClick={() => void onDeleteList(list.id)}
                    title="删除清单（任务将回到收集箱）"
                    className="mr-1 inline-flex rounded p-1.5 text-slate-400 hover:text-rose-500 md:hidden md:group-hover:inline-flex"
                  >
                    <TrashIcon className="h-3.5 w-3.5" />
                  </button>
                </li>
              );
            })}
          </ul>
        </div>

        <div>
          <div className="mb-1 flex items-center justify-between px-2.5">
            <span className="text-xs font-semibold tracking-wider text-slate-400 uppercase">标签</span>
            <button
              type="button"
              onClick={() => setAddingTag((v) => !v)}
              title="新建标签"
              className="rounded p-1 text-slate-400 hover:bg-slate-200 hover:text-slate-700 dark:hover:bg-slate-800 dark:hover:text-slate-200"
            >
              <PlusIcon className="h-3.5 w-3.5" />
            </button>
          </div>

          {addingTag && (
            <form onSubmit={submitTag} className="mb-2 flex gap-1.5 rounded-lg bg-white p-2 shadow-xs dark:bg-slate-950">
              <input
                type="text"
                value={tagName}
                onChange={(e) => setTagName(e.target.value)}
                placeholder="标签名"
                autoFocus
                className="min-w-0 flex-1 rounded border border-slate-200 bg-transparent px-2 py-1 text-sm outline-none focus:border-indigo-500 dark:border-slate-700"
              />
              <button type="submit" className="rounded bg-indigo-600 px-2 py-1 text-xs font-medium text-white">
                添加
              </button>
            </form>
          )}

          <div className="flex flex-wrap gap-1.5 px-2">
            {tags.map((tag) => {
              const active = selection.view === "tag" && selection.tagId === tag.id;
              const count = counts?.byTag[tag.id] ?? 0;
              return (
                <div
                  key={tag.id}
                  className={`group inline-flex items-center rounded-full border text-xs transition ${
                    active
                      ? "border-indigo-500 bg-indigo-600 text-white"
                      : "border-slate-200 bg-white text-slate-600 hover:border-indigo-300 dark:border-slate-700 dark:bg-slate-950 dark:text-slate-300"
                  }`}
                >
                  <button
                    type="button"
                    onClick={() => onSelect({ view: "tag", tagId: tag.id })}
                    className="px-2.5 py-1"
                  >
                    #{tag.name}
                    {count > 0 ? ` · ${count}` : ""}
                  </button>
                  <button
                    type="button"
                    onClick={() => void onDeleteTag(tag.id)}
                    title="删除标签"
                    className="inline pr-2 text-xs opacity-70 hover:opacity-100 md:hidden md:group-hover:inline"
                  >
                    ×
                  </button>
                </div>
              );
            })}
          </div>
        </div>
      </nav>

      <button
        type="button"
        onClick={onOpenSync}
        className="flex items-center justify-between gap-2 border-t border-slate-200 px-3 py-2.5 text-left text-xs transition hover:bg-slate-200/60 dark:border-slate-800 dark:hover:bg-slate-800/70"
      >
        <span className="flex min-w-0 items-center gap-2 text-slate-600 dark:text-slate-300">
          <CloudIcon
            className={`h-4 w-4 shrink-0 ${
              syncStatus?.state === "auth_expired" || syncStatus?.state === "error"
                ? "text-rose-500"
                : syncStatus?.loggedIn
                  ? "text-emerald-500"
                  : "text-slate-400"
            }`}
          />
          <span className="truncate">
            {syncStatus?.loggedIn
              ? syncStatus.state === "syncing"
                ? "正在同步..."
                : syncStatus.state === "offline"
                  ? "离线排队中"
                  : syncStatus.state === "auth_expired"
                    ? "登录过期"
                    : syncStatus.userEmail
              : "登录云同步"}
          </span>
        </span>
        {pendingOutbox > 0 && (
          <span className="shrink-0 rounded-full bg-indigo-100 px-1.5 py-0.5 text-[10px] font-medium tabular-nums text-indigo-700 dark:bg-indigo-950 dark:text-indigo-300">
            {pendingOutbox}
          </span>
        )}
      </button>
    </div>
  );
}
