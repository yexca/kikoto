package dltree

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/yexca/kikoto/backend/internal/searchtext"
	"github.com/yexca/kikoto/backend/internal/sqlutil"
)

// NewSeenAt reads when the account last looked at the works the mirrors
// added, or nil when it never did.
func (s *Store) NewSeenAt(ctx context.Context, userID int64) (*string, error) {
	var seenAt sql.NullString
	err := s.db.QueryRowContext(ctx, `SELECT dltree_new_seen_at FROM user_preference WHERE user_id = ?`, userID).Scan(&seenAt)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && !seenAt.Valid) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &seenAt.String, nil
}

// MarkNewSeen records that the account looked at the added works at stamp.
func (s *Store) MarkNewSeen(ctx context.Context, userID int64, stamp string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO user_preference (user_id, dltree_new_seen_at) VALUES (?, ?)
		ON CONFLICT(user_id) DO UPDATE SET dltree_new_seen_at = excluded.dltree_new_seen_at`, userID, stamp)
	return err
}

// CircleIdentity is a known circle a folded circle name names.
type CircleIdentity struct {
	// ExternalID is the circle's DLsite maker id, which its page is keyed by.
	ExternalID string
	// Favorite says the account marked the circle a favorite.
	Favorite bool
}

// CircleIdentities maps folded circle names to the known circles whose name,
// manual name, provider name, or alias folds to them. A name that folds to
// more than one circle with a maker id is ambiguous and left out, as is one
// that names none.
func (s *Store) CircleIdentities(ctx context.Context, userID int64, folded []string) (map[string]CircleIdentity, error) {
	wanted := map[string]bool{}
	for _, name := range folded {
		if name != "" {
			wanted[name] = true
		}
	}
	result := map[string]CircleIdentity{}
	if len(wanted) == 0 {
		return result, nil
	}
	names := make([]any, 0, len(wanted))
	for name := range wanted {
		names = append(names, name)
	}
	marks := sqlutil.Placeholders(len(names))
	fold := searchtext.SQLFoldFunction
	args := append(append(append(append([]any{userID}, names...), names...), names...), names...)
	rows, err := s.db.QueryContext(ctx, `SELECT party.display_name, party.manual_name, party.provider_name,
			COALESCE((SELECT group_concat(alias.alias, char(10)) FROM party_alias AS alias WHERE alias.party_id = party.id), ''),
			COALESCE((SELECT external.external_id FROM party_external_id AS external
				WHERE external.party_id = party.id AND external.id_type = 'maker_id'
				ORDER BY external.is_primary DESC, external.id LIMIT 1), ''),
			COALESCE(state.favorite, 0)
		FROM party
		LEFT JOIN user_party_state AS state ON state.party_id = party.id AND state.user_id = ?
		WHERE party.party_type = 'circle' AND (`+fold+`(party.display_name) IN (`+marks+`)
			OR `+fold+`(party.manual_name) IN (`+marks+`) OR `+fold+`(party.provider_name) IN (`+marks+`)
			OR EXISTS (SELECT 1 FROM party_alias AS alias WHERE alias.party_id = party.id AND `+fold+`(alias.alias) IN (`+marks+`)))`, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	ambiguous := map[string]bool{}
	for rows.Next() {
		var display, manual, provider, aliases, externalID string
		var favorite bool
		if err := rows.Scan(&display, &manual, &provider, &aliases, &externalID, &favorite); err != nil {
			return nil, err
		}
		externalID = strings.ToUpper(strings.TrimSpace(externalID))
		if externalID == "" {
			continue
		}
		matched := map[string]bool{}
		for _, name := range append([]string{display, manual, provider}, strings.Split(aliases, "\n")...) {
			if key := searchtext.Fold(name); wanted[key] {
				matched[key] = true
			}
		}
		for key := range matched {
			if existing, ok := result[key]; ok && existing.ExternalID != externalID {
				ambiguous[key] = true
			}
			result[key] = CircleIdentity{ExternalID: externalID, Favorite: favorite}
		}
	}
	for key := range ambiguous {
		delete(result, key)
	}
	return result, rows.Err()
}
