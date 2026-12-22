import { readFileSync } from "node:fs";

import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const platform = vi.hoisted(() => ({ android: false, native: false }));
const getStoredServerURL = vi.hoisted(() => vi.fn(() => ""));
const getStoredSessionToken = vi.hoisted(() => vi.fn(() => ""));

vi.mock("@capacitor/core", () => ({
  Capacitor: { getPlatform: () => (platform.android ? "android" : "web"), isNativePlatform: () => platform.native },
  registerPlugin: vi.fn(),
}));
vi.mock("@/lib/serverConfig", () => ({
  getStoredServerURL,
  getStoredSessionToken,
  isAndroidApp: () => platform.android,
  isNativeApp: () => platform.native,
}));
vi.mock("@/lib/mobileDiagnostics", () => ({ recordApiError: vi.fn() }));

import { assetURL } from "./apiTransport";
import { changeApiSession } from "./apiSession";
import {
  currentMediaTicket,
  mayRenewRefusedTicket,
  mediaTicketOf,
  refreshMediaTicket,
  renewRefusedMediaTicket,
  startMediaTicketLifecycle,
  withTicket,
  type MediaTicket,
} from "./mediaTicket";

const SERVER = "https://server.example.invalid/kikoto";
const HOUR = 60 * 60 * 1000;
const { mediaTickets: mediaTicketRoutes } = JSON.parse(
  readFileSync(new URL("../../../contract/native-routes.json", import.meta.url), "utf8"),
) as { mediaTickets: { allowed: string[]; refused: string[] } };

function ticketResponse(ticket: string, lifetime = 12 * HOUR): MediaTicket {
  return { ticket, expiresAt: new Date(Date.now() + lifetime).toISOString() };
}

describe("media tickets", () => {
  let stop = () => {};
  const request = vi.fn<() => Promise<MediaTicket>>();

  beforeEach(() => {
    vi.useFakeTimers();
    platform.android = true;
    platform.native = true;
    getStoredServerURL.mockReturnValue(SERVER);
    getStoredSessionToken.mockReturnValue("synthetic-token");
    request.mockReset();
    request.mockResolvedValue(ticketResponse("1.first.mac"));
    vi.stubGlobal("document", Object.assign(new EventTarget(), { visibilityState: "visible" }));
  });

  afterEach(() => {
    stop();
    stop = () => {};
    vi.useRealTimers();
    vi.unstubAllGlobals();
  });

  async function start() {
    stop = startMediaTicketLifecycle(request);
    await vi.advanceTimersByTimeAsync(0);
  }

  it("adds the ticket to media streams on the configured server only", async () => {
    await start();

    expect(assetURL("/api/records/assets/7/hls/index.m3u8?v=revision#t=1")).toBe(
      `${SERVER}/api/records/assets/7/hls/index.m3u8?v=revision&ticket=1.first.mac#t=1`,
    );
    expect(assetURL("/api/remote-sources/7/works/RJ00000000/media?path=track.mp3")).toBe(
      `${SERVER}/api/remote-sources/7/works/RJ00000000/media?path=track.mp3&ticket=1.first.mac`,
    );
    for (const path of mediaTicketRoutes.allowed) {
      expect(assetURL(path)).toBe(`${SERVER}${path}?ticket=1.first.mac`);
    }
    for (const path of mediaTicketRoutes.refused) {
      expect(assetURL(path)).toBe(`${SERVER}${path}`);
    }
    expect(assetURL("https://other.example.invalid/api/media/7/stream")).toBe(
      "https://other.example.invalid/api/media/7/stream",
    );
    expect(assetURL(`${SERVER}/api/media/7/stream?ticket=1.other.mac`)).toBe(
      `${SERVER}/api/media/7/stream?ticket=1.other.mac`,
    );
  });

  it("leaves URLs unchanged without a ticket or outside the Android shell", async () => {
    request.mockRejectedValue(new Error("not found"));
    await start();
    expect(assetURL("/api/media/7/stream")).toBe(`${SERVER}/api/media/7/stream`);

    stop();
    platform.android = false;
    request.mockResolvedValue(ticketResponse("1.first.mac"));
    await start();
    expect(request).toHaveBeenCalledTimes(1);
    expect(assetURL("/api/media/7/stream")).toBe(`${SERVER}/api/media/7/stream`);
  });

  it("requests no ticket without a native session", async () => {
    getStoredSessionToken.mockReturnValue("");
    await start();

    expect(request).not.toHaveBeenCalled();
    expect(currentMediaTicket()).toBe("");
  });

  it("requests nothing until the ready signal settles", async () => {
    let settle = () => {};
    const ready = new Promise<void>((resolve) => (settle = resolve));
    stop = startMediaTicketLifecycle(request, ready);

    changeApiSession();
    document.dispatchEvent(new Event("visibilitychange"));
    await vi.advanceTimersByTimeAsync(HOUR);
    expect(await refreshMediaTicket()).toBe(false);
    expect(request).not.toHaveBeenCalled();

    settle();
    await vi.advanceTimersByTimeAsync(0);
    expect(request).toHaveBeenCalledTimes(1);
    expect(currentMediaTicket()).toBe("1.first.mac");
  });

  it("drops the ticket when the session changes and requests one for the new session", async () => {
    await start();
    expect(currentMediaTicket()).toBe("1.first.mac");

    let resolve = (_ticket: MediaTicket) => {};
    request.mockImplementationOnce(() => new Promise((next) => (resolve = next)));
    changeApiSession();
    changeApiSession();
    expect(currentMediaTicket()).toBe("");
    expect(assetURL("/api/media/7/stream")).toBe(`${SERVER}/api/media/7/stream`);

    await vi.advanceTimersByTimeAsync(0);
    expect(request).toHaveBeenCalledTimes(2);
    resolve(ticketResponse("1.second.mac"));
    await vi.advanceTimersByTimeAsync(0);
    expect(currentMediaTicket()).toBe("1.second.mac");
  });

  it("ignores a ticket that arrives after its session ended", async () => {
    getStoredSessionToken.mockReturnValue("");
    await start();
    getStoredSessionToken.mockReturnValue("synthetic-token");
    let resolve = (_ticket: MediaTicket) => {};
    request.mockImplementationOnce(() => new Promise((next) => (resolve = next)));

    const refreshed = refreshMediaTicket();
    changeApiSession();
    resolve(ticketResponse("1.old.mac"));

    await expect(refreshed).resolves.toBe(false);
    expect(currentMediaTicket()).not.toBe("1.old.mac");
  });

  it("renews a ticket once less than six hours remain", async () => {
    request.mockResolvedValueOnce(ticketResponse("1.first.mac", 12 * HOUR));
    await start();
    request.mockImplementation(() => Promise.resolve(ticketResponse("1.second.mac")));

    await vi.advanceTimersByTimeAsync(5 * HOUR);
    expect(request).toHaveBeenCalledTimes(1);
    expect(currentMediaTicket()).toBe("1.first.mac");

    await vi.advanceTimersByTimeAsync(HOUR + 15 * 60 * 1000);
    expect(request).toHaveBeenCalledTimes(2);
    expect(currentMediaTicket()).toBe("1.second.mac");
  });

  it("times the ticket on the device clock whatever the server's clock says", async () => {
    // The server's clock is 13 hours behind the device's, then 13 hours ahead.
    request.mockResolvedValueOnce({
      ticket: "1.first.mac",
      expiresAt: new Date(Date.now() - HOUR).toISOString(),
      expiresIn: 12 * 60 * 60,
    });
    await start();
    expect(currentMediaTicket()).toBe("1.first.mac");
    request.mockResolvedValue({
      ticket: "1.second.mac",
      expiresAt: new Date(Date.now() + 25 * HOUR).toISOString(),
      expiresIn: 12 * 60 * 60,
    });

    await vi.advanceTimersByTimeAsync(6 * HOUR + 15 * 60 * 1000);
    expect(currentMediaTicket()).toBe("1.second.mac");
    await vi.advanceTimersByTimeAsync(6 * HOUR + 15 * 60 * 1000);
    expect(request).toHaveBeenCalledTimes(3);
  });

  it("checks a failed source with the ticket it loaded with and renews each later refusal", () => {
    const loaded = `${SERVER}/api/media/7/hls/index.m3u8?v=revision&ticket=1.old.mac`;
    expect(withTicket(`${SERVER}/api/media/7/stream?profile=audio&ticket=1.new.mac`, mediaTicketOf(loaded))).toBe(
      `${SERVER}/api/media/7/stream?profile=audio&ticket=1.old.mac`,
    );
    expect(withTicket(`${SERVER}/api/media/7/stream`, mediaTicketOf(`${SERVER}/api/media/7/stream`))).toBe(
      `${SERVER}/api/media/7/stream`,
    );

    const renewal = { source: "track", at: Date.now() };
    expect(mayRenewRefusedTicket(null, "track")).toBe(true);
    expect(mayRenewRefusedTicket(renewal, "track", renewal.at + 5000)).toBe(false);
    expect(mayRenewRefusedTicket(renewal, "other", renewal.at + 5000)).toBe(true);
    expect(mayRenewRefusedTicket(renewal, "track", renewal.at + 7 * HOUR)).toBe(true);
  });

  it("checks the ticket when the app returns to the foreground", async () => {
    request.mockResolvedValueOnce(ticketResponse("1.first.mac", 5 * HOUR));
    await start();
    request.mockResolvedValue(ticketResponse("1.second.mac"));

    document.dispatchEvent(new Event("visibilitychange"));
    await vi.advanceTimersByTimeAsync(0);

    expect(currentMediaTicket()).toBe("1.second.mac");
  });

  it("renews a ticket the server refuses after a media failure", async () => {
    await start();
    request.mockResolvedValue(ticketResponse("1.second.mac"));
    const fetchMock = vi.fn().mockResolvedValueOnce(new Response(null, { status: 200 }));
    fetchMock.mockResolvedValueOnce(new Response(null, { status: 401 }));
    vi.stubGlobal("fetch", fetchMock);
    const url = assetURL("/api/media/7/stream");

    await expect(renewRefusedMediaTicket(`${SERVER}/api/media/7/stream`)).resolves.toBe(false);
    expect(fetchMock).not.toHaveBeenCalled();
    await expect(renewRefusedMediaTicket(url)).resolves.toBe(false);
    expect(currentMediaTicket()).toBe("1.first.mac");
    await expect(renewRefusedMediaTicket(url)).resolves.toBe(true);
    expect(currentMediaTicket()).toBe("1.second.mac");
    expect(fetchMock).toHaveBeenLastCalledWith(url, expect.objectContaining({ method: "HEAD", credentials: "omit" }));
  });
});
