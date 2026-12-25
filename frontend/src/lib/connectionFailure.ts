import { ManualOfflineError } from "@/lib/offlineSwitch";

/** The code of an error answer that a gateway in front of Kikoto gave instead of Kikoto. */
export const SERVER_UNREACHABLE_CODE = "server_unreachable";

/**
 * A request to Kikoto that got no answer. A TypeError, as `fetch` rejects
 * with, so a caller that tells a network failure by that type still does.
 */
export class ServerConnectionError extends TypeError {
  constructor(readonly cause: unknown) {
    super("Kikoto did not answer.");
    this.name = "ServerConnectionError";
  }
}

/** Whether the request got no answer from Kikoto, rather than an error answer. */
export function isConnectionFailure(error: unknown) {
  return (
    error instanceof ServerConnectionError ||
    error instanceof ManualOfflineError ||
    (error instanceof Error && "code" in error && error.code === SERVER_UNREACHABLE_CODE)
  );
}
