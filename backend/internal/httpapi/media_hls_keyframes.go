package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"math"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/yexca/kikoto/backend/internal/panicguard"
)

const (
	// videoKeyframeIndexCacheDir holds stored keyframe indexes under the
	// transcode cache root, one file per location and source revision.
	videoKeyframeIndexCacheDir = "hls-keyframes"
	// videoKeyframeIndexFormat names the segment rules a stored index was cut
	// with; a stored index of another format is scanned again.
	videoKeyframeIndexFormat          = "keyframes-v1"
	videoKeyframeIndexFileMaximumSize = 8 << 20
	videoKeyframeIndexPartialPrefix   = ".keyframes-"
	// Opening a work queues its videos for a keyframe scan, at most this many
	// at a time across the server.
	videoKeyframePrefetchQueueSize = 32
)

type storedVideoKeyframeIndex struct {
	Format         string    `json:"format"`
	Cuts           []float64 `json:"cuts"`
	Packets        []int     `json:"packets"`
	End            float64   `json:"end"`
	BytesPerSecond float64   `json:"bytesPerSecond"`
}

func videoKeyframeIndexRelativePath(source hlsPlaybackSource) string {
	return path.Join(transcodeCacheRootRelative, videoKeyframeIndexCacheDir,
		source.cacheKey(), videoKeyframeIndexKey(source)+".json")
}

// loadStoredVideoKeyframeIndex returns the stored index of a source revision,
// or nil when none is stored or it does not describe a usable index. A loaded
// index counts as recently used for the cache limit.
func (s *Server) loadStoredVideoKeyframeIndex(ctx context.Context, source hlsPlaybackSource) *videoKeyframeIndex {
	relPath := videoKeyframeIndexRelativePath(source)
	absolutePath, err := safeCachePath(s.cfg.CacheRoot, relPath)
	if err != nil {
		return nil
	}
	s.transcodeCacheActivityMu.RLock()
	defer s.transcodeCacheActivityMu.RUnlock()
	release, err := s.acquireCachePathLock(ctx, relPath)
	if err != nil {
		return nil
	}
	defer release()
	file, err := os.Open(absolutePath)
	if err != nil {
		return nil
	}
	defer func() { _ = file.Close() }()
	if info, err := file.Stat(); err != nil || !info.Mode().IsRegular() || info.Size() > videoKeyframeIndexFileMaximumSize {
		return nil
	}
	var stored storedVideoKeyframeIndex
	if err := json.NewDecoder(io.LimitReader(file, videoKeyframeIndexFileMaximumSize)).Decode(&stored); err != nil {
		return nil
	}
	index := stored.index()
	if index == nil {
		return nil
	}
	now := time.Now()
	_ = os.Chtimes(absolutePath, now, now)
	return index
}

// index returns the stored index when it is one the cutter could have built.
func (stored storedVideoKeyframeIndex) index() *videoKeyframeIndex {
	if stored.Format != videoKeyframeIndexFormat || len(stored.Cuts) == 0 || len(stored.Packets) != len(stored.Cuts) {
		return nil
	}
	finite := func(value float64) bool { return !math.IsNaN(value) && !math.IsInf(value, 0) }
	for position, cut := range stored.Cuts {
		if !finite(cut) || stored.Packets[position] < 0 {
			return nil
		}
		if position > 0 && (cut <= stored.Cuts[position-1] || stored.Packets[position] <= stored.Packets[position-1]) {
			return nil
		}
	}
	if !finite(stored.End) || stored.End <= stored.Cuts[len(stored.Cuts)-1] ||
		!finite(stored.BytesPerSecond) || stored.BytesPerSecond <= 0 {
		return nil
	}
	return &videoKeyframeIndex{cuts: stored.Cuts, packets: stored.Packets, end: stored.End, bytesPerSecond: stored.BytesPerSecond}
}

// storeVideoKeyframeIndex writes the index of a source revision beside its
// final name and renames it into place.
func (s *Server) storeVideoKeyframeIndex(ctx context.Context, source hlsPlaybackSource, index *videoKeyframeIndex) error {
	content, err := json.Marshal(storedVideoKeyframeIndex{
		Format: videoKeyframeIndexFormat, Cuts: index.cuts, Packets: index.packets,
		End: index.end, BytesPerSecond: index.bytesPerSecond,
	})
	if err != nil {
		return err
	}
	relPath := videoKeyframeIndexRelativePath(source)
	absolutePath, err := safeCachePath(s.cfg.CacheRoot, relPath)
	if err != nil {
		return err
	}
	s.transcodeCacheActivityMu.RLock()
	defer s.transcodeCacheActivityMu.RUnlock()
	release, err := s.acquireCachePathLock(ctx, relPath)
	if err != nil {
		return err
	}
	defer release()
	dir := filepath.Dir(absolutePath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	temporary, err := os.CreateTemp(dir, videoKeyframeIndexPartialPrefix+"*.part")
	if err != nil {
		return err
	}
	_, writeErr := temporary.Write(content)
	closeErr := temporary.Close()
	if err := errors.Join(writeErr, closeErr); err != nil {
		_ = os.Remove(temporary.Name())
		return err
	}
	if err := os.Rename(temporary.Name(), absolutePath); err != nil {
		_ = os.Remove(temporary.Name())
		return err
	}
	return nil
}

// videoRemuxCandidate reports whether a client is likely to get a remux of the
// source: its average bitrate is within the remux limit, its video stream is
// one a remux copies, and it is not a file that every current browser plays
// directly. Whether this client decodes it is decided at playback.
func videoRemuxCandidate(source hlsPlaybackSource) bool {
	info, err := os.Stat(source.Path)
	if err != nil || source.Duration <= 0 || float64(info.Size())*8/source.Duration > videoRemuxMaximumBitsPerSecond {
		return false
	}
	if videoCommonlyPlaysDirectly(source.Probe) {
		return false
	}
	video := firstPlaybackStream(source.Probe, "video")
	for _, remux := range videoRemuxes {
		if remux.copyable(video) {
			return true
		}
	}
	return false
}

// commonDirectVideoCapabilities are the direct playback keys every current
// browser reports: H.264 up to High 4.2 in MP4, with AAC, MP3, or no audio.
var commonDirectVideoCapabilities = map[string]bool{
	capVideoMP4H264AAC: true, capVideoMP4H264MP3: true, capVideoMP4H264NoAudio: true,
	capVideoH264Main: true, capVideoH264High: true,
}

// videoCommonlyPlaysDirectly reports whether a video plays directly in every
// current browser with its default audio track, so its keyframes are read
// only when a playback asks for a remux.
func videoCommonlyPlaysDirectly(probe playbackProbe) bool {
	_, direct := directPlaybackContentType(probe, playbackProfileVideo, commonDirectVideoCapabilities)
	return direct && defaultVideoAudioTrack(videoAudioTracks(probe)) == 0
}

// videoKeyframePrefetch queues the videos of opened works and record folders
// for a keyframe scan that runs one at a time behind the response.
type videoKeyframePrefetch struct {
	mu      sync.Mutex
	queue   []videoKeyframePrefetchItem
	queued  map[string]bool
	running bool
}

// videoKeyframePrefetchItem names a queued video by its cache key and loads it
// when its turn comes.
type videoKeyframePrefetchItem struct {
	key  string
	load func(context.Context) (hlsPlaybackSource, error)
}

// prefetchWorkVideoKeyframes queues the local and cached videos of a work the
// viewer opened, so a later playback of one finds its keyframe index ready.
// Demo, which anyone may browse, reads keyframes only for a playback.
func (s *Server) prefetchWorkVideoKeyframes(items []mediaItemDetail) {
	if s.cfg.IsDemo() {
		return
	}
	var videos []videoKeyframePrefetchItem
	for _, item := range items {
		for _, location := range item.Locations {
			if effectiveMediaKind(item.Kind, location.Path) != "video" || location.Availability != "available" ||
				(location.LocationType != "local" && location.LocationType != "cache") {
				continue
			}
			id := location.ID
			videos = append(videos, videoKeyframePrefetchItem{
				key:  strconv.FormatInt(id, 10),
				load: func(ctx context.Context) (hlsPlaybackSource, error) { return s.loadHLSPlaybackSource(ctx, id) },
			})
		}
	}
	s.queueVideoKeyframePrefetch(videos)
}

// queueVideoKeyframePrefetch adds videos to the bounded prefetch queue, once
// each, and starts its worker.
func (s *Server) queueVideoKeyframePrefetch(videos []videoKeyframePrefetchItem) {
	if len(videos) == 0 {
		return
	}
	prefetch := &s.videoKeyframePrefetch
	prefetch.mu.Lock()
	defer prefetch.mu.Unlock()
	if prefetch.queued == nil {
		prefetch.queued = map[string]bool{}
	}
	for _, video := range videos {
		if len(prefetch.queue) >= videoKeyframePrefetchQueueSize {
			break
		}
		if !prefetch.queued[video.key] {
			prefetch.queued[video.key] = true
			prefetch.queue = append(prefetch.queue, video)
		}
	}
	if prefetch.running || len(prefetch.queue) == 0 {
		return
	}
	prefetch.running = true
	if !s.Go(s.runVideoKeyframePrefetch) {
		prefetch.running = false
		prefetch.queue, prefetch.queued = nil, nil
	}
}

func (s *Server) runVideoKeyframePrefetch(lifetime context.Context) {
	prefetch := &s.videoKeyframePrefetch
	for {
		prefetch.mu.Lock()
		if len(prefetch.queue) == 0 || lifetime.Err() != nil {
			prefetch.running = false
			prefetch.queue, prefetch.queued = nil, nil
			prefetch.mu.Unlock()
			return
		}
		video := prefetch.queue[0]
		prefetch.queue = prefetch.queue[1:]
		delete(prefetch.queued, video.key)
		prefetch.mu.Unlock()

		if err := s.prefetchQueuedVideoKeyframes(lifetime, video); err != nil &&
			!errors.Is(err, context.Canceled) && !errors.Is(err, errVideoKeyframeIndexUnusable) {
			slog.Debug("video keyframe prefetch failed", "source", video.key, "error", err)
		}
	}
}

// prefetchQueuedVideoKeyframes scans one queued video when a client may get a
// remux of it. A panic fails only this video, so the queue goes on.
func (s *Server) prefetchQueuedVideoKeyframes(ctx context.Context, video videoKeyframePrefetchItem) (err error) {
	defer panicguard.Recover("video keyframe prefetch", &err)
	source, loadErr := video.load(ctx)
	if loadErr != nil || source.Profile != playbackProfileVideo || !videoRemuxCandidate(source) {
		return nil
	}
	_, err = s.prefetchVideoKeyframeIndex(ctx, source)
	return err
}
