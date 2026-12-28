import { useEffect, useRef, type RefObject } from "react";
import { isIMEComposing } from "../lib/keyboard";

interface DialogEntry {
  token: symbol;
  containerRef: RefObject<HTMLDivElement | null>;
}

const dialogStack: DialogEntry[] = [];

function isTopmostDialog(token: symbol): boolean {
  const leaves = dialogStack.filter((entry) => {
    const el = entry.containerRef.current;
    if (!el) return true;
    return !dialogStack.some(
      (other) => other !== entry && other.containerRef.current && el.contains(other.containerRef.current)
    );
  });
  return leaves[leaves.length - 1]?.token === token;
}

const FOCUSABLE_SELECTOR = [
  "a[href]",
  "button:not([disabled])",
  "summary",
  'input:not([disabled]):not([type="hidden"])',
  "select:not([disabled])",
  "textarea:not([disabled])",
  '[tabindex]:not([tabindex="-1"])',
].join(", ");

function isHiddenOrCollapsed(el: HTMLElement, container: HTMLElement): boolean {
  let cur: HTMLElement | null = el;
  while (cur && cur !== container) {
    if (cur.hasAttribute("hidden") || cur.hasAttribute("inert") || cur.getAttribute("aria-hidden") === "true") {
      return true;
    }
    const parent: HTMLElement | null = cur.parentElement;
    if (parent && parent.tagName === "DETAILS" && !(parent as HTMLDetailsElement).open) {
      const firstSummary = Array.from(parent.children).find((child) => child.tagName === "SUMMARY");
      if (cur !== firstSummary) return true;
    }
    cur = parent;
  }
  return false;
}

function getFocusableElements(container: HTMLElement): HTMLElement[] {
  return Array.from(container.querySelectorAll<HTMLElement>(FOCUSABLE_SELECTOR)).filter(
    (el) => el.getAttribute("tabindex") !== "-1" && !isHiddenOrCollapsed(el, container)
  );
}

function handleTabWrap(e: KeyboardEvent, container: HTMLElement | null) {
  if (!container) return;
  const focusables = getFocusableElements(container);
  if (focusables.length === 0) {
    e.preventDefault();
    container.focus();
    return;
  }
  const first = focusables[0];
  const last = focusables[focusables.length - 1];
  const active = document.activeElement instanceof HTMLElement ? document.activeElement : null;
  if (e.shiftKey) {
    if (!active || active === first || !container.contains(active)) {
      e.preventDefault();
      last.focus();
    }
    return;
  }
  if (!active || active === last || !container.contains(active)) {
    e.preventDefault();
    first.focus();
  }
}

/**
 * Provides topmost-stack Escape dismissal (respecting busy locks), Tab focus containment,
 * initial focus, and focus restoration for accessible modal/drawer dialogs.
 */
export function useDialogA11y(
  open: boolean,
  onClose: () => void,
  initialFocusRef?: RefObject<HTMLElement | null>,
  dismissDisabled = false
) {
  const containerRef = useRef<HTMLDivElement>(null);
  const onCloseRef = useRef(onClose);
  onCloseRef.current = onClose;
  const dismissDisabledRef = useRef(dismissDisabled);
  dismissDisabledRef.current = dismissDisabled;

  useEffect(() => {
    if (!open) return;

    const token = Symbol("dialog");
    dialogStack.push({ token, containerRef });
    const previous = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    const focusTimer = window.setTimeout(() => {
      if (!isTopmostDialog(token)) return;
      const target = initialFocusRef?.current ?? containerRef.current;
      target?.focus();
    }, 0);

    const handleKeyDown = (e: KeyboardEvent) => {
      if (!isTopmostDialog(token)) return;
      if (e.key === "Escape" && !isIMEComposing(e)) {
        e.preventDefault();
        if (!dismissDisabledRef.current) onCloseRef.current();
        return;
      }
      if (e.key === "Tab") {
        handleTabWrap(e, containerRef.current);
      }
    };

    window.addEventListener("keydown", handleKeyDown);
    return () => {
      window.clearTimeout(focusTimer);
      window.removeEventListener("keydown", handleKeyDown);
      const idx = dialogStack.findIndex((entry) => entry.token === token);
      if (idx >= 0) dialogStack.splice(idx, 1);
      if (previous && document.contains(previous)) {
        previous.focus();
      }
    };
  }, [open, initialFocusRef]);

  return containerRef;
}
