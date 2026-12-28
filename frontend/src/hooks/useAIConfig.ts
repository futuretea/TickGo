import { useEffect, useRef, useState } from "react";
import { AIService, type ConfigView } from "../generated/mygo";
import { isIMEComposing } from "../lib/keyboard";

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
