package httpapi

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/yexca/kikoto/backend/internal/buildinfo"
	"github.com/yexca/kikoto/backend/internal/kikoeru"
	"github.com/yexca/kikoto/backend/internal/workflow"
)

// remotePlaybackTimeout bounds one proxied remote media response.
const remotePlaybackTimeout = 2 * time.Hour

func remotePlaybackURLAllowed(value string, source remoteSourceForUse) (*url.URL, error) {
	parsed, err := url.Parse(strings.TrimSpace(value))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.User != nil {
		return nil, fmt.Errorf("remote media URL is not allowed")
	}
	if !remotePreviewURLAllowed(parsed, source) {
		return nil, fmt.Errorf("remote media URL is not allowed")
	}
	return parsed, nil
}

var errRemotePlaybackSourceUnavailable = workflow.NewCodedFailure(workflow.FailureSourceMisconfigured, "remote playback source is unavailable")

func remotePlaybackSourceUsable(source remoteSourceForUse) bool {
	return source.ID > 0 && source.Enabled && isRemoteSourceType(source.SourceType) && strings.TrimSpace(source.Endpoint.APIURL) != ""
}

func (s *Server) loadRemotePlaybackSource(ctx context.Context, sourceID int64) (remoteSourceForUse, error) {
	if sourceID <= 0 || s.db == nil {
		return remoteSourceForUse{}, errRemotePlaybackSourceUnavailable
	}
	source, err := s.loadRemoteSourceForUse(ctx, sourceID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return remoteSourceForUse{}, errRemotePlaybackSourceUnavailable
		}
		return remoteSourceForUse{}, err
	}
	if !remotePlaybackSourceUsable(source) {
		return remoteSourceForUse{}, errRemotePlaybackSourceUnavailable
	}
	return source, nil
}

func writeRemotePlaybackSourceError(w http.ResponseWriter, err error) bool {
	if errors.Is(err, errRemotePlaybackSourceUnavailable) || errors.Is(err, sql.ErrNoRows) {
		writeAPIError(w, http.StatusNotFound, "not_found", "remote media source is not available", false)
		return true
	}
	return false
}

func (s *Server) openRemotePlaybackResponse(ctx context.Context, r *http.Request, source remoteSourceForUse, parsed *url.URL) (*http.Response, error) {
	request, err := http.NewRequestWithContext(ctx, r.Method, parsed.String(), nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("User-Agent", buildinfo.UserAgent()+" Kikoeru-compatible client")
	request.Header.Set("Accept-Encoding", "identity")
	for _, header := range []string{"Range", "If-Range", "If-Match", "If-None-Match", "If-Modified-Since", "If-Unmodified-Since"} {
		if value := strings.TrimSpace(r.Header.Get(header)); value != "" {
			request.Header.Set(header, value)
		}
	}
	request.Header.Set("Accept-Language", s.remoteSourceAcceptLanguage(r.Context(), source))
	return s.sourcePlaybackHTTPClient(source, 0).Do(request)
}

func remotePlaybackContentType(response *http.Response, path string) string {
	contentType := strings.TrimSpace(response.Header.Get("Content-Type"))
	if strings.HasPrefix(strings.ToLower(contentType), "audio/") || strings.HasPrefix(strings.ToLower(contentType), "video/") {
		return contentType
	}
	extension := strings.ToLower(filepath.Ext(path))
	switch extension {
	case ".mp3":
		return "audio/mpeg"
	case ".m4a":
		return "audio/mp4"
	case ".flac":
		return "audio/flac"
	case ".wav":
		return "audio/wav"
	case ".wma":
		return "audio/x-ms-wma"
	case ".aiff", ".aif":
		return "audio/aiff"
	case ".mka":
		return "audio/x-matroska"
	case ".oga", ".ogg", ".opus":
		return "audio/ogg"
	case ".aac":
		return "audio/aac"
	case ".mp4", ".m4v", ".ism", ".ismv":
		return "video/mp4"
	case ".webm":
		return "video/webm"
	case ".mkv":
		return "video/x-matroska"
	case ".mov":
		return "video/quicktime"
	case ".avi", ".divx", ".xvid":
		return "video/x-msvideo"
	case ".wmv":
		return "video/x-ms-wmv"
	case ".flv", ".f4v":
		return "video/x-flv"
	case ".mpeg", ".mpg", ".mpe", ".m2v", ".vob":
		return "video/mpeg"
	case ".m2ts", ".mts", ".ts":
		return "video/mp2t"
	case ".3gp":
		return "video/3gpp"
	case ".3g2":
		return "video/3gpp2"
	case ".ogv", ".ogm":
		return "video/ogg"
	case ".asf":
		return "video/x-ms-asf"
	case ".mjpeg", ".mjpg":
		return "video/x-motion-jpeg"
	case ".y4m":
		return "video/x-yuv4mpeg"
	}
	if guessed := mime.TypeByExtension(extension); strings.HasPrefix(strings.ToLower(guessed), "audio/") || strings.HasPrefix(strings.ToLower(guessed), "video/") {
		return guessed
	}
	return ""
}

func copyRemotePlaybackHeaders(w http.ResponseWriter, response *http.Response, contentType string, maxBytes int64) {
	if contentType != "" {
		w.Header().Set("Content-Type", contentType)
	}
	for _, header := range []string{"Content-Range", "Accept-Ranges", "ETag", "Last-Modified"} {
		if value := response.Header.Get(header); value != "" {
			w.Header().Set(header, value)
		}
	}
	if response.ContentLength >= 0 && (maxBytes <= 0 || response.ContentLength <= maxBytes) {
		w.Header().Set("Content-Length", strconv.FormatInt(response.ContentLength, 10))
	}
	w.Header().Set("Cache-Control", "private, no-cache")
	w.Header().Set("X-Content-Type-Options", "nosniff")
}

func (s *Server) serveRemotePlaybackResponse(w http.ResponseWriter, r *http.Request, response *http.Response, path string, maxBytes int64) error {
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode == http.StatusNotModified || response.StatusCode == http.StatusRequestedRangeNotSatisfiable {
		copyRemotePlaybackHeaders(w, response, "", maxBytes)
		w.WriteHeader(response.StatusCode)
		return nil
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		writeAPIError(w, http.StatusBadGateway, "remote_media_unavailable", "remote media source could not be read", true)
		return fmt.Errorf("remote media returned status %d", response.StatusCode)
	}
	if response.ContentLength > maxBytes && maxBytes > 0 {
		writeAPIError(w, http.StatusRequestEntityTooLarge, "remote_media_too_large", "remote media is too large to play", false)
		return fmt.Errorf("remote media exceeds stream limit")
	}
	contentType := remotePlaybackContentType(response, path)
	if contentType == "" {
		writeAPIError(w, http.StatusBadGateway, "remote_media_type_unknown", "remote media type could not be determined", true)
		return fmt.Errorf("remote media content type is not supported")
	}
	copyRemotePlaybackHeaders(w, response, contentType, maxBytes)
	w.WriteHeader(response.StatusCode)
	if r.Method == http.MethodHead {
		return nil
	}
	if maxBytes <= 0 {
		_, err := io.Copy(w, response.Body)
		return err
	}
	limited := &io.LimitedReader{R: response.Body, N: maxBytes}
	if _, err := io.Copy(w, limited); err != nil {
		return err
	}
	if limited.N > 0 {
		return nil
	}
	var extra [1]byte
	read, err := io.ReadFull(response.Body, extra[:])
	if read > 0 {
		return fmt.Errorf("remote media exceeded stream limit")
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return nil
	}
	return err
}

func (s *Server) streamRemoteURL(w http.ResponseWriter, r *http.Request, source remoteSourceForUse, remoteURL string, path string, kind string) {
	_, err := s.playbackProfile(r, kind)
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", err.Error(), false)
		return
	}
	if !remotePlaybackSourceUsable(source) {
		writeAPIError(w, http.StatusNotFound, "not_found", "remote media source is not available", false)
		return
	}
	parsed, err := remotePlaybackURLAllowed(remoteURL, source)
	if err != nil {
		writeAPIFailure(w, err, http.StatusBadGateway, "remote_media_blocked", "remote media source is not allowed", true)
		return
	}
	method := r.Method
	if method != http.MethodGet && method != http.MethodHead {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	contextWithTimeout, cancel := context.WithTimeout(r.Context(), remotePlaybackTimeout)
	defer cancel()
	response, err := s.openRemotePlaybackResponse(contextWithTimeout, r, source, parsed)
	if err != nil {
		writeUpstreamError(w, err)
		return
	}
	maxBytes := s.remoteMediaDownloadLimitBytes(r.Context())
	if response.ContentLength > maxBytes && maxBytes > 0 {
		_ = response.Body.Close()
		writeAPIError(w, http.StatusRequestEntityTooLarge, "remote_media_too_large", "remote media is too large to play", false)
		return
	}
	if err := s.serveRemotePlaybackResponse(w, r, response, path, maxBytes); err != nil {
		logRequestFailure(w, slog.LevelWarn, "remote media proxy failed", 0, err, "path", path)
	}
}

func (s *Server) streamRemoteSourceMedia(w http.ResponseWriter, r *http.Request) {
	id, err := parseInt64PathValue(r, "id")
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "invalid source id", false)
		return
	}
	code := remoteWorkCodeFromPath(r)
	if refuseCustomWorkCode(w, code) {
		return
	}
	path := cleanRemoteRelativePath(r.URL.Query().Get("path"))
	if code == "" || path == "" {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "work code and media path are required", false)
		return
	}
	source, err := s.loadRemotePlaybackSource(r.Context(), id)
	if err != nil {
		if writeRemotePlaybackSourceError(w, err) {
			return
		}
		writeUpstreamError(w, err)
		return
	}
	_, _, tracks, err := s.loadRemoteWorkTracksCached(r.Context(), id, code)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeAPIError(w, http.StatusNotFound, "not_found", "work not found", false)
			return
		}
		writeUpstreamError(w, err)
		return
	}
	remoteURL, kind, ok := remoteMediaTrackURL(tracks, path, "")
	if !ok || (kind != "audio" && kind != "video") {
		writeAPIError(w, http.StatusNotFound, "not_found", "remote media file was not found", false)
		return
	}
	s.streamRemoteURL(w, r, source, remoteURL, path, kind)
}

func remoteMediaTrackURL(nodes []kikoeru.Track, targetPath string, basePath string) (string, string, bool) {
	for index, node := range nodes {
		path := remoteTrackPath(basePath, remoteTrackName(node.Title, index))
		kind := remoteTrackKindForPath(node.Type, path)
		if len(node.Children) > 0 || kind == "folder" {
			if value, childKind, ok := remoteMediaTrackURL(node.Children, targetPath, path); ok {
				return value, childKind, true
			}
			continue
		}
		if path != targetPath {
			continue
		}
		remoteURL := firstNonBlankTrimmed(node.MediaStreamURL, node.StreamLowQualityURL, node.MediaDownloadURL)
		if remoteURL == "" {
			return "", "", false
		}
		return remoteURL, kind, true
	}
	return "", "", false
}
