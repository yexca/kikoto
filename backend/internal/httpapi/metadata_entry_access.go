package httpapi

import (
	"context"
	"database/sql"
	"net/http"

	"github.com/yexca/kikoto/backend/internal/circleidentity"
	"github.com/yexca/kikoto/backend/internal/contentpolicy"
	"github.com/yexca/kikoto/backend/internal/metadatatags"
	"github.com/yexca/kikoto/backend/internal/sqlutil"
)

// Keep management reads aligned with the Metadata navigation. Work-editor
// completion remains available to library writers without metadata:sync.
func (s *Server) requireMetadataEntryRead(w http.ResponseWriter, r *http.Request) bool {
	user, ok := userFromContext(r.Context())
	if !ok || user.ID <= 0 {
		writeAPIError(w, http.StatusUnauthorized, "authentication_required", "login required", false)
		return false
	}
	if s.cfg.IsDemo() {
		return true
	}
	for _, permission := range user.Permissions {
		switch permission {
		case "library:write", "sources:write", "metadata:sync", "system:admin":
			return true
		}
	}
	writeAPIError(w, http.StatusForbidden, "permission_denied", "permission denied", false)
	return false
}

func (s *Server) metadataCircleVisible(ctx context.Context, id int64) error {
	visible, err := s.circlePartyVisible(ctx, id)
	if err != nil {
		return err
	}
	if !visible {
		return sql.ErrNoRows
	}
	if s.cfg.IsDemo() {
		eligible, err := s.demoCircleEligible(ctx, id)
		if err != nil {
			return err
		}
		if !eligible {
			return sql.ErrNoRows
		}
	}
	return nil
}

func (s *Server) loadMetadataCircleForRead(ctx context.Context, id int64) (circleidentity.Circle, error) {
	circles, err := s.loadMetadataCirclesForRead(ctx, []int64{id})
	if err != nil {
		return circleidentity.Circle{}, err
	}
	circle, ok := circles[id]
	if !ok {
		return circleidentity.Circle{}, sql.ErrNoRows
	}
	return circle, nil
}

// loadMetadataCirclesForRead reads the circles of one list page, keyed by id;
// an id that names no circle is absent. Demo counts only its eligible works.
func (s *Server) loadMetadataCirclesForRead(ctx context.Context, ids []int64) (map[int64]circleidentity.Circle, error) {
	result, err := circleidentity.LoadMany(ctx, s.db, ids)
	if err != nil || !s.cfg.IsDemo() || len(result) == 0 {
		return result, err
	}
	in := "(" + sqlutil.Placeholders(len(ids)) + ")"
	args := make([]any, 0, 2*len(ids))
	for range 2 {
		for _, id := range ids {
			args = append(args, id)
		}
	}
	// The union counts once a work both related to a circle and listed in its
	// catalog.
	query := `SELECT party_id,COUNT(DISTINCT work_id) FROM (
 SELECT relation.party_id AS party_id,demo_work.id AS work_id FROM work_party AS relation JOIN work AS demo_work ON demo_work.id=relation.work_id
 WHERE relation.party_id IN ` + in + ` AND relation.role='circle' AND ` + contentpolicy.DemoEligibleWorkSQL("demo_work") + `
 UNION SELECT catalog.party_id,demo_work.id FROM ` + circleCatalogProjection + ` AS catalog JOIN work AS demo_work ON UPPER(demo_work.primary_code)=UPPER(catalog.primary_code)
 WHERE catalog.party_id IN ` + in + ` AND ` + contentpolicy.DemoEligibleWorkSQL("demo_work") + `
) GROUP BY party_id`
	counts := map[int64]int{}
	if err := s.scanQueryRows(ctx, query, args, func(rows *sql.Rows) error {
		var id int64
		var count int
		if err := rows.Scan(&id, &count); err != nil {
			return err
		}
		counts[id] = count
		return nil
	}); err != nil {
		return nil, err
	}
	for id, circle := range result {
		circle.WorkCount = counts[id]
		result[id] = circle
	}
	return result, nil
}

// loadMetadataTagsForRead reads the tags of one list page, keyed by id; an id
// that names no tag is absent. Demo counts, and lists merged sources, only as
// its eligible works show them.
func (s *Server) loadMetadataTagsForRead(ctx context.Context, ids []int64) (map[int64]metadatatags.Tag, error) {
	result, err := metadatatags.LoadMany(ctx, s.db, ids)
	if err != nil || !s.cfg.IsDemo() || len(result) == 0 {
		return result, err
	}
	pending, err := s.metadataTagPendingWorkCount(ctx)
	if err != nil {
		return nil, err
	}
	counts := map[int64]int{}
	if err := s.queryInt64Batches(ctx, `SELECT link.tag_id,COUNT(DISTINCT link.work_id) FROM work_tag AS link JOIN work AS demo_work ON demo_work.id=link.work_id WHERE link.tag_id IN (%s) AND `+contentpolicy.DemoEligibleWorkSQL("demo_work")+` GROUP BY link.tag_id`, ids, nil, func(rows *sql.Rows) error {
		var id int64
		var count int
		if err := rows.Scan(&id, &count); err != nil {
			return err
		}
		counts[id] = count
		return nil
	}); err != nil {
		return nil, err
	}
	mergedSources := []int64{}
	for _, tag := range result {
		mergedSources = append(mergedSources, tag.MergedFrom...)
	}
	related := map[int64]bool{}
	if err := s.queryInt64Batches(ctx, `SELECT concept.tag_id FROM metadata_tag AS concept WHERE concept.tag_id IN (%s) AND (
 EXISTS(SELECT 1 FROM work_metadata_tag_base AS base JOIN work AS demo_work ON demo_work.id=base.work_id WHERE base.tag_id=concept.tag_id AND `+contentpolicy.DemoEligibleWorkSQL("demo_work")+`)
 OR EXISTS(SELECT 1 FROM work_tag_override AS overrides JOIN work AS demo_work ON demo_work.id=overrides.work_id WHERE overrides.tag_id=concept.tag_id AND `+contentpolicy.DemoEligibleWorkSQL("demo_work")+`))`, mergedSources, nil, func(rows *sql.Rows) error {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return err
		}
		related[id] = true
		return nil
	}); err != nil {
		return nil, err
	}
	for id, tag := range result {
		tag.PendingWorkCount, tag.WorkCount = pending, counts[id]
		visibleSources := []int64{}
		for _, source := range tag.MergedFrom {
			if related[source] {
				visibleSources = append(visibleSources, source)
			}
		}
		tag.MergedFrom = visibleSources
		result[id] = tag
	}
	return result, nil
}

func (s *Server) metadataTagPendingWorkCount(ctx context.Context) (int, error) {
	query := "SELECT COUNT(*) FROM work_metadata_tag_dirty AS dirty"
	if s.cfg.IsDemo() {
		query += " JOIN work AS demo_work ON demo_work.id=dirty.work_id WHERE " + contentpolicy.DemoEligibleWorkSQL("demo_work")
	}
	var count int
	err := s.db.QueryRowContext(ctx, query).Scan(&count)
	return count, err
}
