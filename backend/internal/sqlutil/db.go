package sqlutil

import (
	"context"
	"database/sql"
	"errors"
)

// readPool names the embedded reader pool so that DB promotes its query
// methods without exporting the pool itself as a field.
type readPool = sql.DB

// DB routes database work between a writer pool and a reader pool. SQLite
// admits one writer at a time, so a writer waiting for the write lock occupies
// only a writer connection while reads keep their own connections.
//
// Exec, Begin, BeginTx, and Conn use the writer pool; a read-only transaction
// and every query method use the readers. A statement that writes outside a
// transaction must therefore use Exec or Writer, never a query method.
//
// A DB with a WriteGate lets the waiting writes ask for the writer in the
// order the gate decides, by the priority their context carries; its writer
// pool must open connections through GatedConnector with the same gate, which
// tells the gate when a write gives the connection back.
type DB struct {
	*readPool
	writer *sql.DB
	gate   *WriteGate
}

// NewDB routes writes to writer and reads to readers.
func NewDB(readers, writer *sql.DB) *DB {
	return &DB{readPool: readers, writer: writer}
}

// NewGatedDB routes writes to writer, in the order gate decides, and reads to
// readers. writer must open its connections through GatedConnector with gate.
func NewGatedDB(readers, writer *sql.DB, gate *WriteGate) *DB {
	return &DB{readPool: readers, writer: writer, gate: gate}
}

// SharedDB routes reads and writes to one pool, for databases such as
// in-memory ones whose connections cannot be split.
func SharedDB(pool *sql.DB) *DB {
	return NewDB(pool, pool)
}

// Readers returns the pool that serves queries and read-only transactions.
func (db *DB) Readers() *sql.DB { return db.readPool }

// Writer returns the pool that serves writes. Use it for a statement that
// writes through a query method, such as INSERT ... RETURNING outside a
// transaction.
func (db *DB) Writer() *sql.DB { return db.writer }

// WriterStats returns the writer pool's statistics. With a gate, the writes
// wait at the gate before they ask the pool, so its waits replace the pool's.
func (db *DB) WriterStats() sql.DBStats {
	stats := db.writer.Stats()
	if db.gate != nil {
		stats.WaitCount, stats.WaitDuration = db.gate.stats()
	}
	return stats
}

func (db *DB) Exec(query string, args ...any) (sql.Result, error) {
	return db.ExecContext(context.Background(), query, args...)
}

func (db *DB) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	pass, err := db.gate.acquire(ctx)
	if err != nil {
		return nil, err
	}
	// The connection's return usually ends the pass; this ends it when the
	// statement never got the connection.
	defer db.gate.release(pass)
	return db.writer.ExecContext(ctx, query, args...)
}

// ErrWriterBusy reports that TryExecContext found another write holding or
// waiting for the writer.
var ErrWriterBusy = errors.New("database writer is busy")

// TryExecContext runs a write only when no other write holds or waits for the
// writer, and otherwise returns ErrWriterBusy at once. It is for best-effort
// writes that must never wait behind another, such as one a read request
// makes on the side. Without a gate it cannot tell, so it is ExecContext and
// ctx alone bounds the wait.
func (db *DB) TryExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	pass, ok := db.gate.tryAcquire()
	if !ok {
		return nil, ErrWriterBusy
	}
	defer db.gate.release(pass)
	return db.writer.ExecContext(ctx, query, args...)
}

func (db *DB) Begin() (*sql.Tx, error) {
	return db.BeginTx(context.Background(), nil)
}

// BeginTx starts a read-only transaction on the readers and any other
// transaction on the writer.
func (db *DB) BeginTx(ctx context.Context, opts *sql.TxOptions) (*sql.Tx, error) {
	if opts != nil && opts.ReadOnly {
		return db.readPool.BeginTx(ctx, opts)
	}
	pass, err := db.gate.acquire(ctx)
	if err != nil {
		return nil, err
	}
	// The pass lasts until the transaction gives the connection back.
	tx, err := db.writer.BeginTx(ctx, opts)
	if err != nil {
		db.gate.release(pass)
	}
	return tx, err
}

// Conn leases a writer connection, because callers lease a connection to
// change its session state around maintenance writes.
func (db *DB) Conn(ctx context.Context) (*sql.Conn, error) {
	pass, err := db.gate.acquire(ctx)
	if err != nil {
		return nil, err
	}
	// The pass lasts until the lease ends.
	conn, err := db.writer.Conn(ctx)
	if err != nil {
		db.gate.release(pass)
	}
	return conn, err
}

// Close closes both pools.
func (db *DB) Close() error {
	if db.writer == db.readPool {
		return db.writer.Close()
	}
	return errors.Join(db.writer.Close(), db.readPool.Close())
}
