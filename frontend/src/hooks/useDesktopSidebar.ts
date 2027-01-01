import { useCallback, useEffect, useState } from "react";
import { isIMEComposing } from "../lib/keyboard";

function isEditableElement(target: EventTarget | null): boolean {
  if (typeof HTMLElement === "undefined" || !(target instanceof HTMLElement)) return false;
  if (target.isContentEditable) return true;
  const tag = target.tagName;
  return tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT";
}

export function shouldHandleSidebarShortcut(
  e: Pick<KeyboardEvent, "metaKey" | "ctrlKey" | "shiftKey" | "altKey" | "key" | "isComposing" | "keyCode" | "target">,
  blocked: boolean
): boolean {
  if (blocked || isIMEComposing(e) || isEditableElement(e.target)) return false;
  if (!(e.metaKey || e.ctrlKey) || e.shiftKey || e.altKey) return false;
  return e.key === "\\";
}

export function useDesktopSidebar(isDesktop: boolean, blocked: boolean) {
  const [collapsed, setCollapsed] = useState(false);

  const toggle = useCallback(() => setCollapsed((v) => !v), []);
  const expand = useCallback(() => setCollapsed(false), []);
  const collapse = useCallback(() => setCollapsed(true), []);

  useEffect(() => {
    if (!isDesktop) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (!shouldHandleSidebarShortcut(e, blocked)) return;
      e.preventDefault();
      setCollapsed((v) => !v);
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [isDesktop, blocked]);

  return { collapsed: isDesktop && collapsed, toggle, expand, collapse };
}
