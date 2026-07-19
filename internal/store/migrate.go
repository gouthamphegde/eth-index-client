package store

import (
	"errors"
	"fmt"
	"net/url"

	"github.com/golang-migrate/migrate/v4"
	// Registers the "pgx5" database driver with golang-migrate.
	_ "github.com/golang-migrate/migrate/v4/database/pgx/v5"
	"github.com/golang-migrate/migrate/v4/source/iofs"

	"github.com/gouthamphegde/eth-index-client/migrations"
)

// MigrateUp applies all pending migrations. Returns nil if there is nothing
// to apply.
func MigrateUp(dsn string) error {
	m, closeFn, err := newMigrator(dsn)
	if err != nil {
		return err
	}
	defer closeFn()

	if err := m.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return fmt.Errorf("store: migrate up: %w", err)
	}
	return nil
}

// MigrateDown rolls back exactly one migration. Returns nil if there is
// nothing to roll back.
func MigrateDown(dsn string) error {
	m, closeFn, err := newMigrator(dsn)
	if err != nil {
		return err
	}
	defer closeFn()

	if err := m.Steps(-1); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return fmt.Errorf("store: migrate down: %w", err)
	}
	return nil
}

// MigrateVersion reports the current migration version and whether the
// schema is in a dirty state. Returns (0, false, nil) when no migrations
// have been applied yet.
func MigrateVersion(dsn string) (uint, bool, error) {
	m, closeFn, err := newMigrator(dsn)
	if err != nil {
		return 0, false, err
	}
	defer closeFn()

	v, dirty, err := m.Version()
	if err != nil {
		if errors.Is(err, migrate.ErrNilVersion) {
			return 0, false, nil
		}
		return 0, false, fmt.Errorf("store: migrate version: %w", err)
	}
	return v, dirty, nil
}

// newMigrator constructs a migrate.Migrate against the embedded migrations
// FS and the provided DSN. The returned closeFn must be called to release
// the underlying database handle.
func newMigrator(dsn string) (*migrate.Migrate, func(), error) {
	if dsn == "" {
		return nil, nil, ErrEmptyDSN
	}

	driverDSN, err := pgxMigrateDSN(dsn)
	if err != nil {
		return nil, nil, err
	}

	src, err := iofs.New(migrations.FS, ".")
	if err != nil {
		return nil, nil, fmt.Errorf("store: iofs source: %w", err)
	}

	m, err := migrate.NewWithSourceInstance("iofs", src, driverDSN)
	if err != nil {
		// best-effort cleanup of the source we just opened
		_ = src.Close()
		return nil, nil, fmt.Errorf("store: migrate.NewWithSourceInstance: %w", err)
	}

	closeFn := func() {
		// migrate.Close returns (sourceErr, dbErr); we don't surface them
		// because callers have already gotten the operation result they
		// care about, and Close is best-effort.
		_, _ = m.Close()
	}
	return m, closeFn, nil
}

// pgxMigrateDSN rewrites a libpq-style URL (postgres:// or postgresql://) to
// the scheme golang-migrate's pgx/v5 driver registers itself under (pgx5://).
// Other schemes are returned unchanged so callers can pass a pre-formed URL
// if they really want to.
//
// It also pins the connection's search_path to public. golang-migrate records
// its schema_migrations bookkeeping in current_schema() as resolved when it
// connects; with a caller search_path of "evm_client,public" that resolves to
// public before migration 0001 creates the evm_client schema but to evm_client
// afterwards. Two runs (e.g. parallel test packages) would then track versions
// in different tables and re-apply migrations, so we force public to keep the
// bookkeeping table stable and the driver's advisory lock shared across runs.
// Migrations fully qualify their objects with evm_client, so they do not rely
// on search_path.
func pgxMigrateDSN(dsn string) (string, error) {
	u, err := url.Parse(dsn)
	if err != nil {
		return "", fmt.Errorf("store: parse DATABASE_URL: %w", err)
	}
	switch u.Scheme {
	case "postgres", "postgresql":
		u.Scheme = "pgx5"
	}
	q := u.Query()
	q.Set("search_path", "public")
	u.RawQuery = q.Encode()
	return u.String(), nil
}
