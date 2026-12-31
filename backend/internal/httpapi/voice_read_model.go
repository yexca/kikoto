package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"github.com/yexca/kikoto/backend/internal/contentpolicy"
	"github.com/yexca/kikoto/backend/internal/personal"
	"github.com/yexca/kikoto/backend/internal/searchtext"
	"github.com/yexca/kikoto/backend/internal/sqlutil"
	"strconv"
	"strings"
	"time"
)

func (s *Server) loadVoiceSummaries(ctx context.Context, userID int64) ([]voiceSummary, error) {
	summaries, err := s.loadVoiceSummaryRows(ctx, userID)
	if err != nil {
		return nil, err
	}
	return summaries, s.enrichVoiceSummaries(ctx, userID, summaries)
}

// loadVoiceSummaryRows reads every voice actor's work count, user state, and
// user tags; enrichVoiceSummaries adds what is read for the voice actors left
// after filtering: where their works are, the catalog sync state, and the
// latest work.
func (s *Server) loadVoiceSummaryRows(ctx context.Context, userID int64) ([]voiceSummary, error) {
	rows, err := s.db.QueryContext(ctx, voiceSummaryQuery(false, s.cfg.IsDemo())+" ORDER BY known_works DESC, person.display_name ASC", userID)
	if err != nil {
		return nil, err
	}
	summaries := []voiceSummary{}
	for rows.Next() {
		item, err := scanVoiceSummaryRow(rows)
		if err != nil {
			_ = rows.Close()
			return nil, err
		}
		summaries = append(summaries, item)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	tagsByPerson, err := s.loadVoiceUserTagsBatch(ctx, userID)
	if err != nil {
		return nil, err
	}
	for index := range summaries {
		tags := tagsByPerson[summaries[index].PersonID]
		if tags == nil {
			tags = []voiceUserTag{}
		}
		summaries[index].UserTags = tags
	}
	return summaries, nil
}

func (s *Server) enrichVoiceSummaries(ctx context.Context, userID int64, summaries []voiceSummary) error {
	if err := s.fillVoiceAvailability(ctx, summaries); err != nil {
		return err
	}
	if err := s.fillVoiceCatalogSyncStates(ctx, summaries); err != nil {
		return err
	}
	personIDs := make([]int64, 0, len(summaries))
	for _, summary := range summaries {
		personIDs = append(personIDs, summary.PersonID)
	}
	latestByPerson, coverByPerson, err := s.loadVoiceLatestWorks(ctx, personIDs, savedCreatorCoverChoice("user_person_state", "person_id", userID))
	if err != nil {
		return err
	}
	for index := range summaries {
		summaries[index].LatestWork = latestByPerson[summaries[index].PersonID]
		summaries[index].coverWork = coverByPerson[summaries[index].PersonID]
	}
	return nil
}

func (s *Server) loadVoiceSummary(ctx context.Context, userID int64, personID int64) (voiceSummary, error) {
	row := s.db.QueryRowContext(ctx, voiceSummaryQuery(true, s.cfg.IsDemo()), userID, personID)
	item, err := s.scanVoiceSummary(ctx, row, userID)
	if err != nil {
		return voiceSummary{}, err
	}
	items := []voiceSummary{item}
	if err := s.enrichVoiceSummaries(ctx, userID, items); err != nil {
		return voiceSummary{}, err
	}
	item = items[0]
	s.presentVoiceCover(ctx, &item)
	return item, nil
}

// fillVoiceAvailability counts where the works of the summaries are.
func (s *Server) fillVoiceAvailability(ctx context.Context, summaries []voiceSummary) error {
	personIDs := make([]int64, 0, len(summaries))
	for _, summary := range summaries {
		personIDs = append(personIDs, summary.PersonID)
	}
	counts, err := s.libraryStore.LoadVoiceAvailability(ctx, personIDs, s.cfg.IsDemo())
	if err != nil {
		return err
	}
	for index := range summaries {
		item := &summaries[index]
		found := counts[item.PersonID]
		item.LocalWorks, item.RemoteWorks = found.Local, found.Remote
		item.CachedWorks, item.PlayableWorks = found.Cached, found.Playable
		item.SourceSummaries = voiceSourceSummaries(item.LocalWorks, item.RemoteWorks, item.CachedWorks)
	}
	return nil
}

// presentVoiceCover resolves the covers a summary shows.
func (s *Server) presentVoiceCover(ctx context.Context, item *voiceSummary) {
	s.presentVoiceWorkCover(ctx, item.LatestWork)
	s.presentVoiceWorkCover(ctx, item.coverWork)
	item.Cover = newCreatorCover(item.coverWork, item.LatestWork)
}

// presentVoiceWorkCover prefers the Library cover and otherwise shows the
// catalog's remote cover through the address visibility rule.
func (s *Server) presentVoiceWorkCover(ctx context.Context, work *creatorLatestWork) {
	if work == nil {
		return
	}
	if coverURL := s.coverURL(work.PrimaryCode); coverURL != "" {
		work.CoverURL = coverURL
		return
	}
	work.CoverURL = s.visibleRemoteImageURL(ctx, work.CoverSourceID, work.CoverURL)
}

// voiceCoverWorkUsable reports whether a work can be saved as a voice actor's
// cover: it is one of the voice actor's works and has a cover to show.
func (s *Server) voiceCoverWorkUsable(ctx context.Context, personID int64, code string) (bool, error) {
	_, chosen, err := s.loadVoiceLatestWorks(ctx, []int64{personID}, proposedCreatorCoverChoice(personID, code))
	if err != nil {
		return false, err
	}
	work := chosen[personID]
	return work != nil && (s.coverURL(code) != "" || work.CoverURL != ""), nil
}

type voiceCatalogSyncProjection struct {
	Exists        bool
	Queries       []string
	LastSuccessAt string
	LastAttemptAt string
	LastStatus    string
	Complete      bool
}

func (s *Server) fillVoiceCatalogSyncStates(ctx context.Context, summaries []voiceSummary) error {
	if len(summaries) == 0 {
		return nil
	}
	personIDs := make([]int64, 0, len(summaries))
	for _, summary := range summaries {
		personIDs = append(personIDs, summary.PersonID)
	}
	projections, err := s.loadVoiceCatalogSyncProjections(ctx, personIDs)
	if err != nil {
		return err
	}
	freshnessDays := s.catalogFreshnessDays(ctx)
	now := time.Now().UTC()
	for index := range summaries {
		setVoiceCatalogSyncState(&summaries[index], projections[summaries[index].PersonID], freshnessDays, now)
	}
	return nil
}

func (s *Server) loadVoiceCatalogSyncProjections(ctx context.Context, personIDs []int64) (map[int64]voiceCatalogSyncProjection, error) {
	projections := map[int64]voiceCatalogSyncProjection{}
	if len(personIDs) == 0 {
		return projections, nil
	}
	err := s.queryInt64Batches(ctx, `
		SELECT person_id, query_json, last_success_at, last_attempt_at, last_status, complete
		FROM voice_catalog_refresh_state
		WHERE person_id IN (%s)
	`, personIDs, nil, func(rows *sql.Rows) error {
		var personID int64
		var queryJSON string
		var lastSuccess, lastAttempt sql.NullString
		var lastStatus string
		var complete int
		if err := rows.Scan(&personID, &queryJSON, &lastSuccess, &lastAttempt, &lastStatus, &complete); err != nil {
			return err
		}
		projection := voiceCatalogSyncProjection{
			Exists:        true,
			LastStatus:    lastStatus,
			Complete:      complete != 0,
			LastSuccessAt: voiceCatalogStringValue(lastSuccess),
			LastAttemptAt: voiceCatalogStringValue(lastAttempt),
			Queries:       []string{},
		}
		// Tolerant: the queries only label one voice in a list of many, which
		// an unreadable row must not fail.
		_ = json.Unmarshal([]byte(queryJSON), &projection.Queries)
		if projection.Queries == nil {
			projection.Queries = []string{}
		}
		projections[personID] = projection
		return nil
	})
	return projections, err
}

func setVoiceCatalogSyncState(item *voiceSummary, projection voiceCatalogSyncProjection, freshnessDays int, now time.Time) {
	if projection.LastSuccessAt != "" {
		lastSuccessAt := projection.LastSuccessAt
		item.LastSyncedAt = &lastSuccessAt
	} else {
		item.LastSyncedAt = nil
	}
	item.SyncState, item.SyncReason = catalogFreshnessState(projection.LastSuccessAt, projection.LastAttemptAt, freshnessDays, now)
	if item.SyncState == catalogSyncNever {
		return
	}
	if !projection.Complete {
		item.SyncState = catalogSyncAttention
		item.SyncReason = "incomplete"
		return
	}
	if !equalVoiceCatalogQuerySets(projection.Queries, voiceCatalogQueryValues(item.DisplayName, item.Aliases)) {
		item.SyncState = catalogSyncAttention
		item.SyncReason = "aliases_changed"
	}
}

// voiceSummaryQuery reads every voice actor, or with onePerson only the one
// bound as the second parameter. The viewer is the first.
func voiceSummaryQuery(onePerson, demo bool) string {
	creditDemoWhere := ""
	catalogDemoWhere := ""
	creditPersonWhere, catalogPersonWhere := "", ""
	if onePerson {
		creditPersonWhere, catalogPersonWhere = " AND credit.person_id = ?2", " AND catalog.person_id = ?2"
	}
	if demo {
		creditDemoWhere = " AND " + contentpolicy.DemoEligibleWorkSQL("work")
		catalogDemoWhere = `
			AND EXISTS (
				SELECT 1
				FROM work AS demo_work
				WHERE (demo_work.id = catalog.work_id OR UPPER(demo_work.primary_code) = UPPER(catalog.primary_code))
					AND ` + contentpolicy.DemoEligibleWorkSQL("demo_work") + `
			)
		`
	}
	return `
		WITH credited_roots AS (
			SELECT
				credit.person_id,
				UPPER(COALESCE(logical.canonical_code, work.primary_code)) AS logical_code,
				MAX(work.updated_at) AS last_seen_at
			FROM work_credit AS credit
			INNER JOIN work ON work.id = credit.work_id
			LEFT JOIN work_edition AS edition ON edition.work_id = work.id
			LEFT JOIN logical_work AS logical ON logical.id = edition.logical_work_id
			WHERE credit.role = 'voice_actor'
				` + creditPersonWhere + creditDemoWhere + `
			GROUP BY credit.person_id, UPPER(COALESCE(logical.canonical_code, work.primary_code))
		), catalog_roots AS (
			SELECT
				catalog.person_id,
				UPPER(catalog.primary_code) AS logical_code,
				MAX(catalog.updated_at) AS last_seen_at
			FROM voice_catalog_item AS catalog
			WHERE 1 = 1
				` + catalogPersonWhere + catalogDemoWhere + `
			GROUP BY catalog.person_id, UPPER(catalog.primary_code)
		), voice_work_roots AS MATERIALIZED (
			-- Materialized so the person join builds one index instead of
			-- re-running this union for every person.
			SELECT person_id, logical_code, MAX(last_seen_at) AS last_seen_at
			FROM (
				SELECT person_id, logical_code, last_seen_at FROM credited_roots
				UNION ALL
				SELECT person_id, logical_code, last_seen_at FROM catalog_roots
			)
			GROUP BY person_id, logical_code
		)
		SELECT
			person.id,
			` + voiceRouteKeySQL("person.id") + ` AS route_key,
			person.display_name,
			COALESCE((
				SELECT GROUP_CONCAT(alias.alias, char(31))
				FROM person_alias AS alias
				WHERE alias.person_id = person.id
			), '') AS aliases,
			COUNT(DISTINCT roots.logical_code) AS known_works,
			MAX(roots.last_seen_at) AS last_seen_at,
			state.rating,
			COALESCE(state.note, '') AS note,
			COALESCE(state.favorite, 0) AS favorite
		FROM person
		INNER JOIN voice_work_roots AS roots ON roots.person_id = person.id
		LEFT JOIN user_person_state AS state ON state.person_id = person.id AND state.user_id = ?1
		GROUP BY person.id, person.display_name, state.rating, state.note, state.favorite
	`
}

type voiceSummaryScanner interface {
	Scan(dest ...any) error
}

func (s *Server) scanVoiceSummary(ctx context.Context, scanner voiceSummaryScanner, userID int64) (voiceSummary, error) {
	item, err := scanVoiceSummaryRow(scanner)
	if err != nil {
		return voiceSummary{}, err
	}
	tags, err := s.loadVoiceUserTags(ctx, userID, item.PersonID)
	if err != nil {
		return voiceSummary{}, err
	}
	item.UserTags = tags
	return item, nil
}

func scanVoiceSummaryRow(scanner voiceSummaryScanner) (voiceSummary, error) {
	var item voiceSummary
	var aliasesRaw string
	var lastSeen sql.NullString
	var rating sql.NullInt64
	var favorite int
	if err := scanner.Scan(
		&item.PersonID,
		&item.RouteKey,
		&item.DisplayName,
		&aliasesRaw,
		&item.KnownWorks,
		&lastSeen,
		&rating,
		&item.Note,
		&favorite,
	); err != nil {
		return voiceSummary{}, err
	}
	item.Aliases = splitAliases(aliasesRaw)
	item.LastSeenAt = sqlutil.String(lastSeen)
	if rating.Valid {
		value := int(rating.Int64)
		item.Rating = &value
	}
	item.Favorite = favorite != 0
	return item, nil
}

func filterVoiceSummaries(items []voiceSummary, query string, filter string, tagFilter string) []voiceSummary {
	needle := searchtext.Fold(query)
	filter = strings.ToLower(strings.TrimSpace(filter))
	filtered := make([]voiceSummary, 0, len(items))
	for _, item := range items {
		if !voiceSummaryMatchesQuery(item, needle) {
			continue
		}
		if tagFilter != "" && !voiceSummaryHasTag(item, tagFilter) {
			continue
		}
		if voiceSummaryMatchesFilter(item, filter) {
			filtered = append(filtered, item)
		}
	}
	return filtered
}

// filterVoiceSummariesByUserState applies the filters that depend only on the
// viewer's own state and tags; filterVoiceSummaries still applies them all.
func filterVoiceSummariesByUserState(items []voiceSummary, filter string, tagFilter string) []voiceSummary {
	filter = strings.ToLower(strings.TrimSpace(filter))
	if filter != "favorite" && filter != "tagged" {
		filter = ""
	}
	if filter == "" && tagFilter == "" {
		return items
	}
	filtered := make([]voiceSummary, 0, len(items))
	for _, item := range items {
		if (tagFilter == "" || voiceSummaryHasTag(item, tagFilter)) && voiceSummaryMatchesFilter(item, filter) {
			filtered = append(filtered, item)
		}
	}
	return filtered
}

func voiceSummaryMatchesQuery(item voiceSummary, needle string) bool {
	if needle == "" || searchtext.Contains(item.DisplayName, needle) || strings.Contains(strconv.FormatInt(item.PersonID, 10), needle) {
		return true
	}
	if anyValueContains(item.Aliases, needle) {
		return true
	}
	for _, tag := range item.UserTags {
		if searchtext.Contains(tag.Name, needle) {
			return true
		}
	}
	if item.LatestWork == nil {
		return false
	}
	return strings.Contains(strings.ToLower(item.LatestWork.PrimaryCode), needle) || searchtext.Contains(item.LatestWork.Title, needle)
}

func voiceSummaryHasTag(item voiceSummary, tagFilter string) bool {
	for _, tag := range item.UserTags {
		if tag.Name == tagFilter {
			return true
		}
	}
	return false
}

func voiceSummaryMatchesFilter(item voiceSummary, filter string) bool {
	switch filter {
	case "favorite":
		return item.Favorite
	case "tagged":
		return len(item.UserTags) > 0
	case "available":
		return item.PlayableWorks > 0
	case "local":
		return item.LocalWorks > 0
	case "remote":
		return item.RemoteWorks > 0
	case "missing":
		return item.PlayableWorks == 0
	default:
		return true
	}
}

// loadVoiceLatestWorks returns each voice actor's latest work and, for the
// voice actors the choice names, the chosen cover work while it is still one
// of the voice actor's works.
func (s *Server) loadVoiceLatestWorks(ctx context.Context, personIDs []int64, choice creatorCoverChoice) (map[int64]*creatorLatestWork, map[int64]*creatorLatestWork, error) {
	result := map[int64]*creatorLatestWork{}
	chosen := map[int64]*creatorLatestWork{}
	if len(personIDs) == 0 {
		return result, chosen, nil
	}
	creditDemoWhere := ""
	catalogDemoWhere := ""
	if s.cfg.IsDemo() {
		creditDemoWhere = " AND " + contentpolicy.DemoEligibleWorkSQL("work")
		catalogDemoWhere = `
			AND EXISTS (
				SELECT 1
				FROM work AS demo_work
				WHERE (demo_work.id = catalog.work_id OR UPPER(demo_work.primary_code) = UPPER(catalog.primary_code))
					AND ` + contentpolicy.DemoEligibleWorkSQL("demo_work") + `
			)
		`
	}
	err := s.queryInt64Batches(ctx, `
		WITH chosen AS (`+choice.sql+`), selected_people AS (SELECT id FROM person WHERE id IN (%s)), candidates AS (
			SELECT
				catalog.person_id,
				UPPER(catalog.primary_code) AS primary_code,
				COALESCE(NULLIF(work.title, ''), NULLIF(catalog.title, ''), UPPER(catalog.primary_code)) AS title,
				COALESCE(work.release_date, catalog.release_date) AS release_date,
				catalog.cover_url,
				COALESCE((
					SELECT file_source.id
					FROM voice_catalog_source AS catalog_source
					INNER JOIN metadata_provider AS provider ON provider.id = catalog_source.provider_id
					INNER JOIN file_source ON provider.code = 'kikoeru_source_' || file_source.code
					WHERE catalog_source.catalog_item_id = catalog.id
					ORDER BY file_source.id
					LIMIT 1
				), 0) AS cover_source_id
			FROM voice_catalog_item AS catalog
			INNER JOIN selected_people ON selected_people.id = catalog.person_id
			LEFT JOIN work ON work.id = catalog.work_id
			WHERE 1 = 1
				`+catalogDemoWhere+`
			UNION ALL
			SELECT
				credit.person_id,
				UPPER(COALESCE(logical.canonical_code, work.primary_code)) AS primary_code,
				work.title,
				work.release_date,
				'' AS cover_url,
				0 AS cover_source_id
			FROM work_credit AS credit
			INNER JOIN selected_people ON selected_people.id = credit.person_id
			INNER JOIN work ON work.id = credit.work_id
			LEFT JOIN work_edition AS edition ON edition.work_id = work.id
			LEFT JOIN logical_work AS logical ON logical.id = edition.logical_work_id
			WHERE credit.role = 'voice_actor'
				`+creditDemoWhere+`
				AND NOT EXISTS (
					SELECT 1
					FROM voice_catalog_item AS catalog
					WHERE catalog.person_id = credit.person_id
						AND UPPER(catalog.primary_code) = UPPER(COALESCE(logical.canonical_code, work.primary_code))
				)
		), ranked AS (
			SELECT *,
				ROW_NUMBER() OVER (
					PARTITION BY person_id
					ORDER BY COALESCE(work.release_date, '') DESC, UPPER(work.primary_code) DESC
				) AS position,
				EXISTS (
					SELECT 1
					FROM chosen
					WHERE chosen.creator_id = work.person_id AND chosen.code = work.primary_code
				) AS chosen_cover
			FROM candidates AS work
		)
		SELECT person_id, primary_code, title, release_date, cover_url, cover_source_id, position, chosen_cover
		FROM ranked
		WHERE position = 1 OR chosen_cover = 1
	`, personIDs, choice.args, func(rows *sql.Rows) error {
		var personID int64
		var item creatorLatestWork
		var releaseDate sql.NullString
		var position int
		var chosenCover bool
		if err := rows.Scan(&personID, &item.PrimaryCode, &item.Title, &releaseDate, &item.CoverURL, &item.CoverSourceID, &position, &chosenCover); err != nil {
			return err
		}
		item.ReleaseDate = sqlutil.String(releaseDate)
		if position == 1 {
			latest := item
			result[personID] = &latest
		}
		if chosenCover {
			chosen[personID] = &item
		}
		return nil
	})
	return result, chosen, err
}

func (s *Server) loadVoiceUserTagsBatch(ctx context.Context, userID int64) (map[int64][]voiceUserTag, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT assignment.person_id, tag.id, tag.name, tag.color
		FROM user_person_tag_assignment AS assignment
		INNER JOIN user_person_tag AS tag ON tag.id = assignment.user_person_tag_id
		WHERE assignment.user_id = ?
		ORDER BY assignment.person_id, tag.name, tag.id
	`, userID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	result := map[int64][]voiceUserTag{}
	for rows.Next() {
		var personID int64
		var tag voiceUserTag
		if err := rows.Scan(&personID, &tag.ID, &tag.Name, &tag.Color); err != nil {
			return nil, err
		}
		result[personID] = append(result[personID], tag)
	}
	return result, rows.Err()
}

func (s *Server) loadVoiceKnownWorks(ctx context.Context, userID int64, personID int64) ([]voiceKnownWork, error) {
	workRows, err := s.loadVoiceWorkRows(ctx, userID, personID, nil)
	if err != nil {
		return nil, err
	}
	works, _, err := s.buildVoiceKnownWorks(ctx, userID, workRows, nil)
	return works, err
}

// loadVoiceWorkRows reads the works crediting the voice actor, newest release
// first. A non-nil workIDs keeps only those works.
func (s *Server) loadVoiceWorkRows(ctx context.Context, userID int64, personID int64, workIDs []int64) ([]voiceWorkRow, error) {
	workWhere := ""
	args := []any{userID, personID}
	if workIDs != nil {
		if len(workIDs) == 0 {
			return []voiceWorkRow{}, nil
		}
		workWhere = " AND work.id IN (" + sqlPlaceholders(len(workIDs)) + ")"
		for _, id := range workIDs {
			args = append(args, id)
		}
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT
			work.id,
			work.primary_code,
			work.title,
			work.release_date,
			work.age_rating,
			work.rating_average,
			work.sales_count,
			work.regular_price,
			work.current_price,
			work.price_currency,
			work.is_permanently_free,
			`+latestSnapshotCardColumnsAnyProviderSQL+`,
			(
				SELECT primary_circle.display_name || '|' || primary_circle.external_id
				FROM work_primary_circle AS primary_circle
				WHERE primary_circle.work_id = work.id
			) AS party_link,
			COALESCE(user_work_state.listening_status, 'none') AS listening_status,
			COALESCE(user_work_state.favorite, 0) AS favorite,
			EXISTS (
				SELECT 1 FROM media_file_location AS location
				INNER JOIN media_item AS item ON item.id = location.media_item_id
				WHERE item.work_id = work.id AND location.location_type = 'local' AND location.availability = 'available'
			) AS has_local,
			EXISTS (
				SELECT 1 FROM media_file_location AS location
				INNER JOIN media_item AS item ON item.id = location.media_item_id
				WHERE item.work_id = work.id AND location.location_type IN ('remote_stream', 'remote_download') AND location.availability = 'available'
			) AS has_remote,
			EXISTS (
				SELECT 1 FROM media_file_location AS location
				INNER JOIN media_item AS item ON item.id = location.media_item_id
				WHERE item.work_id = work.id AND location.location_type = 'cache' AND location.availability = 'available'
			) AS has_cache,
			COALESCE((
				SELECT series.title_id
				FROM party_series_work AS series_work
				INNER JOIN party_series AS series ON series.id = series_work.series_id
				WHERE UPPER(series_work.primary_code) = UPPER(work.primary_code)
				ORDER BY series.last_seen_at DESC, series.id DESC
				LIMIT 1
			), '') AS series_title_id
		FROM work_credit AS credit
		INNER JOIN work ON work.id = credit.work_id
		LEFT JOIN user_work_state ON user_work_state.work_id = `+personal.CanonicalWorkIDSQL("work.id")+`
			AND user_work_state.user_id = ?
		WHERE credit.person_id = ?
			AND credit.role = 'voice_actor'
			`+workWhere+`
		ORDER BY COALESCE(work.release_date, '') DESC, work.primary_code DESC
	`, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	// The caller's enrichment issues further queries, so the cursor releases
	// its pooled connection before this returns.
	workRows := []voiceWorkRow{}
	for rows.Next() {
		row, err := scanVoiceWorkRow(rows)
		if err != nil {
			return nil, err
		}
		workRows = append(workRows, row)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return workRows, rows.Close()
}

// buildVoiceKnownWorks enriches the rows and merges the editions of one work
// into its newest row. groupOf names the work a row belongs to; nil groups by
// the canonical code. The second result names each work's group.
func (s *Server) buildVoiceKnownWorks(ctx context.Context, userID int64, workRows []voiceWorkRow, groupOf func(voiceWorkRow) string) ([]voiceKnownWork, []string, error) {
	workRows, refs, err := s.voiceKnownWorkRefs(ctx, workRows)
	if err != nil {
		return nil, nil, err
	}
	data, err := s.loadCreatorWorkData(ctx, userID, refs)
	if err != nil {
		return nil, nil, err
	}
	items, credits := make([]voiceKnownWork, len(workRows)), make([][]voiceCredit, len(workRows))
	for index, row := range workRows {
		items[index] = s.newVoiceKnownWork(row, refs[index], data)
		credits[index] = items[index].VoiceCredits
	}
	if err := s.fillVoiceCreditRouteKeys(ctx, credits...); err != nil {
		return nil, nil, err
	}
	works := []voiceKnownWork{}
	groups := []string{}
	seen := map[string]int{}
	for index, item := range items {
		key := strings.ToUpper(strings.TrimSpace(item.PrimaryCode))
		if groupOf != nil {
			key = groupOf(workRows[index])
		}
		if index, ok := seen[key]; ok {
			mergeVoiceKnownWork(&works[index], item)
			continue
		}
		seen[key] = len(works)
		works = append(works, item)
		groups = append(groups, key)
	}
	workIDs := make([]int64, 0, len(works))
	for _, work := range works {
		workIDs = append(workIDs, work.WorkID)
	}
	tagsByWork, err := s.loadWorkUserTagsBatch(ctx, userID, workIDs)
	if err != nil {
		return nil, nil, err
	}
	worksWithLyrics, err := s.loadWorksWithLyrics(ctx, workIDs)
	if err != nil {
		return nil, nil, err
	}
	titles, err := s.loadWorkTitles(ctx, workIDs)
	if err != nil {
		return nil, nil, err
	}
	for index := range works {
		if title, ok := titles[works[index].WorkID]; ok {
			works[index].Title = title.Title
		}
		works[index].UserTags = tagsByWork[works[index].WorkID]
		works[index].HasLyrics = worksWithLyrics[works[index].WorkID]
	}
	return works, groups, nil
}

// voiceKnownWorkRefs returns the rows Demo may show with the canonical work
// each one's code stands for.
func (s *Server) voiceKnownWorkRefs(ctx context.Context, rows []voiceWorkRow) ([]voiceWorkRow, []creatorWorkRef, error) {
	codes := make([]string, 0, len(rows))
	for _, row := range rows {
		codes = append(codes, row.PrimaryCode)
	}
	canonical, err := s.libraryStore.LoadCanonicalWorks(ctx, codes)
	if err != nil {
		return nil, nil, err
	}
	refs := make([]creatorWorkRef, len(rows))
	for index, row := range rows {
		refs[index] = creatorWorkRef{WorkID: row.ID, Code: row.PrimaryCode}
		if ref := canonical[row.PrimaryCode]; ref.Known && ref.Code != "" {
			refs[index].Code = ref.Code
			if ref.WorkID > 0 {
				refs[index].WorkID = ref.WorkID
			}
		}
	}
	eligible, err := s.demoEligibleRefs(ctx, refs)
	if err != nil || eligible == nil {
		return rows, refs, err
	}
	shown, shownRefs := []voiceWorkRow{}, []creatorWorkRef{}
	for index, row := range rows {
		if eligible[refs[index].WorkID] {
			shown, shownRefs = append(shown, row), append(shownRefs, refs[index])
		}
	}
	return shown, shownRefs, nil
}

func (s *Server) newVoiceKnownWork(row voiceWorkRow, ref creatorWorkRef, data creatorWorkData) voiceKnownWork {
	metadata := dlsiteCardMetadata(row.CardSummary, row.Snapshot)
	tags := data.tags[ref.WorkID]
	metadata.Tags = presentProjectedTags(metadata.Tags, tags.Names, tags.Projected)
	if row.CircleLink.Valid {
		if name, externalID := parsePartyLink(row.CircleLink.String); name != "" {
			metadata.Circle, metadata.CircleExternalID = name, externalID
		}
	}
	remoteCode := ""
	if !strings.EqualFold(row.PrimaryCode, ref.Code) {
		remoteCode = row.PrimaryCode
	}
	releaseDate := sqlutil.String(row.ReleaseDate)
	updatedAt := ""
	if releaseDate != nil {
		updatedAt = *releaseDate
	}
	sourceTags, remoteObservations := voiceWorkSourceState(data.source(ref.Code))
	item := voiceKnownWork{
		WorkID: ref.WorkID, PrimaryCode: ref.Code, RemoteCode: remoteCode, Title: row.Title,
		ReleaseDate: releaseDate, UpdatedAt: updatedAt, CoverURL: data.cover(ref.Code), DLsiteURL: s.dlsiteURL(ref.Code),
		Circle: metadata.Circle, CircleExternalID: metadata.CircleExternalID, AgeRating: row.AgeRating, Rating: row.Rating,
		RatingCount: metadata.RatingCount, Sales: row.Sales, RegularPrice: row.RegularPrice, Price: row.Price,
		PriceCurrency: row.PriceCurrency, PermanentlyFree: row.PermanentlyFree, Tags: metadata.Tags,
		VoiceActors: metadata.VoiceActors, VoiceCredits: data.credits[ref.WorkID], Series: metadata.Series, SeriesTitleID: row.SeriesTitleID,
		ListeningMark: row.ListeningStatus, Favorite: row.Favorite,
		Local: row.HasLocal || sourceStatsContain(sourceTags, "local"), Remote: row.HasRemote || sourceStatsContain(sourceTags, "remote"),
		Cache: row.HasCache || sourceStatsContain(sourceTags, "cache"), SourceTags: sourceTags,
		RemoteObservations: remoteObservations, Progress: data.progress[ref.WorkID],
	}
	applyManualOverridesToVoiceWork(&item, data.overrides[ref.WorkID])
	return item
}

func mergeVoiceKnownWork(target *voiceKnownWork, item voiceKnownWork) {
	mergeVoiceKnownWorkIdentity(target, item)
	mergeVoiceKnownWorkMetadata(target, item)
	mergeVoiceKnownWorkState(target, item)
}

func mergeVoiceKnownWorkIdentity(target *voiceKnownWork, item voiceKnownWork) {
	if target.Title == "" || strings.EqualFold(target.Title, target.PrimaryCode) {
		target.Title = item.Title
	}
	if target.RemoteCode == "" {
		target.RemoteCode = item.RemoteCode
	}
	if target.ReleaseDate == nil {
		target.ReleaseDate = item.ReleaseDate
	}
	if target.UpdatedAt == "" {
		target.UpdatedAt = item.UpdatedAt
	}
	if target.Circle == "" {
		target.Circle = item.Circle
		target.CircleExternalID = item.CircleExternalID
	}
	if target.AgeRating == "" {
		target.AgeRating = item.AgeRating
	}
}

func mergeVoiceKnownWorkMetadata(target *voiceKnownWork, item voiceKnownWork) {
	if target.Rating == nil {
		target.Rating = item.Rating
	}
	if target.Sales == nil {
		target.Sales = item.Sales
	}
	target.HasLyrics = target.HasLyrics || item.HasLyrics
	if target.RegularPrice == nil {
		target.RegularPrice = item.RegularPrice
	}
	if target.Price == nil {
		target.Price = item.Price
	}
	if target.PriceCurrency == "" {
		target.PriceCurrency = item.PriceCurrency
	}
	if target.PermanentlyFree == nil {
		target.PermanentlyFree = item.PermanentlyFree
	}
	if len(target.Tags) == 0 {
		target.Tags = item.Tags
	}
	if len(target.UserTags) == 0 {
		target.UserTags = item.UserTags
	}
	if target.Series == "" {
		target.Series = item.Series
		target.SeriesTitleID = item.SeriesTitleID
	}
}

func mergeVoiceKnownWorkState(target *voiceKnownWork, item voiceKnownWork) {
	if target.ListeningMark == "" || target.ListeningMark == "none" {
		target.ListeningMark = item.ListeningMark
	}
	target.Favorite = target.Favorite || item.Favorite
	target.Local = target.Local || item.Local
	target.Remote = target.Remote || item.Remote
	target.Cache = target.Cache || item.Cache
	target.SourceTags = mergeVoiceSourceStats(target.SourceTags, item.SourceTags)
	target.RemoteObservations = mergeVoiceRemoteObservations(target.RemoteObservations, item.RemoteObservations)
	if target.Progress.MediaItemID == nil {
		target.Progress = item.Progress
	}
}

func mergeVoiceRemoteObservations(left []voiceRemoteObservation, right []voiceRemoteObservation) []voiceRemoteObservation {
	result := append([]voiceRemoteObservation{}, left...)
	seen := map[string]int{}
	for index, item := range result {
		seen[voiceRemoteObservationKey(item)] = index
	}
	for _, item := range right {
		key := voiceRemoteObservationKey(item)
		if index, ok := seen[key]; ok {
			if voiceSourceStatusPriority(item.Status) > voiceSourceStatusPriority(result[index].Status) {
				result[index] = item
			}
			continue
		}
		seen[key] = len(result)
		result = append(result, item)
	}
	return result
}

func voiceRemoteObservationKey(item voiceRemoteObservation) string {
	return fmt.Sprintf("%d:%s", item.SourceID, strings.ToUpper(strings.TrimSpace(item.RemoteCode)))
}

func sourceStatsContain(items []circleSourceStat, key string) bool {
	for _, item := range items {
		if item.Status != "available" && item.Count <= 0 {
			continue
		}
		if item.Key == key || (key == "remote" && strings.HasPrefix(item.Key, "source:")) {
			return true
		}
	}
	return false
}

func mergeVoiceSourceStats(left []circleSourceStat, right []circleSourceStat) []circleSourceStat {
	result := append([]circleSourceStat{}, left...)
	seen := map[string]int{}
	for index, item := range result {
		seen[circleSourceStatKey(item)] = index
	}
	for _, item := range right {
		key := circleSourceStatKey(item)
		if index, ok := seen[key]; ok {
			if voiceSourceStatusPriority(item.Status) > voiceSourceStatusPriority(result[index].Status) {
				result[index].Status = item.Status
			}
			if item.Count > result[index].Count {
				result[index].Count = item.Count
			}
			continue
		}
		seen[key] = len(result)
		result = append(result, item)
	}
	return result
}
