package sqlutil

import (
	"context"
	"database/sql/driver"
	"errors"
)

// GatedConnector opens writer connections that end the gate's pass whenever
// database/sql takes the connection back, after a statement, a transaction, or
// a leased connection ends.
func GatedConnector(drv driver.Driver, dsn string, gate *WriteGate) driver.Connector {
	return &gatedConnector{drv: drv, dsn: dsn, gate: gate}
}

type gatedConnector struct {
	drv  driver.Driver
	dsn  string
	gate *WriteGate
}

func (c *gatedConnector) Connect(ctx context.Context) (driver.Conn, error) {
	inner, err := c.drv.Open(c.dsn)
	if err != nil {
		return nil, err
	}
	conn, ok := newGatedConn(inner, c.gate)
	if !ok {
		_ = inner.Close()
		return nil, errors.New("sqlite driver connection lacks a context method the writer needs")
	}
	return conn, nil
}

func (c *gatedConnector) Driver() driver.Driver { return c.drv }

type gatedDriverConn interface {
	driver.Conn
	driver.ConnBeginTx
	driver.ConnPrepareContext
	driver.ExecerContext
	driver.QueryerContext
	driver.Pinger
	driver.SessionResetter
	driver.Validator
}

type gatedConn struct {
	inner gatedDriverConn
	gate  *WriteGate
	// pass is the gate pass of the write using the connection.
	pass uint64
}

func newGatedConn(inner driver.Conn, gate *WriteGate) (*gatedConn, bool) {
	full, ok := inner.(gatedDriverConn)
	if !ok {
		return nil, false
	}
	return &gatedConn{inner: full, gate: gate}, true
}

// claim records the pass of the write now using the connection: only the
// write holding the pass asks the pool for it.
func (c *gatedConn) claim() {
	if pass := c.gate.current(); pass != 0 {
		c.pass = pass
	}
}

func (c *gatedConn) Prepare(query string) (driver.Stmt, error) {
	c.claim()
	return c.inner.Prepare(query)
}

func (c *gatedConn) PrepareContext(ctx context.Context, query string) (driver.Stmt, error) {
	c.claim()
	return c.inner.PrepareContext(ctx, query)
}

// Begin is part of driver.Conn; database/sql uses BeginTx.
func (c *gatedConn) Begin() (driver.Tx, error) {
	c.claim()
	return c.inner.Begin()
}

func (c *gatedConn) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	c.claim()
	return c.inner.BeginTx(ctx, opts)
}

func (c *gatedConn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	c.claim()
	return c.inner.ExecContext(ctx, query, args)
}

func (c *gatedConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	c.claim()
	return c.inner.QueryContext(ctx, query, args)
}

func (c *gatedConn) Ping(ctx context.Context) error { return c.inner.Ping(ctx) }

func (c *gatedConn) ResetSession(ctx context.Context) error {
	c.claim()
	return c.inner.ResetSession(ctx)
}

// IsValid runs as database/sql takes the connection back from the write that
// held the pass, so the next waiting write may ask for it.
func (c *gatedConn) IsValid() bool {
	valid := c.inner.IsValid()
	c.gate.release(c.gate.current())
	return valid
}

// Close also ends the pass of a write whose connection is discarded instead
// of returned, such as one marked bad.
func (c *gatedConn) Close() error {
	c.gate.release(c.pass)
	return c.inner.Close()
}
