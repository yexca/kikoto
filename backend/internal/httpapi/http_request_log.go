package httpapi

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"io"
	"log/slog"
	"net/http"
	"sync/atomic"
	"time"
)

// requestIDHeader names a request in its response, so a user can quote it
// against the server log. The id is always generated here; one sent by the
// client is never read.
const requestIDHeader = "X-Kikoto-Request-Id"

// slowResponseThreshold is how long an API request may take to begin its
// response before it is logged as slow.
const slowResponseThreshold = 5 * time.Second

// routeSlowResponseThresholds raises the slow-response threshold of the routes
// that are slow by design. Those registered with handleSlowFirstResponse are
// slow only past the budget that bounds the others, and a throttled sign-in
// waits on purpose, so its delay is allowed for.
func routeSlowResponseThresholds(slowFirstResponsePatterns map[string]bool) map[string]time.Duration {
	thresholds := map[string]time.Duration{
		"POST /api/auth/login": slowResponseThreshold + loginAccountDelayPolicy.MaxDelay,
	}
	for pattern := range slowFirstResponsePatterns {
		thresholds[pattern] = apiFirstResponseBudget
	}
	return thresholds
}

// requestLogWriter carries what a log line needs to name its request, and
// notes when and with what status the response began.
//
// Log lines name the request by method and registered route pattern only. The
// URL, query, headers, body and path values can hold media tickets, tokens,
// search text and file paths, so none of them are logged.
type requestLogWriter struct {
	http.ResponseWriter
	mux     *http.ServeMux
	request *http.Request
	id      string
	start   time.Time
	// threshold is the slow-response threshold of most routes, and
	// routeThresholds raises it for the patterns that are slow by design.
	threshold       time.Duration
	routeThresholds map[string]time.Duration
	// status is zero until the response begins.
	status int
	// reported is set once a warning or error line names this request, so the
	// slow-response warning does not repeat it.
	reported atomic.Bool
}

// withRequestLog gives each request an id, returns it in requestIDHeader, and
// warns about a request that is slow to begin its response or that ends with
// a server error nothing else logged. Only the time to
// the first response counts, so playback and event streams are not slow for
// staying open.
func withRequestLog(next http.Handler, mux *http.ServeMux, threshold time.Duration, routeThresholds map[string]time.Duration) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		logged := &requestLogWriter{
			ResponseWriter: w, mux: mux, request: r, id: newRequestID(), start: time.Now(),
			threshold: threshold, routeThresholds: routeThresholds,
		}
		w.Header().Set(requestIDHeader, logged.id)
		next.ServeHTTP(logged, r)
		// A handler that wrote nothing answers 200 as it returns.
		logged.began(http.StatusOK)
		logged.ended()
	})
}

func newRequestID() string {
	var raw [8]byte
	_, _ = rand.Read(raw[:])
	return hex.EncodeToString(raw[:])
}

// requestLogOf finds the request's log writer under any later wrappers, or
// nil for a writer that did not come through withRequestLog.
func requestLogOf(w http.ResponseWriter) *requestLogWriter {
	for w != nil {
		if logged, ok := w.(*requestLogWriter); ok {
			return logged
		}
		wrapper, ok := w.(interface{ Unwrap() http.ResponseWriter })
		if !ok {
			return nil
		}
		w = wrapper.Unwrap()
	}
	return nil
}

// logRequestFailure records why a request failed, naming the request when w
// came through withRequestLog. status is the one it is being answered with, or
// zero when that is not decided yet or was already sent. details are further
// attributes, such as the id of what the request worked on.
func logRequestFailure(w http.ResponseWriter, level slog.Level, message string, status int, err error, details ...any) {
	var attrs []any
	if logged := requestLogOf(w); logged != nil {
		// A response that already began keeps the status it sent.
		if logged.status != 0 {
			status = logged.status
		}
		logged.reported.Store(true)
		attrs = append(logged.attrs(status), "duration", time.Since(logged.start))
	}
	slog.Log(context.Background(), level, message, append(append(attrs, details...), "error", err)...)
}

func (w *requestLogWriter) pattern() string {
	_, pattern := w.mux.Handler(w.request)
	return pattern
}

func (w *requestLogWriter) attrs(status int) []any {
	attrs := []any{"method", w.request.Method, "pattern", w.pattern(), "request_id", w.id}
	if status != 0 {
		attrs = append(attrs, "status", status)
	}
	return attrs
}

// ended warns about a server error no other line explained. A 503 is left
// out: refusals such as a busy encoder or a stopping server answer with it on
// purpose, and a handler that answers it for a failure logs that failure.
func (w *requestLogWriter) ended() {
	if w.status < http.StatusInternalServerError || w.status == http.StatusServiceUnavailable {
		return
	}
	if w.reported.CompareAndSwap(false, true) {
		slog.Warn("http request answered with a server error", append(w.attrs(w.status), "duration", time.Since(w.start))...)
	}
}

// began notes the first response and warns when it was slow.
func (w *requestLogWriter) began(status int) {
	if w.status != 0 {
		return
	}
	w.status = status
	elapsed := time.Since(w.start)
	if elapsed < w.threshold || elapsed < w.routeThresholds[w.pattern()] {
		return
	}
	if w.reported.CompareAndSwap(false, true) {
		slog.Warn("slow http request", append(w.attrs(status), "duration", elapsed)...)
	}
}

func (w *requestLogWriter) WriteHeader(status int) {
	// Informational responses do not begin the response.
	if status >= http.StatusOK || status == http.StatusSwitchingProtocols {
		w.began(status)
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *requestLogWriter) Write(data []byte) (int, error) {
	w.began(http.StatusOK)
	return w.ResponseWriter.Write(data)
}

func (w *requestLogWriter) Flush() {
	w.began(http.StatusOK)
	if flusher, ok := w.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

func (w *requestLogWriter) ReadFrom(source io.Reader) (int64, error) {
	w.began(http.StatusOK)
	if readerFrom, ok := w.ResponseWriter.(io.ReaderFrom); ok {
		return readerFrom.ReadFrom(source)
	}
	return io.Copy(writerOnly{w}, source)
}

func (w *requestLogWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}
