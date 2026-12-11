package connector

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/csv"
	"fmt"
	"io"
	"net"
	"net/url"
	"strconv"
	"time"

	mysqldriver "github.com/go-sql-driver/mysql"
	"github.com/google/uuid"
	_ "github.com/jackc/pgx/v5/stdlib" // registers the "pgx" database/sql driver
)

// sqlDialTimeout bounds how long a source connection attempt may take, so a
// misconfigured host fails the sync fast instead of hanging a worker.
const sqlDialTimeout = 15 * time.Second

// SQLAdapter pulls a table (or a custom query) from a relational source over
// database/sql and streams the result as CSV. It backs both the postgres and
// mysql connector types; only the DSN format and identifier quoting differ.
//
// The whole result is buffered in memory before it is handed on. That matches
// the dataset profiler, which loads the CSV into memory anyway; a streaming
// pull is a later optimization and does not change the storage or DB shape.
type SQLAdapter struct {
	typ Type
}

// NewSQLAdapter builds a SQL adapter for a postgres or mysql connector.
func NewSQLAdapter(t Type) *SQLAdapter { return &SQLAdapter{typ: t} }

// Fetch opens the source, runs the query, and returns the rows as a CSV reader.
func (a *SQLAdapter) Fetch(ctx context.Context, _ uuid.UUID, cfg SourceConfig, cred Credential) (io.ReadCloser, error) {
	driver, dsn, err := a.dsn(cfg, cred)
	if err != nil {
		return nil, err
	}
	db, err := sql.Open(driver, dsn)
	if err != nil {
		return nil, fmt.Errorf("connector: open %s: %w", a.typ, err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)

	pingCtx, cancel := context.WithTimeout(ctx, sqlDialTimeout)
	defer cancel()
	if err := db.PingContext(pingCtx); err != nil {
		return nil, fmt.Errorf("connector: connect %s: %w", a.typ, err)
	}

	query := buildQuery(a.typ, cfg)
	rows, err := db.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("connector: query %s: %w", a.typ, err)
	}
	defer rows.Close()

	cols, err := rows.Columns()
	if err != nil {
		return nil, fmt.Errorf("connector: columns: %w", err)
	}

	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	if err := w.Write(cols); err != nil {
		return nil, fmt.Errorf("connector: write header: %w", err)
	}

	raw := make([]sql.RawBytes, len(cols))
	dest := make([]any, len(cols))
	for i := range raw {
		dest[i] = &raw[i]
	}
	rec := make([]string, len(cols))
	for rows.Next() {
		if err := rows.Scan(dest...); err != nil {
			return nil, fmt.Errorf("connector: scan row: %w", err)
		}
		for i, b := range raw {
			if b == nil {
				rec[i] = "" // SQL NULL → empty cell, same as a missing value
			} else {
				rec[i] = string(b)
			}
		}
		if err := w.Write(rec); err != nil {
			return nil, fmt.Errorf("connector: write row: %w", err)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("connector: iterate rows: %w", err)
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return nil, fmt.Errorf("connector: flush csv: %w", err)
	}
	return io.NopCloser(bytes.NewReader(buf.Bytes())), nil
}

// dsn builds the database/sql driver name and connection string for the type.
func (a *SQLAdapter) dsn(cfg SourceConfig, cred Credential) (driver, dsn string, err error) {
	switch a.typ {
	case TypePostgres:
		sslmode := cfg.SSLMode
		if sslmode == "" {
			sslmode = "disable"
		}
		u := url.URL{
			Scheme:   "postgres",
			User:     url.UserPassword(cred.Username, cred.Password),
			Host:     hostPort(cfg.Host, cfg.Port, 5432),
			Path:     "/" + cfg.Database,
			RawQuery: "sslmode=" + url.QueryEscape(sslmode),
		}
		return "pgx", u.String(), nil
	case TypeMySQL:
		mc := mysqldriver.NewConfig()
		mc.User = cred.Username
		mc.Passwd = cred.Password
		mc.Net = "tcp"
		mc.Addr = hostPort(cfg.Host, cfg.Port, 3306)
		mc.DBName = cfg.Database
		return "mysql", mc.FormatDSN(), nil
	default:
		return "", "", fmt.Errorf("connector: %q is not a SQL source", a.typ)
	}
}

// hostPort joins host and port, substituting def when port is unset.
func hostPort(host string, port, def int) string {
	if port == 0 {
		port = def
	}
	return net.JoinHostPort(host, strconv.Itoa(port))
}

// buildQuery returns the SELECT run against the source. A caller-supplied Query
// wins; otherwise "SELECT * FROM [schema.]table" with quoted identifiers. The
// identifiers were validated to [A-Za-z0-9_] at save time, so quoting here only
// guards against reserved words, not injection.
func buildQuery(t Type, c SourceConfig) string {
	if c.Query != "" {
		return c.Query
	}
	tbl := quoteIdent(t, c.Table)
	if c.Schema != "" {
		tbl = quoteIdent(t, c.Schema) + "." + tbl
	}
	return "SELECT * FROM " + tbl
}

func quoteIdent(t Type, ident string) string {
	if t == TypeMySQL {
		return "`" + ident + "`"
	}
	return `"` + ident + `"`
}
