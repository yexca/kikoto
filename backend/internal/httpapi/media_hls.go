package httpapi

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	hlsProfileVersion               = "hls-v2-720p"
	videoHLSSessionPlaylist         = ".video-hls-session.m3u8"
	hlsSegmentDurationSeconds       = 6.0
	hlsMaximumDurationSeconds       = 24 * 60 * 60
	hlsSegmentMaximumBytes    int64 = 16 << 20
	// Video segment timestamps start here instead of at zero.
	videoHLSTimelineOffsetSeconds = 10.0
)

var (
	hlsSegmentPattern           = regexp.MustCompile(`^segment-([0-9]{6})(\.ts|\.m4s)$`)
	errHLSMediaNotFound         = errors.New("HLS media was not found")
	errHLSMediaUnsupported      = errors.New("HLS media is not supported")
	errHLSPlaybackSourceChanged = errors.New("HLS playback source changed")
	errHLSTranscodeUnavailable  = errors.New("HLS transcoding is unavailable")
)

type videoPlaybackInfoResponse struct {
	Delivery string `json:"delivery"`
	// Conversion says how the server prepares the stream: "none", "remux", or
	// "transcode". Playback needs only Delivery.
	Conversion      string  `json:"conversion"`
	URL             string  `json:"url"`
	DurationSeconds float64 `json:"durationSeconds"`
	Seekable        bool    `json:"seekable"`
	// AudioTracks lists the audio streams of the file, and AudioStream names
	// the one playing; both are absent from a video without audio.
	AudioTracks []videoAudioTrack `json:"audioTracks,omitempty"`
	AudioStream *int              `json:"audioStream,omitempty"`
	// Subtitles lists the embedded text subtitle streams (media_subtitles.go).
	Subtitles []videoSubtitleTrack `json:"subtitles,omitempty"`
}

type hlsPlaybackSource struct {
	LocationID int64
	Path       string
	// Profile is playbackProfileVideo or playbackProfileAudio, the media kind
	// unless the audio player requested the audio of a video.
	Profile string
	// Encode produces the segments of Profile from this media kind.
	Encode   *hlsEncodeProfile
	Revision string
	Duration float64
	Probe    playbackProbe
	// Keyframes places the segments of remuxed video; other playlists follow
	// the six-second grid.
	Keyframes *videoKeyframeIndex
	// AudioTrack is the audio stream, counted among audio streams, that the
	// encodes of a video map; FileRevision is the revision before
	// useAudioTrack derives one for the track.
	AudioTrack   int
	FileRevision string
	// CacheKey names the source's directories in the transcode cache and Route
	// is its API path; a library location leaves both empty for its id and
	// /api/media/{id}.
	CacheKey string
	Route    string
}

func (source hlsPlaybackSource) cacheKey() string {
	if source.CacheKey != "" {
		return source.CacheKey
	}
	return strconv.FormatInt(source.LocationID, 10)
}

func (source hlsPlaybackSource) route() string {
	if source.Route != "" {
		return source.Route
	}
	return fmt.Sprintf("/api/media/%d", source.LocationID)
}

func (source hlsPlaybackSource) segmentCount() int {
	if source.Keyframes != nil {
		return len(source.Keyframes.cuts)
	}
	return hlsSegmentCount(source.Duration)
}

// getMediaPlaybackInfo answers how a library location plays: as video by
// default, or, with the profile query "audio", as the audio player plays it
// (media_audio_playback.go).
func (s *Server) getMediaPlaybackInfo(w http.ResponseWriter, r *http.Request) {
	locationID, err := parseInt64PathValue(r, "id")
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "invalid media location id", false)
		return
	}
	requestedProfile, ok := parseRequestedPlaybackProfile(w, r)
	if !ok {
		return
	}
	if requestedProfile == playbackProfileAudio {
		s.writeAudioPlaybackInfo(w, r, locationID)
		return
	}
	source, err := s.loadHLSPlaybackSource(r.Context(), locationID)
	if err == nil && source.Profile != playbackProfileVideo {
		err = errHLSMediaNotFound
	}
	if err != nil {
		s.writeHLSPlaybackError(w, err, playbackProfileVideo)
		return
	}
	s.writeVideoPlaybackInfo(w, r, source)
}

// writeVideoPlaybackInfo answers how a loaded video source plays: directly,
// as a remux, or as a transcode.
func (s *Server) writeVideoPlaybackInfo(w http.ResponseWriter, r *http.Request, source hlsPlaybackSource) {
	if selectVideoAudioTrack(r, &source) != nil {
		writeInvalidVideoAudioStream(w)
		return
	}
	audioTracks := videoAudioTracks(source.Probe)
	trackQuery := videoAudioTrackQuery(audioTracks, source.AudioTrack)
	subtitles := videoSubtitleTracksFor(source)
	// The player's direct mode plays the file itself, whatever it holds; the
	// browser then plays its first audio stream.
	if forcePlaybackDirect(r) && !forcePlaybackTranscode(r) {
		query := url.Values{"profile": []string{playbackProfileVideo}, "original": []string{"1"}}
		writeJSON(w, http.StatusOK, videoPlaybackInfoResponse{
			Delivery: "direct", Conversion: "none", URL: source.route() + "/stream?" + query.Encode(),
			DurationSeconds: source.Duration, Seekable: true,
			AudioTracks: audioTracks, AudioStream: selectedVideoAudioStream(audioTracks, 0),
			Subtitles: subtitles,
		})
		return
	}
	// A client asks for a transcode after direct playback failed, which a
	// remux of the same video stream would repeat.
	if !forcePlaybackTranscode(r) {
		capabilities := playbackCapabilities(r)
		// The browser chooses the audio of a file it plays directly, so only
		// the first audio stream plays directly.
		if _, direct := directPlaybackContentType(source.Probe, playbackProfileVideo, capabilities); direct && source.AudioTrack == 0 {
			query := url.Values{"profile": []string{playbackProfileVideo}}
			if values := sortedPlaybackCapabilities(capabilities); len(values) > 0 {
				query.Set("capabilities", strings.Join(values, ","))
			}
			writeJSON(w, http.StatusOK, videoPlaybackInfoResponse{
				Delivery: "direct", Conversion: "none", URL: source.route() + "/stream?" + query.Encode(),
				DurationSeconds: source.Duration, Seekable: true,
				AudioTracks: audioTracks, AudioStream: selectedVideoAudioStream(audioTracks, source.AudioTrack),
				Subtitles: subtitles,
			})
			return
		}
		if remux := s.videoRemuxAvailable(r.Context(), source, capabilities); remux != nil {
			writeJSON(w, http.StatusOK, videoPlaybackInfoResponse{
				Delivery:        "hls",
				Conversion:      "remux",
				URL:             fmt.Sprintf("%s/hls/index.m3u8?v=%s%s", source.route(), remux.revision(source), trackQuery),
				DurationSeconds: source.Duration,
				Seekable:        true,
				AudioTracks:     audioTracks,
				AudioStream:     selectedVideoAudioStream(audioTracks, source.AudioTrack),
				Subtitles:       subtitles,
			})
			return
		}
	}
	revision := source.Revision
	if encoder, ok := s.readyVideoHardwareEncoder(); ok && !s.videoHardwareFailedRecently(encoder, source.Path) {
		revision = videoHardwareRevision(source, encoder.mode)
	}
	writeJSON(w, http.StatusOK, videoPlaybackInfoResponse{
		Delivery:        "hls",
		Conversion:      "transcode",
		URL:             fmt.Sprintf("%s/hls/index.m3u8?v=%s%s", source.route(), revision, trackQuery),
		DurationSeconds: source.Duration,
		Seekable:        true,
		AudioTracks:     audioTracks,
		AudioStream:     selectedVideoAudioStream(audioTracks, source.AudioTrack),
		Subtitles:       subtitles,
	})
}

// videoRemuxAvailable returns the remux the client gets of the source, or nil:
// it decodes the video stream in that remux's segments, the source's bitrate
// and keyframes fit the remux limits, and that remux of this revision has not
// failed recently.
func (s *Server) videoRemuxAvailable(ctx context.Context, source hlsPlaybackSource, capabilities map[string]bool) *videoRemux {
	info, err := os.Stat(source.Path)
	if err != nil {
		return nil
	}
	remux := remuxForVideo(source, capabilities, info.Size())
	if remux == nil || s.mediaPreparationFailures.failedRecently(mediaPreparationFailureKey(remux.profile.name, source.Path, info)) {
		return nil
	}
	_, err = s.videoKeyframeIndex(ctx, source, videoKeyframeIndexInfoWait)
	if err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, errRealtimeResourceBusy) {
		slog.Info("video is transcoded because it cannot be remuxed", "location_id", source.LocationID, "error", err)
	}
	if err != nil {
		return nil
	}
	return remux
}

func sortedPlaybackCapabilities(capabilities map[string]bool) []string {
	values := make([]string, 0, len(capabilities))
	for capability, enabled := range capabilities {
		if enabled {
			values = append(values, capability)
		}
	}
	sort.Strings(values)
	return values
}

// serveMediaHLS serves the HLS VOD playlist and segments of a local or cached
// video or audio file. Segments come from continuous encoding sessions (see
// media_hls_session.go). The profile query "audio" plays only the audio of a
// video, for the audio player.
func (s *Server) serveMediaHLS(w http.ResponseWriter, r *http.Request) {
	file, segmentMatch, ok := parseHLSResourceFile(w, r)
	if !ok {
		return
	}
	locationID, err := parseInt64PathValue(r, "id")
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "invalid media location id", false)
		return
	}
	requestedProfile, ok := parseRequestedPlaybackProfile(w, r)
	if !ok {
		return
	}
	source, err := s.loadHLSPlaybackSourceProfile(r.Context(), locationID, requestedProfile)
	if err != nil {
		s.writeHLSPlaybackError(w, err, "media")
		return
	}
	s.serveHLSResource(w, r, source, file, segmentMatch, requestedProfile)
}

// serveHLSResource serves the playlist, initialization section, or segment
// file of a loaded source; segmentMatch is the segment name's match.
func (s *Server) serveHLSResource(w http.ResponseWriter, r *http.Request, source hlsPlaybackSource, file string, segmentMatch []string, requestedProfile string) {
	if selectVideoAudioTrack(r, &source) != nil {
		writeInvalidVideoAudioStream(w)
		return
	}
	profile := source.Encode
	playlistRevision, softwareRevision := source.Revision, source.Revision
	var hardware *videoHardwareEncoder
	revision := strings.TrimSpace(r.URL.Query().Get("v"))
	switch {
	case revision == "" || revision == source.Revision:
	case source.Encode == &videoHLSProfile &&
		(revision == videoHardwareRevision(source, videoHardwareQSV) || revision == videoHardwareRevision(source, videoHardwareVAAPI)):
		// Playback info names a hardware encode by its own revision. Its
		// playlist has the software grid, so the software encode produces its
		// segments when the encoder is off, changed, or failed for this file.
		playlistRevision = revision
		if encoder, ok := s.readyVideoHardwareEncoder(); ok && revision == videoHardwareRevision(source, encoder.mode) &&
			!s.videoHardwareFailedRecently(encoder, source.Path) {
			source.Revision, profile, hardware = revision, videoHardwareHLSProfile(encoder), &encoder
		}
	default:
		// Playback info names a remux by its own revision of the source.
		remux := videoRemuxOfRevision(source, revision)
		if source.Profile != playbackProfileVideo || remux == nil {
			s.writeHLSPlaybackError(w, errHLSPlaybackSourceChanged, source.Profile)
			return
		}
		if !remux.copyable(firstPlaybackStream(source.Probe, "video")) {
			s.writeHLSPlaybackError(w, errHLSMediaUnsupported, source.Profile)
			return
		}
		keyframes, err := s.videoKeyframeIndex(r.Context(), source, hlsSegmentWait)
		if err != nil {
			if errors.Is(err, errVideoKeyframeIndexUnusable) {
				err = errHLSMediaUnsupported
			}
			s.writeHLSPlaybackError(w, err, source.Profile)
			return
		}
		source.Revision, source.Keyframes, profile = revision, keyframes, remux.profile
		playlistRevision = revision
	}
	if file == "index.m3u8" {
		// Segments repeat the requested profile, which selects their encode.
		segmentQuery := url.Values{"v": []string{playlistRevision}}
		if requestedProfile != "" {
			segmentQuery.Set("profile", requestedProfile)
		}
		if value := r.URL.Query().Get(videoAudioStreamQuery); value != "" {
			segmentQuery.Set(videoAudioStreamQuery, value)
		}
		// A playlist read with a ticket hands the ticket to its sections,
		// which the player requests without headers.
		if ticket := requestMediaTicket(r.Context()); ticket != "" {
			segmentQuery.Set(mediaTicketQuery, ticket)
		}
		playlist := buildHLSPlaylist(source.Duration, segmentQuery.Encode())
		if source.Keyframes != nil {
			playlist = buildHLSPlaylistOfSegments(source.Keyframes.durations(), segmentQuery.Encode(), profile.segmentFormat())
		}
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		w.Header().Set("Cache-Control", "private, no-cache")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		// The player's failure check reads this to know the stream is already converted.
		w.Header().Set("X-Kikoto-Playback-Delivery", "transcoded")
		_, _ = w.Write([]byte(playlist))
		return
	}
	if file == hlsFMP4Segments.initSection {
		if profile.segmentFormat().initSection != file {
			writeAPIError(w, http.StatusNotFound, "hls_resource_not_found", "playback resource was not found", false)
			return
		}
		s.serveHLSInitSection(w, r, profile, source)
		return
	}
	segmentIndex, err := strconv.Atoi(segmentMatch[1])
	if err != nil || segmentIndex < 0 || segmentIndex >= source.segmentCount() || segmentMatch[2] != profile.segmentFormat().extension {
		writeAPIError(w, http.StatusNotFound, "hls_segment_not_found", "playback segment was not found", false)
		return
	}
	err = s.serveHLSSessionSegment(w, r, profile, source, segmentIndex)
	// A failed hardware encode is remembered, and the software encode
	// produces the segment instead.
	if hardware != nil && errors.Is(err, errHLSTranscodeUnavailable) && s.videoHardwareFailedRecently(*hardware, source.Path) {
		slog.Warn("hardware video encode failed; encoding in software", "location_id", source.LocationID, "mode", hardware.mode, "error", err)
		source.Revision = softwareRevision
		err = s.serveHLSSessionSegment(w, r, &videoHLSProfile, source, segmentIndex)
	}
	if err != nil {
		if !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
			logRequestFailure(w, slog.LevelWarn, "playback segment preparation failed", 0, err, "location_id", source.LocationID, "profile", source.Profile, "segment", segmentIndex)
		}
		if errors.Is(err, errRealtimeResourceBusy) {
			w.Header().Set("Retry-After", "1")
			writeAPIError(w, http.StatusServiceUnavailable, "media_transcode_busy", "media playback is temporarily busy", true)
			return
		}
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return
		}
		if errors.Is(err, errHLSSegmentNotFound) {
			writeAPIError(w, http.StatusNotFound, "hls_segment_not_found", "playback segment was not found", false)
			return
		}
		if errors.Is(err, errHLSTranscodeUnavailable) {
			writeAPIError(w, http.StatusServiceUnavailable, "media_transcode_unavailable", source.Profile+" playback preparation failed", true)
			return
		}
		writeAPIError(w, http.StatusInsufficientStorage, "transcode_cache_unavailable", source.Profile+" playback cache is unavailable", true)
	}
}

// parseHLSResourceFile reads the playlist, initialization section, or segment
// name of an HLS request and its segment match, answering 404 for any other.
func parseHLSResourceFile(w http.ResponseWriter, r *http.Request) (string, []string, bool) {
	file := strings.TrimSpace(r.PathValue("file"))
	segmentMatch := hlsSegmentPattern.FindStringSubmatch(file)
	if file != "index.m3u8" && file != hlsFMP4Segments.initSection && segmentMatch == nil {
		writeAPIError(w, http.StatusNotFound, "hls_resource_not_found", "playback resource was not found", false)
		return "", nil, false
	}
	return file, segmentMatch, true
}

// parseRequestedPlaybackProfile reads the optional profile query, empty for the
// media kind itself, answering 400 for an unknown profile.
func parseRequestedPlaybackProfile(w http.ResponseWriter, r *http.Request) (string, bool) {
	requestedProfile := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("profile")))
	if requestedProfile != "" && requestedProfile != playbackProfileAudio && requestedProfile != playbackProfileVideo {
		writeAPIError(w, http.StatusBadRequest, "invalid_playback_profile", "playback profile is invalid", false)
		return "", false
	}
	return requestedProfile, true
}

// writeHLSPlaybackError names the media in messages as noun: "video", "audio",
// or "media" before the kind is known.
func (s *Server) writeHLSPlaybackError(w http.ResponseWriter, err error, noun string) {
	if writeLibraryStorageError(w, err) {
		return
	}
	switch {
	case errors.Is(err, errHLSMediaNotFound):
		writeAPIError(w, http.StatusNotFound, "media_not_found", "media file was not found", false)
	case errors.Is(err, errHLSMediaUnsupported):
		writeAPIError(w, http.StatusUnprocessableEntity, "media_hls_unsupported", noun+" cannot be prepared for seekable playback", false)
	case errors.Is(err, errHLSPlaybackSourceChanged):
		writeAPIError(w, http.StatusConflict, "playback_source_changed", noun+" source changed; reload playback", true)
	case errors.Is(err, errRealtimeResourceBusy):
		w.Header().Set("Retry-After", "1")
		writeAPIError(w, http.StatusServiceUnavailable, "media_probe_busy", "media playback inspection is temporarily busy", true)
	default:
		writeAPIFailure(w, err, http.StatusServiceUnavailable, "media_playback_unavailable", noun+" playback preparation is unavailable", true)
	}
}

func (s *Server) loadHLSPlaybackSource(ctx context.Context, locationID int64) (hlsPlaybackSource, error) {
	return s.loadHLSPlaybackSourceProfile(ctx, locationID, "")
}

// hlsPlaybackProfile selects what an HLS playlist of a media kind plays: the
// kind itself when requested is empty, or the audio alone of a video. The
// profile version is part of the revision, so the sessions of one file under
// different profiles never share segments.
func hlsPlaybackProfile(kind string, requested string) (profile string, encode *hlsEncodeProfile, version string, ok bool) {
	switch {
	case kind == "audio" && (requested == "" || requested == playbackProfileAudio):
		return playbackProfileAudio, &audioHLSProfile, audioHLSProfileVersion, true
	case kind == "video" && (requested == "" || requested == playbackProfileVideo):
		return playbackProfileVideo, &videoHLSProfile, hlsProfileVersion, true
	case kind == "video" && requested == playbackProfileAudio:
		return playbackProfileAudio, &videoAudioHLSProfile, videoAudioHLSProfileVersion, true
	}
	return "", nil, "", false
}

// localPlaybackFile is an available local or cached audio or video file that
// the server reads itself.
type localPlaybackFile struct {
	target mediaStreamTarget
	// Kind is the effective media kind, "audio" or "video".
	Kind string
	Path string
	Info os.FileInfo
}

// loadLocalPlaybackFile resolves a library location to a readable local or
// cached audio or video file, or errHLSMediaNotFound.
func (s *Server) loadLocalPlaybackFile(ctx context.Context, locationID int64) (localPlaybackFile, error) {
	target, err := s.loadMediaStreamTarget(ctx, locationID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return localPlaybackFile{}, errHLSMediaNotFound
		}
		return localPlaybackFile{}, err
	}
	kind := effectiveMediaKind(target.Kind, target.RelativePath)
	if (target.LocationType != "local" && target.LocationType != "cache") || target.Availability != "available" || (kind != "video" && kind != "audio") {
		return localPlaybackFile{}, errHLSMediaNotFound
	}
	if err := s.ensureMediaLocationReadable(ctx, target.LocationType, target.RelativePath); err != nil {
		return localPlaybackFile{}, err
	}
	root := s.cfg.DataRoot
	if target.LocationType == "cache" {
		root = s.cfg.CacheRoot
	}
	mediaPath, err := safeResolvedPath(root, target.RelativePath)
	if err != nil {
		return localPlaybackFile{}, errHLSMediaNotFound
	}
	info, err := os.Stat(mediaPath)
	if err != nil || !info.Mode().IsRegular() {
		return localPlaybackFile{}, errHLSMediaNotFound
	}
	return localPlaybackFile{target: target, Kind: kind, Path: mediaPath, Info: info}, nil
}

func (s *Server) loadHLSPlaybackSourceProfile(ctx context.Context, locationID int64, requestedProfile string) (hlsPlaybackSource, error) {
	file, err := s.loadLocalPlaybackFile(ctx, locationID)
	if err != nil {
		return hlsPlaybackSource{}, err
	}
	target, kind, mediaPath, info := file.target, file.Kind, file.Path, file.Info
	probe, err := s.probePlaybackFile(ctx, mediaPath)
	if err != nil {
		return hlsPlaybackSource{}, err
	}
	profile, encode, profileVersion, ok := hlsPlaybackProfile(kind, requestedProfile)
	if !ok {
		return hlsPlaybackSource{}, errHLSMediaNotFound
	}
	if firstPlaybackStream(probe, profile) == nil {
		return hlsPlaybackSource{}, errHLSMediaUnsupported
	}
	duration := playbackDurationSeconds(target, probe)
	if duration <= 0 || duration > hlsMaximumDurationSeconds || math.IsNaN(duration) || math.IsInf(duration, 0) {
		return hlsPlaybackSource{}, errHLSMediaUnsupported
	}
	revisionInput := fmt.Sprintf("%s\x00%d\x00%s\x00%d\x00%d", profileVersion, locationID, filepath.ToSlash(target.RelativePath), info.Size(), info.ModTime().UnixNano())
	revision := sha256.Sum256([]byte(revisionInput))
	return hlsPlaybackSource{
		LocationID: locationID,
		Path:       mediaPath,
		Profile:    profile,
		Encode:     encode,
		Revision:   fmt.Sprintf("%x", revision[:12]),
		Duration:   duration,
		Probe:      probe,
	}, nil
}

func playbackDurationSeconds(target mediaStreamTarget, probe playbackProbe) float64 {
	if value, err := strconv.ParseFloat(strings.TrimSpace(probe.Format.Duration), 64); err == nil && value > 0 {
		return value
	}
	if target.Duration.Valid && target.Duration.Int64 > 0 {
		return float64(target.Duration.Int64)
	}
	return 0
}

func hlsSegmentCount(duration float64) int {
	return int(math.Ceil(duration / hlsSegmentDurationSeconds))
}

func hlsSegmentWindow(duration float64, index int) (float64, float64) {
	start := float64(index) * hlsSegmentDurationSeconds
	return start, math.Min(hlsSegmentDurationSeconds, math.Max(0, duration-start))
}

// buildHLSPlaylist lists the segments of duration, each URL with segmentQuery.
func buildHLSPlaylist(duration float64, segmentQuery string) string {
	durations := make([]float64, hlsSegmentCount(duration))
	for index := range durations {
		_, durations[index] = hlsSegmentWindow(duration, index)
	}
	return buildHLSPlaylistOfSegments(durations, segmentQuery, &hlsMPEGTSSegments)
}

// buildHLSPlaylistOfSegments lists segments of the given durations and
// format, each URL with segmentQuery.
func buildHLSPlaylistOfSegments(durations []float64, segmentQuery string, format *hlsSegmentFormat) string {
	var playlist strings.Builder
	playlist.WriteString("#EXTM3U\n")
	if format.initSection != "" {
		// EXT-X-MAP needs version 6; FFmpeg's fMP4 playlists declare 7.
		playlist.WriteString("#EXT-X-VERSION:7\n")
	} else {
		playlist.WriteString("#EXT-X-VERSION:3\n")
	}
	// The target duration is the longest segment rounded up.
	fmt.Fprintf(&playlist, "#EXT-X-TARGETDURATION:%d\n", int(math.Ceil(slices.Max(durations)-0.0005)))
	playlist.WriteString("#EXT-X-MEDIA-SEQUENCE:0\n")
	playlist.WriteString("#EXT-X-PLAYLIST-TYPE:VOD\n")
	playlist.WriteString("#EXT-X-INDEPENDENT-SEGMENTS\n")
	if format.initSection != "" {
		fmt.Fprintf(&playlist, "#EXT-X-MAP:URI=\"%s?%s\"\n", format.initSection, segmentQuery)
	}
	for index, duration := range durations {
		fmt.Fprintf(&playlist, "#EXTINF:%.3f,\nsegment-%06d%s?%s\n", duration, index, format.extension, segmentQuery)
	}
	playlist.WriteString("#EXT-X-ENDLIST\n")
	return playlist.String()
}

func serveCachedHLSSegment(w http.ResponseWriter, r *http.Request, absolutePath string, contentType string) error {
	file, err := os.Open(absolutePath)
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return fmt.Errorf("cached HLS segment is unavailable")
	}
	if time.Since(info.ModTime()) > 5*time.Minute {
		now := time.Now()
		if err := os.Chtimes(absolutePath, now, now); err == nil {
			info, _ = file.Stat()
		}
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, filepath.Base(absolutePath), info.ModTime(), file)
	return nil
}

func validCachedHLSSegment(path string, maximumBytes int64) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular() && info.Size() > 0 && info.Size() <= maximumBytes
}

// Video HLS encodes stop a few minutes ahead of the viewer and when no request
// arrives for a minute, because a 720p H.264 encode keeps a transcode slot and
// two CPU threads busy for as long as it runs.
var videoHLSProfile = hlsEncodeProfile{
	name:     "video-hls",
	cacheDir: "hls",
	playlist: videoHLSSessionPlaylist,
	// Six minutes ahead of the viewer, refilled two minutes before a gap.
	aheadSegments:      60,
	refillLeadSegments: 20,
	// Restarting at a later segment produces it sooner than encoding the
	// segments before it.
	waitWindowSegments:  2,
	maximumSegments:     60 + 20,
	segmentMaximumBytes: hlsSegmentMaximumBytes,
	// 2800 kbit/s video and 128 kbit/s audio are about 2.2 MB per segment, and
	// the rate control buffer allows a segment to exceed that average.
	reservation: fixedHLSSegmentReservation(60+20, 3<<20),
	idleTimeout: time.Minute,
	args: func(source hlsPlaybackSource, outputDir string, startIndex int) []string {
		return withVideoAudioTrack(videoHLSFFmpegArgs(source.Path, outputDir, startIndex, source.Duration), source.AudioTrack)
	},
}

func videoHLSFFmpegArgs(input string, outputDir string, startIndex int, durationSeconds float64) []string {
	return videoHLSEncodeArgs(nil, input, outputDir, startIndex, durationSeconds)
}

// videoHLSEncodeArgs encodes with libx264, or with a hardware encoder that
// receives the same CPU-decoded and scaled frames.
func videoHLSEncodeArgs(hardware *videoHardwareEncoder, input string, outputDir string, startIndex int, durationSeconds float64) []string {
	start := float64(startIndex) * hlsSegmentDurationSeconds
	formatSeconds := func(value float64) string { return strconv.FormatFloat(value, 'f', 3, 64) }
	var device []string
	upload := ""
	codec := []string{
		"-c:v", "libx264", "-threads:v", "2", "-preset", "veryfast",
		"-crf", "24", "-maxrate", "2800k", "-bufsize", "5600k", "-pix_fmt", "yuv420p", "-sc_threshold", "0",
	}
	if hardware != nil {
		device, upload, codec = hardware.hardwareArgs()
	}
	args := []string{
		"-nostdin", "-hide_banner", "-loglevel", "error", "-y",
		"-threads", "2", "-filter_threads", "1", "-max_alloc", "268435456",
		"-protocol_whitelist", "file,pipe",
	}
	args = append(args, device...)
	args = append(args,
		"-ss", formatSeconds(start), "-i", input,
		"-map", "0:v:0", "-map", "0:a:0?", "-map_metadata", "-1", "-sn", "-dn",
		// Cloning the last frame keeps a video stream ending before the audio
		// cutting segments until the published duration, where -t ends it.
		"-vf", "tpad=stop=-1:stop_mode=clone,"+
			"scale=w='min(1280,iw)':h='min(720,ih)':force_original_aspect_ratio=decrease:force_divisible_by=2,"+
			"pad=width=ceil(iw/2)*2:height=ceil(ih/2)*2:x=0:y=0"+upload,
		"-t", formatSeconds(durationSeconds-start),
		// A constant frame rate puts a frame at every segment boundary of a
		// variable or sparse frame rate source.
		"-fps_mode", "cfr", "-fpsmax", "60",
	)
	args = append(args, codec...)
	args = append(args,
		// Keyframes, where the HLS muxer cuts segments, fall only on the
		// six-second grid that the published playlist describes.
		"-g", "600",
		"-force_key_frames", "expr:gte(t,n_forced*"+strconv.FormatFloat(hlsSegmentDurationSeconds, 'f', -1, 64)+")",
		"-c:a", "aac", "-threads:a", "1", "-b:a", "128k", "-ac", "2", "-ar", "48000",
		// Every session writes the timestamps of one shared timeline, offset so
		// that B-frame decode timestamps stay positive from the first segment;
		// FFmpeg would otherwise shift only the session that starts at zero.
		"-output_ts_offset", formatSeconds(start+videoHLSTimelineOffsetSeconds),
		// Strict interleaving keeps each audio packet in the segment of its
		// timestamp even when the video encoder lags behind the audio.
		"-max_interleave_delta", "0",
		"-muxdelay", "0", "-muxpreload", "0",
	)
	return append(args, hlsSegmentFFmpegOutputArgs(outputDir, videoHLSSessionPlaylist, startIndex)...)
}
