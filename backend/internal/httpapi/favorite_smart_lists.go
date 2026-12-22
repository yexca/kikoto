package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/yexca/kikoto/backend/internal/contentpolicy"
	"github.com/yexca/kikoto/backend/internal/library"
	"github.com/yexca/kikoto/backend/internal/metadatatags"
	"github.com/yexca/kikoto/backend/internal/personal"
)

// maxSmartListWorkIDs bounds the work ids one smart list hands to play-all and
// queue actions; a rule can match a large part of the library.
const maxSmartListWorkIDs = 2000

// loadSmartListCounts counts each smart list the way its shelf shows it, and
// the new works among them.
func (s *Server) loadSmartListCounts(ctx context.Context, userID int64) (map[int64]int, map[int64]int, error) {
	scopes, err := s.personalStore().SmartListScopes(ctx, userID)
	if err != nil {
		return nil, nil, err
	}
	counts, newCounts := map[int64]int{}, map[int64]int{}
	for _, scope := range scopes {
		where, args := favoriteWorksWhere("all", "all", "", userID, scope, nil)
		where = s.demoWorkWhere(where, "work")
		newWhere, newArgs := scope.NewWhere()
		queryArgs := append(append([]any{}, newArgs...), userID)
		queryArgs = append(queryArgs, args...)
		var count, fresh int
		if err := s.db.QueryRowContext(ctx, `
			SELECT COUNT(*), COALESCE(SUM(CASE WHEN `+newWhere+` THEN 1 ELSE 0 END), 0)
			FROM work
			LEFT JOIN user_work_state ON user_work_state.work_id = work.id AND user_work_state.user_id = ?
			WHERE `+where, queryArgs...).Scan(&count, &fresh); err != nil {
			return nil, nil, err
		}
		counts[scope.ID] = count
		if fresh > 0 {
			newCounts[scope.ID] = fresh
		}
	}
	return counts, newCounts, nil
}

// attachSmartRuleViews names the rules of the smart lists among lists in the
// viewer's metadata language.
func (s *Server) attachSmartRuleViews(ctx context.Context, userID int64, lists []personal.FavoriteList) error {
	smartIDs := []int64{}
	for _, list := range lists {
		if list.Kind == "smart" {
			smartIDs = append(smartIDs, list.ID)
		}
	}
	if len(smartIDs) == 0 {
		return nil
	}
	rules, err := personal.LoadSmartRules(ctx, s.db, smartIDs)
	if err != nil {
		return err
	}
	names := map[int64]string{}
	if languages := s.viewerTagLanguages(ctx); languages != nil {
		all := make([]personal.SmartRule, 0, len(rules))
		for _, rule := range rules {
			all = append(all, rule)
		}
		ids, err := personal.SmartRuleMetadataTagIDs(ctx, s.db, all)
		if err != nil {
			return err
		}
		if names, err = metadatatags.LocalizedNames(ctx, s.db, ids, languages); err != nil {
			return err
		}
	}
	for index := range lists {
		if lists[index].Kind != "smart" {
			continue
		}
		view, err := personal.DescribeSmartRule(ctx, s.db, userID, rules[lists[index].ID], names)
		if err != nil {
			return err
		}
		lists[index].Rule = &view
	}
	return nil
}

func writeSmartRuleError(w http.ResponseWriter, err error) bool {
	var ruleErr personal.SmartRuleError
	if !errors.As(err, &ruleErr) {
		return false
	}
	details := map[string]any{"reason": ruleErr.Reason}
	if ruleErr.TagID > 0 {
		details["tagId"] = ruleErr.TagID
	}
	writeAPIErrorDetails(w, http.StatusBadRequest, "invalid_smart_rule", "invalid smart list rule", false, details)
	return true
}

func (s *Server) previewSmartRule(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requirePermission(w, r, "library:read")
	if !ok {
		return
	}
	var payload struct {
		ListID int64              `json:"listId"`
		Rule   personal.SmartRule `json:"rule"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&payload); err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body", false)
		return
	}
	rule, err := s.personalStore().CheckSmartRule(r.Context(), user.ID, payload.ListID, payload.Rule)
	if err != nil {
		writeFavoriteListError(w, err)
		return
	}
	match, err := personal.CompileSmartRule(r.Context(), s.db, user.ID, rule)
	if err != nil {
		writeError(w, err)
		return
	}
	scope := personal.FavoriteScope{Kind: personal.ListKindSmart, Where: match.Where, Args: match.Args}
	where, args := favoriteWorksWhere("all", "all", "", user.ID, scope, nil)
	where = s.demoWorkWhere(where, "work")
	var total int
	if err := s.db.QueryRowContext(r.Context(), "SELECT COUNT(*) FROM work LEFT JOIN user_work_state ON user_work_state.work_id = work.id AND user_work_state.user_id = ? WHERE "+where, append([]any{user.ID}, args...)...).Scan(&total); err != nil {
		writeError(w, err)
		return
	}
	rawWorks, err := s.libraryStore.ListMatchingSorted(r.Context(), where, args, library.MatchingListOptions{UserID: user.ID, Page: 1, PageSize: 6, Sort: "recent", Direction: "desc"})
	if err != nil {
		writeError(w, err)
		return
	}
	works, err := s.scanLibraryWorkRows(r.Context(), user.ID, rawWorks, true)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"total": total, "works": works})
}

type smartRuleTagOption struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	WorkCount int    `json:"workCount"`
}

// listSmartRuleTags is the metadata tag vocabulary of the smart list editor.
// Unlike the Metadata management list it needs only library:read, and it
// offers only tags that resolve to a visible tag some work carries.
func (s *Server) listSmartRuleTags(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requirePermission(w, r, "library:read"); !ok {
		return
	}
	page := max(1, queryInt(r, "page", 1))
	size := max(1, min(50, queryInt(r, "pageSize", 20)))
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	workFilter := ""
	if s.cfg.IsDemo() {
		workFilter = " INNER JOIN work AS demo_work ON demo_work.id = link.work_id AND " + contentpolicy.DemoEligibleWorkSQL("demo_work")
	}
	candidates := `
		WITH candidate AS (
			SELECT DISTINCT resolution.resolved_tag_id AS tag_id
			FROM metadata_tag AS concept
			INNER JOIN tag ON tag.id = concept.tag_id
			INNER JOIN metadata_tag_resolution AS resolution ON resolution.source_tag_id = concept.tag_id
			INNER JOIN metadata_tag AS target ON target.tag_id = resolution.resolved_tag_id
			WHERE target.hidden = 0 AND (? = ''
				OR INSTR(LOWER(tag.display_name), LOWER(?)) > 0
				OR EXISTS (SELECT 1 FROM metadata_tag_name WHERE tag_id = concept.tag_id AND INSTR(LOWER(name), LOWER(?)) > 0)
				OR EXISTS (SELECT 1 FROM metadata_tag_provider_name WHERE tag_id = concept.tag_id AND INSTR(LOWER(name), LOWER(?)) > 0)
				OR EXISTS (SELECT 1 FROM metadata_tag_llm_name WHERE tag_id = concept.tag_id AND INSTR(LOWER(name), LOWER(?)) > 0)
				OR EXISTS (SELECT 1 FROM dlsite_genre_name WHERE genre_id = concept.dlsite_genre_id AND INSTR(LOWER(name), LOWER(?)) > 0))
		), counted AS (
			SELECT candidate.tag_id, (SELECT COUNT(DISTINCT link.work_id) FROM work_tag AS link` + workFilter + ` WHERE link.tag_id = candidate.tag_id) AS work_count
			FROM candidate
		)`
	args := []any{query, query, query, query, query, query}
	var total int
	if err := s.db.QueryRowContext(r.Context(), candidates+" SELECT COUNT(*) FROM counted WHERE work_count > 0", args...).Scan(&total); err != nil {
		writeError(w, err)
		return
	}
	rows, err := s.db.QueryContext(r.Context(), candidates+`
		SELECT counted.tag_id, tag.display_name, counted.work_count
		FROM counted INNER JOIN tag ON tag.id = counted.tag_id
		WHERE counted.work_count > 0
		ORDER BY counted.work_count DESC, LOWER(tag.display_name), counted.tag_id
		LIMIT ? OFFSET ?`, append(args, size, (page-1)*size)...)
	if err != nil {
		writeError(w, err)
		return
	}
	tags := []smartRuleTagOption{}
	for rows.Next() {
		var tag smartRuleTagOption
		if err := rows.Scan(&tag.ID, &tag.Name, &tag.WorkCount); err != nil {
			_ = rows.Close()
			writeError(w, err)
			return
		}
		tags = append(tags, tag)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		writeError(w, err)
		return
	}
	if err := rows.Close(); err != nil {
		writeError(w, err)
		return
	}
	if languages := s.viewerTagLanguages(r.Context()); languages != nil && len(tags) > 0 {
		ids := make([]int64, len(tags))
		for index, tag := range tags {
			ids[index] = tag.ID
		}
		names, err := metadatatags.LocalizedNames(r.Context(), s.db, ids, languages)
		if err != nil {
			writeError(w, err)
			return
		}
		for index := range tags {
			if name, ok := names[tags[index].ID]; ok {
				tags[index].Name = name
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"tags": tags, "total": total, "page": page, "pageSize": size})
}

// markFavoriteListSeen acknowledges every new work of a smart list.
func (s *Server) markFavoriteListSeen(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requirePermission(w, r, "favorites:write")
	if !ok {
		return
	}
	listID, err := parseInt64PathValue(r, "id")
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "invalid favorite list id", false)
		return
	}
	if err := s.personalStore().MarkSmartListSeen(r.Context(), user.ID, listID); err != nil {
		writeFavoriteListError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"listId": listID, "newCount": 0})
}

// convertFavoriteList turns a smart list into a user list that holds exactly
// the works the smart list shows now.
func (s *Server) convertFavoriteList(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requirePermission(w, r, "favorites:write")
	if !ok {
		return
	}
	listID, err := parseInt64PathValue(r, "id")
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "invalid favorite list id", false)
		return
	}
	if err := s.personalStore().ConvertSmartList(r.Context(), user.ID, listID); err != nil {
		writeFavoriteListError(w, err)
		return
	}
	item, err := s.loadFavoriteList(r.Context(), user.ID, listID)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

// listSmartListWorkIDs is the work-ids answer for a smart list, newest library
// works first and bounded by maxSmartListWorkIDs.
func (s *Server) listSmartListWorkIDs(ctx context.Context, userID int64, scope personal.FavoriteScope) ([]int64, bool, error) {
	where, args := favoriteWorksWhere("all", "all", "", userID, scope, nil)
	where = s.demoWorkWhere(where, "work")
	queryArgs := append([]any{userID}, args...)
	queryArgs = append(queryArgs, maxSmartListWorkIDs+1)
	rows, err := s.db.QueryContext(ctx, `
		SELECT work.id FROM work
		LEFT JOIN user_work_state ON user_work_state.work_id = work.id AND user_work_state.user_id = ?
		WHERE `+where+`
		ORDER BY work.created_at DESC, work.id DESC
		LIMIT ?`, queryArgs...)
	if err != nil {
		return nil, false, err
	}
	ids := []int64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return nil, false, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, false, err
	}
	if err := rows.Close(); err != nil {
		return nil, false, err
	}
	truncated := len(ids) > maxSmartListWorkIDs
	if truncated {
		ids = ids[:maxSmartListWorkIDs]
	}
	return ids, truncated, nil
}
