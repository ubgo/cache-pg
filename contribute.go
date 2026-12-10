// contribute.go — the cache table in sqlb's auto mode (package pgcache, github.com/ubgo/cache-pg).
//
// The table is declared once, per engine, with sqlb's CREATE TABLE builders
// in table_cache_entries.go, and handed here to
// github.com/ubgo/sqlb/contrib/migrate as a contribution. An application
// that migrates its own modules with migrate.Auto passes Contribution in
// that one call, so the whole database is on one ledger; Migrate is the same
// call for an application that uses the cache alone. Invariant an AI must
// keep: a change to the table's declaration raises Generation
// (TestGenerations fails otherwise).

package pgcache

import (
	"context"
	"fmt"
	"strings"

	"github.com/ubgo/cache"
	"github.com/ubgo/sqlb/contrib/migrate"
	"github.com/ubgo/sqlb/pg"
	"github.com/ubgo/sqlb/render"
	"github.com/ubgo/sqlb/sqlite"
)

// Owner is the cache table's owner in the auto-mode ledger. A table other
// than DefaultTable is a separate owner, "Owner@<table>", so two caches in
// one database never share ledger rows.
const Owner = "ubgo/cache-pg"

// Generation is the generation of the declared cache table: 1 for the
// shape v0.1.0 created on SQLite (and the one Postgres got from v0.1.1), 2
// for the naming convention's index name, cacheentry_expires_at (v0.1.5). Raise it with every
// change to the declaration.
const Generation = 2

// DefaultTable is the table name used when WithTable is not given.
const DefaultTable = "cache_entries"

// ownerName is the owner of the cache table c is configured with.
func (c *Cache) ownerName() string {
	if c.table == DefaultTable {
		return Owner
	}
	return Owner + "@" + c.table
}

// migrateDialect is the sqlb dialect of c's Dialect.
func (c *Cache) migrateDialect() render.Dialect {
	if c.dialect == SQLite {
		return sqlite.Dialect{}
	}
	return pg.Dialect{}
}

// cacheTable is the cache table c is configured with, declared for its
// dialect (table_cache_entries.go).
func (c *Cache) cacheTable() migrate.Table {
	if c.dialect == SQLite {
		return newCacheEntriesTable(c.table).defineSQLite()
	}
	return newCacheEntriesTable(c.table).definePostgres()
}

// cacheRenames are the rename hints that move the cache table's index from
// the name an earlier release gave it to the naming convention's
// (table_cache_entries.go).
func (c *Cache) cacheRenames() []migrate.Rename {
	return newCacheEntriesTable(c.table).renames(c.dialect)
}

// Contribution is the cache table as a contrib/migrate contribution, for an
// application that runs one migrate.Auto for its whole database, in the
// dialect and under the table c was built with. Its owner is Owner, with
// "@<table>" appended for a table other than DefaultTable. The Config's
// Dialect must be the same engine: pg.Dialect for Postgres, sqlite.Dialect
// for SQLite.
func (c *Cache) Contribution() migrate.Contribution {
	return migrate.Contribution{
		Owner:      c.ownerName(),
		Generation: Generation,
		Engines:    []migrate.Engine{migrate.EnginePostgres, migrate.EngineSQLite},
		Tables:     []migrate.Table{c.cacheTable()},
		Renames:    c.cacheRenames(),
	}
}

// migrateConfig is the configuration Migrate runs Auto with: c's engine
// and contrib/migrate's default ledger, sqlb_migrations, beside the cache
// table, in its schema when the name is schema-qualified (Postgres; so the
// role needs CREATE on that schema only) and else where an unqualified name
// resolves, under the ledger's default lock.
func (c *Cache) migrateConfig() migrate.Config {
	cfg := migrate.Config{Dialect: c.migrateDialect()}
	if s, _, ok := strings.Cut(c.table, "."); ok && c.dialect == Postgres {
		cfg.Ledger.Schema = s
	}
	return cfg
}

// Migrate brings the cache table and its expires_at index to this
// release's declaration with migrate.Auto over Contribution: on a fresh
// database it creates them; on one an earlier release migrated it records
// them as they are and runs nothing. The ledger is contrib/migrate's
// default table, sqlb_migrations, in the cache table's schema for a
// schema-qualified Postgres name, under its default lock, so concurrent calls
// from many processes are safe and an application's own Auto on that
// ledger shares its rows. Idempotent; returns cache.ErrClosed if closed.
func (c *Cache) Migrate(ctx context.Context) error {
	if c.closed.Load() {
		return cache.ErrClosed
	}
	if _, err := migrate.Auto(ctx, c.db, c.migrateConfig(), c.Contribution()); err != nil {
		return fmt.Errorf("pgcache migrate: %w", err)
	}
	return nil
}
