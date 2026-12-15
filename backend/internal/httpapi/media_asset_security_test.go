package httpapi

import (
	"encoding/binary"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMediaAssetsDownloadActiveContentRegardlessOfExtension(t *testing.T) {
	t.Parallel()
	for name, content := range map[string]string{
		"notes.html": "<!doctype html><script>fetch('/api/auth/me')</script>",
		"cover.svg":  `<svg xmlns="http://www.w3.org/2000/svg" onload="fetch('/api/auth/me')"/>`,
		"cover.png":  "<!doctype html><script>fetch('/api/auth/me')</script>",
		"notes.txt":  "plain text",
	} {
		t.Run(name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), name)
			if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			response := httptest.NewRecorder()
			serveRevalidatedFile(response, httptest.NewRequest(http.MethodGet, "/api/media/1/asset", nil), file, name)
			if response.Code != http.StatusOK || response.Body.String() != content {
				t.Fatalf("response = %d/%q", response.Code, response.Body.String())
			}
			if response.Header().Get("Content-Type") != "application/octet-stream" || !strings.HasPrefix(response.Header().Get("Content-Disposition"), "attachment;") {
				t.Fatalf("active file served inline: %v", response.Header())
			}
			if response.Header().Get("X-Content-Type-Options") != "nosniff" || response.Header().Get("Content-Security-Policy") != "default-src 'none'; sandbox" {
				t.Fatalf("missing browser isolation: %v", response.Header())
			}
		})
	}
}

// ftypFixture is a synthetic ISO-BMFF ftyp box with the given brands followed
// by an empty media data box; nothing in it decodes.
func ftypFixture(major string, compatible ...string) []byte {
	box := binary.BigEndian.AppendUint32(nil, uint32(16+4*len(compatible)))
	box = append(append(box, "ftyp"+major...), 0, 0, 0, 0)
	for _, brand := range compatible {
		box = append(box, brand...)
	}
	return append(box, 0, 0, 0, 8, 'm', 'd', 'a', 't')
}

// AVIF, which the standard sniffer does not know, renders inline by its ftyp
// brands; other ftyp files, video and HEIC alike, stay downloads.
func TestMediaAssetsRecognizeAVIFByItsBrands(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		content []byte
		inline  bool
	}{
		{"avif major brand", ftypFixture("avif", "avif", "mif1", "miaf"), true},
		{"avif compatible brand", ftypFixture("mif1", "mif1", "miaf", "avif"), true},
		{"avif sequence", ftypFixture("avis", "avis", "msf1", "miaf"), true},
		{"mp4 video", ftypFixture("isom", "isom", "iso2", "mp41"), false},
		{"heic image", ftypFixture("heic", "mif1", "heic"), false},
		{"ftyp box longer than the file", ftypFixture("avif", "avif")[:18], false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Named as an image either way: only the bytes decide.
			file := filepath.Join(t.TempDir(), "cover.avif")
			if err := os.WriteFile(file, tc.content, 0o600); err != nil {
				t.Fatal(err)
			}
			response := httptest.NewRecorder()
			serveRevalidatedFile(response, httptest.NewRequest(http.MethodGet, "/api/media/1/asset", nil), file, "cover.avif")
			disposition := response.Header().Get("Content-Disposition")
			if tc.inline && (response.Header().Get("Content-Type") != "image/avif" || disposition != "") {
				t.Fatalf("AVIF not inline: %v", response.Header())
			}
			if !tc.inline && (response.Header().Get("Content-Type") == "image/avif" || !strings.HasPrefix(disposition, "attachment;")) {
				t.Fatalf("non-AVIF ftyp file served inline: %v", response.Header())
			}
			if response.Header().Get("X-Content-Type-Options") != "nosniff" {
				t.Fatalf("missing nosniff: %v", response.Header())
			}
		})
	}
}

func TestMediaAssetsKeepRasterPreviewAndRangeRequests(t *testing.T) {
	t.Parallel()
	// Synthetic PNG signature; content recognition is independent of filename.
	content := []byte("\x89PNG\r\n\x1a\nsynthetic-image")
	file := filepath.Join(t.TempDir(), "cover.bin")
	if err := os.WriteFile(file, content, 0o600); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodGet, "/api/media/1/asset", nil)
	request.Header.Set("Range", "bytes=0-7")
	response := httptest.NewRecorder()
	serveRevalidatedFile(response, request, file, "cover.bin")
	if response.Code != http.StatusPartialContent || response.Header().Get("Content-Type") != "image/png" || response.Header().Get("Content-Disposition") != "" || response.Body.String() != string(content[:8]) {
		t.Fatalf("raster range response = %d/%v/%q", response.Code, response.Header(), response.Body.String())
	}
}
