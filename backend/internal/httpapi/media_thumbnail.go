package httpapi

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/yexca/kikoto/backend/internal/record"
)

const (
	mediaThumbnailCacheDir    = "media-thumbs"
	mediaThumbnailConcurrency = 2
	mediaThumbnailScreen      = "screen"
)

// mediaThumbnailBoxes are the sizes a work image is offered in: a tile for
// galleries and filmstrips, and a screen-sized preview for the image viewer.
// A made thumbnail's long side is exactly its box; the viewer reads a screen
// preview of any other size as the image itself (isWholeImagePreview).
var mediaThumbnailBoxes = map[string]int{"tile": 480, mediaThumbnailScreen: 2048}

// newMediaThumbnailers caches downscaled work images in the transcode cache,
// beside Record thumbnails, so they share its quota, eviction, overview, and
// clear action; without a cache root, they are unavailable. Each size has
// ffmpeg processes of its own over one directory, so the viewer's preview
// never waits behind the tiles of a large gallery.
func (s *Server) newMediaThumbnailers(run record.FFmpegFunc) map[string]*record.Thumbnailer {
	if strings.TrimSpace(s.cfg.CacheRoot) == "" {
		return nil
	}
	dir := filepath.Join(s.cfg.CacheRoot, transcodeCacheRootRelative, mediaThumbnailCacheDir)
	thumbnailers := make(map[string]*record.Thumbnailer, len(mediaThumbnailBoxes))
	for size := range mediaThumbnailBoxes {
		thumbnailers[size] = record.NewThumbnailer(dir, run, mediaThumbnailConcurrency,
			record.WithThumbnailWorkDir(s.cfg.TempDir), record.WithThumbnailGuard(s.guardThumbnailWrite))
	}
	return thumbnailers
}

// serveMediaThumbnail serves a JPEG of a local or cached work image that fits
// the requested size's box, made on first request, so a gallery or viewer
// never has to download and decode a full-size picture to show it small.
// The location's storage is checked as for the image itself.
//
// The image itself answers instead when a smaller copy would not help or
// cannot be had: it is already inside the box, it is animated and the viewer
// asks for it, ffmpeg cannot make one, or the viewer's preview is busy.
//
// HEAD runs the same checks without making or sending anything, so a client
// whose thumbnail failed can tell one that will never come (404) from one
// worth asking for again.
func (s *Server) serveMediaThumbnail(w http.ResponseWriter, r *http.Request) {
	size := r.URL.Query().Get("size")
	box, ok := mediaThumbnailBoxes[size]
	if !ok {
		writeAPIError(w, http.StatusBadRequest, "invalid_thumbnail_size", "Unknown thumbnail size.", false)
		return
	}
	path, relPath, err := s.storedMediaPath(r, r.PathValue("id"))
	if err != nil {
		if !writeLibraryStorageError(w, err) {
			writeAPIError(w, http.StatusNotFound, "not_found", "media file was not found", false)
		}
		return
	}
	// storedMediaPath has read the id already.
	id, _ := strconv.ParseInt(strings.TrimSpace(r.PathValue("id")), 10, 64)
	if localFileKind(relPath) != "image" {
		writeMediaThumbnailUnavailable(w)
		return
	}
	info, ok := inlineRasterFile(path)
	if !ok {
		writeMediaThumbnailUnavailable(w)
		return
	}
	if r.Method == http.MethodHead {
		// A viewer whose thumbnail failed to load asks only whether one can
		// come; this image can, so nothing is made for the question.
		w.WriteHeader(http.StatusNoContent)
		return
	}
	header := record.ReadImageHeader(path)
	thumbnails := s.mediaThumbnails[size]
	if thumbnails == nil || header.FitsBox(box) || (size == mediaThumbnailScreen && header.Animated) {
		serveRevalidatedFile(w, r, path, relPath)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), recordThumbnailRequestTimeout)
	defer cancel()
	source := record.ThumbnailSource{
		AssetID: id, Kind: "image", SizeBytes: info.Size(), MtimeNs: info.ModTime().UnixNano(), Box: box,
	}
	file, err := thumbnails.Thumbnail(ctx, path, source)
	switch {
	case errors.Is(err, record.ErrThumbnailUnavailable) || (err != nil && size == mediaThumbnailScreen && r.Context().Err() == nil):
		// The viewer would load the image itself after a failed preview anyway.
		serveRevalidatedFile(w, r, path, relPath)
		return
	case err != nil:
		// Busy generation, a timeout, and a cache that cannot make room are
		// all worth retrying.
		if !errors.Is(err, record.ErrThumbnailBusy) && r.Context().Err() == nil {
			logRequestFailure(w, slog.LevelWarn, "thumbnail preparation failed", http.StatusServiceUnavailable, err)
		}
		writeAPIError(w, http.StatusServiceUnavailable, "media_thumbnail_busy", "The image thumbnail is not ready yet.", true)
		return
	}
	defer func() { _ = file.Close() }()
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	// Reading a thumbnail updates its modification time for eviction, so the
	// source revision and box, not that time, validate a cached copy; the
	// revision names how thumbnails are made, so a new way replaces old copies.
	w.Header().Set("ETag", strconv.Quote(source.Revision()+"-"+strconv.Itoa(box)))
	w.Header().Set("Cache-Control", "private, no-cache")
	http.ServeContent(w, r, "thumbnail.jpg", time.Time{}, file)
}

func writeMediaThumbnailUnavailable(w http.ResponseWriter) {
	writeAPIError(w, http.StatusNotFound, "media_thumbnail_unavailable", "The image thumbnail is unavailable.", false)
}

// pruneMediaThumbnails removes the cached thumbnails of media locations that
// no longer exist and reports how many files it removed.
func (s *Server) pruneMediaThumbnails(ctx context.Context) (int, error) {
	// Every size shares one directory, so any of them prunes all.
	thumbnails := s.mediaThumbnails[mediaThumbnailScreen]
	if thumbnails == nil {
		return 0, nil
	}
	keep, err := s.libraryStore.StoredMediaLocationIDs(ctx)
	if err != nil {
		return 0, err
	}
	return thumbnails.Prune(ctx, func(locationID int64) bool {
		_, ok := keep[locationID]
		return ok
	})
}

// inlineRasterFile reports a regular file whose content is a raster image a
// page may render inline, the only kind a work image is shown or scaled as.
func inlineRasterFile(path string) (os.FileInfo, bool) {
	file, err := os.Open(path)
	if err != nil {
		return nil, false
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return nil, false
	}
	var prefix [512]byte
	n, err := file.Read(prefix[:])
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, false
	}
	return info, isInlineRasterType(sniffMediaContentType(prefix[:n]))
}

// sniffMediaContentType reads the content type of a work file from its first
// bytes. The standard sniffer does not know AVIF, an ISO-BMFF file like MP4,
// so an ftyp box naming an AVIF brand is read first; any other ftyp file
// keeps the standard answer.
func sniffMediaContentType(prefix []byte) string {
	if image, sequence := record.AVIFBrands(prefix); image || sequence {
		return "image/avif"
	}
	return http.DetectContentType(prefix)
}

// isInlineRasterType reports the sniffed content types of passive raster
// images, which render inline on the authenticated application origin.
func isInlineRasterType(contentType string) bool {
	switch contentType {
	case "image/jpeg", "image/png", "image/gif", "image/webp", "image/bmp", "image/x-icon", "image/avif":
		return true
	}
	return false
}
