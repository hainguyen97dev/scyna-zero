// Package sqlx (3rd): wraps *sql.DB to LOG + TRACE every SQL statement (inspired by
// go-zero's core/stores/sqlx). Pure stdlib (database/sql), NO engine dependency — apps
// connect the Observer to engine log/trace sinks. Works with any database/sql driver
// (MySQL/Postgres/Oracle…).
//
// SAFE BY DEFAULT: does NOT log parameter values (prevents PII/secret leakage) — only
// logs the query text + parameter count. Enable value logging via WithArgs for debugging.
package sqlx

import (
	"context"
	"database/sql"
	"time"
)

// QueryInfo describes a single SQL execution for observability.
type QueryInfo struct {
	Driver       string        // driver name (mysql/postgres/…)
	Method       string        // Exec | Query | QueryRow | Begin | Commit | Rollback | Ping
	Query        string        // SQL query text (without argument values)
	Args         int           // number of parameters
	ArgValues    []any         // only set when WithArgs is enabled (default nil)
	Duration     time.Duration // execution time
	RowsAffected int64         // for Exec (if available), -1 if not applicable
	Err          error         // error, if any
}

// Observer receives a QueryInfo after each execution. Apps implement this to push to log/trace.
type Observer interface {
	Observe(QueryInfo)
}

// ObserverFunc allows an ordinary function to implement Observer.
type ObserverFunc func(QueryInfo)

func (f ObserverFunc) Observe(q QueryInfo) { f(q) }

type options struct {
	logArgs bool
}

// Option configures a DB.
type Option func(*options)

// WithArgs enables logging of parameter values in QueryInfo (off by default for security).
func WithArgs() Option { return func(o *options) { o.logArgs = true } }

// DB wraps *sql.DB with observability. Use it like database/sql — every call is measured and reported.
type DB struct {
	db     *sql.DB
	driver string
	obs    Observer
	opt    options
}

// Open opens a connection (sql.Open) then wraps it with observability. driverName is also used as the label.
func Open(driverName, dsn string, obs Observer, opts ...Option) (*DB, error) {
	raw, err := sql.Open(driverName, dsn)
	if err != nil {
		return nil, err
	}
	return Wrap(raw, driverName, obs, opts...), nil
}

// Wrap wraps an existing *sql.DB.
func Wrap(db *sql.DB, driverName string, obs Observer, opts ...Option) *DB {
	d := &DB{db: db, driver: driverName, obs: obs}
	for _, o := range opts {
		o(&d.opt)
	}
	return d
}

// Raw returns the underlying *sql.DB (for APIs not yet wrapped).
func (d *DB) Raw() *sql.DB { return d.db }

// Close closes the connection.
func (d *DB) Close() error { return d.db.Close() }

func (d *DB) observe(method, query string, args []any, start time.Time, rows int64, err error) {
	if d.obs == nil {
		return
	}
	info := QueryInfo{
		Driver:       d.driver,
		Method:       method,
		Query:        query,
		Args:         len(args),
		Duration:     time.Since(start),
		RowsAffected: rows,
		Err:          err,
	}
	if d.opt.logArgs {
		info.ArgValues = args
	}
	d.obs.Observe(info)
}

// ExecContext executes a statement that returns no rows (INSERT/UPDATE/DELETE/DDL).
func (d *DB) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	start := time.Now()
	res, err := d.db.ExecContext(ctx, query, args...)
	rows := int64(-1)
	if err == nil && res != nil {
		if n, e := res.RowsAffected(); e == nil {
			rows = n
		}
	}
	d.observe("Exec", query, args, start, rows, err)
	return res, err
}

// QueryContext executes a query that returns multiple rows.
func (d *DB) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	start := time.Now()
	rows, err := d.db.QueryContext(ctx, query, args...)
	d.observe("Query", query, args, start, -1, err)
	return rows, err
}

// QueryRowContext executes a query that returns a single row. The error is deferred to Scan
// (sql.Row holds the error until then), so only the query build time is measured here;
// use QueryContext if you need to observe the error immediately.
func (d *DB) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	start := time.Now()
	row := d.db.QueryRowContext(ctx, query, args...)
	d.observe("QueryRow", query, args, start, -1, nil)
	return row
}

// PingContext checks the connection.
func (d *DB) PingContext(ctx context.Context) error {
	start := time.Now()
	err := d.db.PingContext(ctx)
	d.observe("Ping", "", nil, start, -1, err)
	return err
}

// BeginTx starts an observed transaction.
func (d *DB) BeginTx(ctx context.Context, opts *sql.TxOptions) (*Tx, error) {
	start := time.Now()
	tx, err := d.db.BeginTx(ctx, opts)
	d.observe("Begin", "", nil, start, -1, err)
	if err != nil {
		return nil, err
	}
	return &Tx{tx: tx, parent: d}, nil
}

// Tx wraps *sql.Tx with the same observability mechanism.
type Tx struct {
	tx     *sql.Tx
	parent *DB
}

// Raw returns the underlying *sql.Tx.
func (t *Tx) Raw() *sql.Tx { return t.tx }

func (t *Tx) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	start := time.Now()
	res, err := t.tx.ExecContext(ctx, query, args...)
	rows := int64(-1)
	if err == nil && res != nil {
		if n, e := res.RowsAffected(); e == nil {
			rows = n
		}
	}
	t.parent.observe("Exec", query, args, start, rows, err)
	return res, err
}

func (t *Tx) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	start := time.Now()
	rows, err := t.tx.QueryContext(ctx, query, args...)
	t.parent.observe("Query", query, args, start, -1, err)
	return rows, err
}

func (t *Tx) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	start := time.Now()
	row := t.tx.QueryRowContext(ctx, query, args...)
	t.parent.observe("QueryRow", query, args, start, -1, nil)
	return row
}

func (t *Tx) Commit() error {
	start := time.Now()
	err := t.tx.Commit()
	t.parent.observe("Commit", "", nil, start, -1, err)
	return err
}

func (t *Tx) Rollback() error {
	start := time.Now()
	err := t.tx.Rollback()
	t.parent.observe("Rollback", "", nil, start, -1, err)
	return err
}
