import type { Priority, SmartView } from "../generated/mygo";

export type NavMode =
  | { kind: "tasks"; view: SmartView; listId?: string; tagId?: string }
  | { kind: "calendar" }
  | { kind: "quadrant" }
  | { kind: "pomodoro" };

export interface QuickAddContextDefaults {
  defaultListId?: string;
  defaultPriority?: Priority;
  defaultDueAtMs?: number;
  defaultDueAllDay?: boolean;
  defaultTagIds?: string[];
}

export interface ConfirmRequest {
  title: string;
  description: string;
  confirmLabel: string;
  tone?: "danger" | "primary";
  onConfirm: () => Promise<void> | void;
}
