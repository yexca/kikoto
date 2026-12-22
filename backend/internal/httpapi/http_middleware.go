package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"reflect"
	"strings"

	"github.com/yexca/kikoto/backend/internal/library"
	"github.com/yexca/kikoto/backend/internal/storage"
)

const maxJSONRequestBytes int64 = 1 << 20

func writeJSON(w http.ResponseWriter, status int, value any) {
	if status >= http.StatusBadRequest {
		value = normalizeErrorResponse(status, value)
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func normalizeErrorResponse(status int, value any) any {
	var response map[string]any
	switch typed := value.(type) {
	case map[string]string:
		response = make(map[string]any, len(typed)+2)
		for key, item := range typed {
			response[key] = item
		}
	case map[string]any:
		response = make(map[string]any, len(typed)+2)
		for key, item := range typed {
			response[key] = item
		}
	default:
		return value
	}
	if _, ok := response["error"]; !ok {
		return value
	}
	code, retryable := defaultErrorClassification(status)
	if _, ok := response["code"]; !ok {
		response["code"] = code
	}
	if _, ok := response["retryable"]; !ok {
		response["retryable"] = retryable
	}
	return response
}

func defaultErrorClassification(status int) (string, bool) {
	switch status {
	case http.StatusBadRequest, http.StatusRequestEntityTooLarge, http.StatusUnprocessableEntity:
		return "invalid_request", false
	case http.StatusUnauthorized:
		return "authentication_required", false
	case http.StatusForbidden:
		return "permission_denied", false
	case http.StatusNotFound:
		return "not_found", false
	case http.StatusConflict:
		return "conflict", false
	case http.StatusTooManyRequests:
		return "rate_limited", true
	case http.StatusBadGateway:
		return "upstream_unavailable", true
	case http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return "service_unavailable", true
	default:
		return "internal_error", false
	}
}

func writeError(w http.ResponseWriter, err error) {
	if writeRequestError(w, err) || writeLibraryStorageError(w, err) {
		return
	}
	if errors.Is(err, library.ErrRecommendationNotReady) {
		writeAPIError(w, http.StatusServiceUnavailable, "recommendation_preparing", "recommendations are preparing; please retry", true)
		return
	}
	if errors.Is(err, library.ErrRecommendationBusy) {
		writeAPIError(w, http.StatusServiceUnavailable, "service_unavailable", "recommendations are busy; please retry", true)
		return
	}
	// A cancelled request context means the client left or the request used
	// its first-response budget, typically while waiting for a database
	// connection. Either way the work can be retried.
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		logRequestFailure(w, slog.LevelWarn, "http request interrupted", http.StatusServiceUnavailable, err)
		writeAPIError(w, http.StatusServiceUnavailable, "service_unavailable", "request did not complete in time; please retry", true)
		return
	}
	if isDatabaseBusyError(err) {
		logRequestFailure(w, slog.LevelError, "http request failed", http.StatusServiceUnavailable, err)
		writeAPIError(w, http.StatusServiceUnavailable, "database_busy", "database is busy; please retry", true)
		return
	}
	logRequestFailure(w, slog.LevelError, "http request failed", http.StatusInternalServerError, err)
	writeAPIError(w, http.StatusInternalServerError, "internal_error", "internal server error", false)
}

// writeUpstreamError answers a failed remote-source operation. A request the
// caller got wrong keeps its own 4xx and a busy database its 503; anything else
// is reported as the source failing to answer.
func writeUpstreamError(w http.ResponseWriter, err error) {
	if writeRequestError(w, err) {
		return
	}
	if isDatabaseBusyError(err) {
		writeError(w, err)
		return
	}
	logRequestFailure(w, slog.LevelError, "upstream request failed", http.StatusBadGateway, err)
	writeAPIError(w, http.StatusBadGateway, "upstream_unavailable", "remote source request failed", true)
}

// writeAPIError answers with the shared error shape: a public message, a
// stable code, and whether retrying can succeed. Every error response in this
// package goes through it or writeAPIErrorDetails; scripts/check-api-errors.go
// rejects ad-hoc {"error": ...} maps. The message must not carry a local path,
// a private endpoint, a credential, or upstream detail.
func writeAPIError(w http.ResponseWriter, status int, code string, message string, retryable bool) {
	writeAPIErrorDetails(w, status, code, message, retryable, nil)
}

// writeAPIFailure is writeAPIError for a request that failed on err. The cause
// goes to the server log only, named by the request, with details as further
// attributes.
func writeAPIFailure(w http.ResponseWriter, err error, status int, code string, message string, retryable bool, details ...any) {
	level, line := slog.LevelError, "http request failed"
	switch {
	case errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded):
		level, line = slog.LevelWarn, "http request interrupted"
	case status == http.StatusBadGateway:
		line = "upstream request failed"
	}
	logRequestFailure(w, level, line, status, err, details...)
	writeAPIError(w, status, code, message, retryable)
}

// writeAPIErrorDetails answers with the shared error shape plus fields that
// tell the client more about the refusal, such as the permission it lacks.
// details cannot replace error, code, or retryable.
func writeAPIErrorDetails(w http.ResponseWriter, status int, code string, message string, retryable bool, details map[string]any) {
	body := make(map[string]any, len(details)+3)
	for key, value := range details {
		body[key] = value
	}
	body["error"] = message
	body["code"] = code
	body["retryable"] = retryable
	writeJSON(w, status, body)
}

// jsonBodyErrorMessage describes why a JSON request body could not be decoded.
// A value of the wrong type names the field it was sent for, so the caller can
// tell which input to correct; anything else is a malformed body.
func jsonBodyErrorMessage(err error) string {
	var typeErr *json.UnmarshalTypeError
	if errors.As(err, &typeErr) && typeErr.Field != "" {
		switch typeErr.Type.Kind() {
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
			reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
			return typeErr.Field + " must be a whole number"
		case reflect.Float32, reflect.Float64:
			return typeErr.Field + " must be a number"
		case reflect.Bool:
			return typeErr.Field + " must be true or false"
		case reflect.String:
			return typeErr.Field + " must be text"
		default:
			return typeErr.Field + " has the wrong type"
		}
	}
	return "invalid JSON body"
}

func isDatabaseBusyError(err error) bool {
	return storage.IsBusyError(err)
}

func mustJSON(value any) string {
	bytes, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	return string(bytes)
}

func limitRequestBody(next http.Handler, maxBytes int64) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Body != nil {
			limit := maxBytes
			// Personal transfers have a separate, explicit 10 MiB file budget.
			// All other mutation routes retain the standard request limit.
			if r.Method == http.MethodPost && (r.URL.Path == "/api/user-data/import" || r.URL.Path == "/api/user-data/import/preview") {
				limit = (10 << 20) + 1024
			}
			// A Kikoeru database upload streams to a temporary file under its
			// own bound; multipart framing adds a little to the file size.
			if r.Method == http.MethodPost && r.URL.Path == kikoeruDatabaseImportPath {
				limit = maxKikoeruDatabaseBytes + (64 << 10)
			}
			if r.ContentLength > limit {
				writeAPIError(w, http.StatusRequestEntityTooLarge, "invalid_request", "request body too large", false)
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, limit)
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) withCORS(next http.Handler) http.Handler {
	allowed := map[string]bool{}
	for _, origin := range s.cfg.AllowedOrigins {
		origin = strings.TrimRight(strings.TrimSpace(origin), "/")
		if origin != "" {
			allowed[origin] = true
		}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := strings.TrimRight(strings.TrimSpace(r.Header.Get("Origin")), "/")
		if origin == "" {
			if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			next.ServeHTTP(w, r)
			return
		}
		if !allowed[origin] && !s.requestOriginMatches(r, origin) && !isMobileAppOrigin(origin) && (!s.cfg.IsDevelopment() || !isLoopbackOrigin(origin)) {
			writeAPIError(w, http.StatusForbidden, "permission_denied", "origin not allowed", false)
			return
		}
		w.Header().Add("Vary", "Origin")
		w.Header().Set("Access-Control-Allow-Origin", origin)
		w.Header().Set("Access-Control-Allow-Credentials", "true")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-Kikoto-Mobile, X-Kikoto-Metadata-Languages")
		w.Header().Set("Access-Control-Allow-Methods", "GET, HEAD, POST, PUT, PATCH, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Expose-Headers", "X-Kikoto-Playback-Delivery, "+requestIDHeader)
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func isMobileAppOrigin(origin string) bool {
	parsed, err := url.Parse(origin)
	if err != nil {
		return false
	}
	if parsed.User != nil || parsed.Path != "" || parsed.RawQuery != "" || parsed.Fragment != "" || parsed.Port() != "" {
		return false
	}
	if !strings.EqualFold(parsed.Hostname(), "localhost") {
		return false
	}
	switch strings.ToLower(parsed.Scheme) {
	case "http", "https", "capacitor":
		return true
	default:
		return false
	}
}

func (s *Server) requestOriginMatches(r *http.Request, origin string) bool {
	parsed, err := url.Parse(origin)
	if err != nil || parsed.Host == "" {
		return false
	}
	return strings.EqualFold(parsed.Host, r.Host) && strings.EqualFold(parsed.Scheme, s.requestScheme(r))
}

// requestScheme is the scheme the browser used to reach Kikoto. Behind a
// reverse proxy that terminates TLS the connection itself is plain HTTP, so
// X-Forwarded-Proto is read, but only from a configured trusted proxy and only
// its nearest value, which that proxy wrote.
func (s *Server) requestScheme(r *http.Request) string {
	if r.TLS != nil {
		return "https"
	}
	if addr, ok := parseRemoteAddr(r.RemoteAddr); ok && s.isTrustedProxy(addr) {
		values := r.Header.Values("X-Forwarded-Proto")
		if len(values) > 0 {
			hops := strings.Split(values[len(values)-1], ",")
			switch proto := strings.ToLower(strings.TrimSpace(hops[len(hops)-1])); proto {
			case "http", "https":
				return proto
			}
		}
	}
	return "http"
}

func isLoopbackOrigin(origin string) bool {
	parsed, err := url.Parse(origin)
	if err != nil {
		return false
	}
	switch strings.ToLower(parsed.Hostname()) {
	case "127.0.0.1", "localhost", "::1":
		return true
	default:
		return false
	}
}
