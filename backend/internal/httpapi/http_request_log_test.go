package httpapi

import (
	"bytes"
	"errors"
	"io"
	"log"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yexca/kikoto/backend/internal/config"
)

type lockedBuffer struct {
	mu     sync.Mutex
	buffer bytes.Buffer
}

func (b *lockedBuffer) Write(data []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buffer.Write(data)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buffer.String()
}

// captureLogs collects the process-wide default logger, so a test that calls it
// stays serial.
func captureLogs(t *testing.T) *lockedBuffer {
	t.Helper()
	logs := &lockedBuffer{}
	previous, output, flags := slog.Default(), log.Writer(), log.Flags()
	slog.SetDefault(slog.New(slog.NewTextHandler(logs, nil)))
	t.Cleanup(func() {
		slog.SetDefault(previous)
		log.SetOutput(output)
		log.SetFlags(flags)
	})
	return logs
}

// loggedRequest serves one request through the request log around a single
// route, as Routes composes them.
func loggedRequest(pattern string, handler http.HandlerFunc, target string, threshold time.Duration, overrides map[string]time.Duration) *httptest.ResponseRecorder {
	mux := http.NewServeMux()
	mux.HandleFunc(pattern, handler)
	request := httptest.NewRequest(http.MethodGet, target, nil)
	request.Header.Set(requestIDHeader, "client-chosen-id")
	response := httptest.NewRecorder()
	withGzip(withRequestLog(mux, mux, threshold, overrides)).ServeHTTP(response, request)
	return response
}

func TestRequestLogNamesAFailedRequestByRouteAndID(t *testing.T) {
	for _, test := range []struct {
		name   string
		write  func(http.ResponseWriter, error)
		line   string
		status string
	}{
		{name: "server", write: writeError, line: `msg="http request failed"`, status: "status=500"},
		{name: "upstream", write: writeUpstreamError, line: `msg="upstream request failed"`, status: "status=502"},
		{name: "own code", write: func(w http.ResponseWriter, err error) {
			writeAPIFailure(w, err, http.StatusServiceUnavailable, "example_unavailable", "Example is unavailable.", true)
		}, line: `error="synthetic failure"`, status: "status=503"},
		{name: "no cause", write: func(w http.ResponseWriter, _ error) {
			writeAPIError(w, http.StatusBadGateway, "example_failed", "Example failed.", true)
		}, line: `msg="http request answered with a server error"`, status: "status=502"},
		{name: "cause after the response", write: func(w http.ResponseWriter, err error) {
			writeAPIError(w, http.StatusBadGateway, "example_failed", "Example failed.", true)
			logRequestFailure(w, slog.LevelWarn, "example stream failed", 0, err)
		}, line: `msg="example stream failed"`, status: "status=502"},
	} {
		t.Run(test.name, func(t *testing.T) {
			logs := captureLogs(t)
			response := loggedRequest("GET /api/example/{id}", func(w http.ResponseWriter, _ *http.Request) {
				test.write(w, errors.New("synthetic failure"))
			}, "/api/example/private-value?mediaTicket=private-ticket", time.Minute, nil)

			id := response.Header().Get(requestIDHeader)
			if len(id) != 16 || id == "client-chosen-id" {
				t.Fatalf("request id = %q, want a server-generated id", id)
			}
			output := logs.String()
			for _, want := range []string{test.line, test.status, "method=GET", `pattern="GET /api/example/{id}"`, "request_id=" + id} {
				if !strings.Contains(output, want) {
					t.Fatalf("log misses %q: %s", want, output)
				}
			}
			for _, private := range []string{"private-value", "private-ticket", "client-chosen-id"} {
				if strings.Contains(output, private) {
					t.Fatalf("log holds %q: %s", private, output)
				}
			}
			if strings.Count(output, "\n") != 1 {
				t.Fatalf("want one line for the request: %s", output)
			}
		})
	}
}

// A failure line stands in for the slow-response warning, and a refusal to
// retry later is not a failure.
func TestRequestLogWritesNoSecondLineAndNoneForARefusal(t *testing.T) {
	for name, test := range map[string]struct {
		threshold time.Duration
		write     func(http.ResponseWriter)
		lines     int
	}{
		"slow failure": {time.Nanosecond, func(w http.ResponseWriter) { writeError(w, errors.New("synthetic failure")) }, 1},
		"busy refusal": {time.Minute, func(w http.ResponseWriter) {
			writeAPIError(w, http.StatusServiceUnavailable, "example_busy", "Example is busy.", true)
		}, 0},
	} {
		t.Run(name, func(t *testing.T) {
			logs := captureLogs(t)
			loggedRequest("GET /api/example", func(w http.ResponseWriter, _ *http.Request) { test.write(w) }, "/api/example", test.threshold, nil)
			if output := logs.String(); strings.Count(output, "\n") != test.lines {
				t.Fatalf("want %d lines: %s", test.lines, output)
			}
		})
	}
}

func TestRequestLogWarnsOnlyWhenTheFirstResponseIsSlow(t *testing.T) {
	const threshold = 50 * time.Millisecond
	slowStart := func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(2 * threshold)
		w.WriteHeader(http.StatusAccepted)
	}

	t.Run("slow to begin", func(t *testing.T) {
		logs := captureLogs(t)
		response := loggedRequest("GET /api/example", slowStart, "/api/example", threshold, nil)
		output := logs.String()
		for _, want := range []string{"level=WARN", `msg="slow http request"`, "status=202", `pattern="GET /api/example"`, "request_id=" + response.Header().Get(requestIDHeader), "duration="} {
			if !strings.Contains(output, want) {
				t.Fatalf("log misses %q: %s", want, output)
			}
		}
	})

	t.Run("long stream", func(t *testing.T) {
		logs := captureLogs(t)
		loggedRequest("GET /api/example", func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusOK)
			time.Sleep(2 * threshold)
			_, _ = w.Write([]byte("end"))
		}, "/api/example", threshold, nil)
		if output := logs.String(); output != "" {
			t.Fatalf("a response that began at once was logged: %s", output)
		}
	})

	t.Run("route slow by design", func(t *testing.T) {
		logs := captureLogs(t)
		loggedRequest("GET /api/example", slowStart, "/api/example", threshold, map[string]time.Duration{"GET /api/example": time.Hour})
		if output := logs.String(); output != "" {
			t.Fatalf("a route within its own threshold was logged: %s", output)
		}
	})

	t.Run("already warned by the first-response budget", func(t *testing.T) {
		logs := captureLogs(t)
		mux := http.NewServeMux()
		mux.HandleFunc("GET /api/example", func(w http.ResponseWriter, r *http.Request) {
			<-r.Context().Done()
			w.WriteHeader(http.StatusServiceUnavailable)
		})
		response := httptest.NewRecorder()
		withRequestLog(withFirstResponseDeadline(mux, mux, threshold, nil), mux, time.Nanosecond, nil).
			ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/example", nil))
		output := logs.String()
		if !strings.Contains(output, "first-response budget") || !strings.Contains(output, "request_id="+response.Header().Get(requestIDHeader)) ||
			strings.Contains(output, "slow http request") {
			t.Fatalf("want only the budget warning, with the request id: %s", output)
		}
	})
}

// The request log sits between handlers and the server's writer, so flushing,
// write deadlines and the writer's own file copy must all still reach it.
func TestRequestLogKeepsStreamingThroughTheWriter(t *testing.T) {
	t.Parallel()
	release := make(chan struct{})
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/example/events/stream", func(w http.ResponseWriter, _ *http.Request) {
		if err := http.NewResponseController(w).SetWriteDeadline(time.Now().Add(time.Minute)); err != nil {
			t.Errorf("set write deadline: %v", err)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "first\n")
		w.(http.Flusher).Flush()
		<-release
	})
	server := httptest.NewServer(withGzip(withRequestLog(
		withFirstResponseDeadline(mux, mux, time.Minute, nil), mux, time.Minute, nil,
	)))
	defer server.Close()
	defer close(release)

	client := server.Client()
	client.Timeout = 10 * time.Second
	response, err := client.Get(server.URL + "/api/example/events/stream")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	first := make([]byte, len("first\n"))
	if _, err := io.ReadFull(response.Body, first); err != nil || string(first) != "first\n" {
		t.Fatalf("first flushed bytes = %q, %v", first, err)
	}
}

type readFromRecorder struct {
	*httptest.ResponseRecorder
	copied bool
}

func (r *readFromRecorder) ReadFrom(source io.Reader) (int64, error) {
	r.copied = true
	return io.Copy(r.ResponseRecorder, source)
}

func TestRequestLogKeepsTheWriterFileCopy(t *testing.T) {
	t.Parallel()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/media/{id}/stream", func(w http.ResponseWriter, _ *http.Request) {
		// http.ServeContent copies this way, which lets the server use sendfile.
		_, _ = io.CopyN(w, strings.NewReader("synthetic audio"), int64(len("synthetic audio")))
	})
	response := &readFromRecorder{ResponseRecorder: httptest.NewRecorder()}
	withRequestLog(mux, mux, time.Minute, nil).ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/media/1/stream", nil))
	if !response.copied || response.Body.String() != "synthetic audio" {
		t.Fatalf("copied by the writer = %v, body = %q", response.copied, response.Body.String())
	}
}

func TestRoutesReturnARequestID(t *testing.T) {
	t.Parallel()
	response := httptest.NewRecorder()
	NewServer(nil, config.Config{}).Routes().ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/health", nil))
	if response.Header().Get(requestIDHeader) == "" {
		t.Fatalf("response carries no request id: %d %#v", response.Code, response.Header())
	}
}
