package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/yexca/kikoto/backend/internal/dlsite"
	"github.com/yexca/kikoto/backend/internal/ranking"
)

// internal/ranking keeps the tracked rankings, their pull schedules, and their
// history. This file answers the requests that configure and refresh them,
// ranking_view.go shows them with the works they rank, and ranking_source.go
// asks their providers.

type rankingOverview struct {
	Lists     []ranking.List          `json:"lists"`
	Workflows []ranking.WorkflowState `json:"workflows"`
	Retention ranking.Retention       `json:"retention"`
	// CurrentYear is the DLsite annual ranking year in progress (JST).
	CurrentYear int `json:"currentYear"`
	// TimeZone is the zone the account reads times and days in, as for the
	// release feed; TimeZoneFollowsDevice when the account has none of its own.
	TimeZone              string `json:"timeZone"`
	TimeZoneFollowsDevice bool   `json:"timeZoneFollowsDevice"`
	Demo                  bool   `json:"demo"`
}

func (s *Server) listRankings(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requirePermission(w, r, "library:read")
	if !ok {
		return
	}
	zone, followsDevice := s.accountTimeZone(r, user.ID)
	if s.cfg.IsDemo() {
		overview := demoRankingOverview()
		overview.TimeZone, overview.TimeZoneFollowsDevice = zone, followsDevice
		writeJSON(w, http.StatusOK, overview)
		return
	}
	lists, err := s.rankings.LoadLists(r.Context(), user.ID, !userHasPermission(user, "metadata:sync"))
	if err != nil {
		writeError(w, err)
		return
	}
	workflows, err := s.rankings.LoadWorkflowStates(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rankingOverview{
		Lists: lists, Workflows: workflows, Retention: s.rankingRetention(r.Context()),
		CurrentYear: dlsite.CurrentRankingYear(time.Now()), TimeZone: zone, TimeZoneFollowsDevice: followsDevice,
	})
}

// requireRankingConfiguration admits an account that may configure rankings;
// Demo admits none.
func (s *Server) requireRankingConfiguration(w http.ResponseWriter, r *http.Request) (currentUser, bool) {
	actor, ok := s.requirePermission(w, r, "metadata:sync")
	return actor, ok && !s.rejectDemoRankingWrite(w)
}

func (s *Server) rejectDemoRankingWrite(w http.ResponseWriter) bool {
	if !s.cfg.IsDemo() {
		return false
	}
	writeAPIError(w, http.StatusForbidden, "demo_read_only", "rankings are read-only in demo", false)
	return true
}

// writeRankingError answers a list the store does not have with 404.
func writeRankingError(w http.ResponseWriter, err error) {
	if errors.Is(err, ranking.ErrListNotFound) {
		writeAPIError(w, http.StatusNotFound, "not_found", err.Error(), false)
		return
	}
	writeError(w, err)
}

// createRanking starts tracking a ranking the settings offer: the list and its
// orders are created when it is first shown, and its first pull is queued at
// once.
func (s *Server) createRanking(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.requireRankingConfiguration(w, r)
	if !ok {
		return
	}
	var request ranking.ListRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&request); err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body", false)
		return
	}
	now := time.Now().UTC()
	request, err := ranking.NormalizeListRequest(request, now)
	if err == nil && request.Provider == ranking.ProviderRemote {
		err = s.requireRankingSource(r.Context(), request.SourceID)
	}
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", err.Error(), false)
		return
	}
	id, err := s.rankings.AddList(r.Context(), request, now)
	if errors.Is(err, ranking.ErrListExists) {
		writeAPIError(w, http.StatusConflict, "conflict", err.Error(), false)
		return
	}
	if err != nil {
		writeError(w, err)
		return
	}
	runs, err := s.rankings.RequestPulls(r.Context(), []int64{id}, actor.ID, "ranking_added")
	if err != nil {
		writeError(w, err)
		return
	}
	list, err := s.rankings.LoadList(r.Context(), actor.ID, id)
	if err != nil {
		writeError(w, err)
		return
	}
	var runID int64
	if len(runs) > 0 {
		runID = runs[0].RunID
	}
	writeJSON(w, http.StatusCreated, map[string]any{"list": list, "runId": runID})
}

func (s *Server) updateRanking(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.requireRankingConfiguration(w, r)
	if !ok {
		return
	}
	id, err := parseInt64PathValue(r, "id")
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "invalid ranking id", false)
		return
	}
	var update ranking.ListUpdate
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&update); err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body", false)
		return
	}
	current, err := s.rankings.LoadList(r.Context(), actor.ID, id)
	if err != nil {
		writeRankingError(w, err)
		return
	}
	now := time.Now().UTC()
	next, err := current.Updated(update, now)
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", err.Error(), false)
		return
	}
	if err := s.rankings.SaveList(r.Context(), current, next, now); err != nil {
		writeError(w, err)
		return
	}
	if next.Enabled && !current.Enabled && next.LastPulledAt == nil {
		if _, err := s.rankings.RequestPulls(r.Context(), []int64{id}, actor.ID, "ranking_added"); err != nil {
			writeError(w, err)
			return
		}
	} else {
		s.rankings.PlanDispatch(r.Context())
	}
	list, err := s.rankings.LoadList(r.Context(), actor.ID, id)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) deleteRanking(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireRankingConfiguration(w, r); !ok {
		return
	}
	id, err := parseInt64PathValue(r, "id")
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "invalid ranking id", false)
		return
	}
	if err := s.rankings.DeleteList(r.Context(), id); err != nil {
		writeRankingError(w, err)
		return
	}
	s.rankings.PlanDispatch(r.Context())
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// runRankingRefresh pulls the named lists now, or every enabled list.
func (s *Server) runRankingRefresh(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.requireRankingConfiguration(w, r)
	if !ok {
		return
	}
	var payload struct {
		ListIDs []int64 `json:"listIds"`
	}
	if r.ContentLength != 0 {
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&payload); err != nil {
			writeAPIError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body", false)
			return
		}
	}
	runs, err := s.rankings.RequestPulls(r.Context(), payload.ListIDs, actor.ID, "manual_run")
	if errors.Is(err, ranking.ErrNothingToPull) {
		writeAPIError(w, http.StatusConflict, "conflict", err.Error(), false)
		return
	}
	if err != nil {
		writeError(w, err)
		return
	}
	status := http.StatusOK
	for _, run := range runs {
		if run.JobID > 0 {
			status = http.StatusAccepted
		}
	}
	writeJSON(w, status, map[string]any{"runs": runs})
}

const (
	rankingFullRetentionKey  = "ranking_full_retention_days"
	rankingDailyRetentionKey = "ranking_daily_retention_days"
)

// rankingRetention reads the configured retention, or the default when the
// stored one is not valid.
func (s *Server) rankingRetention(ctx context.Context) ranking.Retention {
	retention := ranking.Retention{
		FullDays:  s.settingIntContext(ctx, rankingFullRetentionKey, ranking.DefaultRetention.FullDays),
		DailyDays: s.settingIntContext(ctx, rankingDailyRetentionKey, ranking.DefaultRetention.DailyDays),
	}
	if retention.Validate() != nil {
		return ranking.DefaultRetention
	}
	return retention
}

func (s *Server) updateRankingRetention(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireRankingConfiguration(w, r); !ok {
		return
	}
	var retention ranking.Retention
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&retention); err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body", false)
		return
	}
	if err := retention.Validate(); err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", err.Error(), false)
		return
	}
	if err := s.saveRankingRetention(r.Context(), retention); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, retention)
}

func (s *Server) saveRankingRetention(ctx context.Context, retention ranking.Retention) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := saveSettingValueTx(ctx, tx, rankingFullRetentionKey, retention.FullDays); err != nil {
		return err
	}
	if err := saveSettingValueTx(ctx, tx, rankingDailyRetentionKey, retention.DailyDays); err != nil {
		return err
	}
	return tx.Commit()
}
