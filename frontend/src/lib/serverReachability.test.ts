import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import {
  connectionFailureHeld,
  onServerReturn,
  reportUnansweredRequest,
  resetServerReachabilityForTests,
  serverReachability,
} from "@/lib/serverReachability";

describe("server reachability", () => {
  let answering = true;

  beforeEach(() => {
    vi.useFakeTimers();
    resetServerReachabilityForTests();
    answering = true;
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => {
        if (!answering) throw new TypeError("Failed to fetch");
        return Response.json({});
      }),
    );
  });

  afterEach(() => {
    resetServerReachabilityForTests();
    vi.unstubAllGlobals();
    vi.useRealTimers();
  });

  it("does not take one unanswered request for an outage", async () => {
    const returned = vi.fn();
    reportUnansweredRequest();
    onServerReturn(returned, new AbortController().signal);
    await vi.advanceTimersByTimeAsync(5_000);
    expect(serverReachability().status).toBe("online");
    expect(connectionFailureHeld()).toBe(false);
    expect(returned).not.toHaveBeenCalled();
  });

  it("asks an unreachable server until it answers, then reports its return once", async () => {
    const returned = vi.fn();
    answering = false;
    reportUnansweredRequest();
    onServerReturn(returned, new AbortController().signal);
    await vi.advanceTimersByTimeAsync(1_500);
    expect(serverReachability().status).toBe("unreachable");

    answering = true;
    await vi.advanceTimersByTimeAsync(15_000);
    expect(serverReachability()).toMatchObject({ status: "online", returns: 1 });
    expect(returned).toHaveBeenCalledTimes(1);
  });

  it("reports no outage for a restart that is over before the second check", async () => {
    answering = false;
    reportUnansweredRequest();
    await vi.advanceTimersByTimeAsync(500);
    answering = true;
    await vi.advanceTimersByTimeAsync(1_000);
    expect(serverReachability()).toMatchObject({ status: "online", returns: 0 });
  });
});
