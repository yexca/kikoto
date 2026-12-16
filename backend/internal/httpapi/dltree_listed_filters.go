package httpapi

import (
	"context"
	"net/http"

	"github.com/yexca/kikoto/backend/internal/dltree"
)

// dltreeListedAmong reads which of the codes an enabled DLTree source lists,
// by code, in batches the mirror reads at once.
func (s *Server) dltreeListedAmong(ctx context.Context, codes []string) (map[string]bool, error) {
	listed := map[string]bool{}
	for start := 0; start < len(codes); start += dltree.MaxListedCodes {
		batch, err := s.dltree.ListedAmong(ctx, codes[start:min(start+dltree.MaxListedCodes, len(codes))])
		if err != nil {
			return nil, err
		}
		for code, ok := range batch {
			listed[code] = ok
		}
	}
	return listed, nil
}

// keepListedRanking narrows a ranking page to the codes an enabled DLTree
// source lists and those already in the library, and counts what is left.
// Each item keeps its rank in the whole list.
func (s *Server) keepListedRanking(ctx context.Context, page *rankingPage) error {
	codes := make([]string, 0, len(page.Items)+len(page.Dropped))
	for _, item := range page.Items {
		codes = append(codes, item.Code)
	}
	for _, item := range page.Dropped {
		codes = append(codes, item.Code)
	}
	listed, err := s.dltreeListedAmong(ctx, codes)
	if err != nil {
		return err
	}
	items := page.Items[:0]
	page.Counts = rankingCounts{}
	for _, item := range page.Items {
		if !item.InLibrary && !listed[item.Code] {
			continue
		}
		switch item.Change.Kind {
		case "new":
			page.Counts.New++
		case "reentered":
			page.Counts.Reentered++
		case "up":
			page.Counts.Up++
		case "down":
			page.Counts.Down++
		}
		if !item.InLibrary {
			page.Counts.NotInLibrary++
		}
		items = append(items, item)
	}
	page.Items = items
	dropped := page.Dropped[:0]
	for _, item := range page.Dropped {
		if item.InLibrary || listed[item.Code] {
			dropped = append(dropped, item)
		}
	}
	page.Dropped = dropped
	page.Counts.Dropped = len(page.Dropped)
	return nil
}

// writeRankingPage answers a ranking page. With listedOnly=true it keeps the
// codes an enabled DLTree source lists and those already in the library.
func (s *Server) writeRankingPage(w http.ResponseWriter, r *http.Request, page rankingPage) {
	if r.URL.Query().Get("listedOnly") == "true" {
		if err := s.keepListedRanking(r.Context(), &page); err != nil {
			writeError(w, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, page)
}
