import type { Status as SyncStatus } from "../generated/mygo";
import { CloudIcon } from "./Icons";

export function syncIconColorClass(syncStatus: SyncStatus | null): string {
  if (syncStatus?.state === "error" || syncStatus?.state === "auth_expired") {
    return "text-[var(--status-danger)]";
  }
  if (syncStatus?.loggedIn) {
    return "text-[var(--status-success)]";
  }
  return "text-[var(--text-tertiary)]";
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
      className="tg-btn-ghost relative flex h-10 w-10 shrink-0 items-center justify-center rounded-lg md:hidden"
    >
      <CloudIcon className={`h-5 w-5 ${syncIconColorClass(syncStatus)}`} />
      {showDot && (
        <span
          aria-hidden="true"
          className="absolute top-2 right-2 h-2 w-2 rounded-full bg-[var(--accent)]"
        />
      )}
    </button>
  );
}
