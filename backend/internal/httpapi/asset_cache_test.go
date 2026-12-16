package httpapi

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestServeRevalidatedFileUsesIdentityETag(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "cover.png")
	if err := os.WriteFile(path, []byte("current image"), 0o600); err != nil {
		t.Fatal(err)
	}

	request := httptest.NewRequest(http.MethodGet, "/api/media/43/asset?v=current", nil)
	response := httptest.NewRecorder()
	serveRevalidatedFile(response, request, path, "RJ00000001/image/cover_4x3.png")

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusOK)
	}
	if got := response.Header().Get("Cache-Control"); got != "private, no-cache" {
		t.Fatalf("Cache-Control = %q", got)
	}
	etag := response.Header().Get("ETag")
	if etag == "" {
		t.Fatal("ETag is empty")
	}

	revalidatedRequest := httptest.NewRequest(http.MethodGet, "/api/media/43/asset?v=current", nil)
	revalidatedRequest.Header.Set("If-None-Match", etag)
	revalidatedResponse := httptest.NewRecorder()
	serveRevalidatedFile(revalidatedResponse, revalidatedRequest, path, "RJ00000001/image/cover_4x3.png")
	if revalidatedResponse.Code != http.StatusNotModified {
		t.Fatalf("revalidated status = %d, want %d", revalidatedResponse.Code, http.StatusNotModified)
	}

	reboundRequest := httptest.NewRequest(http.MethodGet, "/api/media/43/asset?v=other", nil)
	reboundRequest.Header.Set("If-None-Match", etag)
	reboundResponse := httptest.NewRecorder()
	serveRevalidatedFile(reboundResponse, reboundRequest, path, "RJ00000000/package.jpg")
	if reboundResponse.Code != http.StatusOK {
		t.Fatalf("rebound status = %d, want %d", reboundResponse.Code, http.StatusOK)
	}
	if reboundResponse.Header().Get("ETag") == etag {
		t.Fatal("ETag did not change when the resource identity changed")
	}
}

func TestServeDownloadFileResumesOnlyTheSameVersion(t *testing.T) {
	t.Parallel()
	const identity = "RJ00000001/mp3/01.mp3"
	path := filepath.Join(t.TempDir(), "01.mp3")
	if err := os.WriteFile(path, []byte("0123456789"), 0o600); err != nil {
		t.Fatal(err)
	}
	get := func(ifRange string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodGet, "/api/media/7/download", nil)
		request.Header.Set("Range", "bytes=4-")
		if ifRange != "" {
			request.Header.Set("If-Range", ifRange)
		}
		response := httptest.NewRecorder()
		serveDownloadFile(response, request, path, identity)
		return response
	}

	first := get("")
	etag := first.Header().Get("ETag")
	if first.Code != http.StatusPartialContent || etag == "" || strings.HasPrefix(etag, "W/") {
		t.Fatalf("first = %d, ETag %q", first.Code, etag)
	}
	if resumed := get(etag); resumed.Code != http.StatusPartialContent || resumed.Body.String() != "456789" {
		t.Fatalf("resume of the same version = %d %q", resumed.Code, resumed.Body.String())
	}

	// The file is replaced by another of the same length.
	if err := os.WriteFile(path, []byte("abcdefghij"), 0o600); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(time.Second)
	if err := os.Chtimes(path, later, later); err != nil {
		t.Fatal(err)
	}
	restarted := get(etag)
	if restarted.Code != http.StatusOK || restarted.Body.String() != "abcdefghij" || restarted.Header().Get("ETag") == etag {
		t.Fatalf("resume after a replacement = %d %q, ETag %q", restarted.Code, restarted.Body.String(), restarted.Header().Get("ETag"))
	}
	if disposition := restarted.Header().Get("Content-Disposition"); !strings.HasPrefix(disposition, "attachment") {
		t.Fatalf("Content-Disposition = %q", disposition)
	}
}
