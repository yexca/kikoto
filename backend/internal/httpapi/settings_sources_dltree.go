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
// is a DLTree source.
func (s *Server) fileSourceSummaryWithSync(ctx context.Context, record filesource.Record) (fileSourceSummary, error) {
	summary := fileSourceSummaryFrom(record)
	if record.SourceType != sourceTypeDLTree {
		return summary, nil
	}
	state, err := s.dltree.State(ctx, record.ID)
	if err != nil {
		return fileSourceSummary{}, err
	}
	summary.Sync = &state
	return summary, nil
}

// withSyncStarted reads a saved DLTree source's sync state again after the
// save started what it needs, so the answer shows a sync it began.
func (s *Server) withSyncStarted(ctx context.Context, source fileSourceSummary) fileSourceSummary {
	if source.Sync == nil {
		return source
	}
	if state, err := s.dltree.State(ctx, source.ID); err == nil {
		source.Sync = &state
	}
	return source
}

// afterFileSourceEnabled starts what a newly usable source needs: a DLTree
// source that syncs on its own syncs its mirror once, and a remote source
// checks the library's works. A DLTree source without automatic sync waits
// for Sync now.
func (s *Server) afterFileSourceEnabled(ctx context.Context, source fileSourceSummary, reason string) {
	if source.SourceType == sourceTypeDLTree {
		if source.Config.AutoSync {
			s.syncDLTreeSourceSoon(ctx, source.ID, false, true)
		}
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
// because the old server's revision means nothing to the new one.
func (s *Server) afterFileSourceUpdated(ctx context.Context, source fileSourceSummary, wasEnabled, wasAutoSync, listingChanged, addressChanged bool) {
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
