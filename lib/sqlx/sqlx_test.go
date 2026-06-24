package sqlx_test

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"io"
	"sync"
	"testing"

	"github.com/scyna/impl/lib/sqlx"
)

// ---- Fake driver database/sql (CHỈ trong test) ----

func init() { sql.Register("sqlx_fake", fakeDriver{}) }

type fakeDriver struct{}

func (fakeDriver) Open(string) (driver.Conn, error) { return &fakeConn{}, nil }

type fakeConn struct{}

func (c *fakeConn) Prepare(query string) (driver.Stmt, error) { return &fakeStmt{}, nil }
func (c *fakeConn) Close() error                              { return nil }
func (c *fakeConn) Begin() (driver.Tx, error)                 { return fakeTx{}, nil }

type fakeStmt struct{}

func (s *fakeStmt) Close() error  { return nil }
func (s *fakeStmt) NumInput() int { return -1 } // -1 = bỏ kiểm số tham số
func (s *fakeStmt) Exec(args []driver.Value) (driver.Result, error) {
	return fakeResult{}, nil
}
func (s *fakeStmt) Query(args []driver.Value) (driver.Rows, error) {
	return &fakeRows{}, nil
}

type fakeResult struct{}

func (fakeResult) LastInsertId() (int64, error) { return 7, nil }
func (fakeResult) RowsAffected() (int64, error) { return 1, nil }

type fakeRows struct{ done bool }

func (r *fakeRows) Columns() []string { return []string{"n"} }
func (r *fakeRows) Close() error      { return nil }
func (r *fakeRows) Next(dest []driver.Value) error {
	if r.done {
		return io.EOF
	}
	r.done = true
	dest[0] = int64(1)
	return nil
}

type fakeTx struct{}

func (fakeTx) Commit() error   { return nil }
func (fakeTx) Rollback() error { return nil }

// ---- Tests ----

func collect() (sqlx.Observer, *[]sqlx.QueryInfo, *sync.Mutex) {
	var mu sync.Mutex
	infos := &[]sqlx.QueryInfo{}
	obs := sqlx.ObserverFunc(func(q sqlx.QueryInfo) {
		mu.Lock()
		*infos = append(*infos, q)
		mu.Unlock()
	})
	return obs, infos, &mu
}

func TestObservedLifecycle(t *testing.T) {
	obs, infos, _ := collect()
	db, err := sqlx.Open("sqlx_fake", "dsn", obs)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()

	res, err := db.ExecContext(ctx, "INSERT INTO t VALUES(?)", 1)
	if err != nil {
		t.Fatal(err)
	}
	if n, _ := res.RowsAffected(); n != 1 {
		t.Fatalf("want 1 row affected, got %d", n)
	}

	rows, err := db.QueryContext(ctx, "SELECT n FROM t")
	if err != nil {
		t.Fatal(err)
	}
	rows.Close()

	_ = db.QueryRowContext(ctx, "SELECT 1")

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx, "UPDATE t SET n=?", 2); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	// Kiểm các method được quan sát theo thứ tự.
	wantMethods := []string{"Exec", "Query", "QueryRow", "Begin", "Exec", "Commit"}
	if len(*infos) != len(wantMethods) {
		t.Fatalf("want %d observations, got %d (%+v)", len(wantMethods), len(*infos), *infos)
	}
	for i, m := range wantMethods {
		if (*infos)[i].Method != m {
			t.Fatalf("obs[%d].Method=%s want %s", i, (*infos)[i].Method, m)
		}
	}
	// Exec đầu: 1 arg, rows=1, driver đúng, KHÔNG ghi giá trị args (mặc định).
	first := (*infos)[0]
	if first.Args != 1 || first.RowsAffected != 1 || first.Driver != "sqlx_fake" {
		t.Fatalf("exec info sai: %+v", first)
	}
	if first.ArgValues != nil {
		t.Fatalf("mặc định KHÔNG được ghi giá trị args, got %+v", first.ArgValues)
	}
}

func TestWithArgsRecordsValues(t *testing.T) {
	obs, infos, _ := collect()
	db, err := sqlx.Open("sqlx_fake", "dsn", obs, sqlx.WithArgs())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	if _, err := db.ExecContext(context.Background(), "INSERT INTO t VALUES(?)", 42); err != nil {
		t.Fatal(err)
	}
	if len(*infos) != 1 || len((*infos)[0].ArgValues) != 1 {
		t.Fatalf("WithArgs phải ghi 1 giá trị, got %+v", *infos)
	}
}
