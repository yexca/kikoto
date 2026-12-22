package httpapi

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yexca/kikoto/backend/internal/accesspolicy"
	"github.com/yexca/kikoto/backend/internal/account"
	"github.com/yexca/kikoto/backend/internal/asr"
	"github.com/yexca/kikoto/backend/internal/auththrottle"
	"github.com/yexca/kikoto/backend/internal/buildinfo"
	"github.com/yexca/kikoto/backend/internal/codecard"
	"github.com/yexca/kikoto/backend/internal/config"
	"github.com/yexca/kikoto/backend/internal/demorecord"
	"github.com/yexca/kikoto/backend/internal/dlsite"
	"github.com/yexca/kikoto/backend/internal/dltree"
	"github.com/yexca/kikoto/backend/internal/library"
	"github.com/yexca/kikoto/backend/internal/llm"
	"github.com/yexca/kikoto/backend/internal/metasync"
	"github.com/yexca/kikoto/backend/internal/openlist"
	"github.com/yexca/kikoto/backend/internal/proxyconfig"
	"github.com/yexca/kikoto/backend/internal/ranking"
	"github.com/yexca/kikoto/backend/internal/record"
	"github.com/yexca/kikoto/backend/internal/sqlutil"
	"github.com/yexca/kikoto/backend/internal/storage"
	"github.com/yexca/kikoto/backend/internal/workflow"
)

type updateCheckCache struct {
	checkedAt time.Time
	result    appUpdateResponse
}

type Server struct {
	llmStore                   *llm.Store
	llmRequestSlots            chan struct{}
	asrStore                   *asr.Store
	db                         *sqlutil.DB
	statistics                 *storage.StatisticsMaintainer
	accountStore               *account.Store
	accessPolicy               *accesspolicy.Store
	initialSetup               initialSetupState
	loginThrottle              *auththrottle.Limiter
	loginDelay                 *auththrottle.Delayer
	libraryStore               *library.Store
	recordStore                *record.Store
	recordThumbnails           *record.Thumbnailer
	mediaThumbnails            map[string]*record.Thumbnailer
	workflowStore              *workflow.Store
	rankings                   *ranking.Store
	cfg                        config.Config
	dlsiteEndpoints            dlsite.Endpoints
	dlsiteClient               metasync.DLsiteClient
	editionIdentity            editionIdentityLookups
	proxyConfig                *proxyConfigStore
	metadataTransport          *metadataTransport
	metadataHTTPClient         *http.Client
	remoteWorkCacheMu          sync.Mutex
	remoteBrowseCache          remoteBrowsePageCache
	remoteSourceConfigMu       sync.RWMutex
	manualCoverMu              sync.Mutex
	mediaCleanupMu             contextMutex
	remoteWorkCacheGenerations map[int64]uint64
	remoteWorkCache            map[string]remoteWorkSnapshot
	remoteWorkCacheCalls       map[string]*remoteWorkCall
	remoteWorkTracksCache      map[string]remoteWorkTracksSnapshot
	remoteWorkTracksCacheCalls map[string]*remoteWorkTracksCall
	remoteTrackMu              sync.Mutex
	remoteImageTokens          remoteImageTokenSealer
	mediaTickets               mediaTicketSigner
	cachePathLocks             cachePathLocker
	audioTranscodeLocks        cachePathLocker
	hlsSessions                hlsSessions
	videoKeyframeIndexes       videoKeyframeIndexes
	videoKeyframePrefetch      videoKeyframePrefetch
	recordMediaDetails         recordMediaDetails
	demoRecordFFmpeg           demorecord.FFmpegFunc
	videoHardware              videoHardwareState
	mediaPreparationFailures   mediaPreparationFailures
	loudnessMeasurements       loudnessMeasurementSlot
	metadataSyncMu             sync.Mutex
	metadataPreviewMu          sync.Mutex
	metadataPreviews           map[string]metadataPreviewRecord
	metadataOnboardingMu       sync.Mutex
	metadataCoordinator        *metasync.Coordinator
	jobRunnerMu                sync.Mutex
	fetchFollowUpMu            sync.Mutex
	layoutMigrationMu          sync.Mutex
	layoutMigrationActive      atomic.Bool
	layoutMigrationScan        atomic.Bool
	jobRunnerStarted           bool
	workflowClaimMu            sync.Mutex
	workflowLeases             *workflowLeaseRegistry
	creatorRefreshMu           sync.Mutex
	fetchStagingCleanupMu      sync.Mutex
	sourceGate                 *sourceRequestGate
	sourceTransports           sourceTransportCache
	openListTokens             *openlist.TokenStore
	openListIndex              *openlist.Store
	dltree                     *dltree.Store
	// codeCards fills the cards of folder-source pages and the card fills of
	// OpenList sources; see newCodeCardFiller.
	codeCards *codecard.Filler
	// codeCardGeneration changes whenever a code card is stored or the cards
	// are cleared, so openListCoverages counts a source's cards again, at
	// once while no card fill runs (see openListCoverageCache).
	codeCardGeneration             atomic.Uint64
	openListCoverages              openListCoverageCache
	dltreeDiscovery                dltreeDiscoveryState
	localMediaIndexMu              sync.Mutex
	localMediaIndexes              map[string]*localMediaIndexCall
	localMediaWriteSlot            chan struct{}
	localMediaProbeWake            chan struct{}
	realtimeResourceMu             sync.Mutex
	realtimeProbes                 *realtimeLimiter
	realtimeProbeCacheMu           sync.Mutex
	realtimeProbeCache             map[string]playbackProbeCacheEntry
	realtimeTranscodes             *realtimeLimiter
	subtitleExtractions            *realtimeLimiter
	transcodeCacheActivityMu       sync.RWMutex
	transcodeCacheQuotaMu          sync.Mutex
	transcodeCacheReservedBytes    int64
	filesystemTriggerConfigChanged chan struct{}
	updateCheckMu                  sync.Mutex
	updateCheck                    *updateCheckCache
	updateHTTPClient               *http.Client
	appUpdateEndpoints             appUpdateEndpoints
	lifetime                       *serverLifetime
	// commits tells server event streams that the database may have changed.
	commits            *storage.CommitWatcher
	serverEvents       serverEventTiming
	bellChangesOnce    sync.Once
	bellChanges        *storage.StampWatcher
	startupRepairsOnce sync.Once
	// translationReviewMu settles translation reviews one at a time.
	translationReviewMu sync.Mutex
}

type localMediaIndexCall struct {
	done   chan struct{}
	err    error
	guards []func(context.Context) error // protected by localMediaIndexMu
}

func NewServer(db *sqlutil.DB, cfg config.Config) *Server {
	dlsiteEndpoints := dlsite.DefaultEndpoints()
	server := &Server{
		llmStore:        llm.NewStore(db),
		llmRequestSlots: make(chan struct{}, 2),
		asrStore:        asr.NewStore(db),
		statistics:      storage.NewStatisticsMaintainer(db),
		db:              db, accountStore: account.NewStore(db), accessPolicy: accesspolicy.NewStore(db), libraryStore: library.NewStore(db), recordStore: record.NewStore(db, cfg.RecordRoot, record.WithProber(record.FFprobe)), workflowStore: workflow.NewStore(db), cfg: cfg,
		loginThrottle:                  auththrottle.New(),
		loginDelay:                     auththrottle.NewDelayer(loginAccountDelayPolicy),
		dlsiteEndpoints:                dlsiteEndpoints,
		metadataCoordinator:            metasync.NewCoordinator(),
		metadataPreviews:               map[string]metadataPreviewRecord{},
		remoteWorkCache:                map[string]remoteWorkSnapshot{},
		remoteWorkCacheGenerations:     map[int64]uint64{},
		openListTokens:                 openlist.NewTokenStore(),
		openListIndex:                  openlist.NewStore(db),
		dltree:                         dltree.NewStore(db),
		remoteWorkCacheCalls:           map[string]*remoteWorkCall{},
		remoteWorkTracksCache:          map[string]remoteWorkTracksSnapshot{},
		remoteWorkTracksCacheCalls:     map[string]*remoteWorkTracksCall{},
		localMediaIndexes:              map[string]*localMediaIndexCall{},
		realtimeProbeCache:             map[string]playbackProbeCacheEntry{},
		localMediaWriteSlot:            make(chan struct{}, 1),
		localMediaProbeWake:            make(chan struct{}, 1),
		workflowLeases:                 newWorkflowLeaseRegistry(),
		sourceGate:                     newSourceRequestGate(),
		filesystemTriggerConfigChanged: make(chan struct{}, 1),
		appUpdateEndpoints:             defaultAppUpdateEndpoints(),
		lifetime:                       newServerLifetime(),
		commits:                        storage.NewCommitWatcher(db, storage.DefaultCommitWatchInterval),
		serverEvents:                   defaultServerEventTiming,
	}
	server.recordThumbnails = server.newRecordThumbnailer(record.FFmpeg)
	server.mediaThumbnails = server.newMediaThumbnailers(record.FFmpeg)
	server.demoRecordFFmpeg = runDemoRecordFFmpeg
	server.proxyConfig = &proxyConfigStore{load: server.loadProxyConfig}
	server.metadataTransport = newMetadataTransport(dlsiteEndpoints, func(ctx context.Context) (proxyRoute, error) {
		return server.resolveProxyRoute(ctx, proxyconfig.ScopeDLsite, 0)
	})
	server.metadataHTTPClient = newMetadataHTTPClient(dlsiteEndpoints, server.metadataTransport)
	server.dlsiteClient = dlsiteEndpoints.NewClient(server.metadataHTTPClient)
	// Index runs end at shutdown with the server's other background work.
	server.openListIndex.Spawn = server.Go
	server.openListIndex.OnComplete = server.queueSourceChangePresenceCheck
	server.openListIndex.OnAdded = server.autoFillOpenListCards
	server.dltree.OnNewCodes = server.autoFillDLTreeCards
	server.codeCards = server.newCodeCardFiller()
	server.rankings = ranking.NewStore(db, server.workflowStore, server.remoteSourceResourceKey)
	return server
}

// RunSearchIndexWorker keeps Library search documents current in the
// background, starting with the backlog queued when the index is first
// created, until ctx is cancelled. It first folds the search text of the code
// cards stored before cards kept it, so a source tab can match them.
func (s *Server) RunSearchIndexWorker(ctx context.Context) {
	if _, err := codecard.FoldPending(ctx, s.db); err != nil && ctx.Err() == nil {
		slog.Warn("fold code card search text", "error", err)
	}
	if _, err := dltree.FoldPending(ctx, s.db); err != nil && ctx.Err() == nil {
		slog.Warn("fold dltree mirror search text", "error", err)
	}
	s.libraryStore.RunSearchIndexWorker(ctx)
}

func (s *Server) RunRecommendationWorker(ctx context.Context) {
	if s.cfg.IsDemo() {
		return
	}
	s.libraryStore.RunRecommendationWorker(ctx)
}

func (s *Server) RunStatisticsMaintenance(ctx context.Context) {
	s.statistics.Run(ctx, storage.StatisticsMaintenancePeriod)
}

func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()
	// Routes registered with handleSlowFirstResponse may work past
	// apiFirstResponseBudget before responding, so they keep an unbounded
	// request context: synchronous transcodes, remote-source operations that
	// make several paced upstream requests, and filesystem maintenance scans or
	// deletions that should not stop halfway. Every other API route is bounded.
	slowFirstResponsePatterns := map[string]bool{}
	handleSlowFirstResponse := func(pattern string, handler http.HandlerFunc) {
		mux.HandleFunc(pattern, handler)
		slowFirstResponsePatterns[pattern] = true
	}
	mux.HandleFunc("GET /health", s.health)
	mux.HandleFunc("GET /api/app-update", s.getAppUpdate)
	mux.HandleFunc("GET /api/auth/me", s.getCurrentUser)
	mux.HandleFunc("PATCH /api/auth/me", s.updateCurrentUser)
	mux.HandleFunc("POST /api/auth/login", s.login)
	mux.HandleFunc("POST /api/auth/logout", s.logout)
	mux.HandleFunc("POST /api/auth/media-ticket", s.issueMediaTicket)
	mux.HandleFunc("POST /api/auth/setup", s.completeInitialSetup)
	mux.HandleFunc("PATCH /api/access-policy", s.updateAccessPolicy)
	mux.HandleFunc("GET /api/notifications", s.listNotifications)
	mux.HandleFunc("GET /api/notifications/summary", s.notificationSummary)
	mux.HandleFunc("GET /api/events", s.endsOnShutdown(s.streamServerEvents))
	mux.HandleFunc("POST /api/notifications/clear-succeeded", s.clearSucceededNotifications)
	mux.HandleFunc("DELETE /api/notifications/{id}", s.dismissNotification)
	mux.HandleFunc("GET /api/remote-track-runs/{id}", s.getRemoteTrackRunStatus)
	mux.HandleFunc("GET /api/users", s.listUsers)
	mux.HandleFunc("POST /api/users", s.createUser)
	mux.HandleFunc("PATCH /api/users/{id}", s.updateUser)
	mux.HandleFunc("DELETE /api/users/{id}", s.deleteUser)
	mux.HandleFunc("GET /api/recently-played-works", s.listRecentlyPlayedWorks)
	mux.HandleFunc("GET /api/works", s.listWorks)
	mux.HandleFunc("GET /api/metadata/onboarding", s.getMetadataOnboarding)
	mux.HandleFunc("POST /api/metadata/onboarding/start", s.startMetadataOnboarding)
	mux.HandleFunc("POST /api/metadata/onboarding/dismiss", s.dismissMetadataOnboarding)
	mux.HandleFunc("GET /api/works/{id}", s.getWork)
	mux.HandleFunc("GET /api/works/{id}/recommendation", s.getWorkRecommendation)
	mux.HandleFunc("GET /api/works/{id}/playback-cursor", s.getWorkPlaybackCursor)
	mux.HandleFunc("GET /api/works/{id}/resume-queue", s.getWorkResumeQueue)
	mux.HandleFunc("POST /api/playback/queue/resolve", s.resolvePlaybackQueue)
	mux.HandleFunc("POST /api/recommendation-events", s.recordRecommendationEvents)
	mux.HandleFunc("GET /api/recommendation-telemetry", s.getRecommendationTelemetry)
	mux.HandleFunc("POST /api/for-you/draw", s.drawForYou)
	mux.HandleFunc("GET /api/works/{id}/media", s.getWorkMedia)
	mux.HandleFunc("GET /api/works/{id}/file-display-names", s.getWorkFileDisplayNames)
	mux.HandleFunc("PUT /api/works/{id}/file-display-names", s.setWorkFileDisplayNames)
	handleSlowFirstResponse("POST /api/works/{id}/local-files/refresh", s.refreshWorkLocalFiles)
	handleSlowFirstResponse("POST /api/works/{id}/local-files/duplicates", s.findWorkDuplicateFiles)
	mux.HandleFunc("POST /api/works/{id}/metadata-sync", s.createWorkMetadataSyncRun)
	handleSlowFirstResponse("POST /api/works/{id}/metadata-preview", s.createWorkMetadataPreview)
	handleSlowFirstResponse("POST /api/works/{id}/metadata-preview/apply", s.applyWorkMetadataPreview)
	mux.HandleFunc("PUT /api/media/{id}/lyrics-preference", s.setMediaLyricsPreference)
	mux.HandleFunc("DELETE /api/media/{id}/lyrics-preference", s.clearMediaLyricsPreference)
	mux.HandleFunc("PUT /api/works/{id}/lyrics-assignments", s.setWorkLyricsAssignments)
	handleSlowFirstResponse("POST /api/works/{id}/lyrics-edit/plan", s.planWorkLyricsEdit)
	handleSlowFirstResponse("POST /api/works/{id}/lyrics-edit", s.applyWorkLyricsEdit)
	mux.HandleFunc("GET /api/works/{id}/folder-edit/sources", s.listWorkFolderEditSources)
	handleSlowFirstResponse("POST /api/works/{id}/folder-edit/sources/check", s.checkWorkFolderEditSources)
	handleSlowFirstResponse("POST /api/works/{id}/folder-edit/plan", s.planWorkFolderEdit)
	handleSlowFirstResponse("POST /api/works/{id}/folder-edit/merge-check", s.checkWorkFolderEditMerge)
	handleSlowFirstResponse("POST /api/works/{id}/folder-edit", s.applyWorkFolderEdit)
	mux.HandleFunc("GET /api/metadata/circles", s.listMetadataCircles)
	mux.HandleFunc("GET /api/metadata/circles/{partyId}", s.getMetadataCircle)
	mux.HandleFunc("PATCH /api/metadata/circles/{partyId}", s.changeMetadataCircle)
	mux.HandleFunc("POST /api/metadata/circles/{partyId}/aliases", s.changeMetadataCircle)
	mux.HandleFunc("DELETE /api/metadata/circles/{partyId}/aliases/{aliasId}", s.changeMetadataCircle)
	mux.HandleFunc("POST /api/metadata/circles/{partyId}/merge", s.changeMetadataCircle)
	mux.HandleFunc("GET /api/metadata/circles/{partyId}/merges", s.getMetadataCircle)
	mux.HandleFunc("POST /api/metadata/circles/{partyId}/merges/{mergeId}/undo", s.changeMetadataCircle)
	mux.HandleFunc("GET /api/metadata/tags", s.listMetadataTags)
	mux.HandleFunc("POST /api/metadata/tags", s.changeMetadataTag)
	mux.HandleFunc("GET /api/metadata/tags/{tagId}", s.getMetadataTag)
	handleSlowFirstResponse("PATCH /api/metadata/tags/{tagId}", s.changeMetadataTag)
	handleSlowFirstResponse("POST /api/metadata/tags/{tagId}/merge", s.changeMetadataTag)
	handleSlowFirstResponse("DELETE /api/metadata/tags/{tagId}/merge", s.changeMetadataTag)
	mux.HandleFunc("GET /api/works/{id}/metadata-tags", s.getWorkMetadataTags)
	mux.HandleFunc("PUT /api/works/{id}/metadata-tags", s.setWorkMetadataTags)
	mux.HandleFunc("GET /api/works/{id}/manual-overrides", s.getWorkManualOverrides)
	mux.HandleFunc("PATCH /api/works/{id}/manual-overrides", s.updateWorkManualOverrides)
	mux.HandleFunc("GET /api/works/{id}/llm-translations", s.listLLMTranslations)
	mux.HandleFunc("POST /api/works/{id}/llm-reviews/{review}/restore", s.restoreLLMTranslation)
	mux.HandleFunc("DELETE /api/works/{id}/llm-translations/{language}/{field}", s.revokeLLMTranslation)
	mux.HandleFunc("GET /api/works/{id}/ai-translation", s.getAITranslationPlan)
	mux.HandleFunc("POST /api/works/{id}/ai-translation", s.createAITranslation)
	mux.HandleFunc("POST /api/translation/batch", s.createAITranslationBatch)
	mux.HandleFunc("GET /api/translation/items", s.listTranslationItems)
	mux.HandleFunc("GET /api/translation/items/{id}/text", s.translationItemText)
	mux.HandleFunc("POST /api/translation/items/accept", s.acceptTranslationItems)
	mux.HandleFunc("POST /api/translation/items/reject", s.rejectTranslationItems)
	mux.HandleFunc("POST /api/translation/items/resend", s.resendTranslationItems)
	mux.HandleFunc("GET /api/translation/runs", s.listTranslationRuns)
	mux.HandleFunc("POST /api/translation/runs/{id}/cancel", s.cancelAITranslationRun)
	mux.HandleFunc("GET /api/translation/settings", s.getTranslationSettings)
	mux.HandleFunc("PUT /api/translation/settings", s.updateTranslationSettings)
	mux.HandleFunc("GET /api/works/{id}/asr-transcriptions", s.listASRTranscriptions)
	mux.HandleFunc("POST /api/works/{id}/asr-transcriptions", s.createASRTranscription)
	mux.HandleFunc("POST /api/works/{id}/asr-precheck", s.precheckASRTranscription)
	mux.HandleFunc("GET /api/asr/transcriptions/{transcription}/text", s.asrTranscriptionText)
	mux.HandleFunc("POST /api/asr/transcriptions/{transcription}/accept", s.acceptASRTranscription)
	mux.HandleFunc("DELETE /api/asr/transcriptions/{transcription}", s.rejectASRTranscription)
	mux.HandleFunc("DELETE /api/works/{id}/manual-overrides/{field}", s.deleteWorkManualOverride)
	mux.HandleFunc("GET /api/works/{id}/cover-candidates", s.listWorkCoverCandidates)
	mux.HandleFunc("POST /api/works/{id}/cover-override", s.setWorkCoverOverride)
	mux.HandleFunc("PUT /api/works/{id}/metadata-link", s.setWorkMetadataLink)
	mux.HandleFunc("DELETE /api/works/{id}/metadata-link", s.deleteWorkMetadataLink)
	mux.HandleFunc("PUT /api/works/{id}/purchase-bonus", s.setWorkPurchaseBonus)
	mux.HandleFunc("DELETE /api/works/{id}/purchase-bonus", s.deleteWorkPurchaseBonus)
	mux.HandleFunc("GET /api/works/{id}/bundle-candidates", s.listWorkBundleCandidates)
	mux.HandleFunc("PUT /api/works/{id}/bundle-members/{code}", s.addWorkBundleMember)
	mux.HandleFunc("DELETE /api/works/{id}/bundle-members/{code}", s.removeWorkBundleMember)
	mux.HandleFunc("GET /api/metadata-suggestions/circles", s.suggestCircles)
	mux.HandleFunc("GET /api/metadata-suggestions/voices", s.suggestVoices)
	mux.HandleFunc("GET /api/metadata-suggestions/series", s.suggestSeries)
	mux.HandleFunc("GET /api/works/{code}/resolve", s.resolveWorkCode)
	mux.HandleFunc("GET /api/works/{code}/entity-links", s.lookupWorkEntityLink)
	handleSlowFirstResponse("POST /api/works/{code}/entity-links/resolve", s.resolveWorkEntityLink)
	mux.HandleFunc("GET /api/works/{code}/source-availability", s.getWorkSourceAvailability)
	handleSlowFirstResponse("POST /api/works/{code}/source-availability", s.checkWorkSourceAvailabilityNow)
	mux.HandleFunc("GET /api/works/{code}/dltree-listings", s.getWorkDLTreeListings)
	handleSlowFirstResponse("POST /api/works/{code}/dltree-listings", s.checkWorkDLTreeListingsNow)
	mux.HandleFunc("GET /api/dltree-listings", s.listDLTreeListings)
	s.handleDLTreeDiscovery(mux)
	mux.HandleFunc("POST /api/maintenance/unlinked-works/source-check", s.checkUnlinkedWorkSources)
	mux.HandleFunc("POST /api/maintenance/unlinked-works/delete", s.deleteUnlinkedWorks)
	mux.HandleFunc("PATCH /api/works/{id}/user-state", s.updateWorkUserState)
	mux.HandleFunc("GET /api/tags", s.listUserTagVocabulary)
	mux.HandleFunc("GET /api/user-tags", s.listPersonalTags)
	mux.HandleFunc("PATCH /api/user-tags/{id}", s.changePersonalTag)
	mux.HandleFunc("POST /api/user-tags/{id}/merge", s.changePersonalTag)
	mux.HandleFunc("DELETE /api/user-tags/{id}", s.changePersonalTag)
	mux.HandleFunc("POST /api/listening-sessions", s.recordListeningSession)
	mux.HandleFunc("POST /api/playback-reports", s.recordPlaybackReport)
	mux.HandleFunc("GET /api/listening-sessions", s.getListeningGeneration)
	mux.HandleFunc("GET /api/listening-history", s.getListeningHistory)
	mux.HandleFunc("DELETE /api/listening-history", s.clearListeningHistory)
	mux.HandleFunc("GET /api/listening-statistics", s.getListeningStatistics)
	mux.HandleFunc("GET /api/listening-calendar", s.getListeningCalendar)
	mux.HandleFunc("GET /api/listening-breakdown", s.getListeningBreakdown)
	mux.HandleFunc("GET /api/listening-profile", s.getListeningProfile)
	mux.HandleFunc("GET /api/user-data/export", s.exportPersonalData)
	mux.HandleFunc("POST /api/user-data/import/preview", s.importPersonalData)
	mux.HandleFunc("POST /api/user-data/import", s.importPersonalData)
	mux.HandleFunc("GET /api/user-data/kikoeru/options", s.getKikoeruImportOptions)
	// Both imports bound themselves: the account read by its own deadline, the
	// database upload by its upload window and its read deadline.
	handleSlowFirstResponse("POST /api/user-data/kikoeru/account", s.importKikoeruAccount)
	handleSlowFirstResponse("POST "+kikoeruDatabaseImportPath, s.importKikoeruDatabase)
	mux.HandleFunc("PUT /api/works/{id}/tags", s.setWorkUserTags)
	mux.HandleFunc("GET /api/favorite-works", s.listFavoriteWorks)
	mux.HandleFunc("GET /api/favorite-lists", s.listFavoriteLists)
	mux.HandleFunc("POST /api/favorite-lists", s.createFavoriteList)
	mux.HandleFunc("PATCH /api/favorite-lists/{id}", s.updateFavoriteList)
	mux.HandleFunc("DELETE /api/favorite-lists/{id}", s.deleteFavoriteList)
	mux.HandleFunc("GET /api/favorite-lists/{id}/work-ids", s.listFavoriteListWorkIDs)
	mux.HandleFunc("POST /api/favorite-lists/{id}/seen", s.markFavoriteListSeen)
	mux.HandleFunc("POST /api/favorite-lists/{id}/convert", s.convertFavoriteList)
	mux.HandleFunc("POST /api/favorite-lists/rule-preview", s.previewSmartRule)
	mux.HandleFunc("GET /api/favorite-lists/rule-tags", s.listSmartRuleTags)
	mux.HandleFunc("POST /api/favorite-lists/membership", s.updateFavoriteListMembership)
	mux.HandleFunc("POST /api/favorite-lists/membership/summary", s.summarizeFavoriteListMembership)
	mux.HandleFunc("GET /api/works/{id}/favorite-lists", s.getWorkFavoriteLists)
	mux.HandleFunc("PUT /api/works/{id}/favorite-lists", s.setWorkFavoriteLists)
	mux.HandleFunc("GET /api/circles", s.listCircles)
	mux.HandleFunc("GET /api/circles/{externalId}", s.getCircle)
	mux.HandleFunc("PATCH /api/circles/{externalId}/user-state", s.updateCircleUserState)
	mux.HandleFunc("PUT /api/circles/{externalId}/tags", s.setCircleUserTags)
	mux.HandleFunc("POST /api/circles/{externalId}/refresh", s.refreshCircle)
	mux.HandleFunc("DELETE /api/circles/{externalId}/catalog/{code}", s.deleteCircleCatalogWork)
	mux.HandleFunc("GET /api/voices", s.listVoices)
	mux.HandleFunc("GET /api/voice-routes/{routeKey}", s.getVoiceRoute)
	mux.HandleFunc("GET /api/voices/{personId}", s.getVoice)
	mux.HandleFunc("GET /api/voices/{personId}/works", s.getVoiceWorks)
	mux.HandleFunc("GET /api/voices/{personId}/remote-matches", s.getVoiceRemoteMatches)
	mux.HandleFunc("POST /api/voices/{personId}/catalog/refresh", s.refreshVoiceCatalog)
	mux.HandleFunc("GET /api/voices/{personId}/alias-candidates", s.listVoiceAliasCandidates)
	mux.HandleFunc("POST /api/voices/{personId}/aliases", s.createVoiceAlias)
	mux.HandleFunc("DELETE /api/voices/{personId}/aliases/{aliasId}", s.deleteVoiceAlias)
	mux.HandleFunc("POST /api/voices/{personId}/merge", s.mergeVoiceAliasCandidate)
	mux.HandleFunc("GET /api/voices/{personId}/merges", s.listVoiceMergeReviews)
	mux.HandleFunc("POST /api/voices/{personId}/merges/{mergeId}/undo", s.undoVoiceMergeReview)
	mux.HandleFunc("PATCH /api/voices/{personId}/user-state", s.updateVoiceUserState)
	mux.HandleFunc("PUT /api/voices/{personId}/tags", s.setVoiceUserTags)
	mux.HandleFunc("GET /api/assets/covers/", s.getCoverAsset)
	mux.HandleFunc("GET /api/assets/manual/{file}", s.getManualAsset)
	recordRoute := s.whenRecordLibraryEnabled
	mux.HandleFunc("GET /api/records", recordRoute(s.getRecordRoot))
	mux.HandleFunc("POST /api/records/root/initialize", recordRoute(s.initializeRecordRoot))
	mux.HandleFunc("POST /api/records/root/restore-marker", recordRoute(s.restoreRecordMarker))
	mux.HandleFunc("GET /api/records/tree", recordRoute(s.listRecordTree))
	mux.HandleFunc("GET /api/records/assets/{id}", recordRoute(s.getRecordAsset))
	mux.HandleFunc("GET /api/records/assets/{id}/siblings", recordRoute(s.getRecordAssetSiblings))
	mux.HandleFunc("DELETE /api/records/assets/{id}", recordRoute(s.deleteRecordAsset))
	handleSlowFirstResponse("GET /api/records/assets/{id}/stream", recordRoute(s.endsOnShutdown(s.streamRecordAsset)))
	mux.HandleFunc("GET /api/records/folders/{id}/artwork/{role}", recordRoute(s.serveRecordArtwork))
	mux.HandleFunc("DELETE /api/records/folders/{id}", recordRoute(s.deleteRecordFolder))
	handleSlowFirstResponse("POST /api/records/scans", recordRoute(s.scanRecords))
	mux.HandleFunc("POST /api/records/probes", recordRoute(s.probeRecords))
	mux.HandleFunc("GET /api/records/assets/{id}/progress", recordRoute(s.getRecordProgress))
	mux.HandleFunc("PUT /api/records/assets/{id}/progress", recordRoute(s.updateRecordProgress))
	mux.HandleFunc("GET /api/records/continue", recordRoute(s.listRecordContinue))
	handleSlowFirstResponse("GET /api/records/assets/{id}/thumbnail", recordRoute(s.endsOnShutdown(s.serveRecordThumbnail)))
	mux.HandleFunc("GET /api/records/assets/{id}/subtitle", recordRoute(s.serveRecordSubtitle))
	mux.HandleFunc("GET /api/records/assets/{id}/playback", recordRoute(s.getRecordPlaybackInfo))
	handleSlowFirstResponse("GET /api/records/assets/{id}/hls/{file}", recordRoute(s.endsOnShutdown(s.serveRecordHLS)))
	handleSlowFirstResponse("GET /api/records/assets/{id}/subtitles/{file}", recordRoute(s.serveRecordEmbeddedSubtitle))
	handleSlowFirstResponse("GET /api/records/assets/{id}/download", recordRoute(s.endsOnShutdown(s.downloadRecordAsset)))
	handleSlowFirstResponse("GET /api/media/{id}/stream", s.endsOnShutdown(s.streamMedia))
	mux.HandleFunc("GET /api/media/{id}/playback", s.getMediaPlaybackInfo)
	mux.HandleFunc("GET /api/media/{id}/loudness", s.getMediaLoudness)
	handleSlowFirstResponse("GET /api/media/{id}/hls/{file}", s.endsOnShutdown(s.serveMediaHLS))
	handleSlowFirstResponse("GET /api/media/{id}/subtitles/{file}", s.serveVideoSubtitle)
	mux.HandleFunc("POST /api/media/{id}/cache", s.cacheMediaLocation)
	mux.HandleFunc("DELETE /api/media/{id}/cache", s.deleteMediaCacheLocation)
	mux.HandleFunc("DELETE /api/media/{id}/local", s.deleteMediaLocalLocation)
	mux.HandleFunc("POST /api/media/cleanup", s.cleanupMediaLocations)
	handleSlowFirstResponse("GET /api/maintenance/local-works/cleanup", s.listLocalWorkCleanup)
	handleSlowFirstResponse("POST /api/maintenance/local-works/cleanup", s.cleanupLocalWorks)
	handleSlowFirstResponse("GET /api/cache/overview", s.getCacheOverview)
	handleSlowFirstResponse("GET /api/maintenance/database", s.getDatabaseMaintenance)
	handleSlowFirstResponse("POST /api/maintenance/database/cleanup", s.cleanupDatabase)
	mux.HandleFunc("POST /api/maintenance/database/optimize", s.optimizeDatabase)
	mux.HandleFunc("GET /api/library/layout", s.getLibraryLayout)
	mux.HandleFunc("PUT /api/library/layout", s.updateLibraryLayout)
	mux.HandleFunc("POST /api/library/migration/preview", s.previewLibraryMigration)
	mux.HandleFunc("POST /api/library/migration", s.startLibraryMigration)
	mux.HandleFunc("GET /api/library/migration", s.getLibraryMigration)
	mux.HandleFunc("GET /api/library/migration/public", s.getPublicLibraryMigration)
	mux.HandleFunc("POST /api/library/migration/retry", s.retryLibraryMigration)
	mux.HandleFunc("GET /api/library/legacy-workflows", s.listLegacyWorkflowMigrations)
	mux.HandleFunc("GET /api/library/legacy-workflows/{id}/export", s.exportLegacyWorkflow)
	mux.HandleFunc("POST /api/library/legacy-workflows/{id}/convert", s.convertLegacyWorkflow)
	mux.HandleFunc("POST /api/library/legacy-workflows/{id}/skip", s.skipLegacyWorkflow)
	mux.HandleFunc("POST /api/library/pools/reconnect", s.reconnectLibraryPool)
	mux.HandleFunc("POST /api/library/onboarding/complete", s.completeLibraryOnboarding)
	mux.HandleFunc("GET /api/maintenance/database/backups", s.listDatabaseBackups)
	mux.HandleFunc("POST /api/maintenance/database/backups", s.backUpDatabase)
	handleSlowFirstResponse("POST /api/cache/cleanup", s.cleanupOrphanCache)
	handleSlowFirstResponse("DELETE /api/cache/transcodes", s.clearTranscodeCache)
	mux.HandleFunc("GET /api/media/{id}/asset", s.serveMediaAsset)
	mux.HandleFunc("GET /api/media/{id}/thumbnail", s.serveMediaThumbnail)
	mux.HandleFunc("GET /api/media/{id}/text", s.serveMediaText)
	mux.HandleFunc("POST /api/lyrics/parse", s.parseLyricsText)
	mux.HandleFunc("GET /api/media/{id}/download", s.downloadMedia)
	mux.HandleFunc("PATCH /api/media-items/{id}/progress", s.updateMediaProgress)
	mux.HandleFunc("GET /api/auth/me/preferences", s.getUserPreferences)
	mux.HandleFunc("PATCH /api/auth/me/preferences", s.updateUserPreferences)
	mux.HandleFunc("GET /api/settings", s.getSettings)
	mux.HandleFunc("GET /api/runtime-settings", s.getRuntimeSettings)
	handleSlowFirstResponse("PATCH /api/settings", s.updateSettings)
	mux.HandleFunc("GET /api/llm/providers", s.listLLMProviders)
	mux.HandleFunc("GET /api/llm/translation-models", s.listLLMTranslationModels)
	mux.HandleFunc("GET /api/llm/policy", s.getLLMPolicy)
	mux.HandleFunc("PUT /api/llm/policy", s.updateLLMPolicy)
	mux.HandleFunc("GET /api/llm/lyrics-attribution", s.getLyricsAttribution)
	mux.HandleFunc("PUT /api/llm/lyrics-attribution", s.updateLyricsAttribution)
	mux.HandleFunc("POST /api/llm/notice-acceptance", s.acceptServiceNotice)
	mux.HandleFunc("POST /api/llm/providers", s.saveLLMProvider)
	mux.HandleFunc("PUT /api/llm/providers/{id}", s.saveLLMProvider)
	mux.HandleFunc("DELETE /api/llm/providers/{id}", s.deleteLLMProvider)
	handleSlowFirstResponse("POST /api/llm/providers/{id}/fetch-models", s.fetchLLMModels)
	mux.HandleFunc("GET /api/asr/providers", s.listASRProviders)
	mux.HandleFunc("POST /api/asr/providers", s.saveASRProvider)
	mux.HandleFunc("PUT /api/asr/providers/{id}", s.saveASRProvider)
	mux.HandleFunc("DELETE /api/asr/providers/{id}", s.deleteASRProvider)
	handleSlowFirstResponse("POST /api/asr/providers/{id}/fetch-models", s.fetchASRModels)
	mux.HandleFunc("GET /api/asr/services", s.listASRServices)
	mux.HandleFunc("GET /api/library-sources", s.listLibrarySources)
	mux.HandleFunc("GET /api/file-sources", s.listFileSources)
	mux.HandleFunc("POST /api/file-sources", s.createFileSource)
	mux.HandleFunc("POST /api/file-sources/detect", s.detectFileSource)
	mux.HandleFunc("PATCH /api/file-sources/{id}", s.updateFileSource)
	mux.HandleFunc("DELETE /api/file-sources/{id}", s.deleteFileSource)
	mux.HandleFunc("POST /api/file-sources/{id}/health-check", s.checkFileSourceHealth)
	handleSlowFirstResponse("POST /api/file-sources/{id}/dltree-sync", s.syncDLTreeSourceNow)
	mux.HandleFunc("PUT /api/file-sources/{id}/presence-check", s.updateSourcePresenceCheck)
	mux.HandleFunc("GET /api/file-sources/{id}/openlist-index", s.getOpenListIndex)
	mux.HandleFunc("GET /api/file-sources/{id}/openlist-index/dirs", s.getOpenListIndexDir)
	mux.HandleFunc("GET /api/file-sources/{id}/openlist-index/works", s.getOpenListIndexWorks)
	mux.HandleFunc("POST /api/file-sources/{id}/openlist-index/runs", s.startOpenListIndexRun)
	mux.HandleFunc("DELETE /api/file-sources/{id}/openlist-index/runs/current", s.stopOpenListIndexRun)
	mux.HandleFunc("POST /api/file-sources/{id}/openlist-index/card-fills", s.startOpenListCardFill)
	mux.HandleFunc("DELETE /api/file-sources/{id}/openlist-index/card-fills/current", s.stopOpenListCardFill)
	handleSlowFirstResponse("GET /api/remote-sources/{id}/works", s.listRemoteSourceWorks)
	mux.HandleFunc("POST /api/remote-sources/{id}/recommendations", s.scoreRemoteRecommendations)
	handleSlowFirstResponse("GET /api/remote-sources/{id}/works/{code}", s.getRemoteSourceWork)
	handleSlowFirstResponse("GET /api/remote-sources/{id}/works/{code}/tracks", s.getRemoteSourceWorkTracks)
	handleSlowFirstResponse("GET /api/remote-sources/{id}/works/{code}/media", s.endsOnShutdown(s.streamRemoteSourceMedia))
	handleSlowFirstResponse("GET /api/remote-sources/{id}/works/{code}/text", s.getRemoteSourceWorkText)
	handleSlowFirstResponse("GET /api/remote-sources/{id}/images/{token}", s.serveRemoteSourceImage)
	handleSlowFirstResponse("POST /api/remote-sources/{id}/works/{code}/save-plan", s.planRemoteSourceWorkSave)
	handleSlowFirstResponse("POST /api/remote-sources/{id}/works/{code}/save", s.saveRemoteSourceWork)
	handleSlowFirstResponse("POST /api/remote-sources/{id}/works/{code}/fetch-plan", s.planRemoteSourceWorkSave)
	handleSlowFirstResponse("POST /api/remote-sources/{id}/works/{code}/fetch", s.saveRemoteSourceWork)
	mux.HandleFunc("POST /api/remote-sources/{id}/works/{code}/track", s.trackRemoteSourceWork)
	handleSlowFirstResponse("POST /api/remote-sources/{id}/works/{code}/sync", s.syncRemoteSourceWork)
	handleSlowFirstResponse("POST /api/remote-sources/{id}/works/{code}/cache", s.cacheRemoteSourceWorkMedia)
	handleSlowFirstResponse("DELETE /api/works/{id}/tracked-sources/{sourceId}", s.untrackWorkSource)
	mux.HandleFunc("GET /api/workflow-definitions", s.listWorkflowDefinitions)
	mux.HandleFunc("GET /api/workflow-status", s.listWorkflowStatuses)
	mux.HandleFunc("GET /api/workflow-presets", s.listWorkflowPresets)
	mux.HandleFunc("POST /api/workflow-presets/{code}/runs", s.runWorkflowPreset)
	mux.HandleFunc("GET /api/workflow-triggers", s.listWorkflowTriggers)
	mux.HandleFunc("POST /api/workflow-triggers", s.createWorkflowTrigger)
	mux.HandleFunc("PATCH /api/workflow-triggers/{id}", s.updateWorkflowTrigger)
	mux.HandleFunc("DELETE /api/workflow-triggers/{id}", s.deleteWorkflowTrigger)
	mux.HandleFunc("GET /api/workflow-runs", s.listWorkflowRuns)
	mux.HandleFunc("GET /api/metadata/issues", s.listMetadataIssues)
	mux.HandleFunc("GET /api/maintenance/works", s.listWorkMaintenance)
	mux.HandleFunc("GET /api/maintenance/works/counts", s.countWorkMaintenance)
	mux.HandleFunc("GET /api/metadata/translation-coverage", s.listTranslationCoverage)
	mux.HandleFunc("POST /api/metadata/issues/retry", s.retryMetadataIssues)
	mux.HandleFunc("POST /api/metadata/issues/dismiss", s.dismissMetadataIssues)
	mux.HandleFunc("GET /api/workflow-runs/{id}", s.getWorkflowRun)
	mux.HandleFunc("GET /api/workflow-runs/{id}/events", s.listWorkflowRunEvents)
	mux.HandleFunc("GET /api/workflow-runs/{id}/events/stream", s.endsOnShutdown(s.streamWorkflowRunEvents))
	mux.HandleFunc("GET /api/workflow-runs/{id}/candidates", s.listWorkflowRunCandidates)
	mux.HandleFunc("GET /api/workflow-runs/{id}/fetch-files", s.listWorkflowRunFetchFiles)
	mux.HandleFunc("POST /api/workflow-runs/{id}/cancel", s.cancelWorkflowRun)
	mux.HandleFunc("POST /api/workflow-runs/{id}/retry", s.retryWorkflowRun)
	mux.HandleFunc("POST /api/workflow-runs/{id}/review", s.reviewWorkflowRun)
	mux.HandleFunc("POST /api/workflow-runs/recover-stale", s.recoverStaleWorkflowRuns)
	mux.HandleFunc("PATCH /api/workflow-candidates/{id}", s.updateWorkflowCandidate)
	mux.HandleFunc("POST /api/workflow-candidates/{id}/local-cleanup", s.cleanupLocalWorkflowCandidate)
	handleSlowFirstResponse("POST /api/workflow-candidates/{id}/archived-root-review", s.reviewArchivedFetchRoots)
	mux.HandleFunc("POST /api/workflow-runs/local-scan", s.createLocalScanRun)
	mux.HandleFunc("GET /api/custom-works/folders", s.listCustomWorkFolders)
	mux.HandleFunc("GET /api/custom-works/folder", s.getCustomWorkFolder)
	mux.HandleFunc("GET /api/custom-works/tree", s.listCustomWorkTree)
	mux.HandleFunc("POST /api/custom-works", s.createCustomWork)
	mux.HandleFunc("GET /api/custom-works/notice-acceptance", s.getCustomWorkNotice)
	mux.HandleFunc("POST /api/custom-works/notice-acceptance", s.acceptCustomWorkNotice)
	mux.HandleFunc("POST /api/workflow-runs/local-media-index", s.createLocalMediaIndexRun)
	mux.HandleFunc("POST /api/workflow-runs/source-presence-check", s.createSourcePresenceCheckRun)
	mux.HandleFunc("POST /api/workflow-runs/remote-bulk", s.createRemoteBulkRun)
	mux.HandleFunc("POST /api/workflow-runs/dlsite-sync", s.createDLsiteSyncRun)
	mux.HandleFunc("GET /api/availability-watch", s.getAvailabilityWatch)
	mux.HandleFunc("PUT /api/availability-watch", s.updateAvailabilityWatch)
	mux.HandleFunc("PUT /api/availability-watch/targets", s.updateAvailabilityWatchTargets)
	mux.HandleFunc("POST /api/availability-watch/targets", s.addAvailabilityWatchTargets)
	mux.HandleFunc("DELETE /api/availability-watch/targets/{id}", s.deleteAvailabilityWatchTarget)
	mux.HandleFunc("POST /api/availability-watch/targets/remove", s.removeAvailabilityWatchTargets)
	mux.HandleFunc("POST /api/availability-watch/targets/clean-up", s.cleanUpAvailabilityWatchTargets)
	mux.HandleFunc("POST /api/availability-watch/track", s.trackAvailabilityWatchTargets)
	mux.HandleFunc("POST /api/availability-watch/fetch", s.fetchAvailabilityWatchTargets)
	mux.HandleFunc("POST /api/availability-watch/run", s.runAvailabilityWatch)
	mux.HandleFunc("GET /api/subscriptions", s.listCreatorSubscriptions)
	mux.HandleFunc("POST /api/subscriptions", s.createCreatorSubscription)
	mux.HandleFunc("GET /api/subscriptions/lookup", s.lookupCreatorSubscription)
	mux.HandleFunc("PATCH /api/subscriptions/{id}", s.updateCreatorSubscription)
	mux.HandleFunc("DELETE /api/subscriptions/{id}", s.deleteCreatorSubscription)
	mux.HandleFunc("PUT /api/subscriptions/schedule", s.updateCreatorSubscriptionSchedule)
	mux.HandleFunc("POST /api/subscriptions/refresh", s.runCreatorSubscriptionRefresh)
	mux.HandleFunc("GET /api/subscriptions/feed", s.listReleaseFeed)
	mux.HandleFunc("GET /api/subscriptions/feed/unread", s.releaseFeedUnread)
	mux.HandleFunc("POST /api/subscriptions/feed/seen", s.markReleaseFeedSeen)
	mux.HandleFunc("POST /api/subscriptions/feed/metadata-sync", s.createReleaseFeedMetadataSyncRun)
	mux.HandleFunc("POST /api/subscriptions/feed/source-check", s.createReleaseFeedSourceCheckRun)
	mux.HandleFunc("GET /api/rankings", s.listRankings)
	mux.HandleFunc("POST /api/rankings", s.createRanking)
	mux.HandleFunc("PUT /api/rankings/retention", s.updateRankingRetention)
	mux.HandleFunc("POST /api/rankings/refresh", s.runRankingRefresh)
	mux.HandleFunc("GET /api/rankings/{id}", s.getRanking)
	mux.HandleFunc("GET /api/rankings/{id}/snapshots", s.listRankingSnapshots)
	mux.HandleFunc("PATCH /api/rankings/{id}", s.updateRanking)
	mux.HandleFunc("DELETE /api/rankings/{id}", s.deleteRanking)
	mux.HandleFunc("POST /api/rankings/{id}/seen", s.markRankingSeen)
	mux.HandleFunc("POST /api/rankings/{id}/metadata-sync", s.createRankingMetadataSyncRun)
	mux.HandleFunc("POST /api/rankings/{id}/source-check", s.createRankingSourceCheckRun)
	apiHandler := withRequestLog(s.withCORS(withFirstResponseDeadline(
		withInteractiveWrites(limitRequestBody(s.authMiddleware(s.anonymousAccessMiddleware(s.demoReadOnlyMiddleware(s.demoContentMiddleware(s.libraryMigrationMiddleware(mux))))), maxJSONRequestBytes)),
		mux, apiFirstResponseBudget, slowFirstResponsePatterns,
	)), mux, slowResponseThreshold, routeSlowResponseThresholds(slowFirstResponsePatterns))
	if strings.TrimSpace(s.cfg.StaticDir) == "" {
		return withBrowserSecurityHeaders(withGzip(apiHandler))
	}
	return withBrowserSecurityHeaders(withGzip(s.staticAppHandler(apiHandler)))
}

const (
	// Vite emits content-hashed file names under /assets/, so a URL never
	// changes meaning and may be cached for a year.
	staticImmutableCacheControl = "public, max-age=31536000, immutable"
	// The app shell, service worker, and manifest must be revalidated so a
	// deploy is picked up on the next navigation.
	staticRevalidateCacheControl = "no-cache"
	staticDefaultCacheControl    = "public, max-age=3600"
)

func staticCacheControl(requestPath string) string {
	switch {
	case strings.HasPrefix(requestPath, "/assets/"):
		return staticImmutableCacheControl
	case requestPath == "/sw.js", requestPath == "/theme-bootstrap.js", requestPath == "/manifest.webmanifest", strings.HasSuffix(requestPath, ".html"):
		return staticRevalidateCacheControl
	default:
		return staticDefaultCacheControl
	}
}

func (s *Server) staticAppHandler(apiHandler http.Handler) http.Handler {
	staticRoot := strings.TrimSpace(s.cfg.StaticDir)
	indexPath := filepath.Join(staticRoot, "index.html")
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" || strings.HasPrefix(r.URL.Path, "/api/") {
			apiHandler.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Content-Security-Policy", appContentSecurityPolicy)

		requestPath := path.Clean("/" + strings.TrimPrefix(r.URL.Path, "/"))
		relPath := strings.TrimPrefix(requestPath, "/")
		candidate, err := safeStaticPath(staticRoot, relPath)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			w.Header().Set("Cache-Control", staticCacheControl(requestPath))
			if path.Ext(requestPath) == ".webmanifest" {
				w.Header().Set("Content-Type", "application/manifest+json")
			}
			http.ServeFile(w, r, candidate)
			return
		}
		// A missing hashed asset is a stale or mistyped URL, not an app route;
		// answering with the HTML shell would be cached as a script or style.
		if strings.HasPrefix(requestPath, "/assets/") {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", staticRevalidateCacheControl)
		http.ServeFile(w, r, indexPath)
	})
}

func safeStaticPath(root string, relPath string) (string, error) {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	absPath, err := filepath.Abs(filepath.Join(absRoot, filepath.FromSlash(relPath)))
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(absRoot, absPath)
	if err != nil {
		return "", err
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("path escapes static root")
	}
	return absPath, nil
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "version": buildinfo.Version})
}

func (s *Server) RunStartupWorkflows(ctx context.Context) error {
	if s.layoutMigrationActive.Load() {
		return nil
	}
	defer s.startStartupMetadataRepairs()
	if err := s.ensureSystemWorkflowDefinitions(ctx); err != nil {
		return err
	}
	if err := s.ensureCreatorSubscriptionSchedule(ctx); err != nil {
		return err
	}
	if err := s.rankings.EnsureDispatchers(ctx); err != nil {
		return err
	}
	if err := s.dispatchStartupSystemWorkflowTriggers(ctx); err != nil {
		return err
	}
	if err := s.projectChangedSnapshots(ctx); err != nil {
		return err
	}
	// Learning is optional: queueing it never prevents startup, and an
	// interrupted earlier pass resumes from the remaining unnamed genres.
	s.queueGenreNameLearning(ctx, "startup")
	return nil
}

func (s *Server) RecoverInterruptedWorkflows(ctx context.Context) error {
	if s.layoutMigrationActive.Load() {
		_, err := s.settleInterruptedWorkflowRuns(ctx, "startup interrupted before completion")
		return err
	}
	if _, err := s.settleInterruptedWorkflowRuns(ctx, "startup interrupted before completion"); err != nil {
		return err
	}
	if err := s.failUnrunnableWorkflowGraphRuns(ctx); err != nil {
		return err
	}
	if err := s.reconcileRemoteFetchManifests(ctx); err != nil {
		return err
	}
	s.recoverRemoteFetchFollowUps(ctx)
	s.settleCancelledWorkFolderEdits(ctx)
	_, err := s.cleanupExpiredRemoteFetchStaging(ctx, time.Now())
	return err
}

func safeDataPath(root string, relPath string) (string, error) {
	if strings.TrimSpace(relPath) == "" || filepath.IsAbs(relPath) {
		return "", fmt.Errorf("invalid relative path")
	}

	absRoot, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	absPath, err := filepath.Abs(filepath.Join(absRoot, filepath.FromSlash(relPath)))
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(absRoot, absPath)
	if err != nil {
		return "", err
	}
	if rel == "." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || rel == ".." {
		return "", fmt.Errorf("path escapes data root")
	}
	return absPath, nil
}

// safeResolvedPath resolves a stored path before it is read or copied. The
// lexical check in safeDataPath is insufficient when a library entry or one
// of its parents is a symbolic link. Callers open the returned path, which
// holds no link. A file that does not exist still returns a path, below its
// resolved folder, so the caller reports it missing.
func safeResolvedPath(root string, relPath string) (string, error) {
	absPath, err := safeDataPath(root, relPath)
	if err != nil {
		return "", err
	}
	resolved, err := resolvePathWithinRoot(root, absPath)
	if errors.Is(err, os.ErrNotExist) {
		return resolveMissingPathWithinRoot(root, absPath)
	}
	return resolved, err
}

func safeCachePath(root string, relPath string) (string, error) {
	if strings.TrimSpace(relPath) == "" || filepath.IsAbs(relPath) {
		return "", fmt.Errorf("invalid relative path")
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	absPath, err := filepath.Abs(filepath.Join(absRoot, filepath.FromSlash(relPath)))
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(absRoot, absPath)
	if err != nil {
		return "", err
	}
	if rel == "." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || rel == ".." {
		return "", fmt.Errorf("path escapes cache root")
	}
	return absPath, nil
}
