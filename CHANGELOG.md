# Changelog

All notable changes to `github.com/ubgo/cache-pg` are documented here.
Format follows Keep a Changelog; the project follows SemVer (pre-GA in `v0.x`).

## [Unreleased]

## [v0.1.6] - 2026-12-10

### Changed

- Docs and comments call the table and index names "the naming convention" (plural snake_case tables, index `<type>_<columns>`, constraints as before); `docs/schema.md` section renamed to [Naming convention](docs/schema.md#naming-convention). No change to any name, the API or behaviour.
- `go.mod` retracts v0.1.4, which was tagged by mistake on v0.1.3's commit; `go get` skips it.
- Requires `github.com/ubgo/sqlb` v0.1.13 and `github.com/ubgo/sqlb/contrib/migrate` v0.1.28 (from v0.1.11 and v0.1.25). With them, a second cache whose index name another table already holds (`cache_entry` beside the default `cache_entries`, both `cacheentry_expires_at`) is refused by `Migrate` with `migrate.ErrNameTaken`, naming that table; before, the engine skipped the `CREATE INDEX IF NOT EXISTS`, the run reported success and the second table had no index.

## [v0.1.5] - 2026-12-10

### Changed

- **The index is renamed on the next start.** The table, its index and its key now follow ubgo's naming convention (plural snake_case tables, index `<type>_<columns>`): the default index `cache_entries_expires_at` becomes `cacheentry_expires_at`; for a table set with `WithTable` the index is the bare table name lower-cased without underscores, then `_expires_at` (`my_cache_expires_at` becomes `mycache_expires_at`; `kv_expires_at` keeps its name). The table name `cache_entries` and the key `cache_entries_pkey` already follow it and stay. The first `Migrate` (or an application's `Auto` with `Contribution`) of this release renames the index in place through a contrib/migrate rename hint (Postgres `ALTER INDEX … RENAME`; SQLite drops and recreates the index); the table and its rows are untouched. `Generation` is 2.
- The rename is breaking for older releases: once it ran, `Migrate` of v0.1.3 or earlier refuses the database ("the database is newer than this release"), while their reads and writes keep working. Roll every process to this release before an old one restarts and calls `Migrate`. Two caches in one schema whose names differ only by underscores or case (or `cache_entry` beside the default) now want the same index name; give them distinct names.
- Requires `github.com/ubgo/sqlb` v0.1.11 and `github.com/ubgo/sqlb/contrib/migrate` v0.1.25 (from v0.1.10 and v0.1.21), for its in-place renames.
- Requires `github.com/ubgo/cache` v0.1.1 (from v0.1.0), whose `Remember` no longer loads twice when a caller's miss reaches the single flight after an earlier flight stored the value; the shared conformance case `RememberSingleFlight` failed on Postgres under the race detector, which the test workflow now runs.

### Added

- Upgrade tests: databases v0.1.3 made on Postgres and SQLite (`testdata/upgrade/v0.1.3`, the default table, `kv`, `my_cache` and a schema-qualified table, three rows each, with their ledger) are renamed in place, rows intact, to exactly what a fresh install makes; a second start changes nothing. The test workflow now runs the Postgres tests on Postgres 17 and 18.

## [v0.1.4] - withdrawn

Tagged by mistake on v0.1.3's commit for about a minute and deleted; it holds nothing v0.1.3 does not. Use v0.1.5.

## [v0.1.3] - 2026-12-10

### Changed

- The cache table is declared in its own file, `table_cache_entries.go`: one typed column per line with its type, nullability and default, the key and the index with what it serves, one definition per engine. Readability only: no change to the table, its index, the ledger state or the API; fresh databases dump byte-identical before and after on Postgres 17 and 18 and SQLite, under the default name and custom ones (`kv`, `my_cache`, `app.kv`).
- A private-names guard for contributors: `scripts/check-names.sh` and its `.githooks` (pre-commit, commit-msg, pre-push).

## [v0.1.2] - 2026-12-09

### Changed

- Requires `github.com/ubgo/sqlb` v0.1.10 and `github.com/ubgo/sqlb/contrib/migrate` v0.1.21 (from v0.1.9 and v0.1.13), the releases an application on sqlb's auto mode already builds with, so this module's own tests run on the versions applications get. It brings contrib/migrate's fixes since v0.1.13 to `Migrate`, among them a validation refusal that wraps the builder error it names, so `errors.Is` finds it. No change to the cache table, the API or behaviour.

## [v0.1.1] - 2026-12-06

### Fixed

- `Migrate` failed on every Postgres database: it declared `value BLOB NOT NULL`, and Postgres has no `BLOB` type (`type "blob" does not exist`). This was so since the first release, v0.1.0, so no Postgres install made by `Migrate` exists. The column is now `BYTEA` on Postgres and stays `BLOB` on SQLite.
- `Incr` / `Decr` lost updates on Postgres under concurrency: under READ COMMITTED two transactions read the same value (or both found no row) and both wrote value+delta (the shared conformance case counted 270 of 10000). On Postgres they now take a transaction-scoped advisory lock on the table and key first, so concurrent increments of one key take turns. SQLite was not affected.

### Added

- `Contribution()`: the cache table as a `github.com/ubgo/sqlb/contrib/migrate` contribution, owner `ubgo/cache-pg` (`@<table>` appended for a table set with `WithTable`), generation 1. An application on sqlb's auto mode passes it in its one `migrate.Auto` call, so the cache table is on the application's one ledger and a later change to it is a declared change, not a hand-written one.
- `Owner`, `Generation` and `DefaultTable` constants.
- Tests on Postgres when `PGCACHE_TEST_DSN` is set: the shared conformance suite (which would have caught both bugs above) and the migration tests, each in a schema of its own.

### Changed

- `Migrate` runs `migrate.Auto` over that contribution instead of its own `CREATE TABLE/INDEX IF NOT EXISTS`. Still one idempotent call, now safe from many processes at once; each run records itself in the ledger table `sqlb_migrations` under that ledger's lock, on Postgres in the cache table's schema for a schema-qualified name. A SQLite table v0.1.0 made is adopted as it is, with no change and one ledger row. The module now requires `github.com/ubgo/sqlb` v0.1.9 and `github.com/ubgo/sqlb/contrib/migrate` v0.1.13, which have no third-party dependencies.

- Licensed under Apache-2.0. The previous LICENSE file was a source-available text copied from another project by mistake.

### Added

- Driver-agnostic `database/sql` adapter implementing `cache.Cache`
  (Postgres 14+ in production; SQLite for in-process conformance).
- `Migrate()` (idempotent DDL) and `Vacuum()` (expired-row reclamation).
- Transactional `SetNX` / `Incr` / `Decr` / `SetMulti`.
- `WithDialect`, `WithTable`, `WithClock` options.
- Passes the shared `github.com/ubgo/cache/cachetest` suite under `-race` on
  in-memory SQLite (no Docker).

### Notes

- Deviates from PLAN §4.9: uses portable `database/sql` rather than an Ent
  schema. Rationale documented in README.

[Unreleased]: https://github.com/ubgo/cache-pg/commits/main
