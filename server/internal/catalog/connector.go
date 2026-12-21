package catalog

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/mattn/go-sqlite3"

	"lumilio.dev/server/internal/catalog/vec1ext"
	"lumilio.dev/server/internal/kernel/id"
)

// connector hands database/sql a connection of one pool: the go-sqlite3
// driver of that pool, with that pool's ConnectHook (amendment 414). No driver
// name is registered, so nothing is left in the process-global registry.
type connector struct {
	drv *sqlite3.SQLiteDriver
	dsn string
}

func (c connector) Connect(ctx context.Context) (driver.Conn, error) { return c.drv.Open(c.dsn) }

func (c connector) Driver() driver.Driver { return c.drv }

// openPool opens a pool whose every connection runs hook after the DSN's own
// settings and has Vec1 loaded. No connection is made until the pool is first
// used.
func openPool(dsn string, hook func(*sqlite3.SQLiteConn) error, conns int) *sql.DB {
	vec1ext.Register()
	p := sql.OpenDB(connector{drv: &sqlite3.SQLiteDriver{ConnectHook: hook}, dsn: dsn})
	p.SetMaxOpenConns(conns)
	p.SetMaxIdleConns(conns)
	p.SetConnMaxLifetime(0)
	p.SetConnMaxIdleTime(0)
	return p
}

// dsn is a file URI for an absolute path and the driver's query parameters.
func dsn(path string, query url.Values) string {
	uriPath := filepath.ToSlash(filepath.Clean(path))
	if filepath.VolumeName(path) != "" && !strings.HasPrefix(uriPath, "/") {
		uriPath = "/" + uriPath
	}
	u := &url.URL{Scheme: "file", Path: uriPath}
	if len(query) != 0 {
		u.RawQuery = query.Encode()
	}
	return u.String()
}

func writerDSN(path string) string {
	return dsn(path, url.Values{
		"_busy_timeout": {"5000"},
		"_foreign_keys": {"on"},
		"_journal_mode": {"WAL"},
		"_synchronous":  {"NORMAL"},
		// BEGIN IMMEDIATE: a submission is one write transaction from its first statement.
		"_txlock": {"immediate"},
	})
}

func readerDSN(path string) string {
	return dsn(path, url.Values{
		"mode":          {"ro"},
		"_busy_timeout": {"5000"},
		"_foreign_keys": {"on"},
		"_query_only":   {"on"},
		"_synchronous":  {"NORMAL"},
	})
}

// dsnReadOnly is a read-only connection, immutable for a standalone copy that
// no one writes (it then creates no -wal or -shm).
func dsnReadOnly(path string, immutable bool) string {
	q := url.Values{"mode": {"ro"}, "_busy_timeout": {"5000"}}
	if immutable {
		q.Set("immutable", "1")
	}
	return dsn(path, q)
}

// txClock is what the schema functions of the write connection answer: the
// instant and the identifier source of the transaction the writer is running.
// Only the writer goroutine moves it and only statements of its transaction
// read it.
type txClock struct {
	micros atomic.Int64
	ids    id.Source
}

func (t *txClock) begin(now time.Time) { t.micros.Store(now.UnixMicro()) }

// writerHook is the policy of the write connection, set and verified on every
// connection (legacy: server/internal/catalog/db.go:137,174,663; amendments
// 235, 417), and the schema functions tx_now() and tx_new_id() (6.3).
func writerHook(tc *txClock) func(*sqlite3.SQLiteConn) error {
	return func(c *sqlite3.SQLiteConn) error {
		if _, err := c.Exec("PRAGMA temp_store = MEMORY", nil); err != nil {
			return fmt.Errorf("catalog: apply temp_store: %w", err)
		}
		if err := c.RegisterFunc("tx_now", func() int64 { return tc.micros.Load() }, false); err != nil {
			return fmt.Errorf("catalog: register tx_now: %w", err)
		}
		if err := c.RegisterFunc("tx_new_id", func() string { return tc.ids.New().String() }, false); err != nil {
			return fmt.Errorf("catalog: register tx_new_id: %w", err)
		}
		return verifyPolicy(c, false)
	}
}

// readerHook is the policy of a reader connection: the writer's, query-only.
func readerHook(c *sqlite3.SQLiteConn) error {
	if _, err := c.Exec("PRAGMA temp_store = MEMORY", nil); err != nil {
		return fmt.Errorf("catalog: apply temp_store: %w", err)
	}
	return verifyPolicy(c, true)
}

func verifyPolicy(c *sqlite3.SQLiteConn, reader bool) error {
	mode, err := pragmaValue(c, "journal_mode")
	if err != nil {
		return fmt.Errorf("catalog: read PRAGMA journal_mode: %w", err)
	}
	if mode != "wal" {
		return fmt.Errorf("catalog: journal_mode = %v, want wal", mode)
	}
	want := []struct {
		name string
		want int64
	}{
		{"foreign_keys", 1},
		{"synchronous", 1},
		{"busy_timeout", 5000},
		{"temp_store", 2},
		{"recursive_triggers", 0},
	}
	if reader {
		want = append(want, struct {
			name string
			want int64
		}{"query_only", 1})
	} else {
		// SQLite's default checkpoint threshold, set by no one (amendment 417).
		want = append(want, struct {
			name string
			want int64
		}{"wal_autocheckpoint", 1000})
	}
	for _, w := range want {
		got, err := pragmaValue(c, w.name)
		if err != nil {
			return fmt.Errorf("catalog: read PRAGMA %s: %w", w.name, err)
		}
		if got != w.want {
			return fmt.Errorf("catalog: PRAGMA %s = %v, want %d", w.name, got, w.want)
		}
	}
	return nil
}

// pragmaValue reads a single-value pragma on a raw connection.
func pragmaValue(c *sqlite3.SQLiteConn, name string) (any, error) {
	rows, err := c.Query("PRAGMA "+name, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	dest := make([]driver.Value, len(rows.Columns()))
	if err := rows.Next(dest); err != nil {
		return nil, err
	}
	if s, ok := dest[0].(string); ok {
		return strings.ToLower(s), nil
	}
	return dest[0], nil
}
