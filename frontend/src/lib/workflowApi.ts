import { deleteJSON, getJSON, patchJSONBody, postJSON, postJSONBody, putJSONBody } from "@/lib/apiTransport";
import { readEventStream } from "@/lib/eventStream";
import type { RemoteMetadataFallbackSettings } from "@/lib/settingsApi";

export type WorkflowRun = {
  pendingMetadata?: number;
  /** Pending works with a retryable failure; the rest are products reported as not found. */
  pendingFailedMetadata?: number;
  id: number;
  workflowCode: string;
  displayName: string;
  status: string;
  triggerType: string;
  triggerReason: string;
  createdAt: string;
  startedAt: string;
  finishedAt: string;
  summaryJson: string;
  nodeRunCount: number;
  completedNodeRuns: number;
  failedNodeRuns: number;
  skippedNodeRuns: number;
  jobCount: number;
  completedJobs: number;
  failedJobs: number;
  skippedJobs: number;
  progressBytesCurrent: number;
  progressBytesTotal: number;
  progressBytesUnknownItems: number;
  candidateCount: number;
  pendingCandidates: number;
  acceptedCandidates: number;
  rejectedCandidates: number;
  reviewedAt: string;
  reviewedByUserId: number | null;
  definitionId: number | null;
  triggerId: number | null;
  /** The one work, circle, series, voice actor, or remote source the run acts on; empty for runs over many. */
  subject?: string;
  /** Why the run failed or did not finish everything; empty when that is not known. */
  failureCode: string;
  /** How many times in a row the run's task has failed, this run included; 0 for a run that did not fail. */
  failureCount: number;
  /** Whether the viewer can retry the run. */
  canRetry?: boolean;
};

export type WorkflowRunsPage = {
  runs: WorkflowRun[];
  page: number;
  pageSize: number;
  total: number;
  /** Of the runs that need attention, how many the viewer can dismiss; only in that view. */
  dismissible?: number;
  viewTotals: {
    attention?: number;
    history?: number;
    running: number;
    review: number;
    failed: number;
    completed: number;
  };
};

export type WorkflowNodeRun = {
  id: number;
  nodeId: string;
  nodeType: string;
  displayName: string;
  position: number;
  status: string;
  inputJson: string;
  outputJson: string;
  errorMessage: string;
  startedAt: string;
  finishedAt: string;
  createdAt: string;
};

export type WorkflowRunGraphPort = {
  id: string;
  dataType: string;
};

export type WorkflowRunGraphNode = {
  id: string;
  type: string;
  displayName: string;
  position: { x: number; y: number };
  inputs: WorkflowRunGraphPort[];
  outputs: WorkflowRunGraphPort[];
};

export type WorkflowRunGraphEdge = {
  id: string;
  source: string;
  sourceHandle: string;
  target: string;
  targetHandle: string;
  dataType: string;
};

export type WorkflowRunGraph = {
  schemaVersion: 1;
  nodes: WorkflowRunGraphNode[];
  edges: WorkflowRunGraphEdge[];
};

/**
 * A run over the works a Discover view shows. Without a run, no shown
 * work needed it; an existing run is the one already queued for the same view.
 */
export type ShownWorksActionResult = {
  runId: number;
  jobId: number;
  status: string;
  queued: number;
  skipped: number;
  existing: boolean;
};

/** The run list that holds a run: what is running, what needs attention, or what ended. */
export type WorkflowRunView = "running" | "attention" | "history";

export type WorkflowRunDetail = WorkflowRun & {
  /** The list that holds the run for the viewer; a server before API level 2 does not say. */
  view?: WorkflowRunView;
  metadataIssues?: { encountered: number; pending: number };
  /** False when the viewer may see the run but not cancel, retry, or review it. */
  canManage?: boolean;
  nodeRuns: WorkflowNodeRun[];
  graphJson: string;
};

export type FetchFileState = "pending" | "active" | "done" | "failed" | "paused" | "stopped";

/** One planned file of a Fetch run; `path` is relative to the work folder. */
export type FetchFile = {
  path: string;
  kind: string;
  action: string;
  state: FetchFileState;
  sizeBytes: number | null;
  bytesCurrent: number;
};

export type WorkflowEvent = {
  id: number;
  runId: number;
  nodeRunId: number | null;
  jobId: number | null;
  level: string;
  eventType: string;
  message: string;
  detailJson: string;
  createdAt: string;
};

export type WorkflowRunEventStreamMessage =
  { type: "workflow"; event: WorkflowEvent } | { type: "tick"; status: string; lastEventId: number };

export type WorkflowCandidate = {
  id: number;
  runId: number;
  nodeRunId: number | null;
  type: string;
  externalKey: string;
  status: string;
  payloadJson: string;
  decisionJson: string;
  createdAt: string;
  updatedAt: string;
};

export type WorkflowRunActionResult = {
  runId: number;
  status: string;
  message: string;
  newRunId?: number;
  recovered?: number;
  requeued?: number;
  failed?: number;
  active?: number;
};

/** What a dismissal of several runs did, and the runs that still need the viewer's attention after it. */
export type WorkflowRunsReviewResult = {
  reviewed: number;
  remaining: number;
  /** Remaining runs with items to review. */
  remainingCandidates: number;
  /** Remaining runs with metadata failures to retry. */
  remainingMetadata: number;
};

export type LocalCandidateCleanupResult = {
  runId: number;
  candidateId: number;
  action: string;
  status: string;
  deleted: number;
  marked: number;
  failed: number;
  failures: string[];
};

export type WorkflowDefinition = {
  id: number;
  code: string;
  displayName: string;
  description: string;
  definitionJson: string;
  scope: "system" | "user";
  editable: boolean;
  ownerUserId: number | null;
  triggerCount: number;
  createdAt: string;
  updatedAt: string;
};

export type WorkflowPresetParameter = {
  key: string;
  kind:
    | "circle_id"
    | "series_id"
    | "voice_person"
    | "source_ids"
    | "boolean"
    | "select"
    | "integer"
    | "date"
    | "text_template";
  /** Input selects and refreshes a catalog, filter narrows its works, action syncs and tags them. */
  group: "input" | "filter" | "action";
  required: boolean;
  default?: string | number | boolean;
  options?: string[];
  minimum?: number;
  maximum?: number;
  tokens?: string[];
};

/** Existing works a metadata sync covers; an omitted scope is every work with missing metadata. */
export type MetadataSyncOptions = {
  scope: "all" | "circle" | "voice" | "works";
  circleId?: string;
  personId?: number;
  mode: "missing" | "full";
  workCodes?: string[];
  sourceId?: number;
  remoteMetadataFallback?: RemoteMetadataFallbackSettings;
  purchaseBonusAutoLink?: boolean;
};

export type WorkflowPreset = {
  code: string;
  displayName: string;
  description: string;
  target: "circle" | "series" | "voice";
  defaultTagTemplate: string;
  parameters: WorkflowPresetParameter[];
};

export type WorkflowPresetRunResult = {
  runId: number;
  status: string;
  workflowCode: string;
  tagName: string;
  inputs: Record<string, unknown>;
};

export type AvailabilityWatchFamilyMember = {
  code: string;
  /** Empty for a provider-declared edition without its own work. */
  title: string;
  language: string;
  canonical: boolean;
};

export type AvailabilityWatchTarget = {
  id: number;
  workCode: string;
  title: string;
  /** The watched code's cover, or its family original's; empty when none is cached. */
  coverUrl: string;
  state: "monitoring" | "ready" | "error" | "disabled";
  nextCheckAt: string;
  lastCheckedAt: string;
  lastStatus: string;
  /** The server's English reason, for a code this client does not know. */
  lastError: string;
  /** Why the last check or action failed; `watchTargetError` words it. Absent from a server before API level 3. */
  lastErrorCode?: string;
  availableSourceId: number | null;
  /** The family edition the source offered. */
  availableCode: string;
  /** The available source holds the work's files; false for a DLTree source, and absent from a server that asks none. */
  availableHasFiles?: boolean;
  trackRunId: number | null;
  fetchRunId: number | null;
  /** The status of the referenced Track or Fetch run; empty when there is none. */
  trackRunStatus: string;
  fetchRunStatus: string;
  /** The watched code or the edition found has local, cached, or tracked files. */
  inLibrary: boolean;
  /** When the code last entered the pool. */
  addedAt: string;
  /** The watched code's release date; empty when Kikoto does not know it. */
  releaseDate: string;
  /** Empty until the watch has fetched the code's family metadata. */
  family: AvailabilityWatchFamilyMember[];
};

/** A shared schedule the Discover settings hold: whether it runs by itself, how often, and how it last went. */
export type IntervalSchedule = {
  enabled: boolean;
  intervalHours: number;
  nextRunAt: string | null;
  lastRunAt: string | null;
  lastSuccessAt: string | null;
  lastError: string;
  latestRun: { id: number; status: string } | null;
};

export type IntervalSchedulePatch = Partial<Pick<IntervalSchedule, "enabled" | "intervalHours">>;

export type AvailabilityWatch = {
  id: number;
  sourceId: number | null;
  revision: number;
  targets: AvailabilityWatchTarget[];
  /** The watch's own schedule; absent from a server whose subscription refresh checks it. */
  schedule?: IntervalSchedule;
  /** Enabled DLTree sources, which the watch checks beside the remote sources; absent from a server that does not. */
  indexSources?: AvailabilityWatchSource[];
};

/** A source the watch can check. */
export type AvailabilityWatchSource = { id: number; displayName: string };

/** What a Track or Fetch of watched works queued: one bulk run per remote source. */
export type AvailabilityWatchActionResult = {
  runs: { runId: number; sourceId: number; codes: string[] }[];
  /** The targets a run now acts for. */
  queued: number[];
  /** Listed targets that are not available or already have the action running. */
  skipped: number;
};

export type AvailabilityWatchRunResult = {
  runId: number;
  jobId: number;
  status: string;
  targetCount: number;
  checked: number;
  ready: number;
  newlyAvailableCodes: string[];
  readyCodes: string[];
  failures: string[];
};

export type WorkflowTrigger = {
  id: number;
  workflowDefinitionId: number;
  workflowCode: string;
  displayName: string;
  triggerType: string;
  enabled: boolean;
  scheduleJson: string;
  configJson: string;
  nextRunAt: string | null;
  lastRunAt: string | null;
  lastSuccessAt: string | null;
  lastErrorMessage: string;
  createdAt: string;
  updatedAt: string;
};

export type WorkflowNotification = {
  id: number;
  workflowRunId: number;
  type: string;
  status: string;
  workId: number | null;
  fileSourceId: number | null;
  workCode: string;
  message: string;
  createdAt: string;
};

export type WorkflowNotificationsPage = {
  notifications: WorkflowNotification[];
  page: number;
  pageSize: number;
  total: number;
  totalPages: number;
  clearableTotal: number;
};

/** The workflow half of the header bell: runs that need attention and the newest active run. */
export type NotificationAttention = {
  /** Every run needing attention; `runs` lists the newest few. */
  total: number;
  runs: WorkflowRun[];
  /** The queued and running runs; `runningRun` is the newest. */
  running: number;
  runningRun: WorkflowRun | null;
};

/** One entry of the bell's run sections: a run, or the runs of one workflow that one request queued. */
export type BellRun = {
  /** The entry's newest run, or a running one in the running section. */
  run: WorkflowRun;
  runIds: number[];
  /** Every run of the request, whatever its state, and how many of them ended. */
  batchTotal: number;
  batchFinished: number;
  /** The viewer's own notification of `run`, 0 without one. */
  notificationId: number;
};

/** The first few entries of a section; `total` counts them all. */
export type BellRuns = { total: number; items: BellRun[] };

/** One message: a run or batch that succeeded, or news a run brought. */
export type BellNewsItem = {
  id: number;
  runId: number;
  type: string;
  workflowCode: string;
  /** The one work, circle, or source the message is about, or the first of several works. */
  subject: string;
  /** How many runs a batch folds, or how many works the news is about; 0 when not recorded. */
  count: number;
  fileSourceId: number | null;
  createdAt: string;
  unread: boolean;
};

/** The sections of the header bell. */
export type Bell = {
  needsAction: BellRuns;
  running: BellRuns;
  /** `sequence` is the newest message; reading or clearing up to it leaves later ones alone. */
  news: { total: number; unread: number; sequence: number; items: BellNewsItem[] };
};

/** What the header bell shows, as the server decided it. */
export type NotificationSummary = {
  /** Absent before API level 2, which has only the lists below. */
  bell?: Bell;
  /** Undismissed notifications plus runs needing attention. */
  unreadCount: number;
  /** Null for an account without library access. */
  notifications: WorkflowNotificationsPage | null;
  /** Null for an account that cannot list workflow runs. */
  attention: NotificationAttention | null;
};

/** One system workflow's status, from every run the viewer may see. */
export type WorkflowStatus = {
  definitionId: number;
  code: string;
  /** The stages the workflow declares. */
  stageCount: number;
  /** The newest run of any status; null when it never ran. */
  latestRun: WorkflowRun | null;
  /** The run that states the status: the running run, else the newest queued run, else the latest run. */
  currentRun: WorkflowRun | null;
  /** Queued and running runs. */
  activeRuns: number;
  /** The current run ended with candidates or metadata failures still waiting for a decision. */
  needsReview: boolean;
  /** The soonest next run among the enabled interval schedules. */
  nextRunAt: string | null;
};

export type LocalMediaIndexMode = "incremental" | "full";

export type LocalMediaIndexResult = {
  runId: number;
  jobId: number;
  status: string;
  mode: LocalMediaIndexMode;
  existing: boolean;
};

export type SourcePresenceLibrary = "local" | "all";

export type SourcePresenceFilter = "all" | "no_remote_source";

export type SourcePresenceCheckOptions = {
  sourceId: number;
  library: SourcePresenceLibrary;
  filter: SourcePresenceFilter;
  limit: number;
};

export type SourcePresenceCheckResult = {
  runId: number;
  jobId: number;
  status: string;
  existing: boolean;
};

export type LocalScanResult = {
  runId: number;
  jobId: number;
  fileSourceId: number;
  status: string;
  detectedWorks: number;
  scannedFiles: number;
  updatedLocations: number;
  skippedLocations: number;
  newWorkCodes: string[];
  failures: string[];
};

export type DLsiteSyncResult = {
  runId: number;
  jobId: number;
  status: string;
  targetWorks: number;
  syncedWorks: number;
  failedWorks: number;
  failures: string[];
};

async function streamWorkflowRunEvents(
  id: number,
  afterId: number,
  signal: AbortSignal,
  onMessage: (message: WorkflowRunEventStreamMessage) => void,
) {
  const query = afterId > 0 ? `?afterId=${encodeURIComponent(String(afterId))}` : "";
  const ended = await readEventStream(`/api/workflow-runs/${id}/events/stream${query}`, signal, (event) => {
    const payload: unknown = JSON.parse(event.data);
    if (typeof payload !== "object" || payload === null) return;
    if (event.name === "workflow" && "id" in payload) {
      onMessage({ type: "workflow", event: payload as WorkflowEvent });
      return;
    }
    if (event.name !== "tick") return;
    const tick = payload as { status?: unknown; lastEventId?: unknown };
    const message: WorkflowRunEventStreamMessage = {
      type: "tick",
      status: typeof tick.status === "string" ? tick.status : "",
      lastEventId: typeof tick.lastEventId === "number" ? tick.lastEventId : Number(event.id) || 0,
    };
    onMessage(message);
    const status = message.status.trim().toLowerCase();
    // A terminal status ends the run, and with it the stream.
    return status !== "" && status !== "queued" && status !== "running";
  });
  if (ended === "closed") throw new Error("Workflow event stream closed.");
}

// The flat notification list that a server before API level 2 sends instead of
// the bell's sections. The summary and its event stream name the same page.
const bellPageQuery = "page=1&pageSize=50";

/**
 * Follows the server event stream for the header bell: `onNotifications`
 * receives the bell's version when the stream opens and each time it changes.
 * Resolves when the server ends a stream it kept for its lifetime.
 */
async function streamServerEvents(signal: AbortSignal, onNotifications: (version: string) => void) {
  await readEventStream(`/api/events?${bellPageQuery}`, signal, (event) => {
    if (event.name !== "notifications") return;
    const payload: unknown = JSON.parse(event.data);
    if (
      typeof payload === "object" &&
      payload !== null &&
      "version" in payload &&
      typeof payload.version === "string"
    ) {
      onNotifications(payload.version);
    }
  });
}

export const workflowApi = {
  getNotificationSummary: () => getJSON<NotificationSummary>(`/api/notifications/summary?${bellPageQuery}`),
  /** With `batch`, dismisses every notification its entry in the bell folds. */
  dismissNotification: (id: number, batch = false) =>
    deleteJSON<{ ok: boolean }>(`/api/notifications/${id}${batch ? "?batch=true" : ""}`),
  markNotificationsRead: (through: number) =>
    postJSONBody<{ ok: boolean; read: number }>("/api/notifications/read", { through }),
  clearSucceededNotifications: (through = 0) =>
    postJSONBody<{ ok: boolean; dismissed: number }>("/api/notifications/clear-succeeded", { through }),
  listWorkflowDefinitions: () => getJSON<WorkflowDefinition[]>("/api/workflow-definitions"),
  /** The status of the named system workflows, or of every one when none is named. */
  listWorkflowStatuses: (codes: readonly string[] = [], signal?: AbortSignal) =>
    getJSON<{ workflows: WorkflowStatus[] }>(
      `/api/workflow-status${codes.length > 0 ? `?${codes.map((code) => `code=${encodeURIComponent(code)}`).join("&")}` : ""}`,
      signal,
    ).then((response) => response.workflows),
  getAvailabilityWatch: () => getJSON<AvailabilityWatch>("/api/availability-watch"),
  updateAvailabilityWatch: (payload: { sourceId: number | null }) =>
    putJSONBody<AvailabilityWatch>("/api/availability-watch", payload),
  updateAvailabilityWatchSchedule: (patch: IntervalSchedulePatch) =>
    putJSONBody<AvailabilityWatch>("/api/availability-watch/schedule", patch),
  updateAvailabilityWatchTargets: (targetCodes: string[]) =>
    putJSONBody<AvailabilityWatch>("/api/availability-watch/targets", { targetCodes }),
  addAvailabilityWatchTargets: (targetCodes: string[]) =>
    postJSONBody<AvailabilityWatch>("/api/availability-watch/targets", { targetCodes }),
  removeAvailabilityWatchTarget: (id: number) => deleteJSON<{ ok: boolean }>(`/api/availability-watch/targets/${id}`),
  removeAvailabilityWatchTargets: (targetIds: number[]) =>
    postJSONBody<AvailabilityWatch>("/api/availability-watch/targets/remove", { targetIds }),
  /** Removes the listed targets the library has or whose Track or Fetch is done; the others stay. */
  cleanUpAvailabilityWatchTargets: (targetIds: number[]) =>
    postJSONBody<AvailabilityWatch>("/api/availability-watch/targets/clean-up", { targetIds }),
  trackAvailabilityWatchTargets: (targetIds: number[]) =>
    postJSONBody<AvailabilityWatchActionResult>("/api/availability-watch/track", { targetIds }),
  fetchAvailabilityWatchTargets: (targetIds: number[], excludeExtensions: string[]) =>
    postJSONBody<AvailabilityWatchActionResult>("/api/availability-watch/fetch", { targetIds, excludeExtensions }),
  /** Checks the whole pool, or only the listed targets. */
  runAvailabilityWatch: (targetIds: number[] = []) =>
    postJSONBody<AvailabilityWatchRunResult>("/api/availability-watch/run", { targetIds }),
  listWorkflowTriggers: () => getJSON<WorkflowTrigger[]>("/api/workflow-triggers"),
  createWorkflowTrigger: (payload: {
    workflowDefinitionId: number;
    displayName: string;
    triggerType: string;
    enabled: boolean;
    scheduleJson: string;
    configJson: string;
    nextRunAt: string | null;
  }) => postJSONBody<WorkflowTrigger>("/api/workflow-triggers", payload),
  updateWorkflowTrigger: (
    id: number,
    payload: {
      workflowDefinitionId: number;
      displayName: string;
      triggerType: string;
      enabled: boolean;
      scheduleJson: string;
      configJson: string;
      nextRunAt: string | null;
    },
  ) => patchJSONBody<WorkflowTrigger>(`/api/workflow-triggers/${id}`, payload),
  deleteWorkflowTrigger: (id: number) => deleteJSON<{ ok: boolean }>(`/api/workflow-triggers/${id}`),
  listWorkflowRuns: (page = 1, pageSize = 10, view = "running", query = "", workflowCode = "", signal?: AbortSignal) =>
    getJSON<WorkflowRunsPage>(
      `/api/workflow-runs?page=${page}&pageSize=${pageSize}&view=${encodeURIComponent(view)}${query.trim() ? `&q=${encodeURIComponent(query.trim())}` : ""}${workflowCode.trim() ? `&workflowCode=${encodeURIComponent(workflowCode.trim())}` : ""}`,
      signal,
    ),
  getWorkflowRun: (id: number) => getJSON<WorkflowRunDetail>(`/api/workflow-runs/${id}`),
  listWorkflowRunEvents: (id: number, afterId = 0) =>
    getJSON<WorkflowEvent[]>(`/api/workflow-runs/${id}/events${afterId > 0 ? `?afterId=${afterId}` : ""}`),
  streamServerEvents,
  streamWorkflowRunEvents: (
    id: number,
    afterId: number,
    signal: AbortSignal,
    onMessage: (message: WorkflowRunEventStreamMessage) => void,
  ) => streamWorkflowRunEvents(id, afterId, signal, onMessage),
  listWorkflowRunCandidates: (id: number) => getJSON<WorkflowCandidate[]>(`/api/workflow-runs/${id}/candidates`),
  listWorkflowRunFetchFiles: (id: number) =>
    getJSON<{ runId: number; files: FetchFile[] }>(`/api/workflow-runs/${id}/fetch-files`),
  updateWorkflowCandidate: (
    id: number,
    payload: { status: "accepted" | "rejected" | "ignored" | "resolved"; decisionJson?: string },
  ) =>
    patchJSONBody<WorkflowCandidate>(`/api/workflow-candidates/${id}`, {
      status: payload.status,
      decisionJson: payload.decisionJson ?? "{}",
    }),
  cleanupLocalWorkflowCandidate: (
    id: number,
    payload: { action: "mark_unavailable" | "delete_files"; locationIds?: number[] },
  ) => postJSONBody<LocalCandidateCleanupResult>(`/api/workflow-candidates/${id}/local-cleanup`, payload),
  reviewArchivedFetchRoots: (id: number, action: "keep_archived" | "delete_archived", confirm = "") =>
    postJSONBody<{ candidateId: number; status: string; action: string }>(
      `/api/workflow-candidates/${id}/archived-root-review`,
      { action, confirm },
    ),
  cancelWorkflowRun: (id: number) => postJSON<WorkflowRunActionResult>(`/api/workflow-runs/${id}/cancel`),
  retryWorkflowRun: (id: number) => postJSON<WorkflowRunActionResult>(`/api/workflow-runs/${id}/retry`),
  reviewWorkflowRun: (id: number) => postJSON<WorkflowRun>(`/api/workflow-runs/${id}/review`),
  /** Dismisses the listed runs, or every run the viewer can dismiss; the others stay and are counted. */
  reviewWorkflowRuns: (runIds?: number[]) =>
    postJSONBody<WorkflowRunsReviewResult>("/api/workflow-runs/review", runIds ? { runIds } : {}),
  recoverStaleWorkflowRuns: () => postJSON<WorkflowRunActionResult>("/api/workflow-runs/recover-stale"),
  runLocalScan: () => postJSONBody<LocalScanResult>("/api/workflow-runs/local-scan", {}),
  runLocalMediaIndex: (payload: { mode: LocalMediaIndexMode }) =>
    postJSONBody<LocalMediaIndexResult>("/api/workflow-runs/local-media-index", payload),
  runSourcePresenceCheck: (payload: SourcePresenceCheckOptions) =>
    postJSONBody<SourcePresenceCheckResult>("/api/workflow-runs/source-presence-check", payload),
  listWorkflowPresets: () => getJSON<WorkflowPreset[]>("/api/workflow-presets"),
  runWorkflowPreset: (code: string, inputs: Record<string, unknown>) =>
    postJSONBody<WorkflowPresetRunResult>(`/api/workflow-presets/${encodeURIComponent(code)}/runs`, { inputs }),
  recordRemoteBulkRun: (payload: {
    action: "track" | "fetch" | "track_fetch" | "sync" | "sync_fetch" | "save" | "sync_save";
    sourceId: number;
    codes: string[];
  }) =>
    postJSONBody<{
      runId: number;
      sourceId: number;
      action: string;
      codes: string[];
      status: string;
      synced: number;
      fetched: number;
      failed: number;
      failures: string[];
      childRuns: number[];
    }>("/api/workflow-runs/remote-bulk", payload),
  runDLsiteSync: (options?: MetadataSyncOptions) =>
    options
      ? postJSONBody<DLsiteSyncResult>("/api/workflow-runs/dlsite-sync", options)
      : postJSON<DLsiteSyncResult>("/api/workflow-runs/dlsite-sync"),
};
