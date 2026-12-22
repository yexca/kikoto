package httpapi

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/yexca/kikoto/backend/internal/account"
	"github.com/yexca/kikoto/backend/internal/personal"
)

// Demo favorites are disposable presentation data owned by the read-only Demo
// account. Refreshing them after admission avoids retaining stale associations.
func seedDemoFavorites(ctx context.Context, tx *sql.Tx) error {
	var userID int64
	if err := tx.QueryRowContext(ctx, "SELECT id FROM user_account WHERE username = ?", account.DemoUsername).Scan(&userID); err != nil {
		return fmt.Errorf("find demo account: %w", err)
	}
	for _, query := range []string{

		"DELETE FROM user_work_state WHERE user_id = ?",
		"DELETE FROM user_person_state WHERE user_id = ?",
		"DELETE FROM user_party_state WHERE user_id = ?",
	} {
		if _, err := tx.ExecContext(ctx, query, userID); err != nil {
			return err
		}
	}

	eligibleWork := demoShelfWorkSQL
	workIDs, err := demoRandomIDs(ctx, tx, "SELECT work.id FROM work WHERE "+eligibleWork+" ORDER BY RANDOM() LIMIT 12")
	if err != nil {
		return err
	}
	for index, workID := range workIDs {
		if index >= 5 {
			break
		}
		status := []string{"want_to_listen", "listening", "finished"}[index%3]
		if _, err := tx.ExecContext(ctx, `INSERT INTO user_work_state (user_id, work_id, listening_status)
			VALUES (?, ?, ?)`, userID, workID, status); err != nil {
			return err
		}
	}
	lists := []personal.FilledList{{Name: "Weekend Picks", Icon: "coffee"}, {Name: "On Repeat", Icon: "repeat"}}
	switch {
	case len(workIDs) == 0:
		lists = nil
	case len(workIDs) < 4:
		lists = lists[:1]
	}
	for index := range lists {
		for position := range min(len(workIDs), 5) {
			lists[index].WorkIDs = append(lists[index].WorkIDs, workIDs[(position+index*3)%len(workIDs)])
		}
	}
	if err := personal.ReplaceFavoriteListsTx(ctx, tx, userID, lists); err != nil {
		return err
	}

	personIDs, err := demoRandomIDs(ctx, tx, `SELECT DISTINCT person.id FROM person
		JOIN work_credit AS credit ON credit.person_id = person.id AND credit.role = 'voice_actor'
		JOIN work ON work.id = credit.work_id
		WHERE `+eligibleWork+` ORDER BY RANDOM() LIMIT 4`)
	if err != nil {
		return err
	}
	for _, personID := range personIDs {
		if _, err := tx.ExecContext(ctx, `INSERT INTO user_person_state (user_id, person_id, favorite)
			VALUES (?, ?, 1)`, userID, personID); err != nil {
			return err
		}
	}
	partyIDs, err := demoRandomIDs(ctx, tx, `SELECT DISTINCT party.id FROM party
		JOIN work_party AS relation ON relation.party_id = party.id AND relation.role = 'circle'
		JOIN work ON work.id = relation.work_id
		WHERE `+eligibleWork+` ORDER BY RANDOM() LIMIT 4`)
	if err != nil {
		return err
	}
	for _, partyID := range partyIDs {
		if _, err := tx.ExecContext(ctx, `INSERT INTO user_party_state (user_id, party_id, favorite)
			VALUES (?, ?, 1)`, userID, partyID); err != nil {
			return err
		}
	}
	return nil
}

func demoRandomIDs(ctx context.Context, tx *sql.Tx, query string) ([]int64, error) {
	rows, err := tx.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	ids := []int64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
