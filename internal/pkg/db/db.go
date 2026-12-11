// Package db provides PostgreSQL access primitives for AIForge modules: a
// configured pgxpool wrapper, health check, and a transaction helper. It is
// the single place that imports pgx so modules depend on this package, not
// the driver directly. Migration tooling lives in the migrations/ folder and
// is driven by `make migrate-*` (golang-migrate CLI); this package does not
// run migrations.
package db

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Pool wraps a *pgxpool.Pool with the config used to create it.
type Pool struct {
	*pgxpool.Pool
	dsn string
}

// New constructs a connection pool against dsn. The pool is concurrency-safe
// and is the primary handle modules use for database access. Callers must
// Close the pool at shutdown.
func New(ctx context.Context, dsn string) (*Pool, error) {
	if dsn == "" {
		return nil, errors.New("db: empty DSN")
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("db: parse config: %w", err)
	}
	// Reasonable defaults for a control-plane pool; modules may tune later.
	cfg.MaxConns = 10
	cfg.MinConns = 1
	// docs/DEPLOY_VPS.md tells operators to point AIFORGE_DB_DSN at the managed
	// Postgres provider's POOLER endpoint (Neon/Supabase/RDS Proxy all front
	// with PgBouncer in transaction-pooling mode). pgx's default
	// QueryExecModeCacheStatement prepares statements on whichever physical
	// backend connection served that query, then replays the prepared-statement
	// name on a *different* pgx pool connection later — which the pooler may
	// route to a different backend that never saw the PREPARE, producing
	// intermittent "prepared statement ... does not exist" errors indistinguishable
	// from a random flaky query.
	//
	// QueryExecModeDescribeExec was tried first and rejected: pgx's own doc
	// comment on it admits it "may cause problems with connection poolers that
	// switch the underlying connection between round trips" (it is two round
	// trips, Describe then Bind+Execute), and it was independently caught
	// swallowing a trigger-raised exception on a zero-column DELETE
	// (TestVersionRepoImmutability went from correctly-blocked to
	// silently-succeeding) even against this plain, non-pooled dev Postgres —
	// a real correctness bug, not just a pooler-compat tradeoff.
	//
	// QueryExecModeExec is pgx's own documented preference over both
	// DescribeExec and SimpleProtocol for pooler compatibility. Its one gotcha
	// (also documented) is that it infers a param's PostgreSQL type from its Go
	// type instead of asking the server, and a Go []byte is always inferred as
	// `bytea` — which breaks every `$N::jsonb` cast fed by json.Marshal's
	// []byte return. Every such call site in this codebase was changed to pass
	// string(jsonBytes) instead (Go string infers as `text`, which the
	// `::jsonb` cast accepts) — see the jsonb column comment in each repository
	// package. Verified against a real Postgres: full existing test suite green
	// under this mode, including the immutability trigger test above.
	cfg.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeExec

	p, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("db: new pool: %w", err)
	}
	if err := p.Ping(ctx); err != nil {
		p.Close()
		return nil, fmt.Errorf("db: ping: %w", err)
	}
	return &Pool{Pool: p, dsn: dsn}, nil
}

// DSN returns the connection string the pool was built with (secrets included;
// do not log).
func (p *Pool) DSN() string { return p.dsn }

// JSONB adapts json.Marshal output for a jsonb column/parameter under the
// pool's QueryExecModeExec mode (see New). In that mode pgx infers a Go []byte
// as PostgreSQL `bytea`, which a `::jsonb` cast rejects ("invalid input syntax
// for type json" / "cannot cast bytea to jsonb"); passing the value as a Go
// string instead makes pgx send it untyped so Postgres coerces it straight to
// jsonb via the type's input function. A nil/empty slice becomes SQL NULL so a
// nullable jsonb column is left NULL rather than fed an empty string (which is
// not valid json). Wrap every marshaled-json argument bound to a jsonb column
// in this helper.
func JSONB(b []byte) any {
	if len(b) == 0 {
		return nil
	}
	return string(b)
}

// Health verifies the pool can reach the database by running a trivial query.
func (p *Pool) Health(ctx context.Context) error {
	var one int
	if err := p.QueryRow(ctx, "SELECT 1").Scan(&one); err != nil {
		return fmt.Errorf("db: health: %w", err)
	}
	if one != 1 {
		return fmt.Errorf("db: health: unexpected result %d", one)
	}
	return nil
}

// InTx runs fn inside a transaction. The transaction is committed if fn
// returns nil and rolled back otherwise. A returned pgx.ErrNoRows from fn is
// propagated as-is; any other error from fn is wrapped with the rollback
// outcome when rollback itself fails.
func (p *Pool) InTx(ctx context.Context, fn func(pgx.Tx) error) error {
	tx, err := p.Begin(ctx)
	if err != nil {
		return fmt.Errorf("db: begin: %w", err)
	}
	defer func() {
		if p := recover(); p != nil {
			_ = tx.Rollback(ctx)
			panic(p)
		}
	}()

	if err := fn(tx); err != nil {
		if rbErr := tx.Rollback(ctx); rbErr != nil {
			return fmt.Errorf("db: rollback after %v: %w", err, rbErr)
		}
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("db: commit: %w", err)
	}
	return nil
}
