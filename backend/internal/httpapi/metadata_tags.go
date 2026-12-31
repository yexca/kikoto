package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/yexca/kikoto/backend/internal/contentpolicy"
	"github.com/yexca/kikoto/backend/internal/metadatatags"
	"github.com/yexca/kikoto/backend/internal/metasync"
	"github.com/yexca/kikoto/backend/internal/storage"
)

type metadataTagPage struct {
	PendingWorkCount int                `json:"pendingWorkCount"`
	Tags             []metadatatags.Tag `json:"tags"`
	Total            int                `json:"total"`
	Page             int                `json:"page"`
	PageSize         int                `json:"pageSize"`
}
type workMetadataTags struct {
	Tags          []metadatatags.EffectiveTag `json:"tags"`
	InheritedTags []metadatatags.EffectiveTag `json:"inheritedTags"`
	Overrides     []metadatatags.Override     `json:"overrides"`
}

func metadataTagError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		writeAPIFailure(w, err, http.StatusServiceUnavailable, "metadata_tag_change_timeout", "tag change timed out; retry the operation", true)
	case errors.Is(err, metadatatags.ErrHidden):
		writeAPIError(w, http.StatusConflict, "metadata_tag_hidden", "this name resolves to a hidden tag; unhide it in Metadata before adding it", false)
	case errors.Is(err, metadatatags.ErrInvalid):
		writeAPIError(w, http.StatusBadRequest, "invalid_metadata_tag", "invalid metadata tag change", false)
	case errors.Is(err, sql.ErrNoRows):
		writeAPIError(w, http.StatusNotFound, "metadata_tag_not_found", "metadata tag not found", false)
	default:
		writeError(w, err)
	}
}
func (s *Server) listMetadataTags(w http.ResponseWriter, r *http.Request) {
	if !s.requireMetadataEntryRead(w, r) {
		return
	}
	page := max(1, queryInt(r, "page", 1))
	size := max(1, min(100, queryInt(r, "pageSize", 25)))
	includeHidden := r.URL.Query().Get("includeHidden") == "true"
	if s.cfg.IsDemo() {
		includeHidden = false
	}
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	// A numeric query also finds the tag or DLsite genre with that id, so the
	// list can be searched by the ids it shows.
	queryID, _ := strconv.ParseInt(query, 10, 64)
	where := `TRIM(tag.display_name)<>'' AND (? OR (concept.hidden=0 AND concept.merged_into_tag_id IS NULL)) AND (
 ?='' OR INSTR(LOWER(tag.display_name),LOWER(?))>0
 OR (?>0 AND (tag.id=? OR concept.dlsite_genre_id=?))
 OR EXISTS(SELECT 1 FROM metadata_tag_name WHERE tag_id=tag.id AND INSTR(LOWER(name),LOWER(?))>0)
 OR EXISTS(SELECT 1 FROM metadata_tag_provider_name WHERE tag_id=tag.id AND INSTR(LOWER(name),LOWER(?))>0)
 OR EXISTS(SELECT 1 FROM metadata_tag_llm_name WHERE tag_id=tag.id AND INSTR(LOWER(name),LOWER(?))>0)
 OR EXISTS(SELECT 1 FROM dlsite_genre_name WHERE genre_id=concept.dlsite_genre_id AND INSTR(LOWER(name),LOWER(?))>0))`
	if s.cfg.IsDemo() {
		where += ` AND EXISTS(SELECT 1 FROM work_tag AS link JOIN work AS demo_work ON demo_work.id=link.work_id WHERE link.tag_id=concept.tag_id AND ` + contentpolicy.DemoEligibleWorkSQL("demo_work") + `)`
	}
	args := []any{includeHidden, query, query, queryID, queryID, queryID, query, query, query, query}
	resolveMerged := !s.cfg.IsDemo() && r.URL.Query().Get("resolveMerged") == "true"
	from := "metadata_tag AS concept INNER JOIN tag ON tag.id=concept.tag_id"
	selectedID, order := "tag.id", "LOWER(tag.display_name),tag.id"
	if resolveMerged {
		from += " INNER JOIN metadata_tag_resolution AS resolution ON resolution.source_tag_id=concept.tag_id INNER JOIN tag AS target ON target.id=resolution.resolved_tag_id"
		selectedID, order = "resolution.resolved_tag_id", "LOWER(target.display_name),resolution.resolved_tag_id"
	}
	// The management list orders by id, which does not depend on any
	// language; completion keeps name order.
	if r.URL.Query().Get("sort") == "id" {
		order = selectedID
	}
	result := metadataTagPage{Tags: []metadatatags.Tag{}, Page: page, PageSize: size}
	if err := s.db.QueryRowContext(r.Context(), "SELECT COUNT(DISTINCT "+selectedID+") FROM "+from+" WHERE "+where, args...).Scan(&result.Total); err != nil {
		writeError(w, err)
		return
	}
	args = append(args, size, (page-1)*size)
	rows, err := s.db.QueryContext(r.Context(), "SELECT DISTINCT "+selectedID+" FROM "+from+" WHERE "+where+" ORDER BY "+order+" LIMIT ? OFFSET ?", args...)
	if err != nil {
		writeError(w, err)
		return
	}
	ids := []int64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			writeError(w, err)
			return
		}
		ids = append(ids, id)
	}
	err = rows.Err()
	closeErr := rows.Close()
	if err != nil {
		writeError(w, err)
		return
	}
	if closeErr != nil {
		writeError(w, closeErr)
		return
	}
	tags, err := s.loadMetadataTagsForRead(r.Context(), ids)
	if err != nil {
		writeError(w, err)
		return
	}
	var searchNames map[int64][]metadatatags.Name
	if resolveMerged {
		searchNames, err = metadatatags.SearchNamesMany(r.Context(), s.db, ids)
		if err != nil {
			writeError(w, err)
			return
		}
	}
	for _, id := range ids {
		tag, ok := tags[id]
		if !ok {
			writeError(w, sql.ErrNoRows)
			return
		}
		if resolveMerged {
			tag.Names = searchNames[id]
		}
		result.Tags = append(result.Tags, tag)
	}
	result.PendingWorkCount, err = s.metadataTagPendingWorkCount(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// getMetadataTag returns one shared tag with its names in every language, so a
// work editor can edit them without paging through the tag list.
func (s *Server) getMetadataTag(w http.ResponseWriter, r *http.Request) {
	if !s.requireMetadataEntryRead(w, r) {
		return
	}
	id, err := parseInt64PathValue(r, "tagId")
	if err != nil {
		metadataTagError(w, metadatatags.ErrInvalid)
		return
	}
	tag, err := metadatatags.Load(r.Context(), s.db, id)
	if err == nil && s.cfg.IsDemo() && tag.ResolvedHidden {
		// Demo never lists hidden tags, so it does not reveal them one at a time either.
		err = sql.ErrNoRows
	}
	if err != nil {
		metadataTagError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, tag)
}

func (s *Server) changeMetadataTag(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requirePermission(w, r, "library:write")
	if !ok {
		return
	}
	var payload struct {
		Name        string            `json:"name"`
		Names       map[string]string `json:"names"`
		Hidden      *bool             `json:"hidden"`
		TargetTagID int64             `json:"targetTagId"`
	}
	if r.Method != http.MethodDelete {
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&payload); err != nil {
			metadataTagError(w, metadatatags.ErrInvalid)
			return
		}
	}
	var id int64
	var err error
	if r.PathValue("tagId") != "" {
		id, err = parseInt64PathValue(r, "tagId")
		if err != nil {
			metadataTagError(w, metadatatags.ErrInvalid)
			return
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	priorities := s.instanceMetadataLanguages(ctx)
	tx, release, err := storage.BeginBoundedTx(ctx, s.db)
	if err != nil {
		metadataTagError(w, err)
		return
	}
	defer release()
	reproject := payload.Hidden != nil || strings.HasSuffix(r.URL.Path, "/merge")
	collect := func(tagID int64) error {
		return metadatatags.EnqueueAffectedTx(ctx, tx, tagID)
	}
	if reproject {
		for _, tagID := range []int64{id, payload.TargetTagID} {
			if err := collect(tagID); err != nil {
				metadataTagError(w, err)
				return
			}
		}
	}
	if id == 0 {
		id, err = metadatatags.CreateTx(ctx, tx, payload.Name, user.ID)
	} else {
		if strings.HasSuffix(r.URL.Path, "/merge") {
			if r.Method == http.MethodDelete {
				payload.TargetTagID = 0
			} else if payload.TargetTagID <= 0 {
				metadataTagError(w, metadatatags.ErrInvalid)
				return
			}
			err = metadatatags.MergeTx(ctx, tx, id, payload.TargetTagID)
		} else {
			if _, err = metadatatags.Load(ctx, tx, id); err == nil {
				for language, name := range payload.Names {
					if err = metadatatags.SetNameTx(ctx, tx, id, language, name, user.ID); err != nil {
						break
					}
				}
				if err == nil && payload.Hidden != nil {
					_, err = tx.ExecContext(ctx, "UPDATE metadata_tag SET hidden=?,updated_at=CURRENT_TIMESTAMP WHERE tag_id=?", *payload.Hidden, id)
				}
			}
		}
	}
	if err != nil {
		metadataTagError(w, err)
		return
	}
	if err := metadatatags.RefreshNamesTx(ctx, tx, priorities, id); err != nil {
		writeError(w, err)
		return
	}
	if reproject {
		if err := collect(id); err != nil {
			metadataTagError(w, err)
			return
		}
	}
	if err := tx.Commit(); err != nil {
		metadataTagError(w, err)
		return
	}
	release()
	tag, err := metadatatags.Load(ctx, s.db, id)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, tag)
}
func (s *Server) getWorkMetadataTags(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requirePermission(w, r, "library:read"); !ok {
		return
	}
	id, err := parseInt64PathValue(r, "id")
	if err != nil {
		metadataTagError(w, metadatatags.ErrInvalid)
		return
	}
	if !s.workIDExists(r.Context(), id) {
		writeAPIError(w, http.StatusNotFound, "work_not_found", "work not found", false)
		return
	}
	if !s.requireDemoWork(w, r, id) {
		return
	}
	result, err := s.loadWorkMetadataTags(r.Context(), id)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}
func (s *Server) setWorkMetadataTags(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requirePermission(w, r, "library:write")
	if !ok {
		return
	}
	id, err := parseInt64PathValue(r, "id")
	if err != nil {
		metadataTagError(w, metadatatags.ErrInvalid)
		return
	}
	if !s.workIDExists(r.Context(), id) {
		writeAPIError(w, http.StatusNotFound, "work_not_found", "work not found", false)
		return
	}
	var payload struct {
		Overrides []metadatatags.Override `json:"overrides"`
		NewTags   []string                `json:"newTags"`
		// Language names for tags this request creates, keyed by the trimmed
		// new tag name. The name itself is the all-language name.
		NewTagNames map[string]map[string]string `json:"newTagNames"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&payload); err != nil {
		metadataTagError(w, metadatatags.ErrInvalid)
		return
	}
	priorities := s.instanceMetadataLanguages(r.Context())
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, err)
		return
	}
	defer func() { _ = tx.Rollback() }()
	if len(payload.NewTags) > 256 {
		metadataTagError(w, metadatatags.ErrInvalid)
		return
	}
	// Ids above the current maximum were created by this request. A new name
	// that reuses an existing tag never rewrites that shared tag's names.
	var lastTagID int64
	if err := tx.QueryRowContext(r.Context(), "SELECT COALESCE(MAX(tag_id),0) FROM metadata_tag").Scan(&lastTagID); err != nil {
		writeError(w, err)
		return
	}
	named := []int64{}
	for _, name := range payload.NewTags {
		tagID, err := metadatatags.CreateTx(r.Context(), tx, name, user.ID)
		if err != nil {
			metadataTagError(w, err)
			return
		}
		if names := payload.NewTagNames[strings.TrimSpace(name)]; tagID > lastTagID && len(names) > 0 {
			for language, localized := range names {
				if strings.TrimSpace(language) == "" {
					continue
				}
				if err := metadatatags.SetNameTx(r.Context(), tx, tagID, language, localized, user.ID); err != nil {
					metadataTagError(w, err)
					return
				}
			}
			named = append(named, tagID)
		}
		found := false
		for _, override := range payload.Overrides {
			if override.TagID == tagID {
				found = true
				break
			}
		}
		if !found {
			payload.Overrides = append(payload.Overrides, metadatatags.Override{TagID: tagID, Action: "add"})
		}
	}
	if len(named) > 0 {
		if err := metadatatags.RefreshNamesTx(r.Context(), tx, priorities, named...); err != nil {
			writeError(w, err)
			return
		}
	}
	if err := metadatatags.SetOverridesTx(r.Context(), tx, id, payload.Overrides, user.ID); err != nil {
		metadataTagError(w, err)
		return
	}
	if err := metasync.ProjectWorkMetadataTagsTx(r.Context(), tx, id, priorities); err != nil {
		writeError(w, err)
		return
	}
	if err := tx.Commit(); err != nil {
		writeError(w, err)
		return
	}
	result, err := s.loadWorkMetadataTags(r.Context(), id)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}
