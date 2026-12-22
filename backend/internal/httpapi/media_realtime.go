package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// realtimeProbeTimeout bounds one playback probe, the wait for a probe slot
// included. It is a variable only so that the package's tests, which run
// probes beside many other tests, can set a longer bound before they start.
var realtimeProbeTimeout = 5 * time.Second

const (
	realtimeProbeQueueTimeout     = 1 * time.Second
	realtimeProbeSlotsSize        = 2
	realtimeProbeQueueSize        = 2
	realtimeProbeCacheTTL         = 2 * time.Minute
	realtimeProbeCacheSize        = 128
	realtimeTranscodeStartup      = 15 * time.Second
	realtimeTranscodeTimeout      = 2 * time.Hour
	realtimeTranscodeQueueTimeout = 1 * time.Second
	// The administrator sets how many transcodes run at once, server-wide,
	// within these bounds; realtimeTranscodeSlotsSize is the default.
	realtimeTranscodeSlotsSetting = "realtime_transcode_slots"
	realtimeTranscodeSlotsSize    = 2
	realtimeTranscodeSlotsMinimum = 1
	realtimeTranscodeSlotsMaximum = 5
	realtimeTranscodeQueueSize    = 2
	realtimeProbeOutputLimit      = 128 << 10
)

const (
	playbackProfileAudio = "audio"
	playbackProfileVideo = "video"
)

// capAudioHLS is declared by a client that plays an audio HLS playlist. It is
// not a format, and no stream request needs it.
const capAudioHLS = "audio-hls"

const (
	capAudioMP3            = "audio-mp3"
	capAudioMP4AAC         = "audio-mp4-aac"
	capAudioFLAC           = "audio-flac"
	capAudioOggOpus        = "audio-ogg-opus"
	capAudioOggVorbis      = "audio-ogg-vorbis"
	capAudioWebMOpus       = "audio-webm-opus"
	capAudioWebMVorbis     = "audio-webm-vorbis"
	capAudioWAV            = "audio-wav"
	capVideoMP4H264AAC     = "video-mp4-h264-aac"
	capVideoMP4H264MP3     = "video-mp4-h264-mp3"
	capVideoMP4H264NoAudio = "video-mp4-h264-noaudio"
	capVideoWebMVP8Opus    = "video-webm-vp8-opus"
	capVideoWebMVP8Vorbis  = "video-webm-vp8-vorbis"
	capVideoWebMVP8NoAudio = "video-webm-vp8-noaudio"
	capVideoWebMVP9Opus    = "video-webm-vp9-opus"
	capVideoWebMVP9Vorbis  = "video-webm-vp9-vorbis"
	capVideoWebMVP9NoAudio = "video-webm-vp9-noaudio"
)

type playbackProbe struct {
	Format  playbackProbeFormat   `json:"format"`
	Streams []playbackProbeStream `json:"streams"`
}

type playbackProbeFormat struct {
	FormatName string `json:"format_name"`
	Duration   string `json:"duration"`
}

type playbackProbeStream struct {
	CodecType string `json:"codec_type"`
	CodecName string `json:"codec_name"`
	Profile   string `json:"profile"`
	Level     int    `json:"level"`
	CodecTag  string `json:"codec_tag_string"`
	PixelFmt  string `json:"pix_fmt"`
	Width     int    `json:"width"`
	Height    int    `json:"height"`
	// Audio track and subtitle fields; see media_audio_tracks.go and
	// media_subtitles.go.
	StreamIndex int                      `json:"index"`
	Channels    int                      `json:"channels"`
	Disposition playbackProbeDisposition `json:"disposition"`
	Tags        playbackProbeTags        `json:"tags"`
}

type playbackProbeCacheEntry struct {
	Probe     playbackProbe
	SizeBytes int64
	ModTime   time.Time
	ExpiresAt time.Time
	UsedAt    time.Time
}

type limitedCommandOutput struct {
	buffer   bytes.Buffer
	limit    int
	exceeded bool
}

type transcodeStartResult struct {
	data []byte
	err  error
}

func readTranscodeStart(ctx context.Context, reader io.Reader) ([]byte, error) {
	result := make(chan transcodeStartResult, 1)
	go func() {
		buffer := make([]byte, 32<<10)
		count, err := reader.Read(buffer)
		result <- transcodeStartResult{data: buffer[:count], err: err}
	}()
	timer := time.NewTimer(realtimeTranscodeStartup)
	defer timer.Stop()
	select {
	case value := <-result:
		return value.data, value.err
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-timer.C:
		return nil, fmt.Errorf("media transcoding did not start")
	}
}

func writeTranscodeFailure(w http.ResponseWriter, err error) error {
	writeAPIError(w, http.StatusServiceUnavailable, "media_transcode_unavailable", "media playback preparation failed", true)
	return err
}

func (output *limitedCommandOutput) Write(value []byte) (int, error) {
	remaining := output.limit - output.buffer.Len()
	if remaining <= 0 {
		output.exceeded = true
		return 0, io.ErrShortBuffer
	}
	if len(value) > remaining {
		_, _ = output.buffer.Write(value[:remaining])
		output.exceeded = true
		return remaining, io.ErrShortBuffer
	}
	return output.buffer.Write(value)
}

func (s *Server) playbackProfile(r *http.Request, kind string) (string, error) {
	profile := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("profile")))
	if profile == "" {
		if kind == "video" {
			return playbackProfileVideo, nil
		}
		if kind == "audio" {
			return playbackProfileAudio, nil
		}
		return "", fmt.Errorf("media kind is not playable")
	}
	if profile != playbackProfileAudio && profile != playbackProfileVideo {
		return "", fmt.Errorf("invalid playback profile")
	}
	if profile == playbackProfileVideo && kind != "video" {
		return "", fmt.Errorf("video profile requires video media")
	}
	if profile == playbackProfileAudio && kind != "audio" && kind != "video" {
		return "", fmt.Errorf("audio profile requires audio media")
	}
	return profile, nil
}

func playbackCapabilities(r *http.Request) map[string]bool {
	values := strings.Split(strings.TrimSpace(r.URL.Query().Get("capabilities")), ",")
	allowed := slices.Concat([]string{
		capAudioMP3, capAudioMP4AAC, capAudioFLAC, capAudioOggOpus,
		capAudioOggVorbis, capAudioWebMOpus, capAudioWebMVorbis, capAudioWAV, capAudioHLS,
	}, videoPlaybackCapabilityKeys)
	// Only known keys are kept, so the result is bounded by the allow list.
	result := make(map[string]bool)
	for _, value := range values {
		value = strings.ToLower(strings.TrimSpace(value))
		if slices.Contains(allowed, value) {
			result[value] = true
		}
	}
	return result
}

func forcePlaybackTranscode(r *http.Request) bool {
	value := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("forceTranscode")))
	return value == "1" || value == "true" || value == "yes"
}

func forcePlaybackDirect(r *http.Request) bool {
	value := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("forceDirect")))
	return value == "1" || value == "true" || value == "yes"
}

// playbackOriginal reports a stream request for the file itself, which the
// player's direct mode sends: nothing is probed or converted, whatever the
// file holds.
func playbackOriginal(r *http.Request) bool {
	value := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("original")))
	return value == "1" || value == "true" || value == "yes"
}

type realtimeResourceKind uint8

const (
	realtimeResourceProbe realtimeResourceKind = iota
	realtimeResourceTranscode
	// Subtitle extraction reads a whole video file but encodes almost
	// nothing, so it has a slot of its own instead of a transcode slot.
	realtimeResourceSubtitle
)

var errRealtimeResourceBusy = errors.New("realtime media resource is busy")

// errMediaProbeRejected marks a probe that ran to completion and could not use
// the file. The same file version fails the same way, unlike a timeout.
var errMediaProbeRejected = errors.New("media probe rejected the file")

// realtimeLimiterFor returns the server's limiter of a resource kind. The
// transcode limiter starts at the configured slot count.
func (s *Server) realtimeLimiterFor(ctx context.Context, kind realtimeResourceKind) *realtimeLimiter {
	s.realtimeResourceMu.Lock()
	defer s.realtimeResourceMu.Unlock()
	switch kind {
	case realtimeResourceProbe:
		if s.realtimeProbes == nil {
			s.realtimeProbes = newRealtimeLimiter(realtimeProbeSlotsSize, realtimeProbeQueueSize)
		}
		return s.realtimeProbes
	case realtimeResourceSubtitle:
		if s.subtitleExtractions == nil {
			s.subtitleExtractions = newRealtimeLimiter(videoSubtitleExtractSlots, videoSubtitleExtractQueueSize)
		}
		return s.subtitleExtractions
	default:
		if s.realtimeTranscodes == nil {
			s.realtimeTranscodes = newRealtimeLimiter(s.configuredRealtimeTranscodeSlots(context.WithoutCancel(ctx)), realtimeTranscodeQueueSize)
		}
		return s.realtimeTranscodes
	}
}

// configuredRealtimeTranscodeSlots returns how many transcodes the
// administrator lets run at once, or the default.
func (s *Server) configuredRealtimeTranscodeSlots(ctx context.Context) int {
	if s.db == nil {
		return realtimeTranscodeSlotsSize
	}
	slots := s.settingIntContext(ctx, realtimeTranscodeSlotsSetting, realtimeTranscodeSlotsSize)
	if slots < realtimeTranscodeSlotsMinimum || slots > realtimeTranscodeSlotsMaximum {
		return realtimeTranscodeSlotsSize
	}
	return slots
}

func (s *Server) acquireRealtimeProbe(ctx context.Context) (func(), error) {
	return s.realtimeLimiterFor(ctx, realtimeResourceProbe).acquire(ctx, realtimeProbeQueueTimeout)
}

func (s *Server) acquireRealtimeTranscode(ctx context.Context) (func(), error) {
	return s.realtimeLimiterFor(ctx, realtimeResourceTranscode).acquire(ctx, realtimeTranscodeQueueTimeout)
}

func (s *Server) acquireSubtitleExtraction(ctx context.Context) (func(), error) {
	return s.realtimeLimiterFor(ctx, realtimeResourceSubtitle).acquire(ctx, videoSubtitleExtractQueueWait)
}

func (s *Server) cachedPlaybackProbe(path string, sizeBytes int64, modTime time.Time) (playbackProbe, bool) {
	now := time.Now()
	s.realtimeProbeCacheMu.Lock()
	defer s.realtimeProbeCacheMu.Unlock()
	if s.realtimeProbeCache == nil {
		s.realtimeProbeCache = make(map[string]playbackProbeCacheEntry)
	}
	entry, ok := s.realtimeProbeCache[path]
	if !ok || now.After(entry.ExpiresAt) || entry.SizeBytes != sizeBytes || !entry.ModTime.Equal(modTime) {
		if ok {
			delete(s.realtimeProbeCache, path)
		}
		return playbackProbe{}, false
	}
	entry.UsedAt = now
	s.realtimeProbeCache[path] = entry
	return entry.Probe, true
}

func (s *Server) cachePlaybackProbe(path string, info os.FileInfo, probe playbackProbe) {
	now := time.Now()
	s.realtimeProbeCacheMu.Lock()
	defer s.realtimeProbeCacheMu.Unlock()
	if s.realtimeProbeCache == nil {
		s.realtimeProbeCache = make(map[string]playbackProbeCacheEntry)
	}
	for key, entry := range s.realtimeProbeCache {
		if now.After(entry.ExpiresAt) {
			delete(s.realtimeProbeCache, key)
		}
	}
	for len(s.realtimeProbeCache) >= realtimeProbeCacheSize {
		var oldestKey string
		var oldest time.Time
		for key, entry := range s.realtimeProbeCache {
			if oldestKey == "" || entry.UsedAt.Before(oldest) {
				oldestKey, oldest = key, entry.UsedAt
			}
		}
		if oldestKey == "" {
			break
		}
		delete(s.realtimeProbeCache, oldestKey)
	}
	s.realtimeProbeCache[path] = playbackProbeCacheEntry{
		Probe: probe, SizeBytes: info.Size(), ModTime: info.ModTime(),
		ExpiresAt: now.Add(realtimeProbeCacheTTL), UsedAt: now,
	}
}

func (s *Server) probePlaybackFile(ctx context.Context, path string) (playbackProbe, error) {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return playbackProbe{}, fmt.Errorf("media file was not found")
	}
	if probe, ok := s.cachedPlaybackProbe(path, info.Size(), info.ModTime()); ok {
		return probe, nil
	}
	output, err := s.runBoundedFFprobe(ctx, path, "format=format_name,duration:stream=codec_type,codec_name,codec_tag_string,profile,level,pix_fmt,width,height"+
		",index,channels:stream_tags=language,title:stream_disposition=default,forced,attached_pic")
	if err != nil {
		return playbackProbe{}, err
	}
	var result playbackProbe
	if err := json.Unmarshal(output, &result); err != nil {
		return playbackProbe{}, fmt.Errorf("media probe returned invalid output")
	}
	s.cachePlaybackProbe(path, info, result)
	return result, nil
}

func (s *Server) runBoundedFFprobe(ctx context.Context, path string, showEntries string) ([]byte, error) {
	probeContext, cancel := context.WithTimeout(ctx, realtimeProbeTimeout)
	defer cancel()
	release, err := s.acquireRealtimeProbe(probeContext)
	if err != nil {
		return nil, fmt.Errorf("media probe is busy: %w", err)
	}
	defer release()
	ffprobePath, err := exec.LookPath("ffprobe")
	if err != nil {
		return nil, fmt.Errorf("ffprobe is unavailable")
	}
	command := exec.CommandContext(
		probeContext,
		ffprobePath,
		"-v", "error",
		"-threads", "1",
		"-protocol_whitelist", "file,pipe",
		"-probesize", "32M",
		"-analyzeduration", "10M",
		"-show_entries", showEntries,
		"-of", "json",
		path,
	)
	command.Stderr = io.Discard
	output := &limitedCommandOutput{limit: realtimeProbeOutputLimit}
	command.Stdout = output
	if err := command.Run(); err != nil {
		if errors.Is(probeContext.Err(), context.DeadlineExceeded) {
			return nil, fmt.Errorf("media probe timed out")
		}
		if err := probeContext.Err(); err != nil {
			return nil, err
		}
		if output.exceeded {
			return nil, fmt.Errorf("%w: output exceeded limit", errMediaProbeRejected)
		}
		return nil, fmt.Errorf("%w: ffprobe exited with an error", errMediaProbeRejected)
	}
	return append([]byte(nil), output.buffer.Bytes()...), nil
}

func firstPlaybackStream(probe playbackProbe, codecType string) *playbackProbeStream {
	for index := range probe.Streams {
		if strings.EqualFold(strings.TrimSpace(probe.Streams[index].CodecType), codecType) {
			return &probe.Streams[index]
		}
	}
	return nil
}

func playbackFormatIncludes(probe playbackProbe, name string) bool {
	for _, value := range strings.Split(strings.ToLower(probe.Format.FormatName), ",") {
		if strings.TrimSpace(value) == name {
			return true
		}
	}
	return false
}

// playbackProbeHasMovingPicture reports whether a file holds a video stream
// other than cover art.
func playbackProbeHasMovingPicture(probe playbackProbe) bool {
	for _, stream := range probe.Streams {
		if strings.EqualFold(strings.TrimSpace(stream.CodecType), "video") && stream.Disposition.AttachedPic == 0 {
			return true
		}
	}
	return false
}

// directPlaybackContentType answers whether a client plays the file itself
// under profile, and as what. The audio profile never plays a file with moving
// pictures directly: a mobile browser pauses a media element that decodes a
// picture once the page is hidden, so the audio of a video is always encoded
// on its own and keeps playing with the screen off.
func directPlaybackContentType(probe playbackProbe, profile string, capabilities map[string]bool) (string, bool) {
	audio := firstPlaybackStream(probe, "audio")
	video := firstPlaybackStream(probe, "video")
	if profile == playbackProfileAudio {
		if audio == nil || playbackProbeHasMovingPicture(probe) {
			return "", false
		}
		switch strings.ToLower(strings.TrimSpace(audio.CodecName)) {
		case "mp3":
			if playbackFormatIncludes(probe, "mp3") && capabilities[capAudioMP3] {
				return "audio/mpeg", true
			}
		case "aac":
			if (playbackFormatIncludes(probe, "mov") || playbackFormatIncludes(probe, "mp4") || playbackFormatIncludes(probe, "m4a") || playbackFormatIncludes(probe, "3gp")) && capabilities[capAudioMP4AAC] {
				return "audio/mp4", true
			}
		case "flac":
			if playbackFormatIncludes(probe, "flac") && capabilities[capAudioFLAC] {
				return "audio/flac", true
			}
		case "opus":
			if playbackFormatIncludes(probe, "webm") && capabilities[capAudioWebMOpus] {
				return "audio/webm", true
			}
			if (playbackFormatIncludes(probe, "ogg") || playbackFormatIncludes(probe, "opus")) && capabilities[capAudioOggOpus] {
				return `audio/ogg; codecs="opus"`, true
			}
		case "vorbis":
			if playbackFormatIncludes(probe, "webm") && capabilities[capAudioWebMVorbis] {
				return "audio/webm", true
			}
			if playbackFormatIncludes(probe, "ogg") && capabilities[capAudioOggVorbis] {
				return `audio/ogg; codecs="vorbis"`, true
			}
		// Browsers decode WAV's linear PCM at every depth it stores: unsigned
		// 8-bit, signed 16-, 24-, and 32-bit, and 32-bit float.
		case "pcm_u8", "pcm_s16le", "pcm_s24le", "pcm_s32le", "pcm_f32le":
			if playbackFormatIncludes(probe, "wav") && capabilities[capAudioWAV] {
				return "audio/wav", true
			}
		}
		return "", false
	}
	if video == nil {
		return "", false
	}
	audioCodec := "noaudio"
	if audio != nil {
		audioCodec = strings.ToLower(strings.TrimSpace(audio.CodecName))
	}
	return directVideoContentType(probe, video, audioCodec, capabilities)
}

// fallbackDirectPlaybackContentType decides direct playback from the file
// extension alone, for a file the probe could not read. The audio profile
// plays only audio-only extensions directly: an .mp4 or .webm may hold a
// picture, and the sound of a video is always converted, never served as the
// video file, which a phone pauses once the page is hidden.
func fallbackDirectPlaybackContentType(path string, profile string) (string, bool) {
	extension := strings.ToLower(filepath.Ext(path))
	if profile == playbackProfileAudio {
		switch extension {
		case ".mp3":
			return "audio/mpeg", true
		case ".m4a":
			return "audio/mp4", true
		case ".wav":
			return "audio/wav", true
		case ".flac":
			return "audio/flac", true
		case ".oga", ".ogg", ".opus":
			return "audio/ogg", true
		}
		return "", false
	}
	switch extension {
	case ".mp4", ".m4v":
		return "video/mp4", true
	case ".webm":
		return "video/webm", true
	}
	return "", false
}

// originalPlaybackContentType names a media file served as it is by its
// extension. Only an audio or video type is ever named: any other extension is
// served as bytes, so a file of the library never renders as a page.
func originalPlaybackContentType(path string) string {
	if contentType, ok := fallbackDirectPlaybackContentType(path, playbackProfileAudio); ok {
		return contentType
	}
	if contentType, ok := fallbackDirectPlaybackContentType(path, playbackProfileVideo); ok {
		return contentType
	}
	contentType, _, _ := mime.ParseMediaType(mime.TypeByExtension(strings.ToLower(filepath.Ext(path))))
	if strings.HasPrefix(contentType, "audio/") || strings.HasPrefix(contentType, "video/") {
		return contentType
	}
	return "application/octet-stream"
}

func effectiveMediaKind(kind string, mediaPath string) string {
	kind = strings.ToLower(strings.TrimSpace(kind))
	if kind == "audio" || kind == "video" {
		return kind
	}
	inferred := mediaKindFromPath(mediaPath)
	if inferred == "audio" || inferred == "video" {
		return inferred
	}
	return kind
}

func (s *Server) serveAutomaticLocalPlayback(w http.ResponseWriter, r *http.Request, target mediaStreamTarget, path string) {
	info, statErr := os.Stat(path)
	if statErr != nil || !info.Mode().IsRegular() {
		writeAPIError(w, http.StatusNotFound, "media_not_found", "media file was not found", false)
		return
	}
	profile, err := s.playbackProfile(r, target.Kind)
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", err.Error(), false)
		return
	}
	capabilities := playbackCapabilities(r)
	forceTranscode := forcePlaybackTranscode(r)
	forceDirect := forcePlaybackDirect(r)
	if !forceTranscode && playbackOriginal(r) {
		setUntrustedFileHeaders(w)
		s.serveDirectPlaybackFile(w, r, path, originalPlaybackContentType(path))
		return
	}
	if !forceTranscode {
		if forceDirect {
			// The current player deliberately trusts a known media extension first.
			// A browser decode error can then opt into the explicit compatibility
			// path without making every request wait for FFprobe.
			if contentType, direct := fallbackDirectPlaybackContentType(path, profile); direct {
				s.serveDirectPlaybackFile(w, r, path, contentType)
				return
			}
		} else {
			probe, probeErr := s.probePlaybackFile(r.Context(), path)
			if errors.Is(probeErr, errRealtimeResourceBusy) {
				w.Header().Set("Retry-After", "1")
				writeAPIError(w, http.StatusServiceUnavailable, "media_probe_busy", "media playback inspection is temporarily busy", true)
				return
			}
			if probeErr == nil {
				if contentType, direct := directPlaybackContentType(probe, profile, capabilities); direct {
					s.serveDirectPlaybackFile(w, r, path, contentType)
					return
				}
			}
			if probeErr != nil && len(capabilities) == 0 {
				// A small number of legacy/demo files are not probeable despite having a
				// browser-native extension. Keep those streams usable; valid media always
				// takes the probe decision above, and unknown extensions still transcode.
				if contentType, direct := fallbackDirectPlaybackContentType(path, profile); direct {
					slog.Warn("media probe failed; using extension fallback", "path", path, "profile", profile, "error", probeErr)
					s.serveDirectPlaybackFile(w, r, path, contentType)
					return
				}
			}
		}
	}
	w.Header().Set("X-Kikoto-Playback-Delivery", "transcoded")
	if profile == playbackProfileAudio {
		s.serveCompatibleAudio(w, r, path, info)
		return
	}
	if r.Method == http.MethodHead {
		s.setRealtimePlaybackHeaders(w, realtimeContentType(profile))
		w.WriteHeader(http.StatusOK)
		return
	}
	if err := s.streamFFmpegFile(w, r, path, profile); err != nil {
		logRequestFailure(w, slog.LevelWarn, "realtime media transcode failed", 0, err, "path", path, "profile", profile)
	}
}

func (s *Server) serveDirectPlaybackFile(w http.ResponseWriter, r *http.Request, path string, contentType string) {
	if w.Header().Get("X-Kikoto-Playback-Delivery") == "" {
		w.Header().Set("X-Kikoto-Playback-Delivery", "direct")
	}
	file, err := os.Open(path)
	if err != nil {
		writeAPIError(w, http.StatusNotFound, "media_not_found", "media file was not found", false)
		return
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		writeAPIError(w, http.StatusNotFound, "media_not_found", "media file was not found", false)
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, no-cache")
	http.ServeContent(w, r, filepath.Base(path), info.ModTime(), file)
}

func realtimeContentType(profile string) string {
	if profile == playbackProfileAudio {
		return "audio/mpeg"
	}
	return "video/mp4"
}

func (s *Server) setRealtimePlaybackHeaders(w http.ResponseWriter, contentType string) {
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Accept-Ranges", "none")
	w.Header().Set("X-Content-Type-Options", "nosniff")
}

func stopRealtimeCommand(cancel context.CancelFunc, command *exec.Cmd, stdout io.ReadCloser) error {
	cancel()
	if stdout != nil {
		_ = stdout.Close()
	}
	return command.Wait()
}

func realtimeFFmpegArgs(profile string, input string) []string {
	args := []string{
		"-nostdin",
		"-hide_banner",
		"-loglevel", "error",
		"-threads", "2",
		"-filter_threads", "1",
		"-filter_complex_threads", "1",
		"-max_alloc", "268435456",
		"-protocol_whitelist", "file,pipe",
		"-i", input,
		"-map_metadata", "-1",
		"-sn",
		"-dn",
	}
	if profile == playbackProfileAudio {
		return append(args,
			"-map", "0:a:0",
			"-vn",
			"-c:a", "libmp3lame",
			"-threads:a", "1",
			"-q:a", "4",
			"-f", "mp3",
			"pipe:1",
		)
	}
	return append(args,
		"-map", "0:v:0",
		"-map", "0:a:0?",
		"-c:v", "libx264",
		"-threads:v", "2",
		"-preset", "veryfast",
		"-tune", "zerolatency",
		"-crf", "23",
		"-vf", "pad=width=ceil(iw/2)*2:height=ceil(ih/2)*2:x=0:y=0",
		"-pix_fmt", "yuv420p",
		"-c:a", "aac",
		"-threads:a", "1",
		"-b:a", "160k",
		"-movflags", "frag_keyframe+empty_moov+default_base_moof",
		"-f", "mp4",
		"pipe:1",
	)
}

func (s *Server) streamFFmpegFile(w http.ResponseWriter, r *http.Request, path string, profile string) error {
	failureKey := ""
	if info, err := os.Stat(path); err == nil {
		failureKey = mediaPreparationFailureKey("realtime-"+profile, path, info)
		if s.mediaPreparationFailures.failedRecently(failureKey) {
			return writeTranscodeFailure(w, fmt.Errorf("media transcoding failed recently"))
		}
	}
	contextWithTimeout, cancel := context.WithTimeout(r.Context(), realtimeTranscodeTimeout)
	defer cancel()
	release, err := s.acquireRealtimeTranscode(contextWithTimeout)
	if err != nil {
		w.Header().Set("Retry-After", "1")
		writeAPIError(w, http.StatusServiceUnavailable, "media_transcode_busy", "media playback is temporarily busy", true)
		return err
	}
	err = s.streamFFmpegFileWithLease(w, r, path, profile, contextWithTimeout, release)
	if errors.Is(err, errRealtimeTranscodeDidNotStart) && failureKey != "" && r.Context().Err() == nil {
		s.mediaPreparationFailures.remember(failureKey)
	}
	return err
}

// errRealtimeTranscodeDidNotStart marks a transcode that ended before it
// produced any output, such as FFmpeg rejecting the input.
var errRealtimeTranscodeDidNotStart = errors.New("media transcoding produced no output")

func (s *Server) streamFFmpegFileWithLease(w http.ResponseWriter, r *http.Request, path string, profile string, contextWithTimeout context.Context, release func()) error {
	defer release()
	commandContext, cancel := context.WithCancel(contextWithTimeout)
	defer cancel()
	ffmpegPath, err := exec.LookPath("ffmpeg")
	if err != nil {
		writeAPIError(w, http.StatusServiceUnavailable, "media_transcode_unavailable", "media playback preparation is unavailable", true)
		return err
	}
	command := exec.CommandContext(commandContext, ffmpegPath, realtimeFFmpegArgs(profile, path)...)
	command.Stderr = io.Discard
	stdout, err := command.StdoutPipe()
	if err != nil {
		writeAPIError(w, http.StatusServiceUnavailable, "media_transcode_unavailable", "media playback preparation is unavailable", true)
		return err
	}
	if err := command.Start(); err != nil {
		writeAPIError(w, http.StatusServiceUnavailable, "media_transcode_unavailable", "media playback preparation is unavailable", true)
		return err
	}
	initial, initialErr := readTranscodeStart(commandContext, stdout)
	if len(initial) == 0 && initialErr != nil {
		_ = stopRealtimeCommand(cancel, command, stdout)
		if errors.Is(initialErr, io.EOF) {
			initialErr = fmt.Errorf("%w: %v", errRealtimeTranscodeDidNotStart, initialErr)
		}
		return writeTranscodeFailure(w, initialErr)
	}
	s.setRealtimePlaybackHeaders(w, realtimeContentType(profile))
	w.WriteHeader(http.StatusOK)
	if flusher, ok := w.(http.Flusher); ok {
		flusher.Flush()
	}
	if len(initial) > 0 {
		if _, err := w.Write(initial); err != nil {
			_ = stopRealtimeCommand(cancel, command, stdout)
			return err
		}
	}
	_, copyErr := io.Copy(w, stdout)
	if copyErr != nil {
		cancel()
		_ = stdout.Close()
	}
	waitErr := command.Wait()
	if copyErr != nil && !errors.Is(copyErr, context.Canceled) && !errors.Is(copyErr, context.DeadlineExceeded) {
		return copyErr
	}
	if waitErr != nil {
		if errors.Is(contextWithTimeout.Err(), context.DeadlineExceeded) {
			return fmt.Errorf("media transcoding timed out")
		}
		return waitErr
	}
	return nil
}
