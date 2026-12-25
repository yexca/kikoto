package runfailure

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/url"
	"syscall"
	"testing"

	"github.com/yexca/kikoto/backend/internal/dlsite"
	"github.com/yexca/kikoto/backend/internal/kikoeru"
	"github.com/yexca/kikoto/backend/internal/openlist"
	"github.com/yexca/kikoto/backend/internal/outbound"
	"github.com/yexca/kikoto/backend/internal/record"
	"github.com/yexca/kikoto/backend/internal/workflow"
)

// A run's reason is read from the types an error wraps. An error whose text
// names a reason but whose type does not stays without one.
func TestClassifyReadsErrorTypesOnly(t *testing.T) {
	request := func(cause error) error {
		return &url.Error{Op: "Get", URL: "https://media.example.invalid/works", Err: cause}
	}
	for name, test := range map[string]struct {
		err  error
		want workflow.FailureCode
	}{
		"no answer":               {request(&net.OpError{Op: "dial", Err: syscall.ECONNREFUSED}), workflow.FailureSourceUnreachable},
		"provider error":          {fmt.Errorf("sync: %w", dlsite.HTTPStatusError{StatusCode: 503}), workflow.FailureSourceError},
		"provider refusal":        {dlsite.HTTPStatusError{StatusCode: 403}, workflow.FailureSourceAccessDenied},
		"expired sign-in":         {fmt.Errorf("list works: %w", kikoeru.ErrAccountUnauthorized), workflow.FailureSourceAccessDenied},
		"source refusal":          {kikoeru.StatusError{Code: 401}, workflow.FailureSourceAccessDenied},
		"rate limit":              {fmt.Errorf("read folder: %w", openlist.ErrRateLimited), workflow.FailureSourceRateLimited},
		"missing product":         {fmt.Errorf("fetch: %w", dlsite.ErrNoProduct), workflow.FailureSourceNotFound},
		"refused address":         {request(outbound.ErrPolicyViolation), workflow.FailureSourceAddressBlocked},
		"full disk":               {&fs.PathError{Op: "write", Path: "example", Err: syscall.ENOSPC}, workflow.FailureDiskFull},
		"unreadable folder":       {&fs.PathError{Op: "open", Path: "example", Err: fs.ErrPermission}, workflow.FailureStorageAccessDenied},
		"unmounted record root":   {fmt.Errorf("scan: %w", record.ErrRootOffline), workflow.FailureStorageOffline},
		"declared by its error":   {fmt.Errorf("job: %w", workflow.NewCodedFailure(workflow.FailureToolMissing, "example")), workflow.FailureToolMissing},
		"cancelled request":       {request(context.Canceled), ""},
		"reason only in its text": {errors.New("HTTP 429: connection refused, no space left on device"), ""},
		"no error":                {nil, ""},
	} {
		if got := Classify(test.err); got != test.want {
			t.Errorf("%s = %q, want %q", name, got, test.want)
		}
	}
	if got := ClassifySource(kikoeru.StatusError{Code: 404}); got != workflow.FailureSourceError {
		t.Errorf("404 for a source's catalog = %q, want %q", got, workflow.FailureSourceError)
	}
}
