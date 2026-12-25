import i18n from "@/i18n";
import { ApiError } from "@/lib/apiTransport";
import { SERVER_UNREACHABLE_CODE, isConnectionFailure } from "@/lib/connectionFailure";

export { isConnectionFailure };

/**
 * What a failure means for the viewer, which decides whether trying again can
 * help. The surface that shows it names what failed; this module says why.
 */
export type FailureKind =
  /** The request never reached Kikoto. */
  | "connection"
  /** Signing in is what helps. */
  | "sign-in"
  /** The account may not do this. */
  | "permission"
  /** What was asked for does not exist, or no longer does. */
  | "missing"
  /** Busy, preparing, rate limited, or a disk or source out of reach for now. */
  | "temporary"
  | "failed";

/** A request the client gave up on, as `AbortSignal.timeout` reports it. */
function isTimeout(error: unknown) {
  return error instanceof DOMException && error.name === "TimeoutError";
}

export function failureKind(error: unknown): FailureKind {
  if (isConnectionFailure(error)) return "connection";
  if (isTimeout(error)) return "temporary";
  if (!(error instanceof ApiError)) return "failed";
  if (error.status === 401) return "sign-in";
  if (error.status === 403) return "permission";
  if (error.status === 404) return "missing";
  if (error.retryable || error.status === 429 || error.status === 503) return "temporary";
  return "failed";
}

// Reasons use the stable API classification. The server's own message is a
// diagnostic: it stays in the API diagnostics store, never in the interface.
const reasonKeys: Record<string, string> = {
  [SERVER_UNREACHABLE_CODE]: "failure.connection",
  storage_pool_offline: "libraryOffline.storage_pool_offline",
  library_offline: "libraryOffline.library_offline",
  metadata_tag_hidden: "metadataEntries.hiddenNameConflict",
  database_busy: "errorFeedback.databaseBusy",
  service_model_not_installed: "errorFeedback.serviceModelNotInstalled",
  service_agreement_required: "errorFeedback.llmServiceAgreementRequired",
  llm_unsupported_language_pair: "errorFeedback.llmUnsupportedLanguagePair",
  llm_service_not_ready: "errorFeedback.llmServiceNotReady",
  llm_service_start_failed: "errorFeedback.llmServiceStartFailed",
  llm_service_out_of_memory: "errorFeedback.llmServiceOutOfMemory",
  llm_service_agreement_required: "errorFeedback.llmServiceAgreementRequired",
  lyrics_folder_blocked: "errorFeedback.lyricsFolderBlocked",
  invalid_request: "errorFeedback.invalidRequest",
  invalid_ui_locale: "errors.invalidLanguage",
  authentication_required: "errors.authenticationRequired",
  permission_denied: "errors.permissionDenied",
  demo_read_only: "permissions.demoReadOnly",
  not_found: "errors.notFound",
  entity_not_in_database: "errors.entityNotInDatabase",
  conflict: "errorFeedback.conflict",
  source_not_usable: "errorFeedback.sourceNotUsable",
  index_run_active: "errorFeedback.indexRunActive",
  source_index_incomplete: "errorFeedback.sourceIndexIncomplete",
  scan_depth_too_shallow: "errorFeedback.scanDepthTooShallow",
  save_template_too_deep: "errorFeedback.saveTemplateTooDeep",
  download_limit_exceeded: "errorFeedback.downloadLimitExceeded",
  insufficient_disk_space: "errorFeedback.insufficientDiskSpace",
  unknown_file_size: "errorFeedback.unknownFileSize",
  rate_limited: "errorFeedback.rateLimited",
  upstream_unavailable: "failure.upstream",
  service_unavailable: "failure.temporary",
  internal_error: "failure.server",
};

/** The reason of an error code no entry names, from the status it came with. */
function statusReasonKey(status: number, retryable: boolean) {
  if (status === 401) return "errors.authenticationRequired";
  if (status === 403) return "errors.permissionDenied";
  if (status === 404) return "errors.notFound";
  if (status === 429) return "errorFeedback.rateLimited";
  if (retryable || status === 503) return "failure.temporary";
  if (status >= 500) return "failure.server";
  return "failure.refused";
}

/** Why it failed, in the viewer's language. */
export function failureReason(error: unknown): string {
  if (isConnectionFailure(error)) return i18n.t("failure.connection");
  if (isTimeout(error)) return i18n.t("failure.timeout");
  if (!(error instanceof ApiError)) return i18n.t("failure.unknown");
  return i18n.t(reasonKeys[error.code] ?? statusReasonKey(error.status, error.retryable));
}
