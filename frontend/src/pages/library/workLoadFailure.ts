import { ApiError } from "@/lib/api";

/**
 * How a work detail load ended when it produced no work.
 *
 * `not_found` is a definite answer: the server knows no such work, or rejects
 * the address as something that cannot name one. `failed` covers everything
 * else, where the work may well exist and trying again can succeed.
 */
export type WorkLoadFailure = "not_found" | "failed";

export function workLoadFailure(error: unknown): WorkLoadFailure {
  if (error instanceof ApiError && (error.status === 404 || error.status === 400)) return "not_found";
  return "failed";
}

/** The HTTP status a failed work load answered with, or null when no answer came. */
export function workLoadStatus(error: unknown): number | null {
  return error instanceof ApiError ? error.status : null;
}

/**
 * Whether a failed load means the server no longer has the work or no longer
 * shows it to this account, rather than that it could not answer.
 */
export function workRefusedByServer(status: number | null) {
  return status === 404 || status === 403;
}
