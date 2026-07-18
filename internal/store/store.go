// Package store owns Postgres connectivity for the indexer.
//
// The exported surface is intentionally small: [Open] returns a concrete
// *pgxpool.Pool, and the migrate helpers ([MigrateUp], [MigrateDown],
// [MigrateVersion]) are thin wrappers around golang-migrate.
//
// Per the project's Go style, consumers that want to abstract over the pool
// should declare their own narrow interface where they consume it.
package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrEmptyDSN is returned by Open when called with an empty DSN. Callers
// should use errors.Is.
var ErrEmptyDSN = errors.New("store: empty DATABASE_URL")

// Open creates a pgx connection pool and verifies the connection with a ping.
// The caller owns the returned pool and must call Close.
func Open(ctx context.Context, dsn string) (*pgxpool.Pool, error) {
	if dsn == "" {
		return nil, ErrEmptyDSN
	}
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, fmt.Errorf("store: pgxpool.New: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("store: ping: %w", err)
	}
	return pool, nil
}
