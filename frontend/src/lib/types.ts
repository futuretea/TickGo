import type { Priority, SmartView } from "../generated/mygo";

export type AITab = "capture" | "schedule" | "breakdown" | "review";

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
  defaultStartAtMs?: number;
  defaultDurationMin?: number;
  defaultTagIds?: string[];
}

export interface ConfirmRequest {
  title: string;
  description: string;
  confirmLabel: string;
  tone?: "danger" | "primary";
  onConfirm: () => Promise<void> | void;
}

export interface ToastMessage {
  message: string;
  actionLabel?: string;
  onAction?: () => void;
}
