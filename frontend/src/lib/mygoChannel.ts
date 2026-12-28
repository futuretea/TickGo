import { Channel } from "mygo-runtime";

/** Runs a MyGo streaming IPC call with a managed Channel closed once on completion, failure, or abort. */
export async function runWithMyGoChannel<TEvent, TResult>(
  invoke: (ch: Channel<TEvent>) => Promise<TResult>,
  signal?: AbortSignal,
  onEvent?: (ev: TEvent) => void
): Promise<TResult> {
  const ch = new Channel<TEvent>((ev) => onEvent?.(ev));
  let closed = false;
  const closeOnce = () => {
    if (closed) return;
    closed = true;
    ch.close();
  };
  if (signal?.aborted) {
    closeOnce();
  } else {
    signal?.addEventListener("abort", closeOnce, { once: true });
  }
  try {
    return await invoke(ch);
  } finally {
    signal?.removeEventListener("abort", closeOnce);
    closeOnce();
  }
}
