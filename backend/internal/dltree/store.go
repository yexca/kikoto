package dltree

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/yexca/kikoto/backend/internal/filesource"
	"github.com/yexca/kikoto/backend/internal/sqlutil"
	"github.com/yexca/kikoto/backend/internal/workcode"
)

const (
	// maxListingRestarts bounds how often one sync starts a listing again
	// after the server's revision moved under it.
	maxListingRestarts = 3
	// maxListingPages bounds the pages one listing reads.
	maxListingPages = 5000

	// StatusNever is a source no sync has finished for.
	StatusNever = "never"
	// StatusOK is a source whose last sync completed.
	StatusOK = "ok"
	// StatusUnauthorized is a source whose server refused the token.
	StatusUnauthorized = "unauthorized"
	// StatusUnsupported is a source whose server does not offer the contract.
	StatusUnsupported = "unsupported"
	// StatusUnavailable is a source whose server could not be read.
	StatusUnavailable = "unavailable"
)

// ErrListingUnstable reports a listing whose revision kept moving.
var ErrListingUnstable = errors.New("dltree listing changed on every attempt")

// ErrSourceChanged reports a sync that read a source before its address
// changed. It writes and records nothing: what it read describes the old
// server.
var ErrSourceChanged = errors.New("dltree source changed while it was syncing")

// Reader is what a sync asks a server.
type Reader interface {
	Health(ctx context.Context) (Health, error)
	Entries(ctx context.Context, since *int64, cursor string) (Page, error)
}

// SyncState is a source's last sync. Revision is nil until a sync completes.
// Syncing reports a sync of the source that is started or running in this
// process; it is not stored.
type SyncState struct {
	Revision      *int64  `json:"revision"`
	LastSuccessAt *string `json:"lastSuccessAt"`
	LastAttemptAt *string `json:"lastAttemptAt"`
	LastStatus    string  `json:"lastStatus"`
	EntryCount    int64   `json:"entryCount"`
	SkippedCount  int64   `json:"skippedCount"`
	Syncing       bool    `json:"syncing"`
	// Fields are the optional entry fields the server declared at the last
	// complete sync; empty for a server that declares none.
	Fields []string `json:"fields"`
}

// Listing is a code an enabled DLTree source's mirror lists.
type Listing struct {
	SourceID    int64   `json:"sourceId"`
	DisplayName string  `json:"displayName"`
	Code        string  `json:"code"`
	Title       *string `json:"title"`
	Circle      *string `json:"circle"`
	SizeBytes   *int64  `json:"sizeBytes"`
	SyncedAt    string  `json:"syncedAt"`
}

// Store keeps the mirrors in the database. One sync runs per source at a
// time. A sync reads its whole listing before it writes, which can take as
// long as its bound, so a lookup waits only for a sync's writes, never for its
// reads. A source's epoch counts the times its mirror was invalidated; a sync
// writes only while the epoch it started under is current.
type Store struct {
	db *sqlutil.DB
	mu sync.Mutex
	// syncLocks holds one source's sync, its reads included.
	syncLocks map[int64]*sync.Mutex
	// writeLocks holds one source's mirror writes. A sync takes it inside its
	// sync lock; a lookup takes it alone.
	writeLocks map[int64]*sync.Mutex
	// syncing counts each source's syncs that are started or running.
	syncing map[int64]int
	// epochs counts each source's invalidations, which mu guards.
	epochs map[int64]uint64

	// OnNewCodes is called after a sync wrote its listing, with the codes it
	// added to a mirror that was complete before it (see added_at in the
	// schema), in code order. A sync that added none, the snapshot that
	// builds a mirror, and a sync that did not finish writing call nothing;
	// the codes such a sync wrote are reported by the next that finishes.
	OnNewCodes func(ctx context.Context, sourceID int64, codes []string)
}

// NewStore returns a store over db.
func NewStore(db *sqlutil.DB) *Store {
	return &Store{db: db, syncLocks: map[int64]*sync.Mutex{}, writeLocks: map[int64]*sync.Mutex{}, syncing: map[int64]int{}, epochs: map[int64]uint64{}}
}

// Epoch reads a source's epoch. A caller that loads the source's settings
// reads it first and hands it to SyncAt, so a sync that read a source before
// its address changed is discarded instead of writing the old server's listing.
func (s *Store) Epoch(sourceID int64) uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.epochs[sourceID]
}

// BeginSync marks a sync of the source as started until done is called, so
// State reports it. A caller that runs a sync in the background calls it
// before scheduling the sync, so the source reads as syncing at once.
func (s *Store) BeginSync(sourceID int64) (done func()) {
	s.mu.Lock()
	s.syncing[sourceID]++
	s.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			s.mu.Lock()
			defer s.mu.Unlock()
			if s.syncing[sourceID]--; s.syncing[sourceID] <= 0 {
				delete(s.syncing, sourceID)
			}
		})
	}
}

func (s *Store) isSyncing(sourceID int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.syncing[sourceID] > 0
}

func (s *Store) syncLock(sourceID int64) func() { return s.lockIn(s.syncLocks, sourceID) }

func (s *Store) writeLock(sourceID int64) func() { return s.lockIn(s.writeLocks, sourceID) }

func (s *Store) lockIn(locks map[int64]*sync.Mutex, sourceID int64) func() {
	s.mu.Lock()
	lock := locks[sourceID]
	if lock == nil {
		lock = &sync.Mutex{}
		locks[sourceID] = lock
	}
	s.mu.Unlock()
	lock.Lock()
	return lock.Unlock
}

// State reads a source's last sync; a source never synced has StatusNever.
func (s *Store) State(ctx context.Context, sourceID int64) (SyncState, error) {
	state := SyncState{LastStatus: StatusNever, Syncing: s.isSyncing(sourceID)}
	state.Fields = []string{}
	var revision sql.NullInt64
	var success, attempt sql.NullString
	var fields string
	err := s.db.QueryRowContext(ctx, `
		SELECT revision, last_success_at, last_attempt_at, last_status, entry_count, skipped_count, fields_json
		FROM dltree_sync_state WHERE file_source_id = ?`, sourceID).
		Scan(&revision, &success, &attempt, &state.LastStatus, &state.EntryCount, &state.SkippedCount, &fields)
	if errors.Is(err, sql.ErrNoRows) {
		return state, nil
	}
	if err != nil {
		return SyncState{}, err
	}
	state.Fields = decodeFields(fields)
	if revision.Valid {
		state.Revision = &revision.Int64
	}
	if success.Valid {
		state.LastSuccessAt = &success.String
	}
	if attempt.Valid {
		state.LastAttemptAt = &attempt.String
	}
	return state, nil
}

// Result is what one sync did.
type Result struct {
	// Unchanged is a sync that found the server at the stored revision.
	Unchanged bool
	// Snapshot is a sync that replaced the whole mirror.
	Snapshot bool
	Revision int64
	State    SyncState
	// NewCodes are the codes the sync added to a mirror that was complete
	// before it, in code order.
	NewCodes []string
}

// Sync brings a source's mirror to the server's current revision. It reads
// the changes since the stored revision, or a snapshot when there is none or
// the server cannot answer them, and writes the listing only after its last
// page. A sync that fails while reading changes nothing but the attempt; one
// stopped while writing is settled by the next, as apply describes.
func (s *Store) Sync(ctx context.Context, sourceID int64, reader Reader, now time.Time) (Result, error) {
	return s.SyncAt(ctx, sourceID, reader, now, s.Epoch(sourceID))
}

// SyncAt is Sync for a reader built under the given epoch. It returns
// ErrSourceChanged, having written and recorded nothing, once Invalidate ran
// after that epoch was read.
func (s *Store) SyncAt(ctx context.Context, sourceID int64, reader Reader, now time.Time, epoch uint64) (Result, error) {
	done := s.BeginSync(sourceID)
	// Also when the sync panics; State below reads the source as synced.
	defer done()
	result, err := s.syncLocked(ctx, sourceID, reader, now, epoch)
	done()
	if err != nil {
		return Result{}, err
	}
	if len(result.NewCodes) > 0 && s.OnNewCodes != nil {
		// The listing is written, so the codes are new even if the caller
		// stops now.
		s.OnNewCodes(context.WithoutCancel(ctx), sourceID, result.NewCodes)
	}
	result.State, err = s.State(ctx, sourceID)
	return result, err
}

func (s *Store) syncLocked(ctx context.Context, sourceID int64, reader Reader, now time.Time, epoch uint64) (Result, error) {
	unlock := s.syncLock(sourceID)
	defer unlock()
	stamp := now.UTC().Format(time.RFC3339)
	result, err := s.sync(ctx, sourceID, reader, stamp, epoch)
	if err != nil {
		// A sync that ran out of time is a failed attempt; only a cancelled
		// one, such as at shutdown, records nothing, and a sync of a source
		// whose address changed says nothing about the new server.
		if !errors.Is(ctx.Err(), context.Canceled) && !errors.Is(err, ErrSourceChanged) {
			if recordErr := s.recordFailure(context.WithoutCancel(ctx), sourceID, epoch, failureStatus(err), stamp); recordErr != nil {
				return Result{}, errors.Join(err, recordErr)
			}
		}
		return Result{}, err
	}
	return result, nil
}

func (s *Store) sync(ctx context.Context, sourceID int64, reader Reader, stamp string, epoch uint64) (Result, error) {
	state, err := s.State(ctx, sourceID)
	if err != nil {
		return Result{}, err
	}
	health, err := reader.Health(ctx)
	if err != nil {
		return Result{}, err
	}
	fields := declaredFields(health.Fields)
	// A server that declares other optional fields than at the last sync,
	// such as one upgraded to send more, changed what every entry carries,
	// while its changes since the stored revision name only the entries that
	// changed: the sync reads a snapshot so each entry carries them.
	sameFields := slices.Equal(fields, state.Fields)
	if state.Revision != nil && *state.Revision == health.Revision && sameFields {
		unlock := s.writeLock(sourceID)
		defer unlock()
		if s.Epoch(sourceID) != epoch {
			return Result{}, ErrSourceChanged
		}
		_, err := s.db.ExecContext(ctx, `
			UPDATE dltree_sync_state SET last_success_at = ?, last_attempt_at = ?, last_status = ?
			WHERE file_source_id = ?`, stamp, stamp, StatusOK, sourceID)
		return Result{Unchanged: true, Revision: health.Revision}, err
	}
	since := state.Revision
	// A revision below the stored one is a server that started its history
	// again, such as after a rebuild: the changes since the stored revision
	// say nothing about it, so the sync reads a snapshot.
	if since != nil && (health.Revision < *since || !sameFields) {
		since = nil
	}
	// A mirror with a stored revision was complete before this sync, so a
	// code the sync adds to it is new; the snapshot that builds a mirror adds
	// nothing new. The codes new since the last complete sync include those a
	// sync stopped partway wrote, which this sync reports with its own.
	var addedAfter *string
	if state.Revision != nil {
		after := ""
		if state.LastSuccessAt != nil {
			after = *state.LastSuccessAt
		}
		addedAfter = &after
	}
	for restarts := 0; ; {
		listing, err := readListing(ctx, reader, since)
		switch {
		case err == nil:
			listing.fields = fields
			added, err := s.apply(ctx, sourceID, listing, stamp, epoch, addedAfter)
			if err != nil {
				return Result{}, err
			}
			return Result{Snapshot: listing.snapshot, Revision: listing.revision, NewCodes: added}, nil
		case since != nil && IsSinceExpired(err):
			since = nil
		case IsRevisionChanged(err) || errors.Is(err, ErrListingUnstable):
			restarts++
			if restarts > maxListingRestarts {
				return Result{}, ErrListingUnstable
			}
		default:
			return Result{}, err
		}
	}
}

type listing struct {
	snapshot bool
	revision int64
	entries  map[string]Entry
	skipped  int64
	// fields are the optional fields the server declared for the listing.
	fields []string
}

// readListing reads every page of one listing at one revision.
func readListing(ctx context.Context, reader Reader, since *int64) (listing, error) {
	result := listing{snapshot: since == nil, revision: -1, entries: map[string]Entry{}}
	cursor := ""
	for page := 0; page < maxListingPages; page++ {
		current, err := reader.Entries(ctx, since, cursor)
		if err != nil {
			return listing{}, err
		}
		if result.revision >= 0 && current.Revision != result.revision {
			return listing{}, ErrListingUnstable
		}
		result.revision = current.Revision
		for _, entry := range current.Entries {
			code := workcode.NormalizeCatalog(entry.Code)
			if code == "" {
				if !entry.Deleted {
					result.skipped++
				}
				continue
			}
			if result.snapshot && entry.Deleted {
				continue
			}
			// Two server codes that normalize to one are one entry; the
			// later change wins.
			if previous, ok := result.entries[code]; ok && previous.ChangedRevision > entry.ChangedRevision {
				continue
			}
			entry.Code = code
			result.entries[code] = entry
		}
		if current.NextCursor == nil || strings.TrimSpace(*current.NextCursor) == "" {
			return result, nil
		}
		cursor = *current.NextCursor
	}
	return listing{}, fmt.Errorf("dltree listing has more than %d pages", maxListingPages)
}

// applyBatchSize is the most rows one apply transaction writes. The database
// has one writer, so a whole index in one transaction would hold every other
// write, such as playback progress, for seconds.
const applyBatchSize = 500

// apply writes a listing in short transactions so other writers run between
// them, and records the revision last. A snapshot drops the codes the server
// no longer lists instead of emptying the mirror first, so the listings stay
// readable while it is written. A sync stopped partway leaves rows of the new
// revision beside the old revision's state; the next sync reads the changes
// since that revision again, or a snapshot, and settles them.
//
// addedAfter is nil unless the mirror was complete before the sync: a code
// the sync stores that the mirror did not hold is then stamped added, and
// every code stamped after addedAfter, the last complete sync, is returned in
// code order, so codes a stopped sync wrote are reported by the next. A code
// the mirror holds keeps its stamp, so a new title does not make it new again.
func (s *Store) apply(ctx context.Context, sourceID int64, listed listing, stamp string, epoch uint64, addedAfter *string) ([]string, error) {
	unlock := s.writeLock(sourceID)
	defer unlock()
	if s.Epoch(sourceID) != epoch {
		return nil, ErrSourceChanged
	}
	complete := addedAfter != nil
	var held map[string]bool
	if listed.snapshot || complete {
		var err error
		if held, err = s.mirroredCodes(ctx, sourceID); err != nil {
			return nil, err
		}
	}
	writes := make([]Entry, 0, len(listed.entries))
	added := []string{}
	for _, entry := range listed.entries {
		writes = append(writes, entry)
		if complete && !entry.Deleted && !held[entry.Code] {
			added = append(added, entry.Code)
		}
	}
	if listed.snapshot {
		for code := range held {
			if _, ok := listed.entries[code]; !ok {
				writes = append(writes, Entry{Code: code, Deleted: true})
			}
		}
	}
	// Written in code order, a batch changes neighbouring index pages rather
	// than pages all over the mirror, which keeps each commit and the
	// checkpoints it runs small.
	slices.SortFunc(writes, func(a, b Entry) int { return strings.Compare(a.Code, b.Code) })
	addedAt := ""
	if complete {
		addedAt = stamp
	}
	for start := 0; start < len(writes); start += applyBatchSize {
		if err := s.applyBatch(ctx, sourceID, writes[start:min(start+applyBatchSize, len(writes))], stamp, addedAt); err != nil {
			return nil, err
		}
	}
	if complete {
		// Read before the revision is recorded: should that fail, the next
		// sync still finds them.
		earlier, err := s.addedSince(ctx, sourceID, *addedAfter)
		if err != nil {
			return nil, err
		}
		added = append(added, earlier...)
	}
	slices.Sort(added)
	added = slices.Compact(added)
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO dltree_sync_state (
			file_source_id, revision, last_success_at, last_attempt_at, last_status, entry_count, skipped_count, fields_json
		)
		VALUES (?, ?, ?, ?, ?, (SELECT COUNT(*) FROM dltree_entry WHERE file_source_id = ?), ?, ?)
		ON CONFLICT(file_source_id) DO UPDATE SET
			revision = excluded.revision,
			last_success_at = excluded.last_success_at,
			last_attempt_at = excluded.last_attempt_at,
			last_status = excluded.last_status,
			entry_count = excluded.entry_count,
			skipped_count = excluded.skipped_count,
			fields_json = excluded.fields_json`,
		sourceID, listed.revision, stamp, stamp, StatusOK, sourceID, listed.skipped, encodeFields(listed.fields))
	if err != nil {
		return nil, err
	}
	return added, nil
}

// addedSince reads the codes of a source's mirror stamped added after the
// given time.
func (s *Store) addedSince(ctx context.Context, sourceID int64, after string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT code FROM dltree_entry WHERE added_at > ? AND file_source_id = ?`, after, sourceID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	codes := []string{}
	for rows.Next() {
		var code string
		if err := rows.Scan(&code); err != nil {
			return nil, err
		}
		codes = append(codes, code)
	}
	return codes, rows.Err()
}

// mirroredCodes reads every code a source's mirror holds. It reads, so it
// holds no write.
func (s *Store) mirroredCodes(ctx context.Context, sourceID int64) (map[string]bool, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT code FROM dltree_entry WHERE file_source_id = ?`, sourceID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	held := map[string]bool{}
	for rows.Next() {
		var code string
		if err := rows.Scan(&code); err != nil {
			return nil, err
		}
		held[code] = true
	}
	return held, rows.Err()
}

func encodeFields(fields []string) string {
	data, err := json.Marshal(declaredFields(fields))
	if err != nil {
		return "[]"
	}
	return string(data)
}

func decodeFields(raw string) []string {
	var fields []string
	if err := json.Unmarshal([]byte(raw), &fields); err != nil {
		return []string{}
	}
	return declaredFields(fields)
}

// applyBatch writes one batch of a listing in one transaction: a deleted
// entry drops its code, any other entry is stored. A code the mirror did not
// hold is stamped addedAt, or left unstamped when addedAt is "".
func (s *Store) applyBatch(ctx context.Context, sourceID int64, entries []Entry, stamp, addedAt string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	upsert, err := tx.PrepareContext(ctx, upsertEntrySQL)
	if err != nil {
		return err
	}
	defer func() { _ = upsert.Close() }()
	codes := make([]string, 0, len(entries))
	for _, entry := range entries {
		codes = append(codes, entry.Code)
		if entry.Deleted {
			if _, err := tx.ExecContext(ctx, `DELETE FROM dltree_entry WHERE file_source_id = ? AND code = ?`, sourceID, entry.Code); err != nil {
				return err
			}
			continue
		}
		if _, err := upsert.ExecContext(ctx, entryArgs(sourceID, entry, stamp, addedAt)...); err != nil {
			return err
		}
	}
	if err := mergeCodes(ctx, tx, codes); err != nil {
		return err
	}
	return tx.Commit()
}

// upsertEntrySQL stores an entry. added_at is written only when the code is
// inserted; an update keeps it.
const upsertEntrySQL = `
	INSERT INTO dltree_entry (file_source_id, code, title, circle, size_bytes, changed_revision, synced_at,
		added_at, voice_actors_json, sale_date, work_type, listed_revision, search_title, search_circle, search_voices)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT(file_source_id, code) DO UPDATE SET
		title = excluded.title,
		circle = excluded.circle,
		size_bytes = excluded.size_bytes,
		changed_revision = excluded.changed_revision,
		synced_at = excluded.synced_at,
		voice_actors_json = excluded.voice_actors_json,
		sale_date = excluded.sale_date,
		work_type = excluded.work_type,
		listed_revision = excluded.listed_revision,
		search_title = excluded.search_title,
		search_circle = excluded.search_circle,
		search_voices = excluded.search_voices`

func entryArgs(sourceID int64, entry Entry, stamp, addedAt string) []any {
	var size any
	if entry.SizeBytes != nil && *entry.SizeBytes >= 0 {
		size = *entry.SizeBytes
	}
	var added, voices, listedRevision any
	if addedAt != "" {
		added = addedAt
	}
	if entry.VoiceActors != nil {
		data, err := json.Marshal(entry.VoiceActors)
		if err == nil {
			voices = string(data)
		}
	}
	if entry.ListedRevision != nil {
		listedRevision = *entry.ListedRevision
	}
	title, circle := clipped(entry.Title), clipped(entry.Circle)
	folded := foldEntry(textOf(title), textOf(circle), entry.VoiceActors)
	return []any{sourceID, entry.Code, title, circle, size, entry.ChangedRevision, stamp,
		added, voices, clipped(entry.SaleDate), clipped(entry.WorkType), listedRevision,
		folded.title, folded.circle, folded.voices}
}

func textOf(value any) string {
	text, _ := value.(string)
	return text
}

func clipped(value *string) any {
	if value == nil {
		return nil
	}
	if text := clip(*value); text != "" {
		return text
	}
	return nil
}

// Execer runs a statement, as a database or a transaction does.
type Execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// Clear empties a source's mirror and its sync state, for a source whose
// address changed: the stored revision and codes describe the old server, so
// the next sync starts from a snapshot. Run it in the transaction that saves
// the address.
func Clear(ctx context.Context, db Execer, sourceID int64) error {
	if err := dropSourceFromListing(ctx, db, sourceID); err != nil {
		return err
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM dltree_entry WHERE file_source_id = ?`, sourceID); err != nil {
		return err
	}
	_, err := db.ExecContext(ctx, `DELETE FROM dltree_sync_state WHERE file_source_id = ?`, sourceID)
	return err
}

// Invalidate clears a source's mirror and starts a new epoch, after a save
// changed its address. A sync that started under an earlier epoch, such as one
// reading the old server when the save committed, is discarded when it tries
// to write, and no sync of the source reports success on state from before the
// address changed. It waits only for a sync's writes, not its reads, and runs
// once the save's transaction has committed.
func (s *Store) Invalidate(ctx context.Context, sourceID int64) error {
	unlock := s.writeLock(sourceID)
	defer unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := Clear(ctx, tx, sourceID); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.mu.Lock()
	s.epochs[sourceID]++
	s.mu.Unlock()
	return nil
}

func (s *Store) recordFailure(ctx context.Context, sourceID int64, epoch uint64, status, stamp string) error {
	unlock := s.writeLock(sourceID)
	defer unlock()
	if s.Epoch(sourceID) != epoch {
		return nil
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO dltree_sync_state (file_source_id, last_attempt_at, last_status)
		VALUES (?, ?, ?)
		ON CONFLICT(file_source_id) DO UPDATE SET
			last_attempt_at = excluded.last_attempt_at,
			last_status = excluded.last_status`, sourceID, stamp, status)
	return err
}

func failureStatus(err error) string {
	var apiErr *APIError
	switch {
	case errors.Is(err, ErrUnsupportedAPI):
		return StatusUnsupported
	case errors.As(err, &apiErr) && (apiErr.Status == 401 || apiErr.Status == 403):
		return StatusUnauthorized
	default:
		return StatusUnavailable
	}
}

// ApplyLookup records a live answer for a few codes: a found code is listed
// with its fields, a missing one is no longer listed. The stored revision is
// unchanged, so the next sync still reads every change after it. A sync that
// is reading its listing does not hold it up; one that is writing does, until
// its listing is written.
func (s *Store) ApplyLookup(ctx context.Context, sourceID int64, result LookupResult, now time.Time) error {
	stamp := now.UTC().Format(time.RFC3339)
	unlock := s.writeLock(sourceID)
	defer unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	codes := []string{}
	for _, entry := range result.Found {
		if entry.Code = workcode.NormalizeCatalog(entry.Code); entry.Code == "" || entry.Deleted {
			continue
		}
		codes = append(codes, entry.Code)
		// A live answer is not a sync: a code it adds is not new.
		if _, err := tx.ExecContext(ctx, upsertEntrySQL, entryArgs(sourceID, entry, stamp, "")...); err != nil {
			return err
		}
	}
	for _, code := range result.Missing {
		if code = workcode.NormalizeCatalog(code); code == "" {
			continue
		}
		codes = append(codes, code)
		if _, err := tx.ExecContext(ctx, `DELETE FROM dltree_entry WHERE file_source_id = ? AND code = ?`, sourceID, code); err != nil {
			return err
		}
	}
	if err := mergeCodes(ctx, tx, codes); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE dltree_sync_state SET entry_count = (SELECT COUNT(*) FROM dltree_entry WHERE file_source_id = ?)
		WHERE file_source_id = ?`, sourceID, sourceID); err != nil {
		return err
	}
	return tx.Commit()
}

// MaxListedCodes bounds the codes one Listed call reads.
const MaxListedCodes = 500

// Listed returns the mirror rows of enabled DLTree sources for the codes, by
// code and then source priority.
func (s *Store) Listed(ctx context.Context, codes []string) ([]Listing, error) {
	normalized := make([]any, 0, len(codes)+1)
	normalized = append(normalized, filesource.TypeDLTree)
	seen := map[string]bool{}
	for _, code := range codes {
		code = workcode.NormalizeCatalog(code)
		if code == "" || seen[code] {
			continue
		}
		seen[code] = true
		normalized = append(normalized, code)
		if len(seen) >= MaxListedCodes {
			break
		}
	}
	listings := []Listing{}
	if len(seen) == 0 {
		return listings, nil
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT entry.file_source_id, source.display_name, entry.code, entry.title, entry.circle,
			entry.size_bytes, entry.synced_at
		FROM dltree_entry AS entry
		JOIN file_source AS source ON source.id = entry.file_source_id
		WHERE source.enabled = 1 AND source.source_type = ?
			AND entry.code IN (`+strings.TrimSuffix(strings.Repeat("?, ", len(seen)), ", ")+`)
		ORDER BY entry.code, source.priority, source.id`, normalized...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var listing Listing
		var title, circle sql.NullString
		var size sql.NullInt64
		if err := rows.Scan(&listing.SourceID, &listing.DisplayName, &listing.Code, &title, &circle, &size, &listing.SyncedAt); err != nil {
			return nil, err
		}
		if title.Valid {
			listing.Title = &title.String
		}
		if circle.Valid {
			listing.Circle = &circle.String
		}
		if size.Valid {
			listing.SizeBytes = &size.Int64
		}
		listings = append(listings, listing)
	}
	return listings, rows.Err()
}

// HasEnabledSource reports whether any DLTree source is enabled, so a caller
// can skip asking for listings nobody keeps.
func (s *Store) HasEnabledSource(ctx context.Context) (bool, error) {
	var exists bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM file_source WHERE enabled = 1 AND source_type = ?)`, filesource.TypeDLTree).Scan(&exists)
	return exists, err
}
