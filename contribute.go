// contribute.go — the cache table in sqlb's auto mode (package pgcache, github.com/ubgo/cache-pg).
//
// The table is declared once here, per engine, with sqlb's CREATE TABLE
// builders, and handed to github.com/ubgo/sqlb/contrib/migrate as a
// contribution. An application that migrates its own modules with
// migrate.Auto passes Contribution in that one call, so the whole database
// is on one ledger; Migrate is the same call for an application that uses
// the cache alone. Invariants an AI must keep: the SQLite declaration is
// what the released DDL made there (a nullable TEXT key, expires_at spelled
// BIGINT), so an existing install is adopted with no change; the Postgres
// value column is BYTEA, since Postgres has no BLOB type; a change to either
// declaration raises Generation (TestGenerations fails otherwise).

package pgcache

import (
	"context"
	"fmt"
	"strings"

	"github.com/ubgo/cache"
	"github.com/ubgo/sqlb"
	"github.com/ubgo/sqlb/contrib/migrate"
	"github.com/ubgo/sqlb/ddl"
	"github.com/ubgo/sqlb/pg"
	"github.com/ubgo/sqlb/render"
	"github.com/ubgo/sqlb/sqlite"
)

// Owner is the cache table's owner in the auto-mode ledger. A table other
// than DefaultTable is a separate owner, "Owner@<table>", so two caches in
// one database never share ledger rows.
const Owner = "ubgo/cache-pg"

// Generation is the generation of the declared cache table: 1 for the
// shape v0.1.0 created on SQLite (and the one Postgres now gets). Raise it
// with every change to the declaration.
const Generation = 1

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
// dialect. A "schema.table" name is split, as the queries resolve it.
func (c *Cache) cacheTable() migrate.Table {
	t := sqlb.Table{Name: c.table}
	if s, n, ok := strings.Cut(c.table, "."); ok {
		t = sqlb.Table{Schema: s, Name: n}
	}
	var (
		key       = sqlb.Col[string](t, "key")
		value     = sqlb.Col[[]byte](t, "value")
		expiresAt = sqlb.Col[*int64](t, "expires_at")
	)
	ix := t.Name + "_expires_at"
	// IfNotExists keeps the create harmless beside a process of an earlier
	// release creating the same table at the same moment.
	if c.dialect == SQLite {
		return sqlite.CreateTable(t).IfNotExists().Columns([]ddl.ColumnSpec{
			// SQLite lets a key that is not an INTEGER PRIMARY KEY hold
			// NULL; the released table has it so, and Set never writes one.
			ddl.Column(key).Nullable(),
			ddl.Column(value),
			// expires_at is unix nanoseconds, NULL = no expiry, spelled
			// BIGINT as the released table has it.
			ddl.Column(expiresAt).As(ddl.RawType[*int64]("BIGINT")),
		}).Clause(sqlite.PrimaryKey(key)).
			Index(sqlite.CreateIndex(sqlite.Index{Name: ix}, t).IfNotExists().OnColumns(expiresAt))
	}
	return pg.CreateTable(t).IfNotExists().Columns([]ddl.ColumnSpec{
		ddl.Column(key),
		// value is BYTEA: Postgres has no BLOB type.
		ddl.Column(value),
		ddl.Column(expiresAt),
	}).Clause(pg.PrimaryKey(key)).
		Index(pg.CreateIndex(pg.Index{Name: ix}, t).IfNotExists().OnColumns(expiresAt))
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
