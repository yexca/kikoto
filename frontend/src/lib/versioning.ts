import { KIKOTO_GITHUB_ENDPOINTS } from "@/lib/official-links";

const KIKOTO_RELEASES_URL = KIKOTO_GITHUB_ENDPOINTS.releasesURL;

// The API levels this client is built for. contract/api.json records them, and
// docs/development/api-compatibility.md has the rules for raising them.
export const CLIENT_API_LEVEL = 1;
export const MIN_SERVER_API_LEVEL = 0;

export type AppCompatibility =
  | "compatible"
  | "client-update-available"
  | "client-update-required"
  | "server-update-available"
  | "server-update-required";

/** The API levels a server's health answer declares; a server that declares none is level 0. */
export type ServerAPILevels = { apiLevel?: number; minClientApiLevel?: number };

/**
 * Whether this client and a server work together. Release versions take no
 * part: a client and a server released apart share no version line.
 */
export function appCompatibility(
  server: ServerAPILevels,
  client = { apiLevel: CLIENT_API_LEVEL, minServerApiLevel: MIN_SERVER_API_LEVEL },
): AppCompatibility {
  const serverLevel = declaredLevel(server.apiLevel);
  if (client.apiLevel < declaredLevel(server.minClientApiLevel)) return "client-update-required";
  if (serverLevel < client.minServerApiLevel) return "server-update-required";
  if (client.apiLevel < serverLevel) return "client-update-available";
  if (client.apiLevel > serverLevel) return "server-update-available";
  return "compatible";
}

function declaredLevel(value: unknown) {
  return typeof value === "number" && Number.isInteger(value) && value > 0 ? value : 0;
}

export function githubReleaseURL(version = "") {
  const normalized = version.trim().replace(/^v/i, "");
  if (!/^\d+\.\d+\.\d+$/.test(normalized)) return `${KIKOTO_RELEASES_URL}/latest`;
  return `${KIKOTO_RELEASES_URL}/tag/v${normalized}`;
}
