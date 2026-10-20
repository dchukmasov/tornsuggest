package db

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	TypeProfile    = "sync_own_profile"
	TypeBazaar     = "sync_own_bazaar"
	TypeSells      = "sync_bazaar_sells"
	TypeTornMarket = "fetch_torn_itemmarket"
	TypeWeavBook   = "fetch_weav3r_book"
	TypeSuggest    = "suggest"

	OwnerTorn    = "torn_api"
	OwnerWeav    = "weav3r_api"
	OwnerSuggest = "suggest"

	ProviderTorn = "torn"
	ProviderWeav = "weav3r"

	SourceWeav = "weav3r_book"
	SourceTorn = "torn_itemmarket"

	MetaOwnPlayerID = "own_player_id"
)

// ErrLeaseLost means the scheduler already failed the running task.
var ErrLeaseLost = errors.New("lease lost")

//go:embed schema.sql
var schemaSQL string

// Querier is the pool or a transaction.
type Querier interface {
	Exec(ctx context.Context, sql string, arguments ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// DB is the Postgres pool.
type DB struct {
	Pool *pgxpool.Pool
}

// Open connects and checks the database.
func Open(ctx context.Context, url string) (*DB, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, fmt.Errorf("database url: %w", err)
	}
	cfg.MaxConns = 8
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("database: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("database ping: %w", err)
	}
	return &DB{Pool: pool}, nil
}

func (d *DB) Close() {
	d.Pool.Close()
}

// Migrate creates the schema. It is safe to run on every startup.
func (d *DB) Migrate(ctx context.Context) error {
	if _, err := d.Pool.Exec(ctx, schemaSQL); err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	return nil
}

// Tx runs fn in a transaction.
func (d *DB) Tx(ctx context.Context, fn func(pgx.Tx) error) error {
	tx, err := d.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// Retain deletes rows older than the configured horizons.
func (d *DB) Retain(ctx context.Context, now time.Time, tasks, raw, quotes, suggestions time.Duration) error {
	if _, err := d.Pool.Exec(ctx, `DELETE FROM quote_snapshots WHERE observed_at < $1`, now.Add(-quotes)); err != nil {
		return err
	}
	if _, err := d.Pool.Exec(ctx, `DELETE FROM api_calls WHERE requested_at < $1`, now.Add(-raw)); err != nil {
		return err
	}
	if _, err := d.Pool.Exec(ctx, `DELETE FROM bazaar_sells WHERE sold_at < $1`, now.Add(-raw)); err != nil {
		return err
	}
	if _, err := d.Pool.Exec(ctx, `DELETE FROM tasks WHERE finished_at IS NOT NULL AND finished_at < $1`, now.Add(-tasks)); err != nil {
		return err
	}
	if _, err := d.Pool.Exec(ctx, `
		DELETE FROM suggestion_runs
		WHERE COALESCE(finished_at, started_at) < $1`, now.Add(-suggestions)); err != nil {
		return err
	}
	return nil
}

// FailExpired marks running tasks whose claim is older than the lease.
func (d *DB) FailExpired(ctx context.Context, claimedBefore, now time.Time) error {
	_, err := d.Pool.Exec(ctx, `
		UPDATE tasks
		SET status = 'failed', last_error = 'lease_expired', finished_at = $2
		WHERE status = 'running' AND claimed_at < $1`, claimedBefore, now)
	return err
}

func isUnique(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
