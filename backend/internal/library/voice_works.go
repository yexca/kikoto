package library

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"

	"github.com/yexca/kikoto/backend/internal/sqlutil"
)

// VoiceCreditedWork is a work crediting a voice actor and the work its code
// stands for. A query reads a list of them with json_each.
type VoiceCreditedWork struct {
	WorkID int64 `json:"workId"`
	// Code is the canonical code of the family, or the work's own without one.
	Code string `json:"code"`
	// DisplayWorkID is the canonical work, or the work itself while Kikoto
	// does not hold that.
	DisplayWorkID int64 `json:"displayWorkId"`
	// FamilyID is CanonicalWork.FamilyID.
	FamilyID int64 `json:"familyId"`
}

// LoadVoiceCreditedWorks returns the works crediting a voice actor.
func (s *Store) LoadVoiceCreditedWorks(ctx context.Context, personID int64) ([]VoiceCreditedWork, error) {
	works, codes := []VoiceCreditedWork{}, []string{}
	rows, err := s.db.QueryContext(ctx, `
		SELECT work.id, work.primary_code
		FROM work_credit AS credit
		INNER JOIN work ON work.id = credit.work_id
		WHERE credit.person_id = ? AND credit.role = 'voice_actor'
	`, personID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var work VoiceCreditedWork
		if err := rows.Scan(&work.WorkID, &work.Code); err != nil {
			_ = rows.Close()
			return nil, err
		}
		works, codes = append(works, work), append(codes, work.Code)
	}
	if err := sqlutil.CloseRows(rows); err != nil {
		return nil, err
	}
	canonical, err := s.LoadCanonicalWorks(ctx, codes)
	if err != nil {
		return nil, err
	}
	for index := range works {
		work := &works[index]
		ref := canonical[work.Code]
		work.Code, work.DisplayWorkID, work.FamilyID = strings.ToUpper(strings.TrimSpace(work.Code)), work.WorkID, ref.FamilyID
		if ref.Code != "" {
			work.Code = ref.Code
		}
		if ref.Known && ref.WorkID > 0 {
			work.DisplayWorkID = ref.WorkID
		}
	}
	return works, nil
}

// DemoVoiceFilter limits a query to what Demo may show of voice actors: the
// works crediting them that LoadDemoEligibleWorks allows, and the remote
// catalog rows of such works. The zero value limits nothing, as outside Demo.
//
// The conditions only filter rows a query has found: the unary + keeps SQLite
// from walking the whole list again for each voice actor.
type DemoVoiceFilter struct {
	// With starts the query's list of common table expressions, and Args bind
	// to it.
	With string
	Args []any
}

// Work is the condition on a credited work read under the alias.
func (f DemoVoiceFilter) Work(alias string) string {
	if f.With == "" {
		return ""
	}
	return " AND +" + alias + ".id IN (SELECT id FROM demo_work)"
}

// CatalogItem is the condition on a catalog row read under the alias.
func (f DemoVoiceFilter) CatalogItem(alias string) string {
	if f.With == "" {
		return ""
	}
	return " AND +" + alias + ".id IN (SELECT id FROM demo_catalog_item)"
}

// VoiceActor is the condition on a person read under the alias: a voice actor
// with a credited work or a catalog row Demo shows.
func (f DemoVoiceFilter) VoiceActor(alias string) string {
	if f.With == "" {
		return ""
	}
	return " AND " + alias + `.id IN (
		SELECT person_id FROM work_credit WHERE role = 'voice_actor' AND work_id IN (SELECT id FROM demo_work)
		UNION
		SELECT person_id FROM voice_catalog_item WHERE id IN (SELECT id FROM demo_catalog_item)
	)`
}

// LoadDemoVoiceFilter judges the works of the voice actors; nil means every
// voice actor. A catalog row needs a work Kikoto holds.
func (s *Store) LoadDemoVoiceFilter(ctx context.Context, personIDs []int64) (DemoVoiceFilter, error) {
	creditWhere, itemWhere := " AND credit.person_id IN (%s)", " WHERE item.person_id IN (%s)"
	if personIDs == nil {
		// Every id is above the one bound value.
		personIDs, creditWhere, itemWhere = []int64{0}, " AND credit.person_id > %s", " WHERE item.person_id > %s"
	}
	credited, workIDs, itemsByWork := []int64{}, []int64{}, map[int64][]int64{}
	if err := sqlutil.ReadBatches(ctx, s.db, `
		SELECT DISTINCT credit.work_id FROM work_credit AS credit WHERE credit.role = 'voice_actor'`+creditWhere,
		nil, personIDs, func(rows *sql.Rows) error {
			var workID int64
			if err := rows.Scan(&workID); err != nil {
				return err
			}
			credited = append(credited, workID)
			return nil
		}); err != nil {
		return DemoVoiceFilter{}, err
	}
	workIDs = append(workIDs, credited...)
	if err := sqlutil.ReadBatches(ctx, s.db, `
		SELECT item.id, work.id
		FROM voice_catalog_item AS item
		INNER JOIN work ON work.id = item.work_id OR UPPER(work.primary_code) = UPPER(item.primary_code)`+itemWhere,
		nil, personIDs, func(rows *sql.Rows) error {
			var itemID, workID int64
			if err := rows.Scan(&itemID, &workID); err != nil {
				return err
			}
			itemsByWork[workID], workIDs = append(itemsByWork[workID], itemID), append(workIDs, workID)
			return nil
		}); err != nil {
		return DemoVoiceFilter{}, err
	}
	eligible, err := s.LoadDemoEligibleWorks(ctx, workIDs)
	if err != nil {
		return DemoVoiceFilter{}, err
	}
	shownWorks, shownItems := []int64{}, []int64{}
	for _, workID := range credited {
		if eligible[workID] {
			shownWorks = append(shownWorks, workID)
		}
	}
	for workID, items := range itemsByWork {
		if eligible[workID] {
			shownItems = append(shownItems, items...)
		}
	}
	args := make([]any, 0, 2)
	for _, ids := range [][]int64{shownWorks, shownItems} {
		encoded, err := json.Marshal(ids)
		if err != nil {
			return DemoVoiceFilter{}, err
		}
		args = append(args, string(encoded))
	}
	return DemoVoiceFilter{
		With: "demo_work(id) AS (SELECT value FROM json_each(?)), demo_catalog_item(id) AS (SELECT value FROM json_each(?)), ",
		Args: args,
	}, nil
}
