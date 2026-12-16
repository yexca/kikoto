import {
  deleteJSON,
  getJSON,
  patchJSONBody,
  postJSON,
  postJSONBody,
  putJSONBody,
  sharedGetJSON,
} from "@/lib/apiTransport";
import type { DLTreeSyncState } from "@/lib/dltreeApi";
import type { OpenListIndexSummary } from "@/lib/openListIndexApi";
import type { RecommendationConfig } from "@/lib/libraryApi";
import type { SourcePresenceCheckOptions } from "@/lib/workflowApi";

export type FileSourceDetectResult = {
  detected: boolean;
  sourceType: string;
  displayName: string;
  baseUrl: string;
  apiUrl: string;
  tried: string[];
};

export type DatabaseCleanupTaskKey =
  | "missing_folders"
  | "missing_files"
  | "empty_media_items"
  | "missing_presence"
  | "orphan_snapshots"
  | "code_cards"
  | "unused_tags"
  | "expired_sessions"
  | "dismissed_notifications"
  | "old_runs"
  | "old_recommendation_events"
  | "stale_recommendation_generations"
  | "old_ranking_snapshots";

export type DatabaseMaintenanceOverview = {
  scannedAt: string;
  databaseBytes: number;
  freeBytes: number;
  walBytes: number;
  dataRootAvailable: boolean;
  tasks: Array<{ key: DatabaseCleanupTaskKey; count: number; available: boolean }>;
};

export type DatabaseCleanupResult = {
  removed: number;
  results: Array<{ key: DatabaseCleanupTaskKey; removed: number; skipped: boolean }>;
};

/** One work family with local folders, carrying the viewer's own rating and Quick mark. */
export type LocalWorkCleanupWork = {
  workId: number;
  primaryCode: string;
  title: string;
  /** The cached or manual cover; empty when the work has none. */
  coverUrl: string;
  rating: number | null;
  listeningStatus: "none" | "want_to_listen" | "listening" | "finished" | "relisten" | "paused";
  sizeBytes: number;
  fileCount: number;
  unknownSizeFiles: number;
  folders: Array<{ id: number; path: string; online: boolean }>;
  offline: boolean;
  /** Another source still provides the work, so forgetting keeps it. */
  sourceAvailable: boolean;
};

/** Settled works have no Quick mark or are finished: nothing queues them to be heard. */
export type LocalWorkCleanupListening = "any" | "none" | "finished" | "settled";

export type LocalWorkCleanupSort = "size" | "rating";

/** One search for local works to clean up; it keeps at most `limit` works. */
export type LocalWorkCleanupSearch = {
  /** Any rating, only unrated works, or rated works up to that many stars. */
  rating: "any" | "unrated" | number;
  listening: LocalWorkCleanupListening;
  minBytes: number;
  /** A storage pool's path, or null for every pool. */
  pool: string | null;
  sort: LocalWorkCleanupSort;
  direction: "asc" | "desc";
  limit: number;
};

/** One page of a search: `total` counts the works it keeps, `matched` every matching work. */
export type LocalWorkCleanupPage = {
  works: LocalWorkCleanupWork[];
  total: number;
  matched: number;
  limit: number;
  page: number;
  pageSize: number;
  /** The storage pools of a pooled library; empty for a standard one. */
  pools: Array<{ path: string; online: boolean }>;
};

export type LocalWorkCleanupRequest = {
  works: Array<{ workId: number; folders: Array<{ id: number; path: string }> }>;
  clearRating: boolean;
  clearMark: boolean;
  forget: boolean;
  confirmHighRated: boolean;
};

export type LocalWorkCleanupQueued = {
  runId: number;
  jobId: number;
  status: "queued";
  works: number;
};

/** Compaction runs as a workflow job; an active run is returned instead of a second one. */
export type DatabaseOptimizeResult = {
  runId: number;
  jobId: number;
  status: "queued" | "running";
  existing: boolean;
};

export type LibraryMode = "standard" | "pools";

export type LibraryPool = {
  /** First-level folder of the data directory; empty for the standard library. */
  path: string;
  online: boolean;
  reason?: string;
  canReconnect: boolean;
};

export type LibraryLayout = {
  mode: LibraryMode | "";
  configured: boolean;
  locked: boolean;
  onboardingCompleted: boolean;
  hasLegacyWorkflows: boolean;
  pools: LibraryPool[];
  candidates: string[];
  fetchPool: string;
  migrationScanRunId?: number;
  localScanTriggers: { startupScan: boolean; watchFolders: boolean };
};

export type LibraryLayoutUpdate = {
  mode: LibraryMode;
  pools?: string[];
  fetchPool?: string;
};

export type LibraryMigrationPreview = {
  hash: string;
  mode: LibraryMode;
  moveCount: number;
  bytes: number;
};

export type LibraryMigrationStatus = {
  status: "idle" | "running" | "failed" | "completed";
  phase?: string;
  progressCurrent?: number;
  progressTotal?: number;
  progressBytesCurrent?: number;
  progressBytesTotal?: number;
};

export type LegacyWorkflowMigrationItem = {
  id: number;
  name: string;
  reviewStatus: "pending" | "converted" | "skipped";
  preset?: string;
  inputs?: Record<string, unknown>;
  triggerCount: number;
  canConvert: boolean;
  reason?: string;
};

export type DatabaseBackupKind = "scheduled" | "manual" | "pre-migration";

export type DatabaseBackupFile = {
  name: string;
  kind: DatabaseBackupKind;
  sizeBytes: number;
  createdAt: string;
};

export type DatabaseBackupList = {
  available: boolean;
  backups: DatabaseBackupFile[];
};

export type FileSource = {
  id: number;
  code: string;
  displayName: string;
  sourceType: string;
  priority: number;
  enabled: boolean;
  config: {
    saveRootTemplate?: string;
    scanDepth?: number;
    /** Language a remote source is asked in last, after the viewer's metadata languages. */
    requestLanguage?: string;
    /** Declared capabilities; absent keeps the source type's default. */
    capabilities?: string[];
    /** Server folder an OpenList source searches for work folders, below which scanDepth applies. */
    rootPath?: string;
    /** User-Agent sent with every request to a remote source; absent keeps Kikoto's own. */
    userAgent?: string;
    /** Whether a DLTree source syncs its mirror on its own: once when saved usable, then every interval. */
    autoSync?: boolean;
    /** Hours between a DLTree source's automatic mirror syncs. */
    syncIntervalHours?: number;
    /**
     * Whether an OpenList source fills, after each index run, the cards of the
     * codes it found new, and a DLTree source, after each sync, the cards of
     * the codes the sync newly listed.
     */
    autoFillCards?: boolean;
    /** Whether an OpenList or DLTree source's automatic card fill also caches covers. */
    autoFillCovers?: boolean;
  };
  endpoint: {
    baseUrl: string;
    apiUrl: string;
    fallbackUrl: string;
    workUrlTemplate: string;
    restrictOutboundHosts: boolean;
    allowedHostPatterns: string[];
  };
  healthStatus: string;
  lastCheckedAt: string | null;
  /** Listed for a remote source that answers work checks. */
  presenceCheck?: FileSourcePresenceCheck;
  /** Whether the source's type describes works: covers, tags, circles, rankings. */
  catalog?: boolean;
  /**
   * The sign-in of a source that signs in. The server never returns the
   * password; a draft sets `password` only to replace or clear it.
   */
  credential?: { username: string; hasPassword: boolean; password?: string };
  /** A DLTree source's last mirror sync. */
  sync?: DLTreeSyncState;
  /** An OpenList source's directory index. */
  openListIndex?: OpenListIndexSummary;
};

/**
 * A remote source's library work check: its latest run, its next scheduled
 * one, the options Run and the automatic checks share, and its startup and
 * interval checks.
 */
export type FileSourcePresenceCheck = {
  lastRun: {
    id: number;
    status: string;
    at: string;
    checkedWorks: number;
    availableWorks: number;
    /** Works an incomplete source index could answer neither way. */
    indexIncompleteWorks: number;
  } | null;
  nextRunAt: string | null;
  options: SourcePresenceCheckOptions;
  startup: SourcePresenceAutomaticCheck;
  schedule: SourcePresenceAutomaticCheck & { intervalMinutes: number };
};

export type SourcePresenceAutomaticCheck = {
  enabled: boolean;
  /** Why a switched-off check was paused, such as its source being disabled. */
  pausedMessage?: string;
};

/** Replaces a source's check options and its startup and interval checks together. */
export type SourcePresenceCheckSettings = {
  options: SourcePresenceCheckOptions;
  startup: { enabled: boolean };
  schedule: { enabled: boolean; intervalMinutes: number };
};

/** Copy the work's own lyrics into Kikoto's lyrics folder, or move them there. */
export type FolderLyricsMode = "copy" | "move";

/** GPU encoder for converted video, or none for the software encoder. */
export type VideoHardwareAcceleration = "none" | "qsv" | "vaapi";

/** Outcome of the server check of the configured video encoder. */
export type VideoHardwareStatus = {
  state: "disabled" | "checking" | "ready" | "unavailable";
  reason?: "device_missing" | "encoder_missing" | "encode_failed" | "keyframes_unaligned";
  lowPower?: boolean;
};

export type RuntimeSettings = {
  anonymousAccessEnabled: boolean;
  anonymousRemoteBrowsingEnabled?: boolean;
  cacheEnabled: boolean;
  mode: "development" | "production" | "demo";
  demoMode: boolean;
  directoryRoutingRules: DirectoryRoutingRule[];
  recommendationThreshold: number;
  /** How a lyrics edit brings lyrics of the work folder into Kikoto's lyrics folder by default; signed-in readers only. */
  folderLyricsMode?: FolderLyricsMode;
  /** Whether the Record library is on; signed-in readers only. */
  recordLibraryEnabled?: boolean;
};

export type AppUpdate = {
  currentVersion: string;
  latestVersion: string;
  updateAvailable: boolean;
  releaseUrl: string;
  checkedAt: string;
};

export type AppSettings = {
  anonymousAccessEnabled: boolean;
  anonymousRemoteBrowsingEnabled?: boolean;
  localScanDepth: number;
  /** Shallowest scan depth that still reaches every Fetch folder. */
  localScanDepthMinimum?: number;
  cacheEnabled: boolean;
  cacheLimitGb: number;
  transcodeCacheLimitGb: number;
  /** Playback conversions that run at once across the server, 1 to 5. */
  transcodeSlots?: number;
  videoHardwareAcceleration?: VideoHardwareAcceleration;
  /** Render node the hardware encoder opens. */
  videoHardwareDevice?: string;
  videoHardwareStatus?: VideoHardwareStatus;
  remoteDownloadLimitGb: number;
  fetchStagingRetentionDays: number;
  remoteSaveTemplate: string;
  remoteDelayBaseSeconds: number;
  remoteDelayRandomSeconds: number;
  remoteBackoffSeconds: number;
  remoteMaxBackoffSeconds: number;
  catalogFreshnessDays: number;
  remoteMetadataFallback?: RemoteMetadataFallbackSettings;
  /** Metadata sync attaches a detected purchase bonus to its parent work's family. */
  purchaseBonusAutoLink?: boolean;
  proxy: ProxySettings;
  /** Lets every account enter a private or LAN address for a Kikoeru account import. */
  kikoeruImportPrivateAddresses: boolean;
  /** Keeps remote source addresses from accounts without sources:write and from signed-out readers. */
  hideRemoteSourceAddresses: boolean;
  /** How a lyrics edit brings lyrics of the work folder into Kikoto's lyrics folder unless it chooses. */
  folderLyricsMode: FolderLyricsMode;
  /** Offers the Record library and its API. */
  recordLibraryEnabled: boolean;
  directoryRoutingRules: DirectoryRoutingRule[];
  recommendationThreshold: number;
  recommendationConfig: RecommendationConfig;
  recommendationDefaults: RecommendationConfig;
  dataRoot: string;
  cacheRoot: string;
  fileSources: FileSource[];
};

/** Opt-in lookup in selected remote sources, in order, when DLsite has no record. */
export type RemoteMetadataFallbackSettings = {
  enabled: boolean;
  sourceIds: number[];
};

export type ProxyScheme = "http" | "https" | "socks5" | "socks5h";

/** A forward proxy. Host is empty for a proxy on the machine that runs Kikoto. */
export type OutboundProxy = {
  id: string;
  name: string;
  kind: "host" | "custom";
  scheme: ProxyScheme;
  host: string;
  port: number;
  username: string;
  /** The server never returns a stored password. */
  hasPassword: boolean;
};

/** Enables proxies for a scope; empty proxyIds selects every proxy. */
export type ProxyRoute = { enabled: boolean; proxyIds: string[] };

export type SourceProxyRoute = { mode: "inherit" | "direct" | "proxy"; proxyIds: string[] };

export type ProxyRoutes = {
  dlsite: ProxyRoute;
  remote: ProxyRoute;
  /** LLM providers and speech recognition services at another address. */
  ai: ProxyRoute;
  other: ProxyRoute;
  /** Overrides keyed by remote file source id. */
  sources: Record<string, SourceProxyRoute>;
};

export type ProxySettings = {
  /** Where a local-machine proxy is reached from the server; not editable. */
  hostAddress: string;
  proxies: OutboundProxy[];
  routes: ProxyRoutes;
  /** Retry directly after every proxy of a route failed to connect. */
  directFallback: boolean;
  /** Destinations every scope reaches directly: hostnames, *.domain, IP addresses and networks. */
  bypass: string[];
  /** The list a new configuration starts with. */
  defaultBypass: string[];
};

/** Omitting password keeps the stored one for that id; an empty string clears it. */
export type ProxySettingsPayload = {
  proxies: Array<Omit<OutboundProxy, "hasPassword"> & { password?: string }>;
  routes: ProxyRoutes;
  directFallback: boolean;
  bypass: string[];
};

export type DirectoryRoutingRule = {
  id: string;
  label: string;
  weight: number;
  aliases: string[];
  negativeAliases: string[];
  enabled: boolean;
};

export type FileSourceHealthCheckResult = {
  healthy: boolean;
  healthStatus: string;
  lastCheckedAt: string | null;
  elapsedMs: number;
};

export const settingsApi = {
  appUpdate: () => getJSON<AppUpdate>("/api/app-update"),
  getRuntimeSettings: (signal?: AbortSignal): Promise<RuntimeSettings> =>
    sharedGetJSON("/api/runtime-settings", signal),
  listFileSources: () => getJSON<FileSource[]>("/api/file-sources"),
  getSettings: () => getJSON<AppSettings>("/api/settings"),
  updateSettings: (payload: {
    localScanDepth?: number;
    cacheEnabled?: boolean;
    cacheLimitGb?: number;
    transcodeCacheLimitGb?: number;
    transcodeSlots?: number;
    videoHardwareAcceleration?: VideoHardwareAcceleration;
    videoHardwareDevice?: string;
    remoteDownloadLimitGb?: number;
    fetchStagingRetentionDays?: number;
    remoteSaveTemplate?: string;
    remoteDelayBaseSeconds?: number;
    remoteDelayRandomSeconds?: number;
    remoteBackoffSeconds?: number;
    remoteMaxBackoffSeconds?: number;
    catalogFreshnessDays?: number;
    remoteMetadataFallback?: RemoteMetadataFallbackSettings;
    purchaseBonusAutoLink?: boolean;
    proxy?: ProxySettingsPayload;
    kikoeruImportPrivateAddresses?: boolean;
    hideRemoteSourceAddresses?: boolean;
    folderLyricsMode?: FolderLyricsMode;
    recordLibraryEnabled?: boolean;
    directoryRoutingRules?: DirectoryRoutingRule[];
    recommendationThreshold?: number;
    recommendationConfig?: RecommendationConfig;
  }) => patchJSONBody<AppSettings>("/api/settings", payload),
  createFileSource: (payload: {
    displayName: string;
    sourceType: string;
    priority: number;
    enabled: boolean;
    config: FileSource["config"];
    endpoint: FileSource["endpoint"];
  }) => postJSONBody<FileSource>("/api/file-sources", payload),
  updateFileSource: (
    id: number,
    payload: {
      displayName: string;
      sourceType: string;
      priority: number;
      enabled: boolean;
      config: FileSource["config"];
      endpoint: FileSource["endpoint"];
    },
  ) => patchJSONBody<FileSource>(`/api/file-sources/${id}`, payload),
  deleteFileSource: (id: number) => deleteJSON<{ ok: boolean }>(`/api/file-sources/${id}`),
  checkFileSourceHealth: (id: number) => postJSON<FileSourceHealthCheckResult>(`/api/file-sources/${id}/health-check`),
  updateSourcePresenceCheck: (id: number, payload: SourcePresenceCheckSettings) =>
    putJSONBody<FileSourcePresenceCheck>(`/api/file-sources/${id}/presence-check`, payload),
  detectFileSource: (url: string, signal?: AbortSignal) =>
    postJSONBody<FileSourceDetectResult>("/api/file-sources/detect", { url }, signal),
  getDatabaseMaintenance: () => getJSON<DatabaseMaintenanceOverview>("/api/maintenance/database"),
  cleanupDatabase: (tasks: DatabaseCleanupTaskKey[]) =>
    postJSONBody<DatabaseCleanupResult>("/api/maintenance/database/cleanup", { tasks }),
  optimizeDatabase: () => postJSONBody<DatabaseOptimizeResult>("/api/maintenance/database/optimize", {}),
  listLocalWorkCleanup: (search: LocalWorkCleanupSearch, page: number, pageSize: number, signal?: AbortSignal) => {
    const params = new URLSearchParams({
      rating: String(search.rating),
      listening: search.listening,
      minBytes: String(search.minBytes),
      sort: search.sort,
      direction: search.direction,
      limit: String(search.limit),
      page: String(page),
      pageSize: String(pageSize),
    });
    if (search.pool !== null) params.set("pool", search.pool);
    return getJSON<LocalWorkCleanupPage>(`/api/maintenance/local-works/cleanup?${params.toString()}`, signal);
  },
  cleanupLocalWorks: (request: LocalWorkCleanupRequest) =>
    postJSONBody<LocalWorkCleanupQueued>("/api/maintenance/local-works/cleanup", request),
  getLibraryLayout: (signal?: AbortSignal) => getJSON<LibraryLayout>("/api/library/layout", signal),
  updateLibraryLayout: (payload: LibraryLayoutUpdate) => putJSONBody<LibraryLayout>("/api/library/layout", payload),
  previewLibraryMigration: (layout: LibraryLayoutUpdate) =>
    postJSONBody<LibraryMigrationPreview>("/api/library/migration/preview", layout),
  startLibraryMigration: (layout: LibraryLayoutUpdate, hash: string) =>
    postJSONBody<LibraryMigrationStatus>("/api/library/migration", { layout, hash }),
  getLibraryMigration: () => getJSON<LibraryMigrationStatus>("/api/library/migration"),
  getPublicLibraryMigration: () => getJSON<{ maintenance: boolean }>("/api/library/migration/public"),
  retryLibraryMigration: () => postJSONBody<LibraryMigrationStatus>("/api/library/migration/retry", {}),
  listLegacyWorkflowMigrations: () => getJSON<LegacyWorkflowMigrationItem[]>("/api/library/legacy-workflows"),
  convertLegacyWorkflow: (id: number) =>
    postJSONBody<{ preset: string; triggersCreated: number; enabled: boolean }>(
      `/api/library/legacy-workflows/${id}/convert`,
      {},
    ),
  skipLegacyWorkflow: (id: number) => postJSONBody<{ ok: boolean }>(`/api/library/legacy-workflows/${id}/skip`, {}),
  exportLegacyWorkflow: (id: number) => getJSON<unknown>(`/api/library/legacy-workflows/${id}/export`),
  reconnectLibraryPool: (path: string) => postJSONBody<LibraryLayout>("/api/library/pools/reconnect", { path }),
  completeLibraryOnboarding: (payload: { startupScan: boolean; watchFolders: boolean }) =>
    postJSONBody<LibraryLayout>("/api/library/onboarding/complete", payload),
  listDatabaseBackups: () => getJSON<DatabaseBackupList>("/api/maintenance/database/backups"),
  backUpDatabase: () => postJSONBody<DatabaseOptimizeResult>("/api/maintenance/database/backups", {}),
};
