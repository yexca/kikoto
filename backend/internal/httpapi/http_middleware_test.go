package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"

	"github.com/yexca/kikoto/backend/internal/config"
	"github.com/yexca/kikoto/backend/internal/library"
)

func TestCORSRequiresExplicitAllowedOrigin(t *testing.T) {
	t.Parallel()
	server := NewServer(nil, config.Config{AllowedOrigins: []string{"http://127.0.0.1:7655"}})
	handler := server.withCORS(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))

	denied := httptest.NewRecorder()
	deniedRequest := httptest.NewRequest(http.MethodOptions, "/api/works", nil)
	deniedRequest.Header.Set("Origin", "https://example.invalid")
	handler.ServeHTTP(denied, deniedRequest)
	if denied.Code != http.StatusForbidden || denied.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("denied response = %d, origin %q", denied.Code, denied.Header().Get("Access-Control-Allow-Origin"))
	}

	allowed := httptest.NewRecorder()
	allowedRequest := httptest.NewRequest(http.MethodOptions, "/api/works", nil)
	allowedRequest.Header.Set("Origin", "http://127.0.0.1:7655")
	handler.ServeHTTP(allowed, allowedRequest)
	if allowed.Code != http.StatusNoContent || allowed.Header().Get("Access-Control-Allow-Origin") != "http://127.0.0.1:7655" {
		t.Fatalf("allowed response = %d, origin %q", allowed.Code, allowed.Header().Get("Access-Control-Allow-Origin"))
	}
	if !strings.Contains(allowed.Header().Get("Access-Control-Allow-Methods"), "HEAD") || allowed.Header().Get("Access-Control-Expose-Headers") != "X-Kikoto-Playback-Delivery, X-Kikoto-Request-Id" {
		t.Fatalf("allowed origin cannot inspect playback delivery: %#v", allowed.Header())
	}
}

func TestCORSAllowsConfirmedSameOrigin(t *testing.T) {
	t.Parallel()
	server := NewServer(nil, config.Config{})
	handler := server.withCORS(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
	request := httptest.NewRequest(http.MethodPost, "http://backend/api/works", nil)
	request.Host = "127.0.0.1:7655"
	request.Header.Set("Origin", "http://127.0.0.1:7655")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || response.Header().Get("Access-Control-Allow-Origin") != "http://127.0.0.1:7655" {
		t.Fatalf("response = %d, origin %q", response.Code, response.Header().Get("Access-Control-Allow-Origin"))
	}
}

func TestCORSReadsForwardedProtoOnlyFromTrustedProxy(t *testing.T) {
	t.Parallel()
	server := NewServer(nil, config.Config{TrustedProxies: []netip.Prefix{netip.MustParsePrefix("192.0.2.10/32")}})
	handler := server.withCORS(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))

	tests := []struct {
		name      string
		peer      string
		forwarded []string
		origin    string
		want      int
	}{
		{name: "trusted proxy terminating TLS", peer: "192.0.2.10:40000", forwarded: []string{"https"}, origin: "https://app.example.invalid", want: http.StatusOK},
		{name: "nearest hop wins", peer: "192.0.2.10:40000", forwarded: []string{"http, https"}, origin: "https://app.example.invalid", want: http.StatusOK},
		{name: "nearest hop over client value", peer: "192.0.2.10:40000", forwarded: []string{"https", "http"}, origin: "https://app.example.invalid", want: http.StatusForbidden},
		{name: "untrusted peer", peer: "198.51.100.7:40000", forwarded: []string{"https"}, origin: "https://app.example.invalid", want: http.StatusForbidden},
		{name: "trusted proxy without header", peer: "192.0.2.10:40000", origin: "https://app.example.invalid", want: http.StatusForbidden},
		{name: "unknown scheme", peer: "192.0.2.10:40000", forwarded: []string{"capacitor"}, origin: "http://app.example.invalid", want: http.StatusOK},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodPost, "/api/for-you/draw", nil)
			request.Host = "app.example.invalid"
			request.RemoteAddr = test.peer
			for _, value := range test.forwarded {
				request.Header.Add("X-Forwarded-Proto", value)
			}
			request.Header.Set("Origin", test.origin)
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != test.want {
				t.Fatalf("response = %d, want %d", response.Code, test.want)
			}
		})
	}
}

func TestCORSAllowsLoopbackOnlyInDevMode(t *testing.T) {
	t.Parallel()
	server := NewServer(nil, config.Config{Mode: config.ModeDevelopment})
	handler := server.withCORS(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
	request := httptest.NewRequest(http.MethodPost, "http://backend/api/works", nil)
	request.Header.Set("Origin", "http://localhost:5173")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("response = %d", response.Code)
	}
}

func TestCORSRestrictsMobileAppOriginsInProduction(t *testing.T) {
	t.Parallel()
	server := NewServer(nil, config.Config{})
	handler := server.withCORS(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))

	tests := []struct {
		name    string
		origin  string
		allowed bool
	}{
		{name: "capacitor", origin: "capacitor://localhost", allowed: true},
		{name: "http localhost", origin: "http://localhost", allowed: true},
		{name: "https localhost", origin: "https://localhost", allowed: true},
		{name: "development port", origin: "http://localhost:5173"},
		{name: "path", origin: "http://localhost/app"},
		{name: "credentials", origin: fmt.Sprintf("%s://%s:%s@%s", "http", "user", "pass", "localhost")},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodOptions, "/api/works", nil)
			request.Header.Set("Origin", test.origin)
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if test.allowed {
				if response.Code != http.StatusNoContent || response.Header().Get("Access-Control-Allow-Origin") != test.origin {
					t.Fatalf("response = %d, origin = %q", response.Code, response.Header().Get("Access-Control-Allow-Origin"))
				}
				return
			}
			if response.Code != http.StatusForbidden || response.Header().Get("Access-Control-Allow-Origin") != "" {
				t.Fatalf("response = %d, origin = %q", response.Code, response.Header().Get("Access-Control-Allow-Origin"))
			}
		})
	}
}

func TestDemoReadOnlyMiddlewareRejectsMutations(t *testing.T) {
	t.Parallel()
	server := NewServer(nil, config.Config{Mode: config.ModeDemo})
	called := false
	handler := server.demoReadOnlyMiddleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		called = true
		w.WriteHeader(http.StatusOK)
	}))

	mutation := httptest.NewRecorder()
	handler.ServeHTTP(mutation, httptest.NewRequest(http.MethodPatch, "/api/settings", nil))
	if called || mutation.Code != http.StatusForbidden || !strings.Contains(mutation.Body.String(), `"code":"demo_read_only"`) {
		t.Fatalf("mutation called = %v, status = %d, body = %s", called, mutation.Code, mutation.Body.String())
	}

	read := httptest.NewRecorder()
	handler.ServeHTTP(read, httptest.NewRequest(http.MethodGet, "/api/settings", nil))
	if !called || read.Code != http.StatusOK {
		t.Fatalf("read called = %v, status = %d", called, read.Code)
	}
}

func TestDemoModeDoesNotDispatchOrRunQueuedJobs(t *testing.T) {
	t.Parallel()
	server := NewServer(nil, config.Config{Mode: config.ModeDemo})
	ctx := context.Background()
	if err := server.dispatchDueScheduledWorkflowTrigger(ctx); err != nil {
		t.Fatal(err)
	}
	if err := server.runNextQueuedWorkflowJob(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestRequestBodyLimitRejectsKnownOversizeBody(t *testing.T) {
	t.Parallel()
	called := false
	handler := limitRequestBody(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		called = true
		w.WriteHeader(http.StatusOK)
	}), 8)
	request := httptest.NewRequest(http.MethodPost, "/api/test", strings.NewReader("123456789"))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if called || response.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("called = %v, status = %d", called, response.Code)
	}
}

func TestWriteJSONAddsStableErrorClassification(t *testing.T) {
	t.Parallel()
	tests := []struct {
		status    int
		code      string
		retryable bool
	}{
		{status: http.StatusBadRequest, code: "invalid_request", retryable: false},
		{status: http.StatusUnauthorized, code: "authentication_required", retryable: false},
		{status: http.StatusForbidden, code: "permission_denied", retryable: false},
		{status: http.StatusNotFound, code: "not_found", retryable: false},
		{status: http.StatusConflict, code: "conflict", retryable: false},
		{status: http.StatusBadGateway, code: "upstream_unavailable", retryable: true},
	}
	for _, test := range tests {
		response := httptest.NewRecorder()
		writeJSON(response, test.status, map[string]string{"error": "safe message"})
		body := response.Body.String()
		if !strings.Contains(body, `"code":"`+test.code+`"`) ||
			!strings.Contains(body, fmt.Sprintf(`"retryable":%t`, test.retryable)) {
			t.Fatalf("status %d body = %q", test.status, body)
		}
	}
}

func TestWriteErrorHidesInternalMessage(t *testing.T) {
	t.Parallel()
	response := httptest.NewRecorder()
	writeError(response, errors.New("private database path"))
	if strings.Contains(response.Body.String(), "private database path") ||
		!strings.Contains(response.Body.String(), "internal server error") ||
		!strings.Contains(response.Body.String(), `"code":"internal_error"`) ||
		!strings.Contains(response.Body.String(), `"retryable":false`) {
		t.Fatalf("body = %q", response.Body.String())
	}
}

func TestWriteErrorClassifiesFullRecommendationQueue(t *testing.T) {
	t.Parallel()
	response := httptest.NewRecorder()
	writeError(response, library.ErrRecommendationBusy)
	if response.Code != http.StatusServiceUnavailable ||
		!strings.Contains(response.Body.String(), `"code":"service_unavailable"`) ||
		!strings.Contains(response.Body.String(), `"retryable":true`) {
		t.Fatalf("recommendation overflow = %d %s", response.Code, response.Body.String())
	}
}

func TestWriteUpstreamErrorHidesInternalMessage(t *testing.T) {
	t.Parallel()
	response := httptest.NewRecorder()
	writeUpstreamError(response, errors.New("Get https://private.invalid/api: connection refused"))
	body := response.Body.String()
	if response.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502", response.Code)
	}
	if strings.Contains(body, "private.invalid") ||
		!strings.Contains(body, `"code":"upstream_unavailable"`) ||
		!strings.Contains(body, `"retryable":true`) {
		t.Fatalf("body = %q", body)
	}
}

func TestWriteErrorClassifiesDatabaseBusy(t *testing.T) {
	t.Parallel()
	response := httptest.NewRecorder()
	writeError(response, databaseLockedError{})
	body := response.Body.String()
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", response.Code)
	}
	if !strings.Contains(body, `"code":"database_busy"`) || !strings.Contains(body, `"retryable":true`) {
		t.Fatalf("body = %q", body)
	}
	if strings.Contains(body, "database is locked") {
		t.Fatalf("body exposed driver error: %q", body)
	}
}

// databaseLockedError stands in for a driver error, which carries SQLite's
// result code.
type databaseLockedError struct{}

func (databaseLockedError) Error() string { return "database is locked (5)" }

func (databaseLockedError) Code() int { return 5 }
