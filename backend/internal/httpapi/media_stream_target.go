package httpapi

import (
	"context"
	"database/sql"
)

// mediaStreamTarget is what serving one media location needs from the database.
type mediaStreamTarget struct {
	LocationType string
	RelativePath string
	Availability string
	FileSourceID int64
	StreamURL    string
	DownloadURL  string
	Kind         string
	HasAudio     sql.NullBool
	Duration     sql.NullInt64
	// CheckDue reports that the location's last_checked_at is old enough to be
	// written again, so a stream's range requests do not each queue a write.
	CheckDue bool
}

// loadMediaStreamTarget reads a location as it is now, since a folder edit,
// scan, cleanup, or delete can move or retire it in place. It answers
// sql.ErrNoRows for a location that does not exist or that Demo does not serve.
func (s *Server) loadMediaStreamTarget(ctx context.Context, locationID int64) (mediaStreamTarget, error) {
	eligible, err := s.demoMediaLocationEligible(ctx, locationID)
	if err != nil {
		return mediaStreamTarget{}, err
	}
	if !eligible {
		return mediaStreamTarget{}, sql.ErrNoRows
	}

	var target mediaStreamTarget
	if err := s.db.QueryRowContext(ctx, `
		SELECT location.location_type,
			location.path,
			location.availability,
			location.file_source_id,
			COALESCE(location.stream_url, ''),
			COALESCE(location.download_url, ''),
			item.kind,
			item.has_audio,
			COALESCE(location.duration_seconds, item.duration_seconds),
			location.last_checked_at IS NULL OR location.last_checked_at < datetime('now', '-10 minutes')
		FROM media_file_location AS location
		INNER JOIN media_item AS item ON item.id = location.media_item_id
		WHERE location.id = ?
	`, locationID).Scan(
		&target.LocationType,
		&target.RelativePath,
		&target.Availability,
		&target.FileSourceID,
		&target.StreamURL,
		&target.DownloadURL,
		&target.Kind,
		&target.HasAudio,
		&target.Duration,
		&target.CheckDue,
	); err != nil {
		return mediaStreamTarget{}, err
	}
	return target, nil
}
