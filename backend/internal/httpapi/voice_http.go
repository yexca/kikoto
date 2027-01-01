package httpapi

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strings"
)

func (s *Server) listVoices(w http.ResponseWriter, r *http.Request) {
	userID := optionalUserID(r.Context())
	summaries, err := s.loadVoiceSummaryRows(r.Context(), userID)
	if err != nil {
		writeError(w, err)
		return
	}
	tagNames := map[string]bool{}
	for _, summary := range summaries {
		for _, tag := range summary.UserTags {
			tagNames[tag.Name] = true
		}
	}
	tagOptions := make([]string, 0, len(tagNames))
	for name := range tagNames {
		tagOptions = append(tagOptions, name)
	}
	sort.Strings(tagOptions)
	filter := strings.TrimSpace(r.URL.Query().Get("filter"))
	tag := strings.TrimSpace(r.URL.Query().Get("tag"))
	// User state and tags are known before enrichment, so those filters skip
	// the catalog and latest-work reads for every other voice actor.
	summaries = filterVoiceSummariesByUserState(summaries, filter, tag)
	if err := s.enrichVoiceSummaries(r.Context(), userID, summaries); err != nil {
		writeError(w, err)
		return
	}
	summaries = filterVoiceSummaries(summaries, strings.TrimSpace(r.URL.Query().Get("q")), filter, tag)
	// Metadata organizes voice actors by Kikoto person id, independent of
	// names or credit counts; browsing keeps the most-credited first.
	if r.URL.Query().Get("sort") == "id" {
		sort.SliceStable(summaries, func(i, j int) bool { return summaries[i].PersonID < summaries[j].PersonID })
	}
	pageSize := queryInt(r, "pageSize", 24)
	page, start, end := creatorPageBounds(queryInt(r, "page", 1), pageSize, len(summaries))
	pageItems := summaries[start:end]
	for index := range pageItems {
		s.presentVoiceCover(r.Context(), &pageItems[index])
		if localOnlyRequest(r.Context()) {
			pageItems[index].SourceSummaries = localSourceStats(pageItems[index].SourceSummaries)
		}
	}
	writeJSON(w, http.StatusOK, voiceSummaryPage{
		Voices: pageItems, Page: page, PageSize: min(pageSize, 100), Total: len(summaries), TagOptions: tagOptions,
	})
}

func (s *Server) getVoice(w http.ResponseWriter, r *http.Request) {
	userID := optionalUserID(r.Context())
	personID, err := parseInt64PathValue(r, "personId")
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "invalid voice person id", false)
		return
	}
	summary, err := s.loadVoiceSummary(r.Context(), userID, personID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeAPIError(w, http.StatusNotFound, "not_found", "voice actor not found", false)
			return
		}
		writeError(w, err)
		return
	}
	works := []voiceKnownWork{}
	if r.URL.Query().Get("includeWorks") != "false" {
		works, err = s.loadVoiceKnownWorks(r.Context(), userID, personID)
		if err != nil {
			writeError(w, err)
			return
		}
	}
	aliases, err := s.loadVoiceAliases(r.Context(), personID)
	if err != nil {
		writeError(w, err)
		return
	}
	summary.Aliases = aliasNames(aliases)
	if localOnlyRequest(r.Context()) {
		summary.SourceSummaries = localSourceStats(summary.SourceSummaries)
		kept := works[:0]
		for index := range works {
			if works[index].Local {
				localVoiceKnownWork(&works[index])
				kept = append(kept, works[index])
			}
		}
		works = kept
	}
	missing, err := s.loadVoiceCatalogMetadataTargets(r.Context(), personID, "incremental")
	if err != nil {
		writeError(w, err)
		return
	}
	detail := voiceDetail{voiceSummary: summary, Works: works, RemoteMatches: []voiceRemoteSourceSet{}, MetadataMissingWorks: len(missing)}
	if !localOnlyRequest(r.Context()) {
		detail.ListedWorks, err = s.dltreeListedCount(r.Context(), func() (int, error) {
			_, _, total, err := s.voiceWorksLogicalPage(r.Context(), userID, personID, voiceWorksQuery{Page: 1, PageSize: 1, Availability: circleWorksListed})
			return total, err
		})
		if err != nil {
			writeError(w, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, struct {
		voiceDetail
		AliasRecords []voiceAlias `json:"aliasRecords"`
	}{voiceDetail: detail, AliasRecords: aliases})
}

func (s *Server) getVoiceWorks(w http.ResponseWriter, r *http.Request) {
	userID := optionalUserID(r.Context())
	personID, err := parseInt64PathValue(r, "personId")
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "invalid voice person id", false)
		return
	}
	query := parseVoiceWorksQuery(r)
	if localOnlyRequest(r.Context()) {
		query.Availability = "local"
	}
	page, err := s.loadVoiceWorksPage(r.Context(), userID, personID, query)
	if err != nil {
		writeError(w, err)
		return
	}
	if localOnlyRequest(r.Context()) {
		works := page.Works[:0]
		for _, view := range page.Works {
			if view.Known == nil {
				continue
			}
			localVoiceKnownWork(view.Known)
			view.RemoteObservations = nil
			works = append(works, view)
		}
		page.Works = works
	}
	writeJSON(w, http.StatusOK, page)
}

func (s *Server) getVoiceRemoteMatches(w http.ResponseWriter, r *http.Request) {
	personID, err := parseInt64PathValue(r, "personId")
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "invalid voice person id", false)
		return
	}
	if !s.requireShownVoice(w, r, personID) {
		return
	}
	state, err := s.currentVoiceCatalogRefreshState(r.Context(), personID)
	if err != nil {
		writeError(w, err)
		return
	}
	if s.cfg.IsDemo() {
		// The searched names and the codes found may belong to what Demo hides.
		state.Queries = []string{}
		for index := range state.Sources {
			state.Sources[index].Cursors = nil
		}
	}
	matches, err := s.loadVoiceCatalogMatches(r.Context(), personID)
	if err != nil {
		writeError(w, err)
		return
	}
	if r.URL.Query().Get("includeWorks") == "false" {
		// The source states and totals stay; the works are read in pages.
		for index := range matches {
			matches[index].Works = []voiceRemoteWork{}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"personId": personID, "remoteMatches": matches, "refresh": state})
}

// requireShownVoice answers 404 for a voice actor who does not exist or whose
// page Demo hides.
func (s *Server) requireShownVoice(w http.ResponseWriter, r *http.Request, personID int64) bool {
	var err error
	if s.cfg.IsDemo() {
		_, err = s.loadVoiceSummary(r.Context(), 0, personID)
	} else {
		_, err = s.loadPersonName(r.Context(), personID)
	}
	if errors.Is(err, sql.ErrNoRows) {
		writeAPIError(w, http.StatusNotFound, "not_found", "voice actor not found", false)
		return false
	}
	if err != nil {
		writeError(w, err)
		return false
	}
	return true
}

func (s *Server) listVoiceAliasCandidates(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requirePermission(w, r, "library:read"); !ok {
		return
	}
	personID, err := parseInt64PathValue(r, "personId")
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "invalid voice person id", false)
		return
	}
	if !s.requireShownVoice(w, r, personID) {
		return
	}
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	candidates, err := s.loadVoiceAliasCandidates(r.Context(), personID, query)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, candidates)
}

func (s *Server) createVoiceAlias(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requirePermission(w, r, "metadata:sync"); !ok {
		return
	}
	personID, err := parseInt64PathValue(r, "personId")
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "invalid voice person id", false)
		return
	}
	var payload struct {
		Alias string `json:"alias"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "invalid json", false)
		return
	}
	alias := strings.TrimSpace(payload.Alias)
	if alias == "" {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "alias is required", false)
		return
	}
	if len(alias) > 120 {
		alias = alias[:120]
	}
	if _, err := s.loadPersonName(r.Context(), personID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeAPIError(w, http.StatusNotFound, "not_found", "voice actor not found", false)
			return
		}
		writeError(w, err)
		return
	}
	if _, err := s.db.ExecContext(r.Context(), `
		INSERT INTO person_alias (person_id, alias, source)
		VALUES (?, ?, 'manual_review')
		ON CONFLICT(person_id, alias) DO NOTHING
	`, personID, alias); err != nil {
		writeError(w, err)
		return
	}
	aliases, err := s.loadVoiceAliases(r.Context(), personID)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, aliases)
}

func (s *Server) deleteVoiceAlias(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requirePermission(w, r, "metadata:sync"); !ok {
		return
	}
	personID, err := parseInt64PathValue(r, "personId")
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "invalid voice person id", false)
		return
	}
	aliasID, err := parseInt64PathValue(r, "aliasId")
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "invalid alias id", false)
		return
	}
	result, err := s.db.ExecContext(r.Context(), "DELETE FROM person_alias WHERE id = ? AND person_id = ? AND source <> 'primary_name'", aliasID, personID)
	if err != nil {
		writeError(w, err)
		return
	}
	deleted, _ := result.RowsAffected()
	aliases, err := s.loadVoiceAliases(r.Context(), personID)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": deleted, "aliases": aliases})
}

func (s *Server) mergeVoiceAliasCandidate(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requirePermission(w, r, "metadata:sync"); !ok {
		return
	}
	targetID, err := parseInt64PathValue(r, "personId")
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "invalid voice person id", false)
		return
	}
	var payload struct {
		SourcePersonID int64 `json:"sourcePersonId"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "invalid json", false)
		return
	}
	if payload.SourcePersonID <= 0 || payload.SourcePersonID == targetID {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "source person must be different", false)
		return
	}
	result, err := s.mergeVoicePeople(r.Context(), targetID, payload.SourcePersonID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeAPIError(w, http.StatusNotFound, "not_found", "voice actor not found", false)
			return
		}
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) listVoiceMergeReviews(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requirePermission(w, r, "library:read"); !ok {
		return
	}
	personID, err := parseInt64PathValue(r, "personId")
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "invalid voice person id", false)
		return
	}
	if s.cfg.IsDemo() {
		// A merge record names both people, and an undone one may name a voice
		// actor Demo hides, so Demo lists none, as for circles.
		if s.requireShownVoice(w, r, personID) {
			writeJSON(w, http.StatusOK, []voiceMergeReview{})
		}
		return
	}
	items, err := s.loadVoiceMergeReviews(r.Context(), personID)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) undoVoiceMergeReview(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requirePermission(w, r, "metadata:sync"); !ok {
		return
	}
	personID, err := parseInt64PathValue(r, "personId")
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "invalid voice person id", false)
		return
	}
	mergeID, err := parseInt64PathValue(r, "mergeId")
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "invalid merge id", false)
		return
	}
	result, err := s.undoVoiceMerge(r.Context(), personID, mergeID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeAPIError(w, http.StatusNotFound, "not_found", "merge review not found", false)
			return
		}
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}
