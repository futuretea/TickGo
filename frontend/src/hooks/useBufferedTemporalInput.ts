import { useEffect, useRef, useState, type ChangeEvent, type FocusEvent, type MutableRefObject } from "react";

export type TemporalChangeAction =
  | "draft_empty"
  | "draft_invalid"
  | "noop_reset"
  | "commit_clear"
  | "commit_valid";

export interface UseBufferedTemporalInputOptions {
  committedValue: string;
  syncKey: string;
  isValid: (raw: string) => boolean;
  onCommit: (nextValue: string) => Promise<boolean> | boolean | void;
}

export interface BufferedTemporalInputHandlers {
  value: string;
  onChange: (e: ChangeEvent<HTMLInputElement>) => void;
  onBlur: (e: FocusEvent<HTMLInputElement>) => void;
  reset: () => void;
}

interface TemporalControlRefs {
  seq: number;
  inFlight: boolean;
  blurredWhileInFlight: boolean;
}

/** Classifies a native temporal input change without losing partial drafts or mistaking badInput for explicit clear. */
export function classifyTemporalChange(
  raw: string,
  badInput: boolean,
  committedValue: string,
  inFlight: boolean,
  isValid: (raw: string) => boolean
): TemporalChangeAction {
  if (badInput) return "draft_empty";
  if (raw === "") {
    return committedValue === "" && !inFlight ? "noop_reset" : "commit_clear";
  }
  if (!isValid(raw)) return "draft_invalid";
  return raw === committedValue && !inFlight ? "noop_reset" : "commit_valid";
}

function invalidatePending(ctrl: TemporalControlRefs): void {
  ctrl.seq += 1;
  ctrl.inFlight = false;
  ctrl.blurredWhileInFlight = false;
}

function runTemporalCommit(
  ctrlRef: MutableRefObject<TemporalControlRefs>,
  syncKey: string,
  nextValue: string,
  onCommit: UseBufferedTemporalInputOptions["onCommit"],
  setDraft: (next: { syncKey: string; value: string | null }) => void
): void {
  const ctrl = ctrlRef.current;
  const seq = ++ctrl.seq;
  ctrl.inFlight = true;
  ctrl.blurredWhileInFlight = false;
  setDraft({ syncKey, value: nextValue });

  const finalize = (clearOnSuccess: boolean) => {
    if (ctrl.seq !== seq) return;
    ctrl.inFlight = false;
    const shouldClear = clearOnSuccess || ctrl.blurredWhileInFlight;
    ctrl.blurredWhileInFlight = false;
    if (shouldClear) setDraft({ syncKey, value: null });
  };

  void Promise.resolve(onCommit(nextValue)).then(
    (ok) => finalize(ok !== false),
    () => finalize(false)
  );
}

/**
 * Buffers native date/datetime-local/time keyboard drafts so intermediate segments (e.g. "0002-12-28" or
 * single-segment Backspace badInput) never trigger destructive writes or snap-back mid-typing, while still
 * committing complete valid changes immediately without requiring blur and reverting abandoned drafts on blur.
 */
export function useBufferedTemporalInput({
  committedValue,
  syncKey,
  isValid,
  onCommit,
}: UseBufferedTemporalInputOptions): BufferedTemporalInputHandlers {
  const [draft, setDraft] = useState<{ syncKey: string; value: string | null }>({
    syncKey,
    value: null,
  });
  const ctrlRef = useRef<TemporalControlRefs>({ seq: 0, inFlight: false, blurredWhileInFlight: false });

  useEffect(() => {
    const ctrl = ctrlRef.current;
    invalidatePending(ctrl);
    setDraft((prev) => (prev.syncKey === syncKey && prev.value === null ? prev : { syncKey, value: null }));
    return () => invalidatePending(ctrl);
  }, [syncKey]);

  const activeDraft = draft.syncKey === syncKey ? draft.value : null;
  const value = activeDraft ?? committedValue;

  const reset = () => {
    invalidatePending(ctrlRef.current);
    setDraft({ syncKey, value: null });
  };

  const onChange = (e: ChangeEvent<HTMLInputElement>) => {
    const raw = e.target.value;
    const badInput = Boolean(e.currentTarget.validity?.badInput);
    const action = classifyTemporalChange(raw, badInput, committedValue, ctrlRef.current.inFlight, isValid);
    if (action === "draft_empty" || action === "draft_invalid") {
      invalidatePending(ctrlRef.current);
      setDraft({ syncKey, value: action === "draft_empty" ? "" : raw });
      return;
    }
    if (action === "noop_reset") {
      reset();
      return;
    }
    runTemporalCommit(ctrlRef, syncKey, action === "commit_clear" ? "" : raw, onCommit, setDraft);
  };

  const onBlur = (e: FocusEvent<HTMLInputElement>) => {
    if (ctrlRef.current.inFlight) {
      ctrlRef.current.blurredWhileInFlight = true;
      return;
    }
    if (e.currentTarget.validity?.badInput || e.currentTarget.value !== committedValue) {
      e.currentTarget.value = committedValue;
    }
    if (activeDraft !== null) reset();
  };

  return { value, onChange, onBlur, reset };
}
