package storage

import (
	"context"
	"database/sql"
	"log/slog"
	"sync"
	"time"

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
		go w.watch(ctx)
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
