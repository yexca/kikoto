package workflow

import (
	"context"
	"database/sql"
	"errors"
)

// FailureCode is the stable reason a run failed or finished partial. Clients
// translate it, so a released code keeps its meaning. It holds no path,
// address, or upstream text. Empty means the reason is not known: a code comes
// from the type of the error that stopped the run, never from its message.
type FailureCode string

const (
	// FailureSourceUnreachable: a provider or source did not answer.
	FailureSourceUnreachable FailureCode = "source_unreachable"
	// FailureSourceError: it answered with a server error or a broken body.
	FailureSourceError FailureCode = "source_error"
	// FailureSourceAccessDenied: it refused the sign-in or the client.
	FailureSourceAccessDenied FailureCode = "source_access_denied"
	// FailureSourceNotFound: it does not have the requested work or file.
	FailureSourceNotFound FailureCode = "source_not_found"
	// FailureSourceRateLimited: it asked Kikoto to send fewer requests.
	FailureSourceRateLimited FailureCode = "source_rate_limited"
	// FailureSourceMisconfigured: the source is disabled, removed, or changed,
	// or its settings cannot serve the run.
	FailureSourceMisconfigured FailureCode = "source_misconfigured"
	// FailureSourceAddressBlocked: the outbound policy refused an address the
	// source uses.
	FailureSourceAddressBlocked FailureCode = "source_address_blocked"
	// FailureDownloadTooLarge: a file is above the remote download limit.
	FailureDownloadTooLarge FailureCode = "download_too_large"

	// FailureDiskFull: a volume has too little free space.
	FailureDiskFull FailureCode = "disk_full"
	// FailureStorageOffline: the library, a pool, or the record root is not
	// mounted.
	FailureStorageOffline FailureCode = "storage_offline"
	// FailureStorageAccessDenied: Kikoto cannot read or write a folder.
	FailureStorageAccessDenied FailureCode = "storage_access_denied"
	// FailureStorageNotConfigured: no library or Fetch pool is set up.
	FailureStorageNotConfigured FailureCode = "storage_not_configured"

	// FailureServiceNotReady: the translation or transcription service cannot
	// be reached or has no model ready.
	FailureServiceNotReady FailureCode = "service_not_ready"
	// FailureServiceRejected: that service refused the request.
	FailureServiceRejected FailureCode = "service_rejected"
	// FailureServiceNoResult: that service returned nothing usable.
	FailureServiceNoResult FailureCode = "service_no_result"

	// FailureToolMissing: FFmpeg or ffprobe is not available.
	FailureToolMissing FailureCode = "tool_missing"
	// FailureInputChanged: the files or settings the run was started with
	// changed before it used them.
	FailureInputChanged FailureCode = "input_changed"
	// FailurePermissionRevoked: the requester's account or permission is gone.
	FailurePermissionRevoked FailureCode = "permission_revoked"
	// FailurePolicyBlocked: the content policy does not allow the request.
	FailurePolicyBlocked FailureCode = "policy_blocked"
	// FailureDatabaseBusy: another write kept the database locked.
	FailureDatabaseBusy FailureCode = "database_busy"
	// FailureInterrupted: the run stopped without an outcome, as after a
	// restart it could not resume from.
	FailureInterrupted FailureCode = "interrupted"
	// FailureInternalError: Kikoto itself stopped the run unexpectedly.
	FailureInternalError FailureCode = "internal_error"
)

// A CodedFailure is an error that knows its own failure code. An empty code
// leaves the reason to what the error wraps.
type CodedFailure interface {
	error
	FailureCode() FailureCode
}

type codedFailure struct {
	code    FailureCode
	message string
}

func (err *codedFailure) Error() string { return err.message }

func (err *codedFailure) FailureCode() FailureCode { return err.code }

// NewCodedFailure returns a sentinel error that carries its failure code.
func NewCodedFailure(code FailureCode, message string) error {
	return &codedFailure{code: code, message: message}
}

// CodeOf returns the code err declares itself, or the first one an error it
// wraps declares. It is empty when none does.
func CodeOf(err error) FailureCode {
	for err != nil {
		var coded CodedFailure
		if !errors.As(err, &coded) {
			return ""
		}
		if code := coded.FailureCode(); code != "" {
			return code
		}
		err = errors.Unwrap(coded)
	}
	return ""
}

// FailureTally finds the one reason of a run whose items failed on their own.
type FailureTally struct {
	code    FailureCode
	count   int
	mixed   bool
	stopped bool
}

// Add counts one failed item. An empty code is an item whose reason is not
// known.
func (tally *FailureTally) Add(code FailureCode) {
	tally.mixed = tally.mixed || code == "" || (tally.count > 0 && tally.code != code)
	tally.code = code
	tally.count++
}

// Merge counts the failed items of other.
func (tally *FailureTally) Merge(other FailureTally) {
	if other.count == 0 {
		return
	}
	tally.mixed = tally.mixed || other.mixed || (tally.count > 0 && tally.code != other.code)
	tally.code = other.code
	tally.count += other.count
}

// Stop records the failure that ended the run early. It is the run's reason
// whatever items failed before it.
func (tally *FailureTally) Stop(code FailureCode) { tally.code, tally.stopped = code, true }

// Count is the number of failed items.
func (tally FailureTally) Count() int { return tally.count }

// Code is the reason all of the run's failures share. It is empty when they
// differ, when one is not known, or when the run has more failures than were
// counted, as after it resumed from a checkpoint.
func (tally FailureTally) Code(failures int) FailureCode {
	if tally.stopped {
		return tally.code
	}
	if tally.mixed || tally.count == 0 || tally.count < failures {
		return ""
	}
	return tally.code
}

// SetRunFailure records the reason of a run inserted already finished, such as
// a Demo example. FinishJobTx records it for a run whose job ends.
func SetRunFailure(ctx context.Context, tx *sql.Tx, runID int64, code FailureCode) error {
	_, err := tx.ExecContext(ctx, "UPDATE workflow_run SET failure_code = ? WHERE id = ?", string(code), runID)
	return err
}
