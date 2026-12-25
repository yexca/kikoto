package httpapi

import (
	"github.com/yexca/kikoto/backend/internal/kikotohelper"
	"github.com/yexca/kikoto/backend/internal/runfailure"
	"github.com/yexca/kikoto/backend/internal/workflow"
)

// The failure codes of this package's typed errors, read by
// runfailure.Classify when one of them stops a run.

func (err *requestError) FailureCode() workflow.FailureCode {
	switch {
	case err == errRemoteWorkNotFound:
		return workflow.FailureSourceNotFound
	case err == errRemoteSourceNotFound, err.code == "source_not_usable":
		return workflow.FailureSourceMisconfigured
	case err.code == "insufficient_disk_space":
		return workflow.FailureDiskFull
	case err.code == "download_limit_exceeded":
		return workflow.FailureDownloadTooLarge
	}
	return ""
}

func (err libraryStorageError) FailureCode() workflow.FailureCode {
	switch err.Code {
	case errFetchLibraryNotConfigured.Code, errFetchPoolRequired.Code:
		return workflow.FailureStorageNotConfigured
	}
	return workflow.FailureStorageOffline
}

func (e remoteDownloadError) FailureCode() workflow.FailureCode {
	return runfailure.ForStatus(e.StatusCode)
}

func (e sourceBackoffError) FailureCode() workflow.FailureCode {
	return workflow.FailureSourceRateLimited
}

func (err remoteOriginReviewError) FailureCode() workflow.FailureCode {
	return workflow.FailureSourceAddressBlocked
}

func (e sourcePresenceCheckInputError) FailureCode() workflow.FailureCode {
	return workflow.FailureSourceMisconfigured
}

func (err workFolderEditConflictError) FailureCode() workflow.FailureCode {
	return workflow.FailureInputChanged
}

func (workFolderEditMergeChangedError) FailureCode() workflow.FailureCode {
	return workflow.FailureInputChanged
}

func (err remoteWorkSaveConflictError) FailureCode() workflow.FailureCode {
	return workflow.FailureInputChanged
}

func (e mediaCleanupTargetConflictError) FailureCode() workflow.FailureCode {
	return workflow.FailureInputChanged
}

// serviceFailureCode names the failure of a run by the code its transcription
// task or translation item stopped with. A code that says nothing about what
// to do, such as audio that could not be decoded, names none.
func serviceFailureCode(code string) workflow.FailureCode {
	switch code {
	case "endpoint_unavailable", kikotohelper.FailureNotReady, kikotohelper.FailureStartFailed,
		kikotohelper.FailureOutOfMemory, kikotohelper.FailureAgreementRequired:
		return workflow.FailureServiceNotReady
	case "upstream_rejected", "upstream_failed", "request_too_large", kikotohelper.FailureUnsupportedLanguagePair:
		return workflow.FailureServiceRejected
	case asrResultUnknown, asrFailureLanguageMismatch, "no_timestamps", "no_speech", "transcript_too_large",
		"invalid_output", "invalid_lyrics_output", "translation_output_too_large":
		return workflow.FailureServiceNoResult
	case "ffmpeg_unavailable":
		return workflow.FailureToolMissing
	case "provider_changed", "policy_changed", "source_changed", "source_unavailable":
		return workflow.FailureInputChanged
	case "permission_changed":
		return workflow.FailurePermissionRevoked
	case "policy_blocked":
		return workflow.FailurePolicyBlocked
	}
	return ""
}
