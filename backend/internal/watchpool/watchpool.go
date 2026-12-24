// Package watchpool reads and writes the targets of the shared Availability
// Watch pool as a check sees them: which ones still need one, and what it
// found.
//
// A target is available when an enabled source offers an edition of its
// family. A source with a remote API offers the work's files. An index source
// (filesource.TypeDLTree) only lists its code, so a target available there
// cannot be tracked or fetched, and checks go on asking for a source that
// holds its files.
package watchpool

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/yexca/kikoto/backend/internal/filesource"
	"github.com/yexca/kikoto/backend/internal/sqlutil"
)

// ID is the instance's one watch.
const ID int64 = 1

// InLibrarySQL is true for a target row named `target` whose watched code or
// found edition has a work with an available local, cached, or tracked remote
// file location.
const InLibrarySQL = `EXISTS (
	SELECT 1 FROM work
	INNER JOIN media_item ON media_item.work_id = work.id
	INNER JOIN media_file_location AS location ON location.media_item_id = media_item.id
	WHERE work.primary_code IN (target.work_code, NULLIF(target.available_code, ''))
		AND location.availability = 'available'
		AND location.location_type IN ('local', 'cache', 'remote_stream', 'remote_download')
)`

// HasFilesSQL is true for a target row named `target` whose available source
// holds works' files, so the target can be tracked and fetched.
var HasFilesSQL = `EXISTS (
	SELECT 1 FROM file_source AS files_source
	WHERE files_source.id = target.available_source_id
		AND files_source.source_type IN ('` + strings.Join(filesource.RemoteTypes(), "', '") + `')
)`

// needsCheckSQL is true for a target row named `target` that a check asks the
// sources about: one no source offers yet, one whose last check failed, and
// an available one without a source that holds its files, unless the library
// has the work.
var needsCheckSQL = `(target.state IN ('monitoring', 'error')
	OR (target.state = 'ready' AND NOT ` + HasFilesSQL + ` AND NOT ` + InLibrarySQL + `))`

// OffersWorks reports whether a source type can make a watched work
// available.
func OffersWorks(sourceType string) bool {
	return filesource.IsRemoteType(sourceType) || sourceType == filesource.TypeDLTree
}

// Store reads and writes the pool.
type Store struct {
	db *sqlutil.DB
}

// NewStore returns a store over db.
func NewStore(db *sqlutil.DB) *Store {
	return &Store{db: db}
}

// Target is one watched code as a check finds it.
type Target struct {
	State             string
	Revision          int
	LastStatus        string
	Epoch             int
	AvailableSourceID int64
	AvailableCode     string
	Active            bool
	// NeedsCheck reports a target a check asks the sources about.
	NeedsCheck bool
}

// Target reads one target. A target that is not in the pool reads as
// inactive.
func (s *Store) Target(ctx context.Context, id int64) (Target, error) {
	var target Target
	err := s.db.QueryRowContext(ctx, `
		SELECT state, revision, last_status, availability_epoch, COALESCE(available_source_id, 0), available_code, active, `+needsCheckSQL+`
		FROM availability_watch_target AS target WHERE id = ? AND watch_id = ?
	`, id, ID).Scan(
		&target.State, &target.Revision, &target.LastStatus, &target.Epoch, &target.AvailableSourceID, &target.AvailableCode,
		&target.Active, &target.NeedsCheck,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return Target{}, nil
	}
	return target, err
}

// Config is the watch's setting and the account that last saved it.
type Config struct {
	// SourceID is the one source the watch asks, or 0 for any source.
	SourceID int64
	// UserID is the account whose permissions govern the checks nobody
	// starts, or 0 when it is gone.
	UserID int64
	// Targets counts the watched codes.
	Targets int
}

// Config reads the watch's setting; found is false for a pool nobody used.
func (s *Store) Config(ctx context.Context) (config Config, found bool, err error) {
	err = s.db.QueryRowContext(ctx, `
		SELECT COALESCE(source_id, 0), COALESCE(configured_by_user_id, 0),
			(SELECT COUNT(*) FROM availability_watch_target AS target WHERE target.watch_id = watch.id AND target.active = 1)
		FROM availability_watch AS watch WHERE id = ?
	`, ID).Scan(&config.SourceID, &config.UserID, &config.Targets)
	if errors.Is(err, sql.ErrNoRows) {
		return Config{}, false, nil
	}
	return config, err == nil, err
}

// SetUser makes an account the one whose permissions govern the checks nobody
// starts.
func (s *Store) SetUser(ctx context.Context, userID int64) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO availability_watch (id, configured_by_user_id)
		VALUES (?, ?)
		ON CONFLICT(id) DO UPDATE SET
			configured_by_user_id = excluded.configured_by_user_id,
			updated_at = CURRENT_TIMESTAMP
	`, ID, userID)
	return err
}

// Unsettled lists, by code, the active targets a source can still change: for
// a source that holds files, every target that needs a check; for one that
// only lists codes, those no source offers.
func (s *Store) Unsettled(ctx context.Context, sourceHasFiles bool) (map[string]int64, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT target.work_code, target.id FROM availability_watch_target AS target
		WHERE target.watch_id = ? AND target.active = 1 AND `+needsCheckSQL+`
			AND (? OR target.state <> 'ready' OR target.available_source_id IS NULL)
	`, ID, sourceHasFiles)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	targets := map[string]int64{}
	for rows.Next() {
		var code string
		var id int64
		if err := rows.Scan(&code, &id); err != nil {
			return nil, err
		}
		targets[strings.ToUpper(code)] = id
	}
	return targets, rows.Err()
}

// RecordTargetError records a check that got no answer about a target. A
// result is written only while the target is at the revision the check read.
func (s *Store) RecordTargetError(ctx context.Context, id int64, revision int, message string) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE availability_watch_target
		SET state = 'error', last_checked_at = CURRENT_TIMESTAMP, last_status = 'error',
			last_error = ?, available_source_id = NULL, available_code = '', next_check_at = NULL, updated_at = CURRENT_TIMESTAMP
		WHERE id = ? AND active = 1 AND revision = ?
	`, message, id, revision)
	return err
}

// RecordTargetNotFound records that no source offers a target.
func (s *Store) RecordTargetNotFound(ctx context.Context, id int64, revision int) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE availability_watch_target
		SET state = 'monitoring', last_checked_at = CURRENT_TIMESTAMP, last_status = 'not_found',
			last_error = '', available_source_id = NULL, available_code = '', next_check_at = NULL, updated_at = CURRENT_TIMESTAMP
		WHERE id = ? AND active = 1 AND revision = ?
	`, id, revision)
	return err
}

// RecordTargetAvailable records the source and the edition that make a target
// available.
func (s *Store) RecordTargetAvailable(ctx context.Context, id int64, revision int, sourceID int64, code string, epoch int) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE availability_watch_target
		SET state = 'ready', last_checked_at = CURRENT_TIMESTAMP, last_status = 'available',
			last_error = '', available_source_id = ?, available_code = ?, availability_epoch = ?,
			next_check_at = NULL, updated_at = CURRENT_TIMESTAMP
		WHERE id = ? AND active = 1 AND revision = ?
	`, sourceID, code, epoch, id, revision)
	return err
}
