import type { FileSource, FileSourceDetectResult } from "@/lib/api";

export const LEGACY_NUMBER178_SOURCE_TYPE = "kikoeru_compatible_number178";
export const OPENLIST_SOURCE_TYPE = "openlist";
/** An index source: it lists which work codes a DLTree server has, with no files or catalog. */
export const DLTREE_SOURCE_TYPE = "dltree";
/** Source types the Remote sources settings list shows. */
export const REMOTE_SOURCE_TYPES = new Set([
  "kikoeru_compatible",
  LEGACY_NUMBER178_SOURCE_TYPE,
  OPENLIST_SOURCE_TYPE,
  DLTREE_SOURCE_TYPE,
]);
export const DEFAULT_DLTREE_SYNC_INTERVAL_HOURS = 24;
export const MAX_DLTREE_SYNC_INTERVAL_HOURS = 168;

/** Whether a source serves files: Fetch, Track, cache, and work checks use only these. */
export function sourceServesFiles(source: Pick<FileSource, "sourceType">) {
  return source.sourceType !== DLTREE_SOURCE_TYPE;
}
/** Folder levels below an OpenList root searched for work folders, the local scan's default. */
export const DEFAULT_OPENLIST_SCAN_DEPTH = 3;
export const MAX_OPENLIST_SCAN_DEPTH = 8;
export const DATA_PREFIX = "/data";
export const DEFAULT_SAVE_SUFFIX = "/<source_code>/<code_prefix>_<code_group>/<work_code>";
export const DEFAULT_CACHE_SUFFIX = "/media/<source_code>/<code_prefix>/<code_group>/<work_code>";

export type RemoteSourceHealth = "healthy" | "unavailable" | "unknown" | "disabled";

/**
 * Fallback languages offered for a remote source. A request asks in the
 * viewer's metadata languages first and in this language last.
 */
export const REMOTE_FALLBACK_LANGUAGE_OPTIONS = [
  { value: "ja-JP", labelKey: "metadata.japanese" },
  { value: "en-US", labelKey: "metadata.english" },
  { value: "zh-CN", labelKey: "metadata.simplifiedChinese" },
  { value: "zh-TW", labelKey: "metadata.traditionalChinese" },
  { value: "ko-KR", labelKey: "metadata.korean" },
] as const;

/** The configured fallback, matched case-insensitively to a known option. */
export function remoteFallbackLanguage(source: Pick<FileSource, "config">) {
  const configured = source.config.requestLanguage?.trim() || "ja-JP";
  const known = REMOTE_FALLBACK_LANGUAGE_OPTIONS.find(
    (option) => option.value.toLowerCase() === configured.toLowerCase(),
  );
  return { value: known?.value ?? configured, custom: !known };
}

export const emptyRemoteSource = {
  id: 0,
  code: "",
  displayName: "",
  sourceType: "kikoeru_compatible",
  priority: 30,
  enabled: true,
  config: { requestLanguage: "ja-JP" },
  endpoint: {
    baseUrl: "",
    apiUrl: "",
    fallbackUrl: "",
    workUrlTemplate: "/work/{code}",
    restrictOutboundHosts: false,
    allowedHostPatterns: [],
  },
  healthStatus: "unknown",
  lastCheckedAt: null,
} satisfies FileSource;

/** A new OpenList source: an address, the folder its works are in, and an optional sign-in. */
export const emptyOpenListSource = {
  ...emptyRemoteSource,
  sourceType: OPENLIST_SOURCE_TYPE,
  config: { rootPath: "/", scanDepth: DEFAULT_OPENLIST_SCAN_DEPTH },
  catalog: false,
  credential: { username: "", hasPassword: false },
} satisfies FileSource;

/**
 * A new DLTree source: an address and an optional token. It syncs only on
 * Sync now until automatic sync is turned on.
 */
export const emptyDLTreeSource = {
  ...emptyRemoteSource,
  sourceType: DLTREE_SOURCE_TYPE,
  config: {
    autoSync: false,
    syncIntervalHours: DEFAULT_DLTREE_SYNC_INTERVAL_HOURS,
    autoFillCards: false,
    autoFillCovers: false,
  },
  catalog: false,
  credential: { username: "", hasPassword: false },
} satisfies FileSource;

export function remoteSourceHealth(source: FileSource): RemoteSourceHealth {
  if (!source.enabled) return "disabled";
  if (source.healthStatus === "healthy") return "healthy";
  if (["error", "unavailable"].includes(source.healthStatus)) return "unavailable";
  return "unknown";
}

/** What a health check, work check, DLTree sync, or OpenList index run records about a source. */
export type RemoteSourceStatus = Pick<FileSource, "id" | "healthStatus" | "lastCheckedAt" | "sync" | "openListIndex">;

/**
 * The sources with each update's recorded state and nothing else, so a check
 * or sync that ends while the page is open changes no other setting shown.
 */
export function withSourceStatus(sources: FileSource[], updates: RemoteSourceStatus[]) {
  return sources.map((source) => {
    const next = updates.find((candidate) => candidate.id === source.id);
    if (!next) return source;
    const { healthStatus, lastCheckedAt } = next;
    return {
      ...source,
      healthStatus,
      lastCheckedAt,
      sync: next.sync ?? source.sync,
      openListIndex: next.openListIndex ?? source.openListIndex,
    };
  });
}

/** Host shown in compact source rows; the full URL stays in the dialog. */
export function remoteSourceHost(source: FileSource) {
  for (const value of [source.endpoint.baseUrl, source.endpoint.apiUrl]) {
    try {
      const parsed = new URL(value.trim());
      if (parsed.protocol === "http:" || parsed.protocol === "https:") return parsed.host;
    } catch {
      // Fall through to the next configured endpoint.
    }
  }
  return "";
}

export function sourcePayload(source: FileSource) {
  const payload = {
    displayName: source.displayName,
    sourceType: source.sourceType,
    priority: source.priority,
    enabled: source.enabled,
    config: source.config,
    endpoint: source.endpoint,
  };
  if (source.sourceType !== OPENLIST_SOURCE_TYPE && source.sourceType !== DLTREE_SOURCE_TYPE) return payload;
  // An omitted password or token keeps the stored one while the username and address stay the same.
  const password = source.credential?.password;
  return {
    ...payload,
    credential: { username: source.credential?.username ?? "", ...(password === undefined ? {} : { password }) },
  };
}

/** Merges a detection result into the draft without discarding typed values. */
/** The username and address a saved source's stored password was entered for. */
export type StoredSignIn = { username: string; address: string };

export function storedSignInOf(source: Pick<FileSource, "credential" | "endpoint">): StoredSignIn {
  return { username: (source.credential?.username ?? "").trim(), address: source.endpoint.apiUrl.trim() };
}

/**
 * A save that sends no password keeps the stored one only while the username
 * and address it was entered for stay the same; otherwise the server clears it.
 */
export function storedPasswordKept(source: Pick<FileSource, "credential" | "endpoint">, stored: StoredSignIn) {
  const current = storedSignInOf(source);
  return (
    Boolean(source.credential?.hasPassword) &&
    current.username === stored.username &&
    current.address === stored.address
  );
}

/**
 * The password a field sends: empty keeps a stored password, and stays a
 * clear once the stored one was cleared.
 */
export function passwordFieldValue(
  value: string,
  credential: Pick<NonNullable<FileSource["credential"]>, "hasPassword">,
) {
  return value === "" && credential.hasPassword ? undefined : value;
}

export function applyDetectResult(source: FileSource, result: FileSourceDetectResult): FileSource {
  return {
    ...source,
    displayName: source.displayName.trim() || result.displayName,
    sourceType: result.sourceType || source.sourceType,
    endpoint: {
      ...source.endpoint,
      apiUrl: result.detected ? result.apiUrl : source.endpoint.apiUrl,
      baseUrl: source.endpoint.baseUrl.trim() || result.baseUrl,
    },
  };
}

export function storagePathPreview(template: string, sourceCode: string) {
  const workCode = "RJ00000000";
  const normalizedSource = sourceCode.trim() || "source";
  const replacements: Array<[string, string]> = [
    ["<source_name>", normalizedSource],
    ["<source_code>", normalizedSource],
    ["<work_code>", workCode],
    ["<code_prefix>", "RJ"],
    ["<code_group>", "000"],
  ];
  return replacements.reduce(
    (value, [token, replacement]) => value.split(token).join(replacement),
    template.trim() || `${DATA_PREFIX}${DEFAULT_SAVE_SUFFIX}`,
  );
}

export function configuredSourceOrigins(endpoint: FileSource["endpoint"]) {
  const origins = new Set<string>();
  [endpoint.apiUrl, endpoint.baseUrl, endpoint.fallbackUrl].forEach((value) => {
    try {
      const parsed = new URL(value.trim());
      if ((parsed.protocol === "http:" || parsed.protocol === "https:") && !parsed.username && !parsed.password) {
        origins.add(parsed.origin);
      }
    } catch {
      // Incomplete endpoint input is validated by the server when saved.
    }
  });
  return [...origins];
}
