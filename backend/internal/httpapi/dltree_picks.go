package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sync"

	"github.com/yexca/kikoto/backend/internal/codecard"
	"github.com/yexca/kikoto/backend/internal/dltree"
	"github.com/yexca/kikoto/backend/internal/library"
)

// dltreePicksMax bounds the picks one request draws.
const (
	dltreePicksDefault = 6
	dltreePicksMax     = 12
)

type dltreePickItem struct {
	dltreeWorkItem
	Reason library.ForYouReason `json:"reason"`
}

// dltreeDirectedFill estimates the card fill of the listed codes whose
// mirrored circle or voice actors the account's profile likes.
type dltreeDirectedFill struct {
	Entities int     `json:"entities"`
	Codes    int     `json:"codes"`
	Requests int     `json:"requests"`
	Seconds  float64 `json:"seconds"`
	// Running says a directed fill runs; its progress is GET
	// /api/dltree/picks/fill.
	Running bool `json:"running"`
}

type dltreePicks struct {
	Items        []dltreePickItem    `json:"items"`
	ColdStart    bool                `json:"coldStart"`
	DirectedFill *dltreeDirectedFill `json:"directedFill"`
}

func dltreeInterests(profile library.ListedPickProfile) dltree.Interests {
	return dltree.Interests{Circles: profile.Circles, Voices: profile.Voices, Tags: profile.Tags}
}

// listDLTreePicks draws listed codes the account may like, as For you's
// Maybe like draws a column: the candidates whose card or mirror names a
// liked circle, voice actor, or tag, scored by the account's profile. A
// profile with no feedback, or one no candidate matches, draws from the
// best rated codes instead.
func (s *Server) listDLTreePicks(w http.ResponseWriter, r *http.Request) {
	view, ok := s.dltreeViewOf(w, r)
	if !ok {
		return
	}
	response := dltreePicks{Items: []dltreePickItem{}}
	if len(view.sources) == 0 {
		writeJSON(w, http.StatusOK, response)
		return
	}
	ctx := r.Context()
	count := min(queryInt(r, "count", dltreePicksDefault), dltreePicksMax)
	exclude := []string{}
	for _, raw := range r.URL.Query()["exclude"] {
		if code := codecard.NormalizeCode(raw); code != "" && len(exclude) < dltree.MaxListedCodes {
			exclude = append(exclude, code)
		}
	}
	listed := view.listed
	listed.Ownership = dltree.OwnershipUnowned
	profile, err := s.libraryStore.LoadListedPickProfile(ctx, view.user.ID)
	if err != nil {
		writeError(w, err)
		return
	}
	interests := dltreeInterests(profile)
	candidates := []dltree.PickCandidate{}
	if !profile.ColdStart {
		if candidates, err = s.dltree.PickCandidates(ctx, listed, interests, exclude, dltree.MaxPickCandidates); err != nil {
			writeError(w, err)
			return
		}
	}
	if len(candidates) == 0 {
		profile.ColdStart = true
		if candidates, err = s.dltree.PickCandidates(ctx, listed, dltree.Interests{}, exclude, dltree.MaxPickCandidates); err != nil {
			writeError(w, err)
			return
		}
	}
	temperature, err := s.forYouTemperature(ctx, view.user.ID)
	if err != nil {
		writeError(w, err)
		return
	}
	listedCandidates := make([]library.ListedCandidate, 0, len(candidates))
	for _, candidate := range candidates {
		listedCandidates = append(listedCandidates, library.ListedCandidate{
			Code: candidate.Code, Circle: candidate.Circle, VoiceActors: candidate.VoiceActors, Tags: candidate.Tags,
			Rating: candidate.Rating, Sales: candidate.Sales,
		})
	}
	picks, err := s.libraryStore.DrawListedPicks(ctx, profile, listedCandidates, count, temperature, 0, s.viewerTagLanguages(ctx))
	if err != nil {
		writeError(w, err)
		return
	}
	codes := make([]string, 0, len(picks))
	for _, pick := range picks {
		codes = append(codes, pick.Code)
	}
	items, err := s.dltreeWorkItems(ctx, view.user, codes)
	if err != nil {
		writeError(w, err)
		return
	}
	for index, item := range items {
		response.Items = append(response.Items, dltreePickItem{dltreeWorkItem: item, Reason: picks[index].Reason})
	}
	response.ColdStart = profile.ColdStart
	if !s.cfg.IsDemo() && userHasPermission(view.user, "sources:write") {
		if response.DirectedFill, err = s.dltreeDirectedFillEstimate(ctx, listed, dltreeInterests(profile)); err != nil {
			writeError(w, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, response)
}

// dltreeDirectedFillEstimate counts what a directed fill would ask for, or
// nil when it would ask for nothing and none runs.
func (s *Server) dltreeDirectedFillEstimate(ctx context.Context, listed dltree.Listed, interests dltree.Interests) (*dltreeDirectedFill, error) {
	if len(interests.Circles)+len(interests.Voices) == 0 {
		return nil, nil
	}
	running := s.codeCards.JobState(dltreePicksFillJob).Running
	codes, entities, err := s.dltree.InterestHits(ctx, listed, interests)
	if err != nil {
		return nil, err
	}
	if codes == 0 && !running {
		return nil, nil
	}
	return &dltreeDirectedFill{Entities: entities, Codes: codes, Requests: codes, Seconds: float64(codes) * s.cardRequestSeconds(ctx), Running: running}, nil
}

// The directed fill asks DLsite for the cards of the listed codes whose
// mirrored circle or voice actors the account's profile likes, so picks can
// offer them once described. An administrator starts it from the picks; it
// runs on the job lane as dltreePicksFillJob, with the interests of whoever
// started it.
type dltreePicksFillState struct {
	mu    sync.Mutex
	set   codecard.CodeSet
	stamp string
	known bool
}

type dltreePicksFillRequest struct {
	CacheCovers bool `json:"cacheCovers"`
}

// dltreePicksFillView reads the view of a directed fill request, which needs
// source management.
func (s *Server) dltreePicksFillView(w http.ResponseWriter, r *http.Request) (dltreeView, bool) {
	view, ok := s.dltreeViewOf(w, r)
	if !ok {
		return dltreeView{}, false
	}
	if !userHasPermission(view.user, "sources:write") {
		writeAPIError(w, http.StatusForbidden, "permission_denied", "permission denied", false)
		return dltreeView{}, false
	}
	return view, true
}

// startDLTreePicksFill starts the directed fill.
func (s *Server) startDLTreePicksFill(w http.ResponseWriter, r *http.Request) {
	view, ok := s.dltreePicksFillView(w, r)
	if !ok {
		return
	}
	var request dltreePicksFillRequest
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil && !errors.Is(err, io.EOF) {
		writeError(w, errDLTreeCardFillRequest)
		return
	}
	ctx := r.Context()
	profile, err := s.libraryStore.LoadListedPickProfile(ctx, view.user.ID)
	if err != nil {
		writeError(w, err)
		return
	}
	interests := dltreeInterests(profile)
	interests.Tags = nil
	if len(view.sources) == 0 || len(interests.Circles)+len(interests.Voices) == 0 {
		writeAPIError(w, http.StatusConflict, "nothing_to_fill", "no listed work matches the profile", false)
		return
	}
	listed := view.listed
	listed.Ownership = dltree.OwnershipUnowned
	set := dltree.InterestCodes(listed, interests)
	selection := codecard.Selection{Kind: codecard.KindFill}
	err = s.codeCards.Start(codecard.Job{
		SourceID: dltreePicksFillJob, Kind: codecard.KindFill, CacheCovers: request.CacheCovers, Selection: selection,
		Next: func(ctx context.Context, after string, limit int) ([]string, error) {
			return codecard.Pick(ctx, s.db, set, selection, after, limit)
		},
	})
	if errors.Is(err, codecard.ErrJobActive) {
		writeError(w, errOpenListCardFillActive)
		return
	}
	if err != nil {
		writeError(w, err)
		return
	}
	s.dltreeDiscovery.picksFill.mu.Lock()
	s.dltreeDiscovery.picksFill.set, s.dltreeDiscovery.picksFill.stamp, s.dltreeDiscovery.picksFill.known = set, dltreeInterestStamp(listed, interests), true
	s.dltreeDiscovery.picksFill.mu.Unlock()
	s.writeDLTreePicksFill(w, r, http.StatusAccepted)
}

func (s *Server) getDLTreePicksFill(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.dltreePicksFillView(w, r); !ok {
		return
	}
	s.writeDLTreePicksFill(w, r, http.StatusOK)
}

// stopDLTreePicksFill stops the directed fill. The code being requested
// finishes; every card stored stays.
func (s *Server) stopDLTreePicksFill(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.dltreePicksFillView(w, r); !ok {
		return
	}
	s.codeCards.Stop(dltreePicksFillJob)
	s.writeDLTreePicksFill(w, r, http.StatusOK)
}

// writeDLTreePicksFill answers with the last directed fill's cards, or null
// when none started since the server did.
func (s *Server) writeDLTreePicksFill(w http.ResponseWriter, r *http.Request, status int) {
	s.dltreeDiscovery.picksFill.mu.Lock()
	set, stamp, known := s.dltreeDiscovery.picksFill.set, s.dltreeDiscovery.picksFill.stamp, s.dltreeDiscovery.picksFill.known
	s.dltreeDiscovery.picksFill.mu.Unlock()
	if !known {
		writeJSON(w, status, nil)
		return
	}
	cards, err := s.codeSetCardProgress(r.Context(), dltreeCardScope(dltreePicksFillJob, stamp), "", dltreePicksFillJob, set)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, status, cards)
}
