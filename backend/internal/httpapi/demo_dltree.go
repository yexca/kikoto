package httpapi

import (
	"context"
	"strings"
	"time"

	"github.com/yexca/kikoto/backend/internal/dltree"
)

// demoDLTreeListing is the simulated DLTree index: one snapshot of the works
// drawn for the Demo DLTree source, read by the ordinary sync. Demo never asks
// a DLTree server for anything else, since a sync or check of the source is a
// change it refuses.
type demoDLTreeListing struct {
	revision int64
	entries  []dltree.Entry
}

func (listing demoDLTreeListing) Health(context.Context) (dltree.Health, error) {
	now := time.Now().UTC()
	return dltree.Health{
		Revision: listing.revision, EntryCount: int64(len(listing.entries)),
		UpdatedAt: &now, ServerName: demoDLTreeSourceDisplayName,
	}, nil
}

func (listing demoDLTreeListing) Entries(context.Context, *int64, string) (dltree.Page, error) {
	return dltree.Page{Revision: listing.revision, Entries: listing.entries}, nil
}

// prepareDemoDLTreeMirror syncs the Demo DLTree source's mirror, which the
// seed emptied, from the drawn works with their titles and circles.
func (s *Server) prepareDemoDLTreeMirror(ctx context.Context, drawn []demoShowcaseWork) error {
	sourceID, err := s.demoSourceID(ctx, demoDLTreeSourceCode)
	if err != nil || sourceID == 0 {
		return err
	}
	ids := make([]any, 0, len(drawn))
	for _, work := range drawn {
		ids = append(ids, work.id)
	}
	works, err := s.demoCatalogWorks(ctx, ids)
	if err != nil {
		return err
	}
	listing := demoDLTreeListing{revision: 1, entries: make([]dltree.Entry, 0, len(works))}
	for _, work := range works {
		entry := dltree.Entry{Code: work.SourceID, ChangedRevision: listing.revision}
		if title := strings.TrimSpace(work.Title); title != "" {
			entry.Title = &title
		}
		if work.Circle != nil {
			circle := work.Circle.Name
			entry.Circle = &circle
		}
		files, err := s.demoRemoteWorkFiles(ctx, work.ID)
		if err != nil {
			return err
		}
		var size int64
		for _, file := range files {
			size += file.size.Int64
		}
		if size > 0 {
			entry.SizeBytes = &size
		}
		listing.entries = append(listing.entries, entry)
	}
	_, err = s.dltree.Sync(ctx, sourceID, listing, time.Now())
	return err
}
