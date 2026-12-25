// Package runfailure turns the typed errors of Kikoto's clients, storage, and
// database into the failure code of the workflow run they stopped.
package runfailure

import (
	"context"
	"errors"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"syscall"

	"github.com/yexca/kikoto/backend/internal/dlsite"
	"github.com/yexca/kikoto/backend/internal/dltree"
	"github.com/yexca/kikoto/backend/internal/download"
	"github.com/yexca/kikoto/backend/internal/filesource"
	"github.com/yexca/kikoto/backend/internal/kikoeru"
	"github.com/yexca/kikoto/backend/internal/openlist"
	"github.com/yexca/kikoto/backend/internal/outbound"
	"github.com/yexca/kikoto/backend/internal/panicguard"
	"github.com/yexca/kikoto/backend/internal/record"
	"github.com/yexca/kikoto/backend/internal/sqlutil"
	"github.com/yexca/kikoto/backend/internal/storage"
	"github.com/yexca/kikoto/backend/internal/workflow"
)

// Classify names why err stopped a run, or a part of it, from the types err
// wraps. It is empty when they do not say, and for a cancellation, which is
// not a failure of the run's own. Requests to a translation or transcription
// service do not belong here: their network errors would read as a source's.
func Classify(err error) workflow.FailureCode {
	if err == nil || errors.Is(err, context.Canceled) {
		return ""
	}
	if code := workflow.CodeOf(err); code != "" {
		return code
	}
	for _, classify := range []func(error) workflow.FailureCode{classifyStorage, classifyDatabaseError, classifySource, classifyRequest} {
		if code := classify(err); code != "" {
			return code
		}
	}
	if errors.Is(err, panicguard.ErrPanicked) {
		return workflow.FailureInternalError
	}
	return ""
}

// ClassifySource is Classify for a request to a source as a whole, such as its
// health or its catalog: such an answer of 404 is about the source's address,
// not about a missing work.
func ClassifySource(err error) workflow.FailureCode {
	if code := Classify(err); code != workflow.FailureSourceNotFound {
		return code
	}
	return workflow.FailureSourceError
}

func classifyStorage(err error) workflow.FailureCode {
	switch {
	case errors.Is(err, syscall.ENOSPC), errors.Is(err, syscall.EDQUOT):
		return workflow.FailureDiskFull
	case errors.Is(err, fs.ErrPermission), errors.Is(err, syscall.EROFS):
		return workflow.FailureStorageAccessDenied
	case errors.Is(err, record.ErrRootOffline), errors.Is(err, record.ErrRootPathMissing):
		return workflow.FailureStorageOffline
	case errors.Is(err, record.ErrProbeUnavailable):
		return workflow.FailureToolMissing
	}
	return ""
}

func classifyDatabaseError(err error) workflow.FailureCode {
	switch {
	case storage.IsFullError(err):
		return workflow.FailureDiskFull
	case storage.IsBusyError(err), errors.Is(err, sqlutil.ErrWriterBusy):
		return workflow.FailureDatabaseBusy
	}
	return ""
}

// classifySource reads what a provider or source answered.
func classifySource(err error) workflow.FailureCode {
	switch {
	case dlsite.IsRateLimited(err), errors.Is(err, openlist.ErrRateLimited):
		return workflow.FailureSourceRateLimited
	case errors.Is(err, dlsite.ErrNoProduct), errors.Is(err, kikoeru.ErrWorkNotFound), openlist.IsNotFound(err):
		return workflow.FailureSourceNotFound
	case errors.Is(err, kikoeru.ErrAccountUnauthorized):
		return workflow.FailureSourceAccessDenied
	case errors.Is(err, kikoeru.ErrNotConfigured), errors.Is(err, filesource.ErrUnreadableSettings),
		errors.Is(err, dltree.ErrUnsupportedAPI), errors.Is(err, dltree.ErrSourceChanged), errors.Is(err, openlist.ErrSettingsChanged):
		return workflow.FailureSourceMisconfigured
	case errors.Is(err, download.ErrLimitExceeded):
		return workflow.FailureDownloadTooLarge
	case errors.Is(err, openlist.ErrRedirect), errors.Is(err, dltree.ErrRedirect), errors.Is(err, openlist.ErrResponseTooLarge),
		errors.Is(err, dltree.ErrResponseTooLarge), errors.Is(err, kikoeru.ErrResponseTooLarge), errors.Is(err, download.ErrSizeMismatch):
		return workflow.FailureSourceError
	}
	if kind, _ := openlist.ClassifyError(err); kind == openlist.ErrorUnauthorized || kind == openlist.ErrorForbidden {
		return workflow.FailureSourceAccessDenied
	}
	return ForStatus(statusOf(err))
}

func statusOf(err error) int {
	var dlsiteErr dlsite.HTTPStatusError
	var kikoeruErr kikoeru.StatusError
	var openlistStatus openlist.StatusError
	var openlistAnswer *openlist.APIError
	var dltreeErr *dltree.APIError
	switch {
	case errors.As(err, &dlsiteErr):
		return dlsiteErr.StatusCode
	case errors.As(err, &kikoeruErr):
		return kikoeruErr.Code
	case errors.As(err, &openlistStatus):
		return openlistStatus.Code
	case errors.As(err, &openlistAnswer):
		return openlistAnswer.Code
	case errors.As(err, &dltreeErr):
		return dltreeErr.Status
	}
	return 0
}

// ForStatus names the failure an HTTP answer of a source stands for.
func ForStatus(status int) workflow.FailureCode {
	switch {
	case status == http.StatusUnauthorized, status == http.StatusForbidden:
		return workflow.FailureSourceAccessDenied
	case status == http.StatusNotFound, status == http.StatusGone:
		return workflow.FailureSourceNotFound
	case status == http.StatusTooManyRequests:
		return workflow.FailureSourceRateLimited
	case status >= 500:
		return workflow.FailureSourceError
	}
	return ""
}

// classifyRequest reads a request that got no answer.
func classifyRequest(err error) workflow.FailureCode {
	if errors.Is(err, outbound.ErrPolicyViolation) {
		return workflow.FailureSourceAddressBlocked
	}
	var urlErr *url.Error
	var dnsErr *net.DNSError
	var opErr *net.OpError
	if dlsite.IsUnreachable(err) || errors.Is(err, outbound.ErrResponseReadTimeout) ||
		errors.As(err, &urlErr) || errors.As(err, &dnsErr) || errors.As(err, &opErr) {
		return workflow.FailureSourceUnreachable
	}
	return ""
}
