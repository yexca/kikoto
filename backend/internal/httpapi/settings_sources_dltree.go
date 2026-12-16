package httpapi

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode"

	"github.com/yexca/kikoto/backend/internal/dltree"
	"github.com/yexca/kikoto/backend/internal/filesource"
	"github.com/yexca/kikoto/backend/internal/openlist"
)

// DLTree source settings: the server address, an optional token stored as the
// source's password, and how often the mirror is synced.

// validateDLTreeSourcePayload requires the server address and keeps the
// token within bounds. A DLTree source has no username, catalog, or files.
func validateDLTreeSourcePayload(payload *fileSourcePayload) error {
	if payload.Endpoint.BaseURL == "" {
		payload.Endpoint.BaseURL = payload.Endpoint.APIURL
	}
	if payload.Endpoint.BaseURL == "" {
		return errors.New("endpoint.baseUrl is required")
	}
	// An address pasted with the contract's path is stored as the server's.
	payload.Endpoint.BaseURL = dltree.NormalizeAddress(payload.Endpoint.BaseURL)
	payload.Endpoint.APIURL = payload.Endpoint.BaseURL
	payload.Endpoint.FallbackURL = ""
	if err := validateRemoteFileSourceEndpoint(&payload.Endpoint); err != nil {
		return err
	}
	if payload.Endpoint.AllowedHostPatterns == nil {
		payload.Endpoint.AllowedHostPatterns = []string{}
	}
	if hours := payload.Config.SyncIntervalHours; hours < 1 || hours > filesource.MaxSyncIntervalHours {
		return fmt.Errorf("config.syncIntervalHours must be between 1 and %d", filesource.MaxSyncIntervalHours)
	}
	if credential := payload.Credential; credential != nil {
		credential.Username = ""
		if credential.Password != nil && (len(*credential.Password) > maxSourceCredentialLength || strings.ContainsFunc(*credential.Password, unicode.IsControl)) {
			return errors.New("credential.password is not valid")
		}
	}
	return nil
}

// fileSourceSummaryWithSync lists a source with its last mirror sync when it
// is a DLTree source, and with its index summary when it is an OpenList
// source.
func (s *Server) fileSourceSummaryWithSync(ctx context.Context, record filesource.Record) (fileSourceSummary, error) {
	summary := fileSourceSummaryFrom(record)
	if record.SourceType == sourceTypeOpenList {
		index, err := s.openListIndexSummary(ctx, record)
		if err != nil {
			return fileSourceSummary{}, err
		}
		summary.OpenListIndex = index
		return summary, nil
	}
	if record.SourceType != sourceTypeDLTree {
		return summary, nil
	}
	sync, err := s.dltreeSourceSyncOf(ctx, record.ID)
	if err != nil {
		return fileSourceSummary{}, err
	}
	summary.Sync = sync
	return summary, nil
}

// withSyncStarted reads a saved DLTree source's sync state, or an OpenList
// source's index summary, again after the save started what it needs, so the
// answer shows a sync or run it began.
func (s *Server) withSyncStarted(ctx context.Context, source fileSourceSummary) fileSourceSummary {
	if source.OpenListIndex != nil {
		if record, err := filesource.Get(ctx, s.db, source.ID); err == nil {
			if index, err := s.openListIndexSummary(ctx, record); err == nil {
				source.OpenListIndex = index
			}
		}
		return source
	}
	if source.Sync == nil {
		return source
	}
	if sync, err := s.dltreeSourceSyncOf(ctx, source.ID); err == nil {
		source.Sync = sync
	}
	return source
}

// afterFileSourceEnabled starts what a newly usable source needs: a DLTree
// source that syncs on its own syncs its mirror once, an OpenList source
// lists its root and checks the library's works once its index is complete,
// and another remote source checks the library's works. A DLTree source
// without automatic sync waits for Sync now.
func (s *Server) afterFileSourceEnabled(ctx context.Context, source fileSourceSummary, reason string) {
	switch source.SourceType {
	case sourceTypeDLTree:
		if source.Config.AutoSync {
			s.syncDLTreeSourceSoon(ctx, source.ID, false, true)
		}
		return
	case sourceTypeOpenList:
		s.listOpenListRootSoon(ctx, source.ID, reason)
		return
	}
	s.queueSourceChangePresenceCheck(ctx, source.ID, reason)
}

// afterFileSourceUpdated starts what a saved source needs. A source that
// becomes usable, or whose listing settings changed while enabled, is read
// again: a DLTree source that syncs on its own syncs its mirror, as it does
// when automatic sync is turned on, and a remote source checks the library's
// works. Renaming, reordering, or another setting asks nothing. A DLTree
// source whose address changed has its mirror cleared first, enabled or not,
// because the old server's revision means nothing to the new one. An
// OpenList source follows indexChange (see applyOpenListSettings): a new
// index lists its root, a new depth waits for the index to be complete, and a
// password change asks nothing.
func (s *Server) afterFileSourceUpdated(ctx context.Context, source fileSourceSummary, wasEnabled, wasAutoSync, listingChanged, addressChanged bool, indexChange openlist.Change) {
	if source.SourceType == sourceTypeOpenList {
		switch {
		case !source.Enabled:
		case !wasEnabled:
			s.afterFileSourceEnabled(ctx, source, "source_enabled")
		case indexChange == openlist.ChangeScope:
			s.afterFileSourceEnabled(ctx, source, "source_endpoint_changed")
		case indexChange == openlist.ChangeNew:
			// A source saved before indexes were kept: its first save lists
			// its root, and nothing it lists changed.
			s.listOpenListRootSoon(ctx, source.ID, "")
		case indexChange == openlist.ChangeDepth:
			if loaded, err := s.loadRemoteSourceForUse(ctx, source.ID); err == nil {
				s.awaitOpenListIndex(ctx, loaded, "source_endpoint_changed")
			}
		}
		return
	}
	if source.SourceType == sourceTypeDLTree {
		resync := source.Enabled && source.Config.AutoSync && (!wasEnabled || !wasAutoSync || listingChanged)
		if addressChanged || resync {
			s.syncDLTreeSourceSoon(ctx, source.ID, addressChanged, resync)
		}
		return
	}
	switch {
	case source.Enabled && !wasEnabled:
		s.afterFileSourceEnabled(ctx, source, "source_enabled")
	case source.Enabled && listingChanged:
		s.afterFileSourceEnabled(ctx, source, "source_endpoint_changed")
	}
}

// sourceListingKey names the settings that decide what a source lists: its
// address, its sign-in, and for an OpenList source its root folder and folder
// levels.
func sourceListingKey(record filesource.Record) string {
	return openListFingerprint(record.Endpoint.APIURL, record.Credential.Username, record.Credential.Password,
		record.Config.RootPath, strconv.Itoa(openlist.NormalizeScanDepth(record.Config.ScanDepth)))
}
