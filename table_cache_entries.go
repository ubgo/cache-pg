// table_cache_entries.go — the cache table, one typed column per SQL column (package pgcache, github.com/ubgo/cache-pg).
//
// Invariants an AI must keep: the SQLite declaration is what the released
// DDL made there (a nullable TEXT key, expires_at spelled BIGINT), so an
// existing install is adopted with no change; the Postgres value column is
// BYTEA, since Postgres has no BLOB type; the table, its index and its key
// follow the naming convention (plural snake_case table, index
// <type>_<columns>), and a name that changes keeps a rename hint from its
// former one (renames); a change to either
// declaration raises Generation (TestGenerations fails otherwise).

package pgcache

import (
	"strings"

	"github.com/ubgo/sqlb"
	"github.com/ubgo/sqlb/contrib/migrate"
	"github.com/ubgo/sqlb/ddl"
	"github.com/ubgo/sqlb/pg"
	"github.com/ubgo/sqlb/sqlite"
)

// cacheEntriesTable is the cache table (DefaultTable, cache_entries, or the
// name WithTable gave), one typed column per SQL column. One row is one
// cached key: its value bytes and, when it has a TTL, the moment it
// expires.
type cacheEntriesTable struct {
	tbl       sqlb.Table
	key       sqlb.Expr[string]
	value     sqlb.Expr[[]byte]
	expiresAt sqlb.Expr[*int64]
}

// newCacheEntriesTable names the cache table and its columns. A
// "schema.table" name is split, as the queries resolve it.
func newCacheEntriesTable(name string) cacheEntriesTable {
	tbl := sqlb.Table{Name: name}
	if schema, table, ok := strings.Cut(name, "."); ok {
		tbl = sqlb.Table{Schema: schema, Name: table}
	}
	return cacheEntriesTable{
		tbl:       tbl,
		key:       sqlb.Col[string](tbl, "key"),
		value:     sqlb.Col[[]byte](tbl, "value"),
		expiresAt: sqlb.Col[*int64](tbl, "expires_at"),
	}
}

// typeName is the row type lower-cased without underscores, the prefix of
// an index name under the naming convention: "cacheentry" for DefaultTable,
// the type CacheEntry whose plural snake_case table is cache_entries; for a
// name WithTable gave, that name lower-cased without its underscores, as for
// a type whose snake_case name it is ("my_cache" -> "mycache"). A schema is
// not part of it.
func (table cacheEntriesTable) typeName() string {
	if table.tbl.Name == DefaultTable {
		return "cacheentry"
	}
	return strings.ReplaceAll(strings.ToLower(table.tbl.Name), "_", "")
}

// expiresAtIndex is the index on expires_at under the naming convention:
// cacheentry_expires_at. It serves Vacuum's DELETE of expired rows and
// every read's "expires_at IS NULL OR expires_at > now".
func (table cacheEntriesTable) expiresAtIndex() string {
	return table.typeName() + "_expires_at"
}

// formerExpiresAtIndex is the name releases before v0.1.5 gave the index,
// <table>_expires_at, which Migrate renames in place (renames).
func (table cacheEntriesTable) formerExpiresAtIndex() string {
	return table.tbl.Name + "_expires_at"
}

// definePostgres is the cache table on Postgres as it is now: its columns in
// their order, its key and its index. IfNotExists keeps the create harmless
// beside a process of an earlier release creating the same table at the
// same moment.
func (table cacheEntriesTable) definePostgres() migrate.Table {
	return pg.CreateTable(table.tbl).IfNotExists().Column(
		ddl.Column(table.key),       // TEXT NOT NULL
		ddl.Column(table.value),     // BYTEA NOT NULL: Postgres has no BLOB type
		ddl.Column(table.expiresAt), // BIGINT NULL: unix nanoseconds, NULL = no expiry
	).Clause(pg.PrimaryKey(table.key)).Index(
		table.postgresExpiresAtIndex(),
	)
}

// postgresExpiresAtIndex is the index on expires_at on Postgres: expired
// rows (Vacuum) and the expiry filter of every read.
func (table cacheEntriesTable) postgresExpiresAtIndex() *pg.CreateIndexReady {
	return pg.CreateIndex(pg.Index{Name: table.expiresAtIndex()}, table.tbl).IfNotExists().OnColumns(table.expiresAt)
}

// defineSQLite is the cache table on SQLite as the released DDL made it:
// its columns in their order, its key and its index.
func (table cacheEntriesTable) defineSQLite() migrate.Table {
	return sqlite.CreateTable(table.tbl).IfNotExists().Column(
		// TEXT NULL: SQLite lets a key that is not an INTEGER PRIMARY KEY
		// hold NULL; the released table has it so, and Set never writes one.
		ddl.Column(table.key).Nullable(),
		ddl.Column(table.value), // BLOB NOT NULL
		// BIGINT NULL: unix nanoseconds, NULL = no expiry, spelled BIGINT as
		// the released table has it.
		ddl.Column(table.expiresAt).As(ddl.RawType[*int64]("BIGINT")),
	).Clause(sqlite.PrimaryKey(table.key)).Index(
		table.sqliteExpiresAtIndex(),
	)
}

// sqliteExpiresAtIndex is the index on expires_at on SQLite: expired rows
// (Vacuum) and the expiry filter of every read.
func (table cacheEntriesTable) sqliteExpiresAtIndex() *sqlite.CreateIndexReady {
	return sqlite.CreateIndex(sqlite.Index{Name: table.expiresAtIndex()}, table.tbl).IfNotExists().OnColumns(table.expiresAt)
}

// renames are the contrib/migrate rename hints that move a database an
// earlier release made to the naming convention's names in place: the index, when its name
// changed (a name WithTable gave without underscores keeps it). The table
// keeps its name, and so does its key (<table>_pkey on Postgres). A hint whose rename ran finds nothing the next time, so it stays.
func (table cacheEntriesTable) renames(dialect Dialect) []migrate.Rename {
	if table.formerExpiresAtIndex() == table.expiresAtIndex() {
		return nil
	}
	var index migrate.NamedIndex = table.postgresExpiresAtIndex()
	if dialect == SQLite {
		index = table.sqliteExpiresAtIndex()
	}
	return []migrate.Rename{migrate.RenameIndex(index, table.formerExpiresAtIndex())}
}
