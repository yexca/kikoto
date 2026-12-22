package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net"

	"github.com/yexca/kikoto/backend/internal/kikoeru"
)

// voiceRemoteSourceErrorStatus names a failed catalog read for a source's
// status: a public code and message that hold nothing the source answered.
func voiceRemoteSourceErrorStatus(err error, ctxErr error) (string, string) {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctxErr, context.DeadlineExceeded) {
		return "timeout", "Remote source timed out."
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return "timeout", "Remote source timed out."
	}
	var syntaxErr *json.SyntaxError
	if errors.As(err, &syntaxErr) {
		return "invalid_response", "Remote source returned an invalid response."
	}
	var typeErr *json.UnmarshalTypeError
	if errors.As(err, &typeErr) {
		return "invalid_response", "Remote source returned an invalid response."
	}
	if errors.Is(err, kikoeru.ErrNotConfigured) {
		return "misconfigured", "Remote source API endpoint is not configured."
	}
	var statusErr kikoeru.StatusError
	if errors.As(err, &statusErr) || remoteSourceUnreachable(err) {
		return "unavailable", "Remote source is unavailable."
	}
	return "error", "Remote source is unavailable."
}

// remoteSourceUnreachable reports a request that never reached the source: its
// name did not resolve, or no connection was made, directly or through a
// SOCKS proxy.
func remoteSourceUnreachable(err error) bool {
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		return true
	}
	var opErr *net.OpError
	return errors.As(err, &opErr) && (opErr.Op == "dial" || opErr.Op == "socks connect")
}
