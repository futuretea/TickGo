import type { Status as SyncStatus } from "../generated/mygo";
import { syncIconColorClass, syncStatusAccessibleSuffix } from "../lib/syncDisplay";
import { CloudIcon } from "./Icons";

interface MobileSyncButtonProps {
  syncStatus: SyncStatus | null;
  onClick: () => void;
}

function resolveDotColor(syncStatus: SyncStatus | null): string | null {
  if (!syncStatus?.loggedIn) return null;
  if (syncStatus.state === "error" || syncStatus.state === "auth_expired") {
    return "bg-[var(--status-danger)]";
  }
  if (syncStatus.state === "offline") {
    return "bg-[var(--status-warning)]";
  }
  if (syncStatus.pendingCount > 0) {
    return "bg-[var(--accent)]";
  }
  return null;
}

export function MobileSyncButton({ syncStatus, onClick }: MobileSyncButtonProps) {
  const dotColor = resolveDotColor(syncStatus);
  const syncing = syncStatus?.state === "syncing";
  const label = `打开同步设置${syncStatusAccessibleSuffix(syncStatus)}`;
  return (
    <button
      type="button"
      onClick={onClick}
      aria-label={label}
      className="tg-btn-ghost relative flex h-10 w-10 shrink-0 items-center justify-center rounded-lg md:hidden"
    >
      <CloudIcon className={`h-5 w-5 ${syncIconColorClass(syncStatus)} ${syncing ? "tg-sync-breathe" : ""}`} />
      {dotColor && (
        <span
          aria-hidden="true"
          className={`absolute top-2 right-2 h-2 w-2 rounded-full ${dotColor}`}
        />
      )}
    </button>
  );
}
