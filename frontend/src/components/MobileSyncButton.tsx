import type { Status as SyncStatus } from "../generated/mygo";
import { CloudIcon } from "./Icons";

export function syncIconColorClass(syncStatus: SyncStatus | null): string {
  if (syncStatus?.state === "error" || syncStatus?.state === "auth_expired") {
    return "text-rose-600 dark:text-rose-400";
  }
  if (syncStatus?.loggedIn) {
    return "text-emerald-600 dark:text-emerald-400";
  }
  return "text-slate-600 dark:text-slate-400";
}

interface MobileSyncButtonProps {
  syncStatus: SyncStatus | null;
  onClick: () => void;
}

export function MobileSyncButton({ syncStatus, onClick }: MobileSyncButtonProps) {
  const showDot = Boolean(syncStatus?.loggedIn && syncStatus.pendingCount > 0);
  return (
    <button
      type="button"
      onClick={onClick}
      aria-label="打开同步设置"
      className="relative flex h-10 w-10 shrink-0 items-center justify-center rounded-lg text-slate-700 transition-colors hover:bg-slate-100 active:bg-slate-200 md:hidden dark:text-slate-200 dark:hover:bg-slate-800"
    >
      <CloudIcon className={`h-5 w-5 ${syncIconColorClass(syncStatus)}`} />
      {showDot && (
        <span
          aria-hidden="true"
          className="absolute top-2 right-2 h-2 w-2 rounded-full bg-indigo-600 dark:bg-indigo-400"
        />
      )}
    </button>
  );
}
