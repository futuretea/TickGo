import { describe, expect, mock, test } from "bun:test";
import { fireEvent, render } from "@testing-library/react";
import { useState } from "react";
import { ErrorBoundary } from "../components/ErrorBoundary";

function withSilencedConsoleError<T>(fn: () => T): T {
  const original = console.error;
  console.error = () => {};
  try {
    return fn();
  } finally {
    console.error = original;
  }
}

describe("ErrorBoundary", () => {
  test("renders children transparently when no render error occurs", () => {
    const view = render(
      <ErrorBoundary>
        <div>正常工作区</div>
      </ErrorBoundary>,
    );
    expect(view.getByText("正常工作区")).toBeTruthy();
    expect(view.queryByRole("alert")).toBeNull();
  });

  test("catches synchronous render crash, shows accessible fallback, and recovers on retry", () => {
    let shouldCrash = true;
    let mounts = 0;

    function FlakyView() {
      const [mountedOnce] = useState(() => {
        mounts += 1;
        return mounts;
      });
      if (shouldCrash) {
        throw new Error("corrupted schedule state");
      }
      return <div>恢复成功 #{mountedOnce}</div>;
    }

    const onReload = mock(() => {});

    const view = withSilencedConsoleError(() =>
      render(
        <ErrorBoundary onReload={onReload}>
          <FlakyView />
        </ErrorBoundary>,
      ),
    );

    const alert = view.getByRole("alert");
    expect(alert.textContent).toContain("界面渲染遇到异常");
    expect(alert.textContent).toContain("corrupted schedule state");
    // Compact window overflow safety: avoid flex items-center top clipping and safe-top/bottom padding collapse.
    const wrapperClass = alert.parentElement?.className ?? "";
    expect(wrapperClass).toContain("safe-p-modal");
    expect(wrapperClass).not.toContain("items-center");
    expect(wrapperClass).not.toContain("safe-top");
    expect(alert.className).toContain("my-auto");

    const retryBtn = view.getByRole("button", { name: "重试渲染" });
    const reloadBtn = view.getByRole("button", { name: "重载界面" });
    expect(retryBtn.className).toContain("min-h-10");
    expect(reloadBtn.className).toContain("min-h-10");
    expect(retryBtn.className).not.toContain("outline-none");
    expect(reloadBtn.className).not.toContain("outline-none");

    fireEvent.click(reloadBtn);
    expect(onReload).toHaveBeenCalledTimes(1);

    shouldCrash = false;
    const mountsBeforeRetry = mounts;
    fireEvent.click(retryBtn);

    expect(view.queryByRole("alert")).toBeNull();
    expect(mounts > mountsBeforeRetry).toBe(true);
    expect(view.getByText(`恢复成功 #${mounts}`)).toBeTruthy();
  });
});
