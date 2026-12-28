import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { describe, expect, mock, test } from "bun:test";
import { act, fireEvent, render, waitFor } from "@testing-library/react";
import { SlidingPill } from "../components/SlidingIndicator";
import { TaskCheckButton } from "../components/TaskCheckButton";
import { ToastBanner } from "../components/ToastBanner";
import { AICopilotModal } from "../features/ai/AICopilotModal";
import type { AIClient } from "../features/ai/useAICopilotController";
import { TimerRing } from "../features/pomodoro/TimerRing";
import { SubtaskSection } from "../features/tasks/SubtaskSection";
import { useAnimateOnKeyChange, useSlidingIndicator } from "../hooks/useSlidingIndicator";

function SegmentedHarness({
  active,
  scopeKey,
  mockBox,
}: {
  active: string | null;
  scopeKey?: string;
  mockBox?: Record<string, { left: number; width: number }>;
}) {
  const slider = useSlidingIndicator(active, scopeKey);
  const attach = (key: string) => (el: HTMLButtonElement | null) => {
    if (!el || !mockBox?.[key]) return;
    Object.defineProperty(el, "offsetLeft", { configurable: true, get: () => mockBox[key].left });
    Object.defineProperty(el, "offsetTop", { configurable: true, value: 4 });
    Object.defineProperty(el, "offsetWidth", { configurable: true, get: () => mockBox[key].width });
    Object.defineProperty(el, "offsetHeight", { configurable: true, value: 36 });
  };
  return (
    <div ref={slider.containerRef} className="relative flex">
      <SlidingPill ready={slider.ready} style={slider.style} />
      <button ref={attach("a")} type="button" data-segment-key="a">A</button>
      <button ref={attach("b")} type="button" data-segment-key="b">B</button>
    </div>
  );
}

function KeyChangeProbe({ value }: { value: string }) {
  const animated = useAnimateOnKeyChange(value);
  return <output data-testid="animated">{animated ? "yes" : "no"}</output>;
}

describe("Micro-interaction primitives & invariants", () => {
  test("TaskCheckButton suppresses completion animation on initial done mount and triggers synchronously only on same-item false->true", () => {
    const onToggle = mock(() => {});

    // 1) Initial render already done -> must NOT replay pop/burst/draw animation
    const alreadyDone = render(
      <TaskCheckButton itemId="task-done" done={true} ariaLabel="标记未完成" onToggle={onToggle} />
    );
    expect(alreadyDone.container.querySelector(".tg-check-pop")).toBeNull();
    expect(alreadyDone.container.querySelector(".tg-check-burst")).toBeNull();
    expect(alreadyDone.container.querySelector(".tg-check-draw")).toBeNull();
    expect(alreadyDone.getByRole("button", { name: "标记未完成" }).getAttribute("aria-pressed")).toBe("true");
    alreadyDone.unmount();

    // 2) Same item transitions false -> true -> plays pop, burst, and checkmark stroke draw on first painted frame
    const live = render(
      <TaskCheckButton itemId="task-1" done={false} ariaLabel="完成任务" onToggle={onToggle} />
    );
    fireEvent.click(live.getByRole("button", { name: "完成任务" }));
    expect(onToggle).toHaveBeenCalledTimes(1);

    live.rerender(
      <TaskCheckButton itemId="task-1" done={true} ariaLabel="标记未完成" onToggle={onToggle} />
    );
    expect(live.container.querySelector(".tg-check-pop")).not.toBeNull();
    expect(live.container.querySelector(".tg-check-burst")).not.toBeNull();
    expect(live.container.querySelector(".tg-check-draw")).not.toBeNull();

    // 3) Switching to a DIFFERENT already-done item does NOT falsely trigger burst
    live.rerender(
      <TaskCheckButton itemId="task-2" done={false} ariaLabel="完成任务 2" onToggle={onToggle} />
    );
    live.rerender(
      <TaskCheckButton itemId="task-3" done={true} ariaLabel="标记未完成 3" onToggle={onToggle} />
    );
    expect(live.container.querySelector(".tg-check-burst")).toBeNull();
    expect(live.container.querySelector(".tg-check-pop")).toBeNull();
    live.unmount();

    // 4) Square subtask variant preserves role="checkbox" + aria-checked semantics
    const sub = render(
      <TaskCheckButton
        itemId="sub-1"
        done={true}
        variant="square"
        roleCheckbox={true}
        ariaLabel="取消完成子任务"
        onToggle={() => {}}
      />
    );
    const cb = sub.getByRole("checkbox", { name: "取消完成子任务" });
    expect(cb.getAttribute("aria-checked")).toBe("true");
    sub.unmount();
  });

  test("useSlidingIndicator snaps on mount, resize, and scopeKey switch; animates only on same-scope key switch", async () => {
    // Unmeasured environment (happy-dom default 0px boxes) -> SlidingPill stays unmounted
    const unmeasured = render(<SegmentedHarness active="a" />);
    expect(unmeasured.container.querySelector("span[aria-hidden='true']")).toBeNull();
    unmeasured.unmount();

    // Capture ResizeObserver callback to verify resize snapping
    let observerCb: (() => void) | null = null;
    const origRO = globalThis.ResizeObserver;
    let observeCalls = 0;
    globalThis.ResizeObserver = class {
      constructor(cb: ResizeObserverCallback) {
        observerCb = () => cb([], this as unknown as ResizeObserver);
      }
      observe() {
        observeCalls += 1;
        observerCb?.(); // initial attach notification (should be skipped)
      }
      disconnect() {}
      unobserve() {}
    } as unknown as typeof ResizeObserver;

    try {
      const boxes = { a: { left: 4, width: 80 }, b: { left: 88, width: 100 } };
      const measured = render(<SegmentedHarness active="a" scopeKey="task-1" mockBox={boxes} />);
      await waitFor(() => {
        const pill = measured.container.querySelector("span[aria-hidden='true']") as HTMLElement | null;
        expect(pill).not.toBeNull();
        expect(pill!.style.transform).toBe("translate3d(4px, 4px, 0)");
        expect(pill!.style.transition).toBe("none");
      });

      // Same scope switch -> animates transform + width (widths differ 80 -> 100), without recreating ResizeObserver
      measured.rerender(<SegmentedHarness active="b" scopeKey="task-1" mockBox={boxes} />);
      await waitFor(() => {
        const pill = measured.container.querySelector("span[aria-hidden='true']") as HTMLElement | null;
        expect(pill!.style.transform).toBe("translate3d(88px, 4px, 0)");
        expect(pill!.style.width).toBe("100px");
        expect(pill!.style.transition).toContain("transform");
        expect(pill!.style.transition).toContain("width");
      });
      expect(observeCalls).toBe(1);

      // Resize callback -> snaps immediately with transition: none
      boxes.b = { left: 104, width: 120 };
      act(() => {
        observerCb?.();
      });
      await waitFor(() => {
        const pill = measured.container.querySelector("span[aria-hidden='true']") as HTMLElement | null;
        expect(pill!.style.transform).toBe("translate3d(104px, 4px, 0)");
        expect(pill!.style.transition).toBe("none");
      });

      // Different scopeKey (e.g. switching Task 1 -> Task 2 in TaskDetailPane) -> snaps without sliding
      measured.rerender(<SegmentedHarness active="a" scopeKey="task-2" mockBox={boxes} />);
      await waitFor(() => {
        const pill = measured.container.querySelector("span[aria-hidden='true']") as HTMLElement | null;
        expect(pill!.style.transform).toBe("translate3d(4px, 4px, 0)");
        expect(pill!.style.transition).toBe("none");
      });
      measured.unmount();
    } finally {
      globalThis.ResizeObserver = origRO;
    }
  });

  test("useAnimateOnKeyChange returns false on mount and flips true synchronously on first changed render", () => {
    const seen: string[] = [];
    function Recorder({ value }: { value: string }) {
      const animated = useAnimateOnKeyChange(value);
      seen.push(`${value}:${animated}`);
      return <KeyChangeProbe value={value} />;
    }
    const view = render(<Recorder value="tasks" />);
    expect(view.getByTestId("animated").textContent).toBe("no");
    view.rerender(<Recorder value="calendar" />);
    expect(view.getByTestId("animated").textContent).toBe("yes");
    // Must NEVER render calendar:false before flipping to calendar:true
    expect(seen).not.toContain("calendar:false");
    expect(seen).toContain("calendar:true");
    view.unmount();
  });

  test("AICopilotModal opens directly on initialBreakdownTask without double-animating the tabpanel", () => {
    const stubClient = {
      listRecentBatches: async () => [],
    } as unknown as AIClient;

    const view = render(
      <AICopilotModal
        open={false}
        config={{ enabled: true, preset: "ollama", baseUrl: "http://127.0.0.1:11434/v1", model: "qwen3:8b", hasApiKey: false }}
        lists={[]}
        tasks={[]}
        onClose={() => {}}
        onConfigChange={() => {}}
        client={stubClient}
      />
    );

    // Reopen directly into breakdown mode (e.g. clicking "AI 拆解" in TaskDetailPane)
    view.rerender(
      <AICopilotModal
        open={true}
        config={{ enabled: true, preset: "ollama", baseUrl: "http://127.0.0.1:11434/v1", model: "qwen3:8b", hasApiKey: false }}
        lists={[]}
        tasks={[]}
        initialTab="breakdown"
        initialBreakdownTask={{ id: "t-1", title: "拆解示例" }}
        onClose={() => {}}
        onConfigChange={() => {}}
        client={stubClient}
      />
    );

    const breakdownTab = view.getByRole("tab", { name: "拆解任务" });
    expect(breakdownTab.getAttribute("aria-selected")).toBe("true");
    const panel = view.getByRole("tabpanel");
    expect(panel.className).not.toContain("tg-view-enter");
    view.unmount();
  });

  test("SubtaskSection renders GPU-composited scaleX progress bar instead of animating width", () => {
    const view = render(
      <SubtaskSection
        taskId="t-1"
        subtasks={[
          { id: "s-1", taskId: "t-1", title: "步骤一", done: true, sortOrder: 1, updatedAtMs: 1, updatedByDevice: "d", serverSeq: 0 },
          { id: "s-2", taskId: "t-1", title: "步骤二", done: false, sortOrder: 2, updatedAtMs: 1, updatedByDevice: "d", serverSeq: 0 },
        ]}
        doneCount={1}
        onCreateSubtask={async () => true}
        onToggleSubtask={async () => {}}
        onUpdateSubtaskTitle={async () => true}
        onRequestDeleteSubtask={() => {}}
      />
    );
    const bar = view.container.querySelector(".origin-left") as HTMLElement | null;
    expect(bar).not.toBeNull();
    expect(bar!.style.transform).toBe("scaleX(0.5)");
    expect(bar!.style.width).toBe("");
    view.unmount();
  });

  test("ToastBanner applies directional entrances, TimerRing toggles live rhythm, and index.css obeys reduced-motion & cascade rules", () => {
    const toasts = render(
      <ToastBanner error="网络错误" toast="已保存变更" onDismissError={() => {}} onDismissToast={() => {}} />
    );
    expect(toasts.getByRole("alert").className).toContain("tg-toast-top-enter");
    expect(toasts.getByRole("status").querySelector(".tg-toast-bottom-enter")).not.toBeNull();
    toasts.unmount();

    const idle = render(<TimerRing phase="focus" state="idle" remainingSec={1500} progress={0} />);
    expect(idle.container.querySelector(".tg-timer-breathe")).toBeNull();
    expect(idle.container.querySelector(".tg-paused-pulse")).toBeNull();

    idle.rerender(<TimerRing phase="focus" state="running" remainingSec={1200} progress={0.2} />);
    expect(idle.container.querySelector(".tg-timer-breathe")).not.toBeNull();
    expect(idle.container.querySelector(".tg-paused-pulse")).toBeNull();

    idle.rerender(<TimerRing phase="focus" state="paused" remainingSec={1200} progress={0.2} />);
    expect(idle.container.querySelector(".tg-timer-breathe")).toBeNull();
    expect(idle.container.querySelector(".tg-paused-pulse")).not.toBeNull();
    idle.unmount();

    const css = readFileSync(fileURLToPath(new URL("../index.css", import.meta.url)), "utf8");
    expect(/transition:\s*all/.test(css)).toBe(false);
    expect(/animation:[^;]*\bboth\b/.test(css)).toBe(false);
    expect(css).toContain("animation-delay: 0ms !important;");
    expect(css).toContain("transition-delay: 0ms !important;");
  });
});
