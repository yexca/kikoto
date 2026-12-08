import { assertResponseCurrent, completeResponse, fetchAPI, responseError, responseSignal } from "@/lib/apiTransport";

/** One server-sent event: its name, its last `id` field, and its joined data lines. */
export type ServerSentEvent = { name: string; id: string; data: string };

/**
 * Reads the server-sent events of an API path through the session's transport,
 * so a native shell authenticates it and a session change ends it. `onEvent`
 * returns true to stop reading, which resolves the read with `"stopped"`; a
 * stream the server closes resolves with `"closed"`. A refused request rejects
 * with its API error.
 */
export async function readEventStream(
  path: string,
  signal: AbortSignal,
  onEvent: (event: ServerSentEvent) => boolean | void,
): Promise<"stopped" | "closed"> {
  const response = await fetchAPI(path, { signal, headers: { Accept: "text/event-stream" } });
  if (!response.ok) throw await responseError(response, `GET ${path} failed with ${response.status}`);
  if (!response.body) throw new Error("The event stream is unavailable.");

  assertResponseCurrent(response);
  const reader = response.body.getReader();
  const cancel = () => void reader.cancel().catch(() => undefined);
  const current = responseSignal(response);
  current.addEventListener("abort", cancel, { once: true });
  const decoder = new TextDecoder();
  let buffer = "";
  let name = "";
  let id = "";
  let dataLines: string[] = [];
  let stopped = false;

  const dispatch = () => {
    if (dataLines.length > 0) {
      assertResponseCurrent(response);
      stopped = onEvent({ name, id, data: dataLines.join("\n") }) === true;
    }
    name = "";
    id = "";
    dataLines = [];
  };

  const consumeLine = (rawLine: string) => {
    const line = rawLine.endsWith("\r") ? rawLine.slice(0, -1) : rawLine;
    if (line === "") {
      dispatch();
      return;
    }
    if (line.startsWith(":")) return;
    const separator = line.indexOf(":");
    const field = separator >= 0 ? line.slice(0, separator) : line;
    const value = separator >= 0 ? line.slice(separator + 1).replace(/^ /, "") : "";
    if (field === "event") name = value;
    if (field === "id") id = value;
    if (field === "data") dataLines.push(value);
  };

  try {
    while (!stopped) {
      const { value, done } = await reader.read();
      assertResponseCurrent(response);
      if (done) break;
      buffer += decoder.decode(value, { stream: true });
      let newline = buffer.indexOf("\n");
      while (newline >= 0 && !stopped) {
        consumeLine(buffer.slice(0, newline));
        buffer = buffer.slice(newline + 1);
        newline = buffer.indexOf("\n");
      }
    }
    if (!stopped) {
      buffer += decoder.decode();
      if (buffer) consumeLine(buffer);
      dispatch();
    }
  } catch (error) {
    assertResponseCurrent(response);
    throw error;
  } finally {
    current.removeEventListener("abort", cancel);
    if (stopped) cancel();
    reader.releaseLock();
    completeResponse(response);
  }
  return stopped ? "stopped" : "closed";
}
