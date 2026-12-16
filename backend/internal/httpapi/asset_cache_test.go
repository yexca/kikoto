package httpapi

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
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

// The download route resumes only the version a client names in If-Range: a
// file rewritten in place to the same length, with its modification time put
// back, as a timestamp-preserving copy leaves it, is another version.
func TestDownloadRouteResumesOnlyTheSameVersion(t *testing.T) {
	t.Parallel()
	fixture := newLyricsFetchFixture(t, serveLyricsFetchVTT, lyricsFetchVTTURL)
	createTestAdministrator(t, fixture.server, "root", "synthetic-password")
	handler := fixture.server.Routes()
	cookie := loginTestSession(t, handler, "root", "synthetic-password")
	const file = "mp3/Track1.Original name.mp3"
	locationID, _ := fixture.location(t, file)
	get := func(ifRange string) *httptest.ResponseRecorder {
		t.Helper()
		request := httptest.NewRequest(http.MethodGet, "/api/media/"+jsonNumber(locationID)+"/download", nil)
		request.AddCookie(cookie)
		request.Header.Set("Range", "bytes=4-")
		if ifRange != "" {
			request.Header.Set("If-Range", ifRange)
		}
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		return response
	}

	first := get("")
	etag := first.Header().Get("ETag")
	if first.Code != http.StatusPartialContent || etag == "" || strings.HasPrefix(etag, "W/") {
		t.Fatalf("first = %d, ETag %q, body %q", first.Code, etag, first.Body.String())
	}
	if disposition := first.Header().Get("Content-Disposition"); !strings.HasPrefix(disposition, "attachment") {
		t.Fatalf("Content-Disposition = %q", disposition)
	}
	if resumed := get(etag); resumed.Code != http.StatusPartialContent || resumed.Body.String() != "hetic audio" {
		t.Fatalf("resume of the same version = %d %q", resumed.Code, resumed.Body.String())
	}

	path := fixture.absolute(file)
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("replaced audio!"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, before.ModTime(), before.ModTime()); err != nil {
		t.Fatal(err)
	}
	restarted := get(etag)
	if restarted.Code != http.StatusOK || restarted.Body.String() != "replaced audio!" || restarted.Header().Get("ETag") == etag {
		t.Fatalf("resume after a rewrite = %d %q, ETag %q", restarted.Code, restarted.Body.String(), restarted.Header().Get("ETag"))
	}
}
