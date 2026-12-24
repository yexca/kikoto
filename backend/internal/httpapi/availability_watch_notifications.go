package httpapi

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/yexca/kikoto/backend/internal/account"
)

// availabilityWatchRecipients are the enabled accounts that can open the
// watch pool.
func availabilityWatchRecipients(ctx context.Context, tx *sql.Tx) ([]int64, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id, role FROM user_account WHERE enabled = 1 ORDER BY id`)
	if err != nil {
		return nil, err
	}
	recipients := []int64{}
	for rows.Next() {
		var id int64
		var role string
		if err := rows.Scan(&id, &role); err != nil {
			_ = rows.Close()
			return nil, err
		}
		if userHasPermission(currentUser{Permissions: account.PermissionsForRole(role)}, "workflows:run") {
			recipients = append(recipients, id)
		}
	}
	return recipients, rows.Close()
}

// createAvailabilityWatchNotifications notifies every account that can open
// the watch pool and adds each newly available work to its release feed.
func createAvailabilityWatchNotifications(ctx context.Context, tx *sql.Tx, runID int64, codes []string) error {
	message := fmt.Sprintf("%d watched works are now available.", len(codes))
	if len(codes) == 1 {
		message = codes[0] + " is now available."
	}
	recipients, err := availabilityWatchRecipients(ctx, tx)
	if err != nil {
		return err
	}
	for _, userID := range recipients {
		for _, code := range codes {
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO user_release_feed_item (user_id, primary_code, event_type, subject_kind, workflow_run_id)
				VALUES (?, ?, 'available', 'watch', ?)
				ON CONFLICT(user_id, primary_code, event_type) DO UPDATE SET
					created_at = CURRENT_TIMESTAMP,
					workflow_run_id = excluded.workflow_run_id
			`, userID, strings.ToUpper(code), runID); err != nil {
				return err
			}
		}
	}
	for _, userID := range recipients {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO workflow_notification (
				user_id, workflow_run_id, notification_type, status, work_code, message
			)
			VALUES (?, ?, 'availability_watch_ready', 'succeeded', ?, ?)
			ON CONFLICT(user_id, workflow_run_id, notification_type) DO UPDATE SET
				status = excluded.status,
				work_code = excluded.work_code,
				message = excluded.message
		`, userID, runID, codes[0], message); err != nil {
			return err
		}
	}
	return nil
}
