# Schema operations

The table is one row per key:

```
key        TEXT PRIMARY KEY
value      BYTEA NOT NULL  -- BLOB on SQLite
expires_at BIGINT          -- unix nanoseconds; NULL = no expiry
```

plus an index on `expires_at`, `cacheentry_expires_at`. Every read carries
`(expires_at IS NULL OR expires_at > now)`, so an expired row is **never
served** even before it is physically deleted.

### Migrate

`func (c *Cache) Migrate(ctx context.Context) error`

What it is: brings the cache table and its index to this release's
declaration with sqlb's `migrate.Auto` over `Contribution`. On a fresh
database it creates them; on one an earlier release made it records them as
they are and runs nothing. Each run records itself in the ledger table
`sqlb_migrations` (on Postgres in the cache table's schema for a
schema-qualified name) under that ledger's lock, so concurrent calls are safe.
Idempotent — safe to call on every boot. Returns `cache.ErrClosed` if closed.

Before this release `Migrate` declared `value BLOB`, which Postgres does not
have, so it failed on every Postgres database; it is `BYTEA` there now.

Use cases:

- Run once at startup before serving traffic.
- Bootstrap the table in a migration step or an init container.

```go
c := pgcache.New(db, pgcache.WithTable("kv"))
if err := c.Migrate(ctx); err != nil { // creates kv + kv_expires_at
	log.Fatal(err)
}
```

### Contribution

`func (c *Cache) Contribution() migrate.Contribution`

What it is: the cache table, for the dialect and table the cache was built
with, as a `github.com/ubgo/sqlb/contrib/migrate` contribution. Its owner is
`Owner` (`ubgo/cache-pg`), with `@<table>` appended for a table other than
`DefaultTable`; its `Generation` is 2 (the index took the naming convention's name in v0.1.5), raised with every change to the table.

Use cases:

- An application on sqlb's auto mode passes it in its one `migrate.Auto`
  call, so the cache table is on the application's one ledger, and does not
  call `Migrate`.

```go
c := pgcache.New(db, pgcache.WithTable("kv"))
cfg := migrate.Config{Dialect: pg.Dialect{}} // sqlite.Dialect{} with WithDialect(SQLite)
if _, err := migrate.Auto(ctx, db, cfg, orders.Contribution(), c.Contribution()); err != nil {
	log.Fatal(err)
}
```

### Naming convention

The table, its index and its key follow the naming convention every ubgo package uses: a table is the snake_case plural of its row type (`CacheEntry` → `cache_entries`); an index is the row type lower-cased without underscores, then its columns, joined by `_`; constraints keep the names they had.

| Object | Name | Rule |
| --- | --- | --- |
| Table | `cache_entries` | snake_case plural of the row type `CacheEntry` |
| Index on `expires_at` | `cacheentry_expires_at` | `<type>_<columns>`: the row type lower-cased without underscores, then the columns |
| Primary key (Postgres) | `cache_entries_pkey` | unnamed in the `CREATE TABLE`, so Postgres names it `<table>_pkey` |

A table set with `WithTable` keeps its name, and its index takes the table's bare name (without its schema) as the type: lower-cased without underscores, then `_expires_at` (`my_cache` → `mycache_expires_at`, `kv` → `kv_expires_at`, `app.my_cache` → `mycache_expires_at` in schema `app`). Because the name drops underscores, two caches in one schema (one SQLite database) whose names differ only by underscores or case, or a cache named `cache_entry` beside the default `cache_entries`, would want the same index name. `Migrate` refuses the second one with `migrate.ErrNameTaken`, naming the table that holds the name, and creates nothing for it: give the two caches names that stay distinct.

Releases up to v0.1.3 named the index `<table>_expires_at`. `Migrate` (and an application's `Auto` with `Contribution`) renames it in place through a `contrib/migrate` rename hint, which finds nothing to do once it ran. The rename is breaking for older releases: their `Migrate` refuses a renamed database; their reads and writes are unaffected.

### Vacuum

`func (c *Cache) Vacuum(ctx context.Context) error`

What it is: permanently deletes rows whose TTL has elapsed
(`DELETE … WHERE expires_at IS NOT NULL AND expires_at <= now`). Purely space
reclamation — reads already filter expired rows, so skipping `Vacuum` only
grows the table, never serves stale data. Safe to run concurrently with traffic
(single `DELETE`, row locks only). Returns `cache.ErrClosed` if closed.

Use cases:

- Periodic ticker / cron to bound table size.
- Run after a burst of short-TTL writes to reclaim space promptly.

```go
go func() {
	for range time.Tick(15 * time.Minute) {
		if err := c.Vacuum(ctx); err != nil {
			log.Printf("vacuum failed: %v", err)
		}
	}
}()
```
