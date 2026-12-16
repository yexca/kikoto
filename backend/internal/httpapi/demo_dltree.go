package httpapi

import (
	"context"
	"strings"
	"time"

	"github.com/yexca/kikoto/backend/internal/dltree"
)

// demoDLTreeListing is the simulated DLTree index: the works drawn for the
// Demo DLTree source, read by the ordinary sync at two revisions, so the
// second adds the last few works and discovery shows them as newly listed.
// Demo never asks a DLTree server for anything else, since a sync or check of
// the source is a change it refuses.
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

func (listing demoDLTreeListing) Entries(_ context.Context, since *int64, _ string) (dltree.Page, error) {
	entries := listing.entries
	if since != nil {
		entries = []dltree.Entry{}
		for _, entry := range listing.entries {
			if entry.ChangedRevision > *since {
				entries = append(entries, entry)
			}
		}
	}
	return dltree.Page{Revision: listing.revision, Entries: entries}, nil
}

// demoDLTreeNewWorks is how many drawn works the second revision adds.
const demoDLTreeNewWorks = 3

// prepareDemoDLTreeMirror syncs the Demo DLTree source's mirror, which the
// seed emptied, from the drawn works with their titles and circles: first
// without the last few works, then with them.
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
	listing := demoDLTreeListing{revision: 2, entries: make([]dltree.Entry, 0, len(works))}
	added := len(works) - min(demoDLTreeNewWorks, len(works)/2)
	for index, work := range works {
		entry := dltree.Entry{Code: work.SourceID, ChangedRevision: 1}
		if index >= added {
			entry.ChangedRevision = 2
		}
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
	first := demoDLTreeListing{revision: 1, entries: listing.entries[:added]}
	if _, err := s.dltree.Sync(ctx, sourceID, first, time.Now()); err != nil {
		return err
	}
	_, err = s.dltree.Sync(ctx, sourceID, listing, time.Now())
	return err
}
