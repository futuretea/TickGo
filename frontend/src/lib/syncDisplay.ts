import type { Status as SyncStatus } from "../generated/mygo";

export function syncIconColorClass(syncStatus: SyncStatus | null): string {
  if (syncStatus?.state === "error" || syncStatus?.state === "auth_expired") {
    return "text-[var(--status-danger)]";
  }
  if (syncStatus?.state === "offline") {
    return "text-[var(--status-warning)]";
  }
  if (syncStatus?.state === "syncing") {
    return "text-[var(--accent)]";
  }
  if (syncStatus?.loggedIn) {
    return "text-[var(--status-success)]";
  }
  return "text-[var(--text-tertiary)]";
}

export function syncStatusAccessibleSuffix(syncStatus: SyncStatus | null): string {
  if (!syncStatus?.loggedIn) return "";
  if (syncStatus.state === "offline") return "（离线）";
  if (syncStatus.state === "syncing") return "（同步中）";
  if (syncStatus.state === "auth_expired") return "（需重登）";
  if (syncStatus.state === "error") return "（同步异常）";
  return "";
}
