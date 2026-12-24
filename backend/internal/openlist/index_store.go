package openlist

import (
	"context"
	"database/sql"
	"errors"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/yexca/kikoto/backend/internal/sqlutil"
	"github.com/yexca/kikoto/backend/internal/workcode"
)

// An OpenList source's index is the directory tree below its root, kept in
// the database: one row per folder in scope (openlist_index_dir) and one per
// work folder (openlist_index_work). Each folder has its own status, so an
// index is read, extended, and refreshed folder by folder, and it never
// expires. Reads answer from the rows and never wait for the server.
//
// A folder not listed yet, or whose listing failed, may hold any code, so the
// index says a code is absent only while it is complete: the root and every
// folder in scope listed. Rows never create a work and never record presence.

// Error kinds are the only failure detail the API shows; the server's own
// message stays in the protected log.
const (
	ErrorUnauthorized = "unauthorized"
	ErrorForbidden    = "forbidden"
	ErrorNotFound     = "not_found"
	ErrorTimeout      = "timeout"
	ErrorRateLimited  = "rate_limited"
	ErrorTooLarge     = "too_large"
	ErrorUnavailable  = "unavailable"
	// StopCanceled is the stop reason of a run that was stopped on request.
	StopCanceled = "canceled"
)

// Index statuses.
const (
	// IndexNone is an index whose root has never been listed.
	IndexNone = "none"
	// IndexPartial is an index with a folder pending or failed.
	IndexPartial = "partial"
	// IndexComplete is an index whose folders are all listed.
	IndexComplete = "complete"
)

// Folder statuses.
const (
	DirPending = "pending"
	DirListed  = "listed"
	DirFailed  = "failed"
)

// Run kinds.
const (
	// RunRoot lists the root folder alone.
	RunRoot = "root"
	// RunContinue lists every pending or failed folder of a subtree.
	RunContinue = "continue"
	// RunRefresh lists a folder again, or with Recursive every folder of its
	// subtree.
	RunRefresh = "refresh"
	// RunRebuild lists every folder again from the root.
	RunRebuild = "rebuild"
)

const (
	// writeBatchSize is the most rows one transaction writes. The database
	// has one writer, so a large folder in one transaction would hold every
	// other write, such as playback progress.
	writeBatchSize = 500
	// MaxIndexDirectories bounds the folders one source's index holds.
	MaxIndexDirectories = 50000
	// maxFailureStreak is how many folders in a row may fail before a run
	// stops: the source has most likely stopped answering.
	maxFailureStreak = 5
	// stampFormat is a fixed-width UTC RFC 3339 time, so stored times
	// compare as text.
	stampFormat = "2006-01-02T15:04:05.000Z07:00"
)

var (
	// ErrRunActive reports a run of the source that is already active.
	ErrRunActive = errors.New("an openlist index run of the source is active")
	// ErrDirNotIndexed reports a folder the index does not hold.
	ErrDirNotIndexed = errors.New("the folder is not in the openlist index")
	// ErrIndexIncomplete reports a code an incomplete index does not hold:
	// nothing says whether the source has it.
	ErrIndexIncomplete = errors.New("the openlist index is incomplete")
	// ErrRateLimited reports a request the source's origin asked to send
	// later. A caller's transport wraps its own backoff error with it.
	ErrRateLimited = errors.New("openlist source asked to retry later")
	// ErrRunStopped is the cause of a run stopped on request.
	ErrRunStopped = errors.New("openlist index run was stopped")
	// ErrSettingsChanged reports a run asked under settings the index no
	// longer follows: the source was saved since the caller read it.
	ErrSettingsChanged = errors.New("the openlist source's settings changed")
	// errEmptyListing is the failure of a listing that holds nothing for a
	// folder that held work folders or folders, or for the root: OpenList
	// lists a storage whose disk is not mounted as an empty folder.
	errEmptyListing = errors.New("openlist listed a populated folder as empty")
	// errTooManyDirs stops a run whose index would exceed its bound.
	errTooManyDirs = errors.New("openlist index holds too many folders")
)

// Scope names a source and the settings its index is read under. Key
// fingerprints the address, the username, and the root, never the password.
type Scope struct {
	SourceID int64
	Key      string
	Root     string
	Depth    int
}

func (scope Scope) normalized() Scope {
	scope.Root = CleanRootPath(scope.Root)
	if scope.Depth <= 0 {
		scope.Depth = DefaultScanDepth
	}
	return scope
}

// DirCounts counts an index's folders by status.
type DirCounts struct {
	Listed  int64 `json:"listed"`
	Pending int64 `json:"pending"`
	Failed  int64 `json:"failed"`
}

// Summary is an index at a glance. It names no path.
type Summary struct {
	Status  string `json:"status"`
	Running bool   `json:"running"`
	// FollowUp says a run just ended and what follows it, the source's
	// automatic card fill or a root listing queued on the run, is still
	// starting, so a viewer following the run reads again to see it.
	FollowUp       bool      `json:"followUp"`
	Works          int64     `json:"works"`
	Dirs           DirCounts `json:"dirs"`
	LastCompleteAt *string   `json:"lastCompleteAt"`
	LastAttemptAt  *string   `json:"lastAttemptAt"`
	StopReason     *string   `json:"stopReason"`
}

// RunProgress is an active run.
type RunProgress struct {
	Kind        string `json:"kind"`
	Path        string `json:"path"`
	Recursive   bool   `json:"recursive"`
	StartedAt   string `json:"startedAt"`
	DirsListed  int    `json:"dirsListed"`
	DirsPending int    `json:"dirsPending"`
	DirsFailed  int    `json:"dirsFailed"`
	WorksFound  int    `json:"worksFound"`
}

// State is an index with its run, for the source's index panel.
type State struct {
	Summary
	SourceID  int64        `json:"sourceId"`
	RootPath  string       `json:"rootPath"`
	ScanDepth int          `json:"scanDepth"`
	Run       *RunProgress `json:"run"`
	// RefreshBypassesServerCache is whether the server accepted a refresh
	// that reads its storage again; nil until a refresh was asked.
	RefreshBypassesServerCache *bool `json:"refreshBypassesServerCache"`
}

// SubtreeCounts counts a folder's subtree, the folder included.
type SubtreeCounts struct {
	Works   int64 `json:"works"`
	Pending int64 `json:"pending"`
	Failed  int64 `json:"failed"`
}

// Dir is one folder of an index.
type Dir struct {
	Path        string        `json:"path"`
	Name        string        `json:"name"`
	Depth       int           `json:"depth"`
	Status      string        `json:"status"`
	Running     bool          `json:"running"`
	ErrorKind   *string       `json:"errorKind"`
	ListedAt    *string       `json:"listedAt"`
	AttemptedAt *string       `json:"attemptedAt"`
	DirCount    int64         `json:"dirCount"`
	WorkCount   int64         `json:"workCount"`
	Subtree     SubtreeCounts `json:"subtree"`
	Expandable  bool          `json:"expandable"`
}

// IndexedWork is one work folder of an index.
type IndexedWork struct {
	Code       string  `json:"code"`
	Name       string  `json:"name"`
	Path       string  `json:"path"`
	ModifiedAt *string `json:"modifiedAt"`
}

// Store keeps the OpenList indexes and runs them. One run per source is
// active at a time; it runs in the background and never holds a caller.
type Store struct {
	db *sqlutil.DB
	// Spawn runs fn in the background and reports whether it started. It
	// lets the server cancel runs at shutdown and wait for them. Unset, a
	// run gets its own goroutine and context.
	Spawn func(fn func(context.Context)) bool
	// OnComplete is called, once, when an index a source change waits for
	// is complete, with the reason the change recorded.
	OnComplete func(ctx context.Context, sourceID int64, reason string)
	// OnAdded is called when a run of an index that was complete before it
	// ends, other than by a shutdown, whether or not it added a code: such a
	// run marks the work folders it adds whose code the index held nowhere
	// before (see AddedCodes). The runs that build an index, the first listing
	// or the one after a scope change or a deeper folder depth, mark nothing
	// and call nothing; a run cut short by a shutdown calls it when it resumes
	// and ends.
	OnAdded func(ctx context.Context, scope Scope)
	// OnEnded is called when any run ends, other than by a shutdown: the index
	// may hold other works than before it, complete or not.
	OnEnded func(ctx context.Context, scope Scope)

	now   func() time.Time
	mu    sync.Mutex
	runs  map[int64]*activeRun
	locks map[int64]*sync.Mutex
	// followUps counts, by source, the runs that ended and are still starting
	// what follows them (see Summary.FollowUp). Guarded by mu.
	followUps map[int64]int
}

// followUp marks the source as starting what follows a run that is ending,
// from before the run stops reading as active, and returns the call that
// ends the mark once that has started. It holds no lock past its own.
func (s *Store) followUp(sourceID int64) func() {
	s.mu.Lock()
	if s.followUps == nil {
		s.followUps = map[int64]int{}
	}
	s.followUps[sourceID]++
	s.mu.Unlock()
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.followUps[sourceID]--; s.followUps[sourceID] <= 0 {
			delete(s.followUps, sourceID)
		}
	}
}

// followingUp reports whether a run of the source ended and is still
// starting what follows it.
func (s *Store) followingUp(sourceID int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.followUps[sourceID] > 0
}

// NewStore returns a store over db.
func NewStore(db *sqlutil.DB) *Store {
	return &Store{db: db, now: time.Now, runs: map[int64]*activeRun{}, locks: map[int64]*sync.Mutex{}}
}

func (s *Store) stamp() string {
	return s.now().UTC().Format(stampFormat)
}

// lock serializes what changes a source's index from outside a run: starting
// a run and applying changed settings.
func (s *Store) lock(sourceID int64) func() {
	s.mu.Lock()
	lock := s.locks[sourceID]
	if lock == nil {
		lock = &sync.Mutex{}
		s.locks[sourceID] = lock
	}
	s.mu.Unlock()
	lock.Lock()
	return lock.Unlock
}

type stateRow struct {
	key             string
	depth           int
	lastCompleteAt  sql.NullString
	lastAttemptAt   sql.NullString
	stopReason      sql.NullString
	refreshAccepted sql.NullBool
	pendingCheck    sql.NullString
	runKind         sql.NullString
	runPath         sql.NullString
	runRecursive    bool
	runStartedAt    sql.NullString
}

type querier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func readState(ctx context.Context, db querier, sourceID int64) (stateRow, bool, error) {
	var row stateRow
	err := db.QueryRowContext(ctx, `
		SELECT scope_key, scan_depth, last_complete_at, last_attempt_at, stop_reason, refresh_accepted,
			pending_check_reason, run_kind, run_path, run_recursive, run_started_at
		FROM openlist_index_state WHERE file_source_id = ?`, sourceID).
		Scan(&row.key, &row.depth, &row.lastCompleteAt, &row.lastAttemptAt, &row.stopReason, &row.refreshAccepted,
			&row.pendingCheck, &row.runKind, &row.runPath, &row.runRecursive, &row.runStartedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return stateRow{}, false, nil
	}
	return row, err == nil, err
}

// current reads the source's state when its rows were read under scope.
func (s *Store) current(ctx context.Context, scope Scope) (stateRow, bool, error) {
	row, ok, err := readState(ctx, s.db, scope.SourceID)
	if err != nil || !ok || row.key != scope.Key {
		return stateRow{}, false, err
	}
	return row, true, nil
}

func nullable(value sql.NullString) *string {
	if !value.Valid {
		return nil
	}
	text := value.String
	return &text
}

// Summary reads a source's index at a glance. An index read under other
// settings reads as none.
func (s *Store) Summary(ctx context.Context, scope Scope) (Summary, error) {
	scope = scope.normalized()
	summary := Summary{Status: IndexNone, Running: s.Active(scope.SourceID), FollowUp: s.followingUp(scope.SourceID)}
	row, ok, err := s.current(ctx, scope)
	if err != nil || !ok {
		return summary, err
	}
	summary.LastCompleteAt, summary.LastAttemptAt, summary.StopReason = nullable(row.lastCompleteAt), nullable(row.lastAttemptAt), nullable(row.stopReason)
	status, counts, err := s.status(ctx, scope)
	if err != nil {
		return Summary{}, err
	}
	summary.Status, summary.Dirs = status, counts
	err = s.db.QueryRowContext(ctx, `SELECT COUNT(DISTINCT code) FROM openlist_index_work WHERE file_source_id = ?`, scope.SourceID).Scan(&summary.Works)
	return summary, err
}

// status decides whether an index is none, partial, or complete.
func (s *Store) status(ctx context.Context, scope Scope) (string, DirCounts, error) {
	var counts DirCounts
	rows, err := s.db.QueryContext(ctx, `SELECT status, COUNT(*) FROM openlist_index_dir WHERE file_source_id = ? GROUP BY status`, scope.SourceID)
	if err != nil {
		return "", counts, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var status string
		var count int64
		if err := rows.Scan(&status, &count); err != nil {
			return "", counts, err
		}
		switch status {
		case DirListed:
			counts.Listed = count
		case DirFailed:
			counts.Failed = count
		default:
			counts.Pending += count
		}
	}
	if err := rows.Err(); err != nil {
		return "", counts, err
	}
	var rootListedAt sql.NullString
	err = s.db.QueryRowContext(ctx, `SELECT listed_at FROM openlist_index_dir WHERE file_source_id = ? AND path = ?`, scope.SourceID, scope.Root).Scan(&rootListedAt)
	switch {
	case errors.Is(err, sql.ErrNoRows) || (err == nil && !rootListedAt.Valid):
		return IndexNone, counts, nil
	case err != nil:
		return "", counts, err
	case counts.Pending+counts.Failed > 0:
		return IndexPartial, counts, nil
	default:
		return IndexComplete, counts, nil
	}
}

// State reads a source's index with its active run.
func (s *Store) State(ctx context.Context, scope Scope) (State, error) {
	scope = scope.normalized()
	summary, err := s.Summary(ctx, scope)
	if err != nil {
		return State{}, err
	}
	state := State{Summary: summary, SourceID: scope.SourceID, RootPath: scope.Root, ScanDepth: scope.Depth, Run: s.progress(scope.SourceID)}
	row, ok, err := s.current(ctx, scope)
	if err != nil {
		return State{}, err
	}
	if ok && row.refreshAccepted.Valid {
		accepted := row.refreshAccepted.Bool
		state.RefreshBypassesServerCache = &accepted
	}
	return state, nil
}

// LookupCode finds the work folder of a code, the first by path when several
// carry it. complete reports whether the index can say a code it lacks is
// absent.
func (s *Store) LookupCode(ctx context.Context, scope Scope, code string) (folder WorkFolder, found, complete bool, err error) {
	scope = scope.normalized()
	if _, ok, err := s.current(ctx, scope); err != nil || !ok {
		return WorkFolder{}, false, false, err
	}
	code = workcode.NormalizeCatalog(code)
	if code != "" {
		folder, found, err = s.scanFolder(s.db.QueryRowContext(ctx, `
			SELECT code, name, path, modified_at FROM openlist_index_work
			WHERE file_source_id = ? AND code = ? ORDER BY path LIMIT 1`, scope.SourceID, code))
		if err != nil || found {
			return folder, found, true, err
		}
	}
	status, _, err := s.status(ctx, scope)
	return WorkFolder{}, false, status == IndexComplete, err
}

// LookupID finds the work folder of a work id (see WorkID).
func (s *Store) LookupID(ctx context.Context, scope Scope, id int64) (WorkFolder, bool, error) {
	scope = scope.normalized()
	if _, ok, err := s.current(ctx, scope); err != nil || !ok {
		return WorkFolder{}, false, err
	}
	return s.scanFolder(s.db.QueryRowContext(ctx, `
		SELECT code, name, path, modified_at FROM openlist_index_work
		WHERE file_source_id = ? AND remote_id = ? ORDER BY code, path LIMIT 1`, scope.SourceID, id))
}

func (s *Store) scanFolder(row *sql.Row) (WorkFolder, bool, error) {
	var folder WorkFolder
	var modified sql.NullString
	err := row.Scan(&folder.Code, &folder.Name, &folder.Path, &modified)
	if errors.Is(err, sql.ErrNoRows) {
		return WorkFolder{}, false, nil
	}
	if err != nil {
		return WorkFolder{}, false, err
	}
	folder.Modified = parseStamp(modified)
	return folder, true, nil
}

func parseStamp(value sql.NullString) time.Time {
	if !value.Valid {
		return time.Time{}
	}
	parsed, _ := time.Parse(time.RFC3339Nano, value.String)
	return parsed
}

// Works is a query with one row per code the index holds, for the first work
// folder by path that carries it, in the columns code, name, path, and
// modified_at. It lets another package's statement match and order a
// source's works without naming the index's tables. found is false while the
// index was read under other settings, so it lists nothing.
func (s *Store) Works(ctx context.Context, scope Scope) (query string, args []any, found bool, err error) {
	scope = scope.normalized()
	if _, ok, err := s.current(ctx, scope); err != nil || !ok {
		return "", nil, false, err
	}
	return `SELECT work.code AS code, work.name AS name, work.path AS path, work.modified_at AS modified_at
		FROM openlist_index_work AS work
		WHERE work.file_source_id = ? AND work.path = (
			SELECT MIN(other.path) FROM openlist_index_work AS other
			WHERE other.file_source_id = work.file_source_id AND other.code = work.code)`, []any{scope.SourceID}, true, nil
}

// DropWork forgets a work folder the server no longer has and marks its
// parent folder pending, so the index is not complete until it is listed
// again. It returns that parent folder, or "" when the index did not hold the
// work folder.
func (s *Store) DropWork(ctx context.Context, scope Scope, folderPath string) (string, error) {
	scope = scope.normalized()
	if _, ok, err := s.current(ctx, scope); err != nil || !ok {
		return "", err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback() }()
	var parent string
	err = tx.QueryRowContext(ctx, `DELETE FROM openlist_index_work WHERE file_source_id = ? AND path = ? RETURNING parent_path`,
		scope.SourceID, CleanPath(folderPath)).Scan(&parent)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE openlist_index_dir SET status = ?, error_kind = NULL
		WHERE file_source_id = ? AND path = ?`, DirPending, scope.SourceID, parent); err != nil {
		return "", err
	}
	return parent, tx.Commit()
}

// subtreeRange is the condition that a path column lies in the subtree of a
// folder, the folder included. Paths compare as bytes, and '0' follows '/',
// so the folder's descendants are the paths from "dir/" up to "dir0".
func subtreeRange(column, dir string) (string, []any) {
	if dir == "/" {
		return "1 = 1", nil
	}
	return "(" + column + " = ? OR (" + column + " >= ? AND " + column + " < ?))", []any{dir, dir + "/", dir + "0"}
}

// childPrefix is what the paths below a folder start with.
func childPrefix(dir string) string {
	if dir == "/" {
		return "/"
	}
	return dir + "/"
}

// Dir reads a folder of the index and its child folders, by name. The root
// of an index never listed reads as a pending folder.
func (s *Store) Dir(ctx context.Context, scope Scope, dirPath string) (Dir, []Dir, error) {
	scope = scope.normalized()
	dirPath = CleanPath(dirPath)
	_, ok, err := s.current(ctx, scope)
	if err != nil {
		return Dir{}, nil, err
	}
	running := s.runningPath(scope.SourceID)
	if !ok {
		if dirPath != scope.Root {
			return Dir{}, nil, ErrDirNotIndexed
		}
		return Dir{Path: scope.Root, Name: path.Base(scope.Root), Status: DirPending, Running: running == scope.Root}, []Dir{}, nil
	}
	dir, found, err := s.readDir(ctx, scope, dirPath)
	if err != nil {
		return Dir{}, nil, err
	}
	if !found {
		if dirPath != scope.Root {
			return Dir{}, nil, ErrDirNotIndexed
		}
		dir = Dir{Path: scope.Root, Name: path.Base(scope.Root), Status: DirPending}
	}
	children, err := s.childDirs(ctx, scope, dirPath)
	if err != nil {
		return Dir{}, nil, err
	}
	if err := s.countSubtrees(ctx, scope, &dir, children); err != nil {
		return Dir{}, nil, err
	}
	dir.Running = running == dir.Path
	for index := range children {
		children[index].Running = running == children[index].Path
	}
	return dir, children, nil
}

const dirColumns = `path, depth, status, error_kind, listed_at, attempted_at, dir_count, work_count`

func scanDir(scope Scope, scan func(...any) error) (Dir, error) {
	var dir Dir
	var errorKind, listedAt, attemptedAt sql.NullString
	if err := scan(&dir.Path, &dir.Depth, &dir.Status, &errorKind, &listedAt, &attemptedAt, &dir.DirCount, &dir.WorkCount); err != nil {
		return Dir{}, err
	}
	dir.Name = path.Base(dir.Path)
	dir.ErrorKind, dir.ListedAt, dir.AttemptedAt = nullable(errorKind), nullable(listedAt), nullable(attemptedAt)
	dir.Expandable = dir.DirCount > 0 && dir.Depth+1 < scope.Depth
	return dir, nil
}

func (s *Store) readDir(ctx context.Context, scope Scope, dirPath string) (Dir, bool, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+dirColumns+` FROM openlist_index_dir WHERE file_source_id = ? AND path = ?`, scope.SourceID, dirPath)
	dir, err := scanDir(scope, row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return Dir{}, false, nil
	}
	return dir, err == nil, err
}

func (s *Store) hasDir(ctx context.Context, sourceID int64, dirPath string) (bool, error) {
	var one int
	err := s.db.QueryRowContext(ctx, `SELECT 1 FROM openlist_index_dir WHERE file_source_id = ? AND path = ?`, sourceID, dirPath).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

func (s *Store) childDirs(ctx context.Context, scope Scope, dirPath string) ([]Dir, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+dirColumns+` FROM openlist_index_dir
		WHERE file_source_id = ? AND parent_path = ? ORDER BY path`, scope.SourceID, dirPath)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	children := []Dir{}
	for rows.Next() {
		child, err := scanDir(scope, rows.Scan)
		if err != nil {
			return nil, err
		}
		children = append(children, child)
	}
	return children, rows.Err()
}

// countSubtrees counts the subtree of a folder and of each of its children in
// one pass over the folder's subtree, assigning each row below a child to it.
func (s *Store) countSubtrees(ctx context.Context, scope Scope, dir *Dir, children []Dir) error {
	prefix := childPrefix(dir.Path)
	byChild := map[string]*SubtreeCounts{}
	for index := range children {
		byChild[children[index].Path] = &children[index].Subtree
	}
	owner := func(rowPath string) *SubtreeCounts {
		if !strings.HasPrefix(rowPath, prefix) {
			return nil
		}
		rest := rowPath[len(prefix):]
		if slash := strings.IndexByte(rest, '/'); slash >= 0 {
			rest = rest[:slash]
		}
		return byChild[prefix+rest]
	}
	count := func(counts *SubtreeCounts, status string) {
		switch status {
		case DirPending:
			counts.Pending++
		case DirFailed:
			counts.Failed++
		}
	}
	condition, args := subtreeRange("path", dir.Path)
	rows, err := s.db.QueryContext(ctx, `SELECT path, status FROM openlist_index_dir WHERE file_source_id = ? AND `+condition,
		append([]any{scope.SourceID}, args...)...)
	if err != nil {
		return err
	}
	for rows.Next() {
		var rowPath, status string
		if err := rows.Scan(&rowPath, &status); err != nil {
			_ = rows.Close()
			return err
		}
		count(&dir.Subtree, status)
		if rowPath != dir.Path {
			if counts := owner(rowPath); counts != nil {
				count(counts, status)
			}
		}
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	rows, err = s.db.QueryContext(ctx, `SELECT path FROM openlist_index_work WHERE file_source_id = ? AND `+condition,
		append([]any{scope.SourceID}, args...)...)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var rowPath string
		if err := rows.Scan(&rowPath); err != nil {
			return err
		}
		dir.Subtree.Works++
		if counts := owner(rowPath); counts != nil {
			counts.Works++
		}
	}
	return rows.Err()
}

// DirWorks lists a page of the work folders directly in a folder, by name,
// and how many there are.
func (s *Store) DirWorks(ctx context.Context, scope Scope, dirPath string, offset, limit int) ([]IndexedWork, int, error) {
	scope = scope.normalized()
	dirPath = CleanPath(dirPath)
	_, ok, err := s.current(ctx, scope)
	if err != nil {
		return nil, 0, err
	}
	if ok {
		if _, found, err := s.readDir(ctx, scope, dirPath); err != nil {
			return nil, 0, err
		} else if !found {
			ok = false
		}
	}
	if !ok {
		if dirPath != scope.Root {
			return nil, 0, ErrDirNotIndexed
		}
		return []IndexedWork{}, 0, nil
	}
	var total int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM openlist_index_work WHERE file_source_id = ? AND parent_path = ?`,
		scope.SourceID, dirPath).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT code, name, path, modified_at FROM openlist_index_work
		WHERE file_source_id = ? AND parent_path = ? ORDER BY name, path LIMIT ? OFFSET ?`, scope.SourceID, dirPath, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()
	works := []IndexedWork{}
	for rows.Next() {
		var work IndexedWork
		var modified sql.NullString
		if err := rows.Scan(&work.Code, &work.Name, &work.Path, &modified); err != nil {
			return nil, 0, err
		}
		work.ModifiedAt = nullable(modified)
		works = append(works, work)
	}
	return works, total, rows.Err()
}
