package httpapi

import (
	"context"
	"encoding/binary"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

// pngHeaderFixture is a PNG header of the given size, animated when animated is
// set; the server reads only the header, and the fake ffmpeg never decodes it.
func pngHeaderFixture(width, height uint32, animated bool) []byte {
	chunk := func(kind string, data []byte) []byte {
		out := binary.BigEndian.AppendUint32(nil, uint32(len(data)))
		out = append(append(out, kind...), data...)
		return append(out, 0, 0, 0, 0)
	}
	header := binary.BigEndian.AppendUint32(binary.BigEndian.AppendUint32(nil, width), height)
	content := append([]byte("\x89PNG\r\n\x1a\n"), chunk("IHDR", append(header, 8, 6, 0, 0, 0))...)
	if animated {
		content = append(content, chunk("acTL", make([]byte, 8))...)
	}
	return append(content, chunk("IDAT", []byte("synthetic"))...)
}

// A work image is offered downscaled to the box its size names, made once per
// revision, and only from a file whose bytes are a passive raster image; the
// image itself answers where a smaller copy would not help or cannot be made.
func TestServeMediaThumbnailScalesStoredImages(t *testing.T) {
	t.Parallel()
	fixture := newMediaTextFixture(t, "https://source.example.invalid")
	image := filepath.Join(fixture.server.cfg.CacheRoot, "media", "example_remote_a", "RJ00000000", "cover.png")
	setImage := func(content []byte) {
		t.Helper()
		if err := os.WriteFile(image, content, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	setImage(pngHeaderFixture(3000, 2000, false))
	var calls atomic.Int32
	var failing atomic.Bool
	var scale string
	fixture.server.mediaThumbnails = fixture.server.newMediaThumbnailers(func(_ context.Context, args []string) error {
		calls.Add(1)
		if failing.Load() {
			return errors.New("synthetic decode failure")
		}
		for index, arg := range args {
			if arg == "-vf" {
				scale = args[index+1]
			}
		}
		return os.WriteFile(strings.TrimPrefix(args[len(args)-1], "file:"), []byte{0xff, 0xd8, 0xff, 0xd9}, 0o644)
	})
	ask := func(method, id, size, etag string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(method, "/api/media/"+id+"/thumbnail?size="+size, nil)
		request.SetPathValue("id", id)
		if etag != "" {
			request.Header.Set("If-None-Match", etag)
		}
		response := httptest.NewRecorder()
		fixture.server.serveMediaThumbnail(response, request)
		return response
	}
	get := func(id, size, etag string) *httptest.ResponseRecorder { return ask(http.MethodGet, id, size, etag) }
	original := func(name string, response *httptest.ResponseRecorder) {
		t.Helper()
		if response.Code != http.StatusOK || response.Header().Get("Content-Type") != "image/png" {
			t.Fatalf("%s = %d %q, want the image itself", name, response.Code, response.Header().Get("Content-Type"))
		}
	}

	anonymous := httptest.NewRecorder()
	fixture.server.Routes().ServeHTTP(anonymous, httptest.NewRequest(http.MethodGet, "/api/media/6/thumbnail?size=tile", nil))
	if anonymous.Code != http.StatusUnauthorized || calls.Load() != 0 {
		t.Fatalf("anonymous thumbnail = %d, ffmpeg runs %d", anonymous.Code, calls.Load())
	}

	// HEAD only says a thumbnail can come; it makes none.
	if response := ask(http.MethodHead, "6", "tile", ""); response.Code != http.StatusNoContent || calls.Load() != 0 {
		t.Fatalf("HEAD of an image = %d, ffmpeg runs %d", response.Code, calls.Load())
	}

	tile := get("6", "tile", "")
	if tile.Code != http.StatusOK || tile.Header().Get("Content-Type") != "image/jpeg" || !strings.Contains(scale, "min(480,iw)") {
		t.Fatalf("tile = %d %q, scale %q", tile.Code, tile.Header().Get("Content-Type"), scale)
	}
	if again := get("6", "tile", tile.Header().Get("ETag")); again.Code != http.StatusNotModified || calls.Load() != 1 {
		t.Fatalf("revalidated tile = %d, ffmpeg runs %d", again.Code, calls.Load())
	}
	if screen := get("6", "screen", ""); screen.Code != http.StatusOK || !strings.Contains(scale, "min(2048,iw)") ||
		screen.Header().Get("ETag") == tile.Header().Get("ETag") {
		t.Fatalf("screen = %d, scale %q, etag %q", screen.Code, scale, screen.Header().Get("ETag"))
	}
	if response := get("6", "original", ""); response.Code != http.StatusBadRequest {
		t.Fatalf("unknown size = %d", response.Code)
	}
	if response := get("2", "tile", ""); response.Code != http.StatusNotFound {
		t.Fatalf("text location = %d", response.Code)
	}

	// A picture inside the box, an animated picture in the viewer, and one
	// ffmpeg cannot read are the image itself.
	runs := calls.Load()
	setImage(pngHeaderFixture(300, 200, false))
	original("small tile", get("6", "tile", ""))
	setImage(pngHeaderFixture(3000, 2000, true))
	original("animated screen", get("6", "screen", ""))
	if calls.Load() != runs {
		t.Fatalf("ffmpeg ran %d times for pictures served whole", calls.Load()-runs)
	}
	failing.Store(true)
	original("undecodable tile", get("6", "tile", ""))

	// A page named as an image never reaches ffmpeg.
	setImage([]byte("<html><script>alert(1)</script></html>"))
	runs = calls.Load()
	if response := get("6", "tile", ""); response.Code != http.StatusNotFound || calls.Load() != runs {
		t.Fatalf("page named as an image = %d, ffmpeg runs %d", response.Code, calls.Load()-runs)
	}
	if response := ask(http.MethodHead, "6", "tile", ""); response.Code != http.StatusNotFound {
		t.Fatalf("HEAD of a page named as an image = %d, want 404", response.Code)
	}
}

// An AVIF image, whose size the server does not read, is scaled by ffmpeg, and
// is itself the answer when ffmpeg cannot decode it; an AVIF sequence opens
// whole in the viewer, and a video's ftyp named as an image reaches nothing.
func TestServeMediaThumbnailReadsAVIFByItsBrands(t *testing.T) {
	t.Parallel()
	fixture := newMediaTextFixture(t, "https://source.example.invalid")
	// The location is named as a PNG; only its bytes decide what it is.
	image := filepath.Join(fixture.server.cfg.CacheRoot, "media", "example_remote_a", "RJ00000000", "cover.png")
	var calls atomic.Int32
	var failing atomic.Bool
	fixture.server.mediaThumbnails = fixture.server.newMediaThumbnailers(func(_ context.Context, args []string) error {
		calls.Add(1)
		if failing.Load() {
			// As an ffmpeg without an AV1 decoder exits.
			return errors.New("synthetic missing decoder")
		}
		return os.WriteFile(strings.TrimPrefix(args[len(args)-1], "file:"), []byte{0xff, 0xd8, 0xff, 0xd9}, 0o644)
	})
	get := func(content []byte, size string) *httptest.ResponseRecorder {
		t.Helper()
		if err := os.WriteFile(image, content, 0o600); err != nil {
			t.Fatal(err)
		}
		request := httptest.NewRequest(http.MethodGet, "/api/media/6/thumbnail?size="+size, nil)
		request.SetPathValue("id", "6")
		response := httptest.NewRecorder()
		fixture.server.serveMediaThumbnail(response, request)
		return response
	}

	still := ftypFixture("avif", "avif", "mif1", "miaf")
	if tile := get(still, "tile"); tile.Code != http.StatusOK || tile.Header().Get("Content-Type") != "image/jpeg" || calls.Load() != 1 {
		t.Fatalf("AVIF tile = %d %q, ffmpeg runs %d", tile.Code, tile.Header().Get("Content-Type"), calls.Load())
	}
	failing.Store(true)
	// A changed file is a new revision, so the tile made above does not answer;
	// the second tile reads the failure marker the first one left.
	undecodable := append(ftypFixture("mif1", "mif1", "miaf", "avif"), "undecodable"...)
	for _, size := range []string{"tile", "tile", "screen"} {
		if response := get(undecodable, size); response.Code != http.StatusOK || response.Header().Get("Content-Type") != "image/avif" ||
			response.Header().Get("Content-Disposition") != "" {
			t.Fatalf("undecodable AVIF %s = %d %v, want the image itself", size, response.Code, response.Header())
		}
	}
	runs := calls.Load()
	if sequence := get(ftypFixture("avis", "avis", "msf1", "miaf"), "screen"); sequence.Code != http.StatusOK ||
		sequence.Header().Get("Content-Type") != "image/avif" || calls.Load() != runs {
		t.Fatalf("AVIF sequence screen = %d %q, ffmpeg runs %d", sequence.Code, sequence.Header().Get("Content-Type"), calls.Load()-runs)
	}
	if video := get(ftypFixture("isom", "isom", "iso2", "mp41"), "tile"); video.Code != http.StatusNotFound || calls.Load() != runs {
		t.Fatalf("video named as an image = %d, ffmpeg runs %d", video.Code, calls.Load()-runs)
	}
}

// Orphan cleanup removes the image thumbnails of locations that are gone.
func TestPruneMediaThumbnailsKeepsExistingLocations(t *testing.T) {
	t.Parallel()
	fixture := newMediaTextFixture(t, "https://source.example.invalid")
	fixture.server.mediaThumbnails = fixture.server.newMediaThumbnailers(func(context.Context, []string) error { return nil })
	dir := filepath.Join(fixture.server.cfg.CacheRoot, transcodeCacheRootRelative, mediaThumbnailCacheDir)
	kept := filepath.Join(dir, "06", "a6-1-2-v2.b480.jpg")
	gone := filepath.Join(dir, "63", "a99-1-2-v2.b480.jpg")
	for _, path := range []string{kept, gone} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte{0xff, 0xd8, 0xff, 0xd9}, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	removed, err := fixture.server.pruneMediaThumbnails(context.Background())
	if err != nil || removed != 1 {
		t.Fatalf("removed %d, %v", removed, err)
	}
	if _, err := os.Stat(kept); err != nil {
		t.Fatalf("thumbnail of an existing location removed: %v", err)
	}
	if _, err := os.Stat(gone); !os.IsNotExist(err) {
		t.Fatalf("thumbnail of a removed location kept: %v", err)
	}
}
