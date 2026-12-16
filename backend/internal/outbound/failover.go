package outbound

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptrace"
	"sync"
	"sync/atomic"
	"time"
)

// failoverCooldown is how long a route that failed to answer stays behind the
// routes that have not, so one unreachable proxy does not add its connect
// timeout to every request.
const failoverCooldown = 30 * time.Second

// FailoverTransport sends each request through the first of several routes,
// such as one policy transport per configured proxy, that answers it. Routes
// are tried in priority order. A request moves to the next route only when the
// previous one produced no response, the failure permits another route,
// the request context is still live, and the request body can be replayed; an
// HTTP error status is an answer and is returned as is. A request that is not
// idempotent, such as a POST to a paid service, moves on only when it was never
// written, so a proxy that drops the connection mid-request cannot make the
// destination receive it twice. An optional fallback
// route is always tried last, after every other route failed. A local DNS
// rejection can only advance to proxies allowed to resolve the host themselves.
type FailoverTransport struct {
	// routes ends with the fallback route when hasFallback is set.
	routes      []http.RoundTripper
	hasFallback bool
	now         func() time.Time

	mu          sync.Mutex
	failedUntil []time.Time
}

// NewFailoverTransport returns a transport over routes in priority order. A
// single route is returned unchanged.
func NewFailoverTransport(routes ...http.RoundTripper) http.RoundTripper {
	if len(routes) == 1 {
		return routes[0]
	}
	return &FailoverTransport{
		routes:      append([]http.RoundTripper(nil), routes...),
		now:         time.Now,
		failedUntil: make([]time.Time, len(routes)),
	}
}

// NewFailoverTransportWithFallback returns a transport over routes in priority
// order that tries fallback only after every route failed. The fallback never
// enters the cooldown order, so it cannot move ahead of a recovered route.
func NewFailoverTransportWithFallback(fallback http.RoundTripper, routes ...http.RoundTripper) http.RoundTripper {
	all := append(append([]http.RoundTripper(nil), routes...), fallback)
	return &FailoverTransport{
		routes:      all,
		hasFallback: true,
		now:         time.Now,
		failedUntil: make([]time.Time, len(all)),
	}
}

func (t *FailoverTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	if len(t.routes) == 0 {
		if request.Body != nil {
			_ = request.Body.Close()
		}
		return nil, violation("outbound failover has no routes")
	}
	var lastErr error
	var dnsErr error
	idempotent := isIdempotent(request)
	for _, index := range t.order() {
		route := t.routes[index]
		if dnsErr != nil {
			policyRoute, ok := route.(*policyTransport)
			if !ok || !policyRoute.policy.proxyResolvesHost(request.URL.Hostname()) {
				continue
			}
		}
		current := request
		if lastErr != nil || dnsErr != nil {
			replay, ok := replayRequest(request)
			if !ok {
				break
			}
			current = replay
		}
		var written atomic.Bool
		if !idempotent {
			current = current.WithContext(httptrace.WithClientTrace(current.Context(), &httptrace.ClientTrace{
				WroteHeaders: func() { written.Store(true) },
			}))
		}
		response, err := route.RoundTrip(current)
		if err == nil {
			t.mark(index, time.Time{})
			return response, nil
		}
		if request.Context().Err() != nil {
			lastErr = err
			break
		}
		if errors.Is(err, ErrPolicyViolation) {
			if _, ok := errors.AsType[localDestinationDNSError](err); ok && !written.Load() {
				dnsErr = err
				continue
			}
			return nil, err
		}
		lastErr = err
		t.mark(index, t.now().Add(failoverCooldown))
		if written.Load() {
			break
		}
	}
	if lastErr == nil {
		return nil, dnsErr
	}
	if dnsErr != nil {
		return nil, failoverRouteError{cause: lastErr, dns: dnsErr}
	}
	return nil, lastErr
}

// The route failure drives error classification. The rejected local DNS
// answer is diagnostic context for a different route.
type failoverRouteError struct {
	cause error
	dns   error
}

func (err failoverRouteError) Error() string {
	return fmt.Sprintf("%v (another route rejected local DNS: %v)", err.cause, err.dns)
}

func (err failoverRouteError) Unwrap() error { return err.cause }

// url.Error checks Timeout on its immediate cause.
func (err failoverRouteError) Timeout() bool {
	timeout, ok := errors.AsType[interface {
		error
		Timeout() bool
	}](err.cause)
	return ok && timeout.Timeout()
}

// CloseIdleConnections closes idle connections on every route.
func (t *FailoverTransport) CloseIdleConnections() {
	for _, route := range t.routes {
		if closer, ok := route.(interface{ CloseIdleConnections() }); ok {
			closer.CloseIdleConnections()
		}
	}
}

// order lists routes that are not cooling down first, each group in priority
// order, so every route is still attempted when all of them failed recently.
// A fallback route always comes last.
func (t *FailoverTransport) order() []int {
	now := t.now()
	primary := len(t.routes)
	if t.hasFallback {
		primary--
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	ready := make([]int, 0, len(t.routes))
	cooling := make([]int, 0, len(t.routes))
	for index := range primary {
		if t.failedUntil[index].After(now) {
			cooling = append(cooling, index)
		} else {
			ready = append(ready, index)
		}
	}
	order := append(ready, cooling...)
	if t.hasFallback {
		order = append(order, primary)
	}
	return order
}

func (t *FailoverTransport) mark(index int, until time.Time) {
	t.mu.Lock()
	t.failedUntil[index] = until
	t.mu.Unlock()
}

// isIdempotent reports whether sending request twice has the effect of sending
// it once, as net/http judges it for its own retries.
func isIdempotent(request *http.Request) bool {
	switch request.Method {
	case "", http.MethodGet, http.MethodHead, http.MethodOptions, http.MethodTrace, http.MethodPut, http.MethodDelete:
		return true
	}
	_, keyed := request.Header["Idempotency-Key"]
	_, xKeyed := request.Header["X-Idempotency-Key"]
	return keyed || xKeyed
}

func replayRequest(request *http.Request) (*http.Request, bool) {
	replay := request.Clone(request.Context())
	if request.Body == nil || request.Body == http.NoBody {
		return replay, true
	}
	if request.GetBody == nil {
		return nil, false
	}
	body, err := request.GetBody()
	if err != nil {
		return nil, false
	}
	replay.Body = body
	return replay, true
}
