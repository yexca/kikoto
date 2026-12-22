package personal

import (
	"context"
	"database/sql"

	"github.com/yexca/kikoto/backend/internal/sqlutil"
)

// ManualListKindsSQL names the favorite list kinds whose favorite_list_item
// rows a user added by hand. Those works are favorites; a smart list's rule
// matches are not.
const ManualListKindsSQL = "('user', 'smart')"

// favoriteFlagScope names the works whose favorite flag a change may have
// moved. Without a user it covers every account, and without works every work.
type favoriteFlagScope struct {
	userID  int64
	workIDs []int64
}

func (scope favoriteFlagScope) where(userColumn, workColumn string) (string, []any) {
	where, args := "", []any{}
	if scope.userID > 0 {
		where, args = " AND "+userColumn+" = ?", append(args, scope.userID)
	}
	if len(scope.workIDs) > 0 {
		works, ids := sqlutil.Int64InQuery(" AND "+workColumn+" IN (%s)", scope.workIDs)
		where, args = where+works, append(args, ids...)
	}
	return where, args
}

// refreshFavoriteFlagsTx makes user_work_state.favorite true for exactly the
// works in scope that their account holds in a user or smart list by hand.
// Every change to lists or their items ends here: nothing else writes the
// flag. The flag is not a mark, so updated_at stays.
func refreshFavoriteFlagsTx(ctx context.Context, tx *sql.Tx, scope favoriteFlagScope) error {
	where, args := scope.where("list.user_id", "item.work_id")
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO user_work_state (user_id, work_id, listening_status, favorite)
		SELECT DISTINCT list.user_id, item.work_id, 'none', 1
		FROM favorite_list_item AS item
		INNER JOIN favorite_list AS list ON list.id = item.list_id
		WHERE list.kind IN `+ManualListKindsSQL+where+`
		ON CONFLICT(user_id, work_id) DO UPDATE SET favorite = 1 WHERE user_work_state.favorite <> 1
	`, args...); err != nil {
		return err
	}
	where, args = scope.where("user_work_state.user_id", "user_work_state.work_id")
	_, err := tx.ExecContext(ctx, `
		UPDATE user_work_state SET favorite = 0
		WHERE favorite <> 0 AND NOT EXISTS (
			SELECT 1 FROM favorite_list_item AS item
			INNER JOIN favorite_list AS list ON list.id = item.list_id
			WHERE list.user_id = user_work_state.user_id AND list.kind IN `+ManualListKindsSQL+`
				AND item.work_id = user_work_state.work_id
		)`+where, args...)
	return err
}
