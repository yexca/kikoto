package httpapi

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/yexca/kikoto/backend/internal/circleseries"
	"github.com/yexca/kikoto/backend/internal/runfailure"
)

// A subscription refresh finds the codes its catalogs gained and adds the new
// releases among them to the feeds of the accounts that subscribe to them.

// creatorReleaseCandidate is a code that appeared in an actively subscribed
// catalog after its baseline.
type creatorReleaseCandidate struct {
	code        string
	releaseDate string
	partyIDs    []int64
	personIDs   []int64
}

func (s *Server) creatorReleaseCandidates(ctx context.Context) ([]creatorReleaseCandidate, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT 'circle', item.party_id, UPPER(item.primary_code), COALESCE(item.release_date, '')
		FROM party_catalog_item AS item
		INNER JOIN metadata_provider AS provider ON provider.id = item.provider_id AND provider.code = 'dlsite'
		WHERE item.party_id IN (SELECT party_id FROM creator_subscription WHERE party_id IS NOT NULL AND activated_at IS NOT NULL)
			AND NOT EXISTS (
				SELECT 1 FROM party_release_seen AS seen
				WHERE seen.party_id = item.party_id AND seen.primary_code = UPPER(item.primary_code)
			)
		UNION ALL
		SELECT 'voice', item.person_id, UPPER(item.primary_code), COALESCE(item.release_date, '')
		FROM voice_catalog_item AS item
		WHERE item.person_id IN (SELECT person_id FROM creator_subscription WHERE person_id IS NOT NULL AND activated_at IS NOT NULL)
			AND item.catalog_status <> 'not_found'
			AND NOT EXISTS (
				SELECT 1 FROM person_release_seen AS seen
				WHERE seen.person_id = item.person_id AND seen.primary_code = UPPER(item.primary_code)
			)
	`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	byCode := map[string]*creatorReleaseCandidate{}
	for rows.Next() {
		var kind, code, releaseDate string
		var subjectID int64
		if err := rows.Scan(&kind, &subjectID, &code, &releaseDate); err != nil {
			return nil, err
		}
		candidate := byCode[code]
		if candidate == nil {
			candidate = &creatorReleaseCandidate{code: code}
			byCode[code] = candidate
		}
		if candidate.releaseDate == "" {
			candidate.releaseDate = normalizeGraphReleaseDate(releaseDate)
		}
		if kind == "circle" {
			candidate.partyIDs = append(candidate.partyIDs, subjectID)
		} else {
			candidate.personIDs = append(candidate.personIDs, subjectID)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	candidates := make([]creatorReleaseCandidate, 0, len(byCode))
	for _, candidate := range byCode {
		candidates = append(candidates, *candidate)
	}
	// Newer DLsite codes carry higher numbers, so the newest works are synced
	// first when a run reaches its bound.
	sort.Slice(candidates, func(i, j int) bool {
		if len(candidates[i].code) != len(candidates[j].code) {
			return len(candidates[i].code) > len(candidates[j].code)
		}
		return candidates[i].code > candidates[j].code
	})
	return candidates, nil
}

type creatorReleaseSubscriber struct {
	subscriptionID    int64
	userID            int64
	kind              string
	partyID           int64
	seriesID          string
	personID          int64
	watchAvailability bool
}

// creatorReleaseSubscribers returns the subscriptions that cover the code and
// whose account has no release entry for it yet.
func (s *Server) creatorReleaseSubscribers(ctx context.Context, candidate creatorReleaseCandidate) ([]creatorReleaseSubscriber, error) {
	where := []string{}
	args := []any{}
	if len(candidate.partyIDs) > 0 {
		where = append(where, `(sub.party_id IN (`+sqlPlaceholders(len(candidate.partyIDs))+`) AND (
			sub.subject_kind = 'circle' OR EXISTS (
				SELECT 1 FROM party_series AS series
				INNER JOIN party_series_work AS series_work ON series_work.series_id = series.id
				WHERE series.party_id = sub.party_id AND UPPER(series.title_id) = sub.series_title_id
					AND UPPER(series_work.primary_code) = ?
			)
		))`)
		for _, id := range candidate.partyIDs {
			args = append(args, id)
		}
		args = append(args, candidate.code)
	}
	if len(candidate.personIDs) > 0 {
		where = append(where, `sub.person_id IN (`+sqlPlaceholders(len(candidate.personIDs))+`)`)
		for _, id := range candidate.personIDs {
			args = append(args, id)
		}
	}
	if len(where) == 0 {
		return nil, nil
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT sub.id, sub.user_id, sub.subject_kind, COALESCE(sub.party_id, 0), sub.series_title_id,
			COALESCE(sub.person_id, 0), sub.watch_availability
		FROM creator_subscription AS sub
		INNER JOIN user_account AS account ON account.id = sub.user_id AND account.enabled = 1
		WHERE sub.activated_at IS NOT NULL AND (`+strings.Join(where, " OR ")+`)
			AND NOT EXISTS (
				SELECT 1 FROM user_release_feed_item AS feed
				WHERE feed.user_id = sub.user_id AND feed.primary_code = ? AND feed.event_type IN ('released', 'edition')
			)
		ORDER BY sub.user_id, sub.id
	`, append(args, candidate.code)...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	subscribers := []creatorReleaseSubscriber{}
	for rows.Next() {
		var item creatorReleaseSubscriber
		if err := rows.Scan(&item.subscriptionID, &item.userID, &item.kind, &item.partyID, &item.seriesID, &item.personID, &item.watchAvailability); err != nil {
			return nil, err
		}
		subscribers = append(subscribers, item)
	}
	return subscribers, rows.Err()
}

// creatorReleaseWork is what metadata knows about a new code after its
// family was synchronized.
type creatorReleaseWork struct {
	releaseDate          string
	canonical            bool
	canonicalReleaseDate string
	known                bool
}

func (s *Server) loadCreatorReleaseWork(ctx context.Context, code string) (creatorReleaseWork, error) {
	var work creatorReleaseWork
	var releaseDate, canonicalReleaseDate sql.NullString
	var canonical sql.NullBool
	err := s.db.QueryRowContext(ctx, `
		SELECT work.release_date, edition.is_canonical, (
			SELECT canonical_work.release_date
			FROM work_edition AS canonical_edition
			INNER JOIN work AS canonical_work ON canonical_work.id = canonical_edition.work_id
			WHERE canonical_edition.logical_work_id = edition.logical_work_id AND canonical_edition.is_canonical = 1
			LIMIT 1
		)
		FROM work
		LEFT JOIN work_edition AS edition ON edition.work_id = work.id
		WHERE UPPER(work.primary_code) = ?
		LIMIT 1
	`, code).Scan(&releaseDate, &canonical, &canonicalReleaseDate)
	if errors.Is(err, sql.ErrNoRows) {
		return work, nil
	}
	if err != nil {
		return work, err
	}
	work.known = true
	work.releaseDate = normalizeGraphReleaseDate(releaseDate.String)
	work.canonical = !canonical.Valid || canonical.Bool
	work.canonicalReleaseDate = normalizeGraphReleaseDate(canonicalReleaseDate.String)
	return work, nil
}

// creatorReleaseEventType distinguishes a new language edition of a family
// released long before from a new work.
func creatorReleaseEventType(work creatorReleaseWork, now time.Time) string {
	if work.canonical || work.canonicalReleaseDate == "" {
		return "released"
	}
	if released, err := time.Parse("2006-01-02", work.canonicalReleaseDate); err == nil && released.Before(now.Add(-creatorSubscriptionReleaseGrace)) {
		return "edition"
	}
	return "released"
}

// creatorReleaseIsRecent requires a confirmed release date within the refresh's
// grace window; catalog discovery alone is not evidence of a new release.
func creatorReleaseIsRecent(releaseDate string, now time.Time) bool {
	released, err := time.Parse("2006-01-02", releaseDate)
	if err != nil {
		return false
	}
	return !released.Before(now.UTC().Add(-creatorSubscriptionReleaseGrace).Truncate(24 * time.Hour))
}

func (s *Server) processCreatorReleaseCandidates(ctx context.Context, runID int64, syncer dlsiteFamilyMetadataSyncer, execution *creatorSubscriptionExecution) error {
	candidates, err := s.creatorReleaseCandidates(ctx)
	if err != nil {
		return err
	}
	waiting, err := circleseries.CirclesWaitingForSubscribedSeries(ctx, s.db)
	if err != nil {
		return err
	}
	result := &execution.result
	now := time.Now().UTC()
	watchCodes := map[int64][]string{}
	synced := 0
	for _, candidate := range candidates {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !workflowGraphWorkCodePattern.MatchString(candidate.code) {
			if err := s.markCreatorReleaseSeen(ctx, candidate); err != nil {
				return err
			}
			continue
		}
		subscribers, err := s.creatorReleaseSubscribers(ctx, candidate)
		if err != nil {
			return err
		}
		// A known old catalog date settles the code without a metadata request.
		// An undated catalog row still needs metadata to establish its date.
		if candidate.releaseDate != "" && !creatorReleaseIsRecent(candidate.releaseDate, now) {
			if err := s.markCreatorReleaseSeen(ctx, candidate); err != nil {
				return err
			}
			continue
		}
		if len(subscribers) == 0 {
			if err := s.settleCreatorRelease(ctx, candidate, waiting, result); err != nil {
				return err
			}
			continue
		}
		if synced >= creatorSubscriptionMaxNewWorks {
			result.Deferred++
			continue
		}
		synced++
		family, err := syncer.SyncFamily(ctx, candidate.code)
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		if err != nil && !family.RequestedUnavailable {
			slog.Warn("subscription new work metadata sync failed", "work_code", candidate.code, "error", err)
			execution.fail("metadata", candidate.code+": metadata could not be synced", runfailure.Classify(err))
			continue
		}
		if family.RequestedUnavailable {
			if err := s.markCreatorReleaseSeen(ctx, candidate); err != nil {
				return err
			}
			continue
		}
		execution.metadata = append(execution.metadata, candidate.code)
		work, err := s.loadCreatorReleaseWork(ctx, candidate.code)
		if err != nil {
			return err
		}
		releaseDate := firstNonBlankTrimmed(work.releaseDate, candidate.releaseDate)
		if !creatorReleaseIsRecent(releaseDate, now) {
			if err := s.markCreatorReleaseSeen(ctx, candidate); err != nil {
				return err
			}
			continue
		}
		eventType := creatorReleaseEventType(work, now)
		added, err := s.addCreatorReleaseFeedItems(ctx, runID, candidate, subscribers, eventType)
		if err != nil {
			return err
		}
		if len(added) > 0 {
			result.NewWorks++
		}
		for _, subscriber := range subscribers {
			if added[subscriber.subscriptionID] {
				execution.feed[subscriber.userID] = append(execution.feed[subscriber.userID], candidate.code)
				result.FeedItems++
				if subscriber.watchAvailability {
					watchCodes[subscriber.userID] = append(watchCodes[subscriber.userID], candidate.code)
				}
			}
		}
		if err := s.settleCreatorRelease(ctx, candidate, waiting, result); err != nil {
			return err
		}
	}
	s.addSubscriptionReleasesToAvailabilityWatch(ctx, watchCodes, execution)
	return nil
}

// addCreatorReleaseFeedItems adds one feed entry per subscriber for a confirmed
// recent release, and reports which subscriptions received one.
func (s *Server) addCreatorReleaseFeedItems(ctx context.Context, runID int64, candidate creatorReleaseCandidate, subscribers []creatorReleaseSubscriber, eventType string) (map[int64]bool, error) {
	added := map[int64]bool{}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	for _, subscriber := range subscribers {
		var partyID, personID any
		if subscriber.partyID > 0 {
			partyID = subscriber.partyID
		}
		if subscriber.personID > 0 {
			personID = subscriber.personID
		}
		result, err := tx.ExecContext(ctx, `
			INSERT INTO user_release_feed_item (user_id, primary_code, event_type, subject_kind, party_id, series_title_id, person_id, workflow_run_id)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(user_id, primary_code, event_type) DO NOTHING
		`, subscriber.userID, candidate.code, eventType, subscriber.kind, partyID, subscriber.seriesID, personID, nullableRunID(runID))
		if err != nil {
			return nil, err
		}
		if inserted, _ := result.RowsAffected(); inserted > 0 {
			added[subscriber.subscriptionID] = true
		}
	}
	return added, tx.Commit()
}

// settleCreatorRelease marks a code seen after its subscribers were served. A
// circle that waits for a subscribed series keeps the code for a later run,
// because the series may turn out to list it.
func (s *Server) settleCreatorRelease(ctx context.Context, candidate creatorReleaseCandidate, waiting map[int64]bool, result *creatorSubscriptionRunResult) error {
	settled := slices.DeleteFunc(slices.Clone(candidate.partyIDs), func(id int64) bool { return waiting[id] })
	if len(settled) < len(candidate.partyIDs) {
		result.Deferred++
	}
	candidate.partyIDs = settled
	return s.markCreatorReleaseSeen(ctx, candidate)
}

func (s *Server) markCreatorReleaseSeen(ctx context.Context, candidate creatorReleaseCandidate) error {
	for _, partyID := range candidate.partyIDs {
		if _, err := s.db.ExecContext(ctx, `
			INSERT OR IGNORE INTO party_release_seen (party_id, primary_code) VALUES (?, ?)
		`, partyID, candidate.code); err != nil {
			return err
		}
	}
	for _, personID := range candidate.personIDs {
		if _, err := s.db.ExecContext(ctx, `
			INSERT OR IGNORE INTO person_release_seen (person_id, primary_code) VALUES (?, ?)
		`, personID, candidate.code); err != nil {
			return err
		}
	}
	return nil
}
