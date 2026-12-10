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
`DefaultTable`; its `Generation` is 2 (the index took ent's name in v0.1.4), raised with every change to the table.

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

### Names as ent gives them

The table, its index and its key carry the names [entgo.io/ent](https://entgo.io) generates for a type `CacheEntry` with the same columns and an index on `expires_at`, so moving the table to ent later needs no rename. The rules, read from ent v0.14.6 and checked against what its generator writes for that type:

| Object | Name | ent's rule (source) |
| --- | --- | --- |
| Table | `cache_entries` | `snake(rules.Pluralize(t.Name))`, `entc/gen/type.go` `Type.Table` (line 309) |
| Index on `expires_at` | `cacheentry_expires_at` | `strings.ToLower(t.Name)` then the columns, joined by `_`, when no storage key is set, `entc/gen/type.go` `addIndexes` (lines 690–694) |
| Primary key (Postgres) | `cache_entries_pkey` | ent writes `PRIMARY KEY` without a name, so Postgres names it `<table>_pkey` |

A table set with `WithTable` keeps its name, and its index is named as ent would name it for a type whose snake_case name the table is: the bare table name (without its schema) lower-cased without underscores, then `_expires_at` (`my_cache` → `mycache_expires_at`, `kv` → `kv_expires_at`, `app.my_cache` → `mycache_expires_at` in schema `app`). Because the name drops underscores, two caches in one schema (one SQLite database) whose names differ only by underscores or case, or a cache named `cache_entry` beside the default `cache_entries`, would want the same index name: give them names that stay distinct.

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
