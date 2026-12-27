import { afterEach } from "bun:test";
import { Window } from "happy-dom";

const win = new Window({ url: "http://localhost:53065/" });

const globalsToAssign: Array<[string, unknown]> = [
  ["window", win],
  ["document", win.document],
  ["navigator", win.navigator],
  ["HTMLElement", win.HTMLElement],
  ["SVGElement", win.SVGElement],
  ["Element", win.Element],
  ["Node", win.Node],
  ["Event", win.Event],
  ["KeyboardEvent", win.KeyboardEvent],
  ["MouseEvent", win.MouseEvent],
  ["CustomEvent", win.CustomEvent],
  ["FocusEvent", win.FocusEvent],
  ["MutationObserver", win.MutationObserver],
  ["getComputedStyle", win.getComputedStyle.bind(win)],
];

for (const [key, value] of globalsToAssign) {
  Object.defineProperty(globalThis, key, {
    value,
    configurable: true,
    writable: true,
  });
}

// Import after DOM globals are registered so Testing Library binds to happy-dom's document.
const { cleanup } = await import("@testing-library/react");

afterEach(() => {
  cleanup();
  document.body.innerHTML = "";
});
