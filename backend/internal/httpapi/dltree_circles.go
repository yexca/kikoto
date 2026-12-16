package httpapi

import (
	"context"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yexca/kikoto/backend/internal/dltree"
	"github.com/yexca/kikoto/backend/internal/searchtext"
)

// dltreeCircle is the listed codes of one circle.
type dltreeCircle struct {
	Name string `json:"name"`
	// CircleID is the circle's external id when it matches one known circle,
	// for its circle page.
	CircleID  *string `json:"circleId"`
	Total     int     `json:"total"`
	Local     int     `json:"local"`
	Remote    int     `json:"remote"`
	Unowned   int     `json:"unowned"`
	CoverCode string  `json:"coverCode"`
	CoverURL  string  `json:"coverUrl"`
	Followed  bool    `json:"followed"`
	// Affinity is how much the account's profile likes the circle, 0 when it
	// does not.
	Affinity float64 `json:"affinity"`
}

// Grouping every listed code by circle reads the whole mirror, so the groups
// are kept for a while by source and sync state (see dltreeCircleCache). A
// stored card can move a code to its card's circle, so while no card fill
// runs a stored card ends the groups at once, and while one runs they are
// kept for the whole while.
const dltreeCircleTTL = time.Minute

type dltreeCircleEntry struct {
	groups     []dltree.CircleGroup
	generation uint64
	at         time.Time
}

type dltreeCircleCache struct {
	mu      sync.Mutex
	entries map[string]dltreeCircleEntry
}

func (cache *dltreeCircleCache) get(key string, generation uint64, filling bool, read func() ([]dltree.CircleGroup, error)) ([]dltree.CircleGroup, error) {
	now := time.Now()
	cache.mu.Lock()
	entry, ok := cache.entries[key]
	cache.mu.Unlock()
	if ok && now.Sub(entry.at) < dltreeCircleTTL && (entry.generation == generation || filling) {
		return entry.groups, nil
	}
	groups, err := read()
	if err != nil {
		return nil, err
	}
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if cache.entries == nil {
		cache.entries = map[string]dltreeCircleEntry{}
	}
	for candidate, kept := range cache.entries {
		if now.Sub(kept.at) >= dltreeCircleTTL {
			delete(cache.entries, candidate)
		}
	}
	cache.entries[key] = dltreeCircleEntry{groups: groups, generation: generation, at: now}
	return groups, nil
}

func (cache *dltreeCircleCache) drop() {
	cache.mu.Lock()
	defer cache.mu.Unlock()
	cache.entries = nil
}

// dltreeCirclesKey names the circle groups of a view by its source and the
// sync state of every source it reads.
func (s *Server) dltreeCirclesKey(ctx context.Context, view dltreeView) (string, error) {
	parts := []string{strconv.FormatInt(view.listed.SourceID, 10)}
	for _, source := range view.sources {
		if view.listed.SourceID > 0 && source.SourceID != view.listed.SourceID {
			continue
		}
		state, err := s.dltree.State(ctx, source.SourceID)
		if err != nil {
			return "", err
		}
		parts = append(parts, strconv.FormatInt(source.SourceID, 10)+"="+dltreeSyncStamp(state))
	}
	return strings.Join(parts, "\x00"), nil
}

// listDLTreeCircles lists the circles of the listed codes.
func (s *Server) listDLTreeCircles(w http.ResponseWriter, r *http.Request) {
	view, ok := s.dltreeViewOf(w, r)
	if !ok {
		return
	}
	page, pageSize := dltreePage(r)
	response := map[string]any{"items": []dltreeCircle{}, "total": 0, "page": page, "pageSize": pageSize}
	if len(view.sources) == 0 {
		writeJSON(w, http.StatusOK, response)
		return
	}
	ctx := r.Context()
	key, err := s.dltreeCirclesKey(ctx, view)
	if err != nil {
		writeError(w, err)
		return
	}
	groups, err := s.dltreeDiscovery.circles.get(key, s.codeCardGeneration.Load(), s.codeCards.Busy(), func() ([]dltree.CircleGroup, error) {
		return s.dltree.Circles(ctx, view.listed)
	})
	if err != nil {
		writeError(w, err)
		return
	}
	profile, err := s.libraryStore.LoadListedPickProfile(ctx, view.user.ID)
	if err != nil {
		writeError(w, err)
		return
	}
	query := searchtext.Fold(r.URL.Query().Get("q"))
	type ranked struct {
		group    dltree.CircleGroup
		shown    int
		affinity float64
	}
	kept := []ranked{}
	for _, group := range groups {
		shown := group.Total
		switch view.listed.Ownership {
		case dltree.OwnershipUnowned:
			shown = group.Unowned
		case dltree.OwnershipRemote:
			shown = group.Unowned + group.Remote
		}
		if shown == 0 || (query != "" && !strings.Contains(group.Key, query)) {
			continue
		}
		kept = append(kept, ranked{group: group, shown: shown, affinity: profile.CircleAffinity(group.Key)})
	}
	order := r.URL.Query().Get("order")
	sort.SliceStable(kept, func(i, j int) bool {
		left, right := kept[i], kept[j]
		switch order {
		case "total":
			if left.group.Total != right.group.Total {
				return left.group.Total > right.group.Total
			}
		case "name":
			if left.group.Key != right.group.Key {
				return left.group.Key < right.group.Key
			}
		case "latest":
			if left.group.LatestCode != right.group.LatestCode {
				return left.group.LatestCode > right.group.LatestCode
			}
		default:
			if left.shown != right.shown {
				return left.shown > right.shown
			}
		}
		if left.affinity != right.affinity {
			return left.affinity > right.affinity
		}
		return left.group.Key < right.group.Key
	})
	start := min((page-1)*pageSize, len(kept))
	shown := kept[start:min(start+pageSize, len(kept))]
	folded := make([]string, 0, len(shown))
	for _, item := range shown {
		folded = append(folded, item.group.Key)
	}
	identities, err := s.dltree.CircleIdentities(ctx, view.user.ID, folded)
	if err != nil {
		writeError(w, err)
		return
	}
	items := make([]dltreeCircle, 0, len(shown))
	for _, item := range shown {
		cover := item.group.LatestCode
		if view.listed.Ownership != dltree.OwnershipAll && item.group.LatestUnowned != "" {
			cover = item.group.LatestUnowned
		}
		circle := dltreeCircle{
			Name: item.group.Name, Total: item.group.Total, Local: item.group.Local, Remote: item.group.Remote, Unowned: item.group.Unowned,
			CoverCode: cover, CoverURL: s.coverURL(cover), Affinity: item.affinity,
		}
		if identity, ok := identities[item.group.Key]; ok {
			if identity.ExternalID != "" {
				id := identity.ExternalID
				circle.CircleID = &id
			}
			circle.Followed = identity.Favorite
		}
		items = append(items, circle)
	}
	response["items"], response["total"] = items, len(kept)
	writeJSON(w, http.StatusOK, response)
}
