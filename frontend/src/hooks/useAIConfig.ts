import { useCallback, useEffect, useRef, useState } from "react";
import { AIService, type ConfigView } from "../generated/mygo";
import { isIMEComposing } from "../lib/keyboard";
import type { AITab } from "../lib/types";

export const DEFAULT_AI_CONFIG: ConfigView = {
  enabled: false,
  preset: "ollama",
  baseUrl: "http://127.0.0.1:11434/v1",
  model: "qwen3:8b",
  hasApiKey: false,
};

export function shouldHandleAIShortcut(
  e: Pick<KeyboardEvent, "metaKey" | "ctrlKey" | "shiftKey" | "altKey" | "key" | "isComposing" | "keyCode">,
  blocked: boolean
): boolean {
  if (blocked || isIMEComposing(e)) return false;
  if (!(e.metaKey || e.ctrlKey) || e.shiftKey || e.altKey) return false;
  return e.key.toLowerCase() === "j";
}

const defaultLoadAIConfig = () => AIService.getConfig();

export function useAIConfig(loader: () => Promise<ConfigView> = defaultLoadAIConfig) {
  const [config, setConfig] = useState<ConfigView>(DEFAULT_AI_CONFIG);
  const loaderRef = useRef(loader);
  loaderRef.current = loader;
  useEffect(() => {
    let alive = true;
    void loaderRef
      .current()
      .then((cfg) => {
        if (alive && cfg) setConfig(cfg);
      })
      .catch((err) => {
        console.debug("AI config unavailable, keeping default-off state:", err);
      });
    return () => {
      alive = false;
    };
  }, []);
  return { config, setConfig };
}

export function useAIModalState(blocked: boolean, onCloseDrawer: () => void) {
  const { config, setConfig } = useAIConfig();
  const [open, setOpen] = useState(false);
  const [busy, setBusy] = useState(false);
  const [hasPending, setHasPending] = useState(false);
  const [initialTab, setInitialTab] = useState<AITab | undefined>(undefined);
  const [scheduleListId, setScheduleListId] = useState<string | undefined>(undefined);
  const [breakdownTask, setBreakdownTask] = useState<{ id: string; title: string } | null>(null);
  const [activationKey, setActivationKey] = useState(0);

  const openDefault = useCallback(() => {
    if (busy) return;
    setBreakdownTask(null);
    setScheduleListId(undefined);
    setInitialTab(undefined);
    setOpen(true);
  }, [busy]);

  const toggle = useCallback(() => {
    if (busy) return;
    if (open) setOpen(false);
    else openDefault();
  }, [busy, open, openDefault]);

  const openSchedule = useCallback((listId?: string) => {
    if (busy) return;
    setBreakdownTask(null);
    setScheduleListId(listId ?? "");
    setInitialTab("schedule");
    setActivationKey((k) => k + 1);
    setOpen(true);
  }, [busy]);

  const openBreakdown = useCallback((id: string, title: string) => {
    if (busy) return;
    setScheduleListId(undefined);
    setBreakdownTask({ id, title });
    setInitialTab("breakdown");
    setActivationKey((k) => k + 1);
    setOpen(true);
  }, [busy]);

  const openReview = useCallback(() => {
    if (busy) return;
    setBreakdownTask(null);
    setScheduleListId(undefined);
    setInitialTab("review");
    setActivationKey((k) => k + 1);
    setOpen(true);
  }, [busy]);

  const close = useCallback(() => setOpen(false), []);

  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (!shouldHandleAIShortcut(e, blocked || busy)) return;
      e.preventDefault();
      if (open) setOpen(false);
      else {
        onCloseDrawer();
        openDefault();
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [blocked, busy, open, onCloseDrawer, openDefault]);

  return {
    config, setConfig, open, busy, hasPending, setHasPending, initialTab, scheduleListId, breakdownTask, activationKey,
    setBusy, openDefault, toggle, openSchedule, openBreakdown, openReview, close,
  };
}
