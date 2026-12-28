import type { Status as SyncStatus } from "../generated/mygo";

export function syncIconColorClass(syncStatus: SyncStatus | null): string {
  if (syncStatus?.state === "error" || syncStatus?.state === "auth_expired") {
    return "text-[var(--status-danger)]";
  }
  if (syncStatus?.loggedIn) {
    return "text-[var(--status-success)]";
  }
  return "text-[var(--text-tertiary)]";
}
