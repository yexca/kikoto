package storage

import (
	"context"
	"database/sql"
	"log/slog"
	"sync"
	"time"

	"github.com/yexca/kikoto/backend/internal/panicguard"
	"github.com/yexca/kikoto/backend/internal/sqlutil"
)

// DefaultCommitWatchInterval is how often a CommitWatcher reads the database's
// data version while anyone listens.
const DefaultCommitWatchInterval = time.Second

// CommitWatcher tells its listeners that a write may have changed the database.
// While at least one listener is subscribed it holds one query-only connection
// of its own, never one of the reader pool's, and reads SQLite's data_version
// on it each interval: the value changes when any other connection commits, so
// an idle database costs one pragma per interval. With no listener it holds no
// connection. An in-memory database has no file another connection could
// open, so it signals every interval instead.
type CommitWatcher struct {
	db       *sqlutil.DB
	interval time.Duration

	mu        sync.Mutex
	listeners map[uint64]chan struct{}
	next      uint64
	stop      context.CancelFunc
}

// NewCommitWatcher watches db; an interval of zero or less uses
// DefaultCommitWatchInterval.
func NewCommitWatcher(db *sqlutil.DB, interval time.Duration) *CommitWatcher {
	if interval <= 0 {
		interval = DefaultCommitWatchInterval
	}
	return &CommitWatcher{db: db, interval: interval, listeners: map[uint64]chan struct{}{}}
}

// Subscribe returns a channel that receives a value after a commit, holding at
// most one undelivered value however many commits pass, and a function that
// ends the subscription. The first subscriber starts the watch and the last to
// leave stops it. A watch signals once when it starts, since it cannot tell
// what was committed while it opened.
func (w *CommitWatcher) Subscribe() (<-chan struct{}, func()) {
	changes := make(chan struct{}, 1)
	w.mu.Lock()
	defer w.mu.Unlock()
	id := w.next
	w.next++
	w.listeners[id] = changes
	if w.stop == nil {
		ctx, cancel := context.WithCancel(context.Background())
		w.stop = cancel
		go panicguard.Loop(ctx, "database commit watch", w.watch)
	}
	var once sync.Once
	return changes, func() {
		once.Do(func() {
			w.mu.Lock()
			defer w.mu.Unlock()
			delete(w.listeners, id)
			if len(w.listeners) == 0 && w.stop != nil {
				w.stop()
				w.stop = nil
			}
		})
	}
}

func (w *CommitWatcher) broadcast() {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, changes := range w.listeners {
		select {
		case changes <- struct{}{}:
		default:
		}
	}
}

func (w *CommitWatcher) watch(ctx context.Context) {
	conn, err := w.open(ctx)
	if err != nil && ctx.Err() == nil {
		slog.Warn("database commit watch reads on a timer instead", "error", err)
	}
	if conn != nil {
		defer func() { _ = conn.Close() }()
	}
	version, err := dataVersion(ctx, conn)
	// A commit between a subscription and the first read above is in that
	// read, so the subscribers that waited for it are told once.
	w.broadcast()
	ticker := time.NewTicker(w.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		if conn == nil {
			w.broadcast()
			continue
		}
		next, nextErr := dataVersion(ctx, conn)
		if ctx.Err() != nil {
			return
		}
		// A failed read cannot tell whether anything changed, so it reports a change.
		if nextErr != nil || err != nil || next != version {
			w.broadcast()
		}
		version, err = next, nextErr
	}
}

// StampWatcher narrows a CommitWatcher to the commits its listeners care
// about. A stamp is a cheap read that changes whenever what the listeners
// show would; after commits the watcher reads it at most once per spacing,
// however many listeners there are, and signals them only when the stamp
// changed or could not be read. While commits keep coming without a change,
// it still signals once per fallback period, which bounds how long a change
// the stamp does not see waits. With no listener it reads nothing.
type StampWatcher struct {
	commits  *CommitWatcher
	read     func(context.Context) (string, error)
	spacing  time.Duration
	fallback time.Duration

	mu        sync.Mutex
	listeners map[uint64]chan struct{}
	next      uint64
	stop      context.CancelFunc
}

// NewStampWatcher watches the stamp read returns after the commits that
// commits reports.
func NewStampWatcher(commits *CommitWatcher, read func(context.Context) (string, error), spacing, fallback time.Duration) *StampWatcher {
	return &StampWatcher{commits: commits, read: read, spacing: spacing, fallback: fallback, listeners: map[uint64]chan struct{}{}}
}

// Subscribe returns a channel that receives a value after the stamp changes,
// holding at most one undelivered value, and a function that ends the
// subscription. A watch signals once after it reads its first stamp, since a
// change committed while it started is already in that stamp.
func (w *StampWatcher) Subscribe() (<-chan struct{}, func()) {
	changes := make(chan struct{}, 1)
	w.mu.Lock()
	defer w.mu.Unlock()
	id := w.next
	w.next++
	w.listeners[id] = changes
	if w.stop == nil {
		ctx, cancel := context.WithCancel(context.Background())
		w.stop = cancel
		go panicguard.Loop(ctx, "database stamp watch", w.watch)
	}
	var once sync.Once
	return changes, func() {
		once.Do(func() {
			w.mu.Lock()
			defer w.mu.Unlock()
			delete(w.listeners, id)
			if len(w.listeners) == 0 && w.stop != nil {
				w.stop()
				w.stop = nil
			}
		})
	}
}

func (w *StampWatcher) broadcast() {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, changes := range w.listeners {
		select {
		case changes <- struct{}{}:
		default:
		}
	}
}

func (w *StampWatcher) watch(ctx context.Context) {
	// Subscribing first means a commit made while the first stamp is read is
	// still seen afterwards.
	commits, unsubscribe := w.commits.Subscribe()
	defer unsubscribe()
	stamp, err := w.read(ctx)
	if ctx.Err() != nil {
		return
	}
	w.broadcast()
	lastRead, lastSignal := time.Now(), time.Now()
	var due <-chan time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case <-commits:
			if due == nil {
				due = time.After(max(0, w.spacing-time.Since(lastRead)))
			}
		case <-due:
			due = nil
			next, nextErr := w.read(ctx)
			lastRead = time.Now()
			if ctx.Err() != nil {
				return
			}
			// A failed read cannot tell whether anything changed, so it reports a change.
			if nextErr != nil || err != nil || next != stamp || time.Since(lastSignal) >= w.fallback {
				w.broadcast()
				lastSignal = time.Now()
			}
			stamp, err = next, nextErr
		}
	}
}

// open connects to the database's main file, or returns nil for a database
// with no file.
func (w *CommitWatcher) open(ctx context.Context) (*sql.DB, error) {
	var path string
	if err := w.db.QueryRowContext(ctx, `SELECT file FROM pragma_database_list WHERE name = 'main'`).Scan(&path); err != nil {
		return nil, err
	}
	if path == "" {
		return nil, nil
	}
	return openPool(sqliteDSN(path, true), 1)
}

func dataVersion(ctx context.Context, conn *sql.DB) (int64, error) {
	if conn == nil {
		return 0, nil
	}
	var version int64
	err := conn.QueryRowContext(ctx, `PRAGMA data_version`).Scan(&version)
	return version, err
}
