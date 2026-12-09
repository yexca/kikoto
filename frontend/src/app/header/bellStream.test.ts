import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

vi.hoisted(() => {
  (globalThis as typeof globalThis & { __APP_VERSION__: string }).__APP_VERSION__ = "test";
});

import { FIRST_EVENT_TIMEOUT_MS, followBellStream, type OpenBellStream } from "@/app/header/bellStream";
import { ApiError } from "@/lib/apiTransport";

/** A scripted stream: each `open` call yields one controllable connection. */
function scriptedStreams() {
  const connections: {
    signal: AbortSignal;
    send: (version: string) => void;
    close: () => void;
    fail: (error: unknown) => void;
  }[] = [];
  const open: OpenBellStream = (signal, onVersion) =>
    new Promise((resolve, reject) => {
      connections.push({ signal, send: onVersion, close: () => resolve(undefined), fail: reject });
    });
  return { open, connections };
}

describe("followBellStream", () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());

  it("reads the bell only when its version changes, across reopened streams", async () => {
    const { open, connections } = scriptedStreams();
    const refresh = vi.fn();
    const stream = followBellStream({ open, refresh, onUnsupported: vi.fn() });
    stream.resume();
    connections[0].send("a");
    connections[0].send("a");
    expect(refresh).toHaveBeenCalledTimes(1);

    // Hiding the page closes the stream; showing it again reopens it without a read.
    stream.pause();
    expect(connections[0].signal.aborted).toBe(true);
    stream.resume();
    connections[1].send("a");
    expect(refresh).toHaveBeenCalledTimes(1);
    connections[1].send("b");
    expect(refresh).toHaveBeenCalledTimes(2);

    // The server ends a stream that lived its time, and the next one opens at once.
    await vi.advanceTimersByTimeAsync(60_000);
    connections[1].close();
    await vi.advanceTimersByTimeAsync(0);
    expect(connections).toHaveLength(3);
    connections[2].send("b");
    expect(refresh).toHaveBeenCalledTimes(2);
    stream.stop();
  });

  it("reads the bell after a failed stream and opens another later", async () => {
    const { open, connections } = scriptedStreams();
    const refresh = vi.fn();
    const stream = followBellStream({ open, refresh, onUnsupported: vi.fn() });
    stream.resume();
    connections[0].send("a");
    connections[0].fail(new TypeError("Failed to fetch"));
    await vi.advanceTimersByTimeAsync(0);
    expect(refresh).toHaveBeenCalledTimes(2);
    expect(connections).toHaveLength(1);
    await vi.advanceTimersByTimeAsync(1_000);
    expect(connections).toHaveLength(2);
    stream.stop();
  });

  it("reconnects promptly after a stream that lived long fails, however many blips came before", async () => {
    const { open, connections } = scriptedStreams();
    const stream = followBellStream({ open, refresh: vi.fn(), onUnsupported: vi.fn() });
    stream.resume();
    // Four quick failures grow the wait to the fifth delay.
    for (const wait of [1_000, 2_000, 5_000, 15_000]) {
      connections[connections.length - 1].fail(new TypeError("Failed to fetch"));
      await vi.advanceTimersByTimeAsync(wait);
    }
    expect(connections).toHaveLength(5);

    connections[4].send("a");
    await vi.advanceTimersByTimeAsync(5 * 60_000);
    connections[4].fail(new TypeError("Failed to fetch"));
    await vi.advanceTimersByTimeAsync(1_000);

    expect(connections).toHaveLength(6);
    stream.stop();
  });

  it("gives up on a server without the stream", async () => {
    const { open, connections } = scriptedStreams();
    const onUnsupported = vi.fn();
    const stream = followBellStream({ open, refresh: vi.fn(), onUnsupported });
    stream.resume();
    connections[0].fail(new ApiError("not found", 404, "not_found", false));
    await vi.advanceTimersByTimeAsync(60_000);
    expect(onUnsupported).toHaveBeenCalledOnce();
    expect(connections).toHaveLength(1);
  });

  it("gives up after a second stream that a proxy holds silent", async () => {
    const { open, connections } = scriptedStreams();
    const onUnsupported = vi.fn();
    const stream = followBellStream({ open, refresh: vi.fn(), onUnsupported });
    stream.resume();
    await vi.advanceTimersByTimeAsync(FIRST_EVENT_TIMEOUT_MS);
    expect(connections[0].signal.aborted).toBe(true);
    expect(onUnsupported).not.toHaveBeenCalled();
    await vi.advanceTimersByTimeAsync(1_000 + FIRST_EVENT_TIMEOUT_MS);
    expect(connections).toHaveLength(2);
    expect(onUnsupported).toHaveBeenCalledOnce();
  });
});
