# Contributing to ubgo/cache-pg

Thanks for helping improve the SQL (`database/sql`) adapter for `github.com/ubgo/cache`.

## Local gate (must be green before every commit / PR)

```sh
gofmt -w .
go build ./...
go test -race -count=1 ./...
golangci-lint run ./...
```

Or via the Taskfile: `task check`. The CI workflows run the identical gate on manual dispatch only, so the local `task check` is the gate. Not done until **0 failures, 0 lint issues** (`golangci-lint` runs revive, staticcheck, govet, errcheck, gocritic, misspell, unconvert, ineffassign, unused — see `.golangci.yml`).

## Conformance contract

This adapter implements `cache.Cache` and **must keep passing** `github.com/ubgo/cache/cachetest`:

```go
func TestConformance(t *testing.T) { cachetest.Run(t, factory) }
```

`cachetest.Run` is the executable contract. Invariants it enforces:

- `Get` returns `(nil, cache.ErrNotFound)` on miss or expiry — never `(nil, nil)`. Every read query carries `expires_at IS NULL OR expires_at > now`.
- `ttl <= 0` means "no expiry" → `expires_at` stored as `NULL`.
- `SetNX` returns `(true, nil)` only when it created the row (delete-expired-then-insert-if-absent, in a transaction).
- `Incr`/`Decr` are atomic (transactional read-modify-write); a missing key is `0`.
- After `Close()`, every method returns `cache.ErrClosed`; `Close()` is idempotent and does not close the `*sql.DB`.

`pgcache_test.go` additionally pins `Migrate` idempotency and `Vacuum` removing expired rows, and `contribute_test.go` the auto-mode table: an install the released `Migrate` made is adopted (its index renamed to the naming convention's name), a fresh install, the application's one `migrate.Auto`, and `testdata/generations.txt` (a changed declaration needs a higher `Generation`; rewrite the file with `SQLB_UPDATE_GENERATIONS=1`). `upgrade_test.go` loads the databases v0.1.3 made (`testdata/upgrade/`, rebuilt by `testdata/upgrade/gen/gen.sh`, see its README) on each engine and checks that this release renames them in place, rows intact, to exactly what a fresh install makes. Keep all of it green.

## The table

The cache table lives in `table_cache_entries.go`, laid out the way every ubgo package declares a table: a comment saying what one row is, one typed column per line (`sqlb.Col[string]`, `[]byte`, `*int64` for a nullable one) with its SQL type, nullability and default visible on that line, then the key and the index with a comment naming the query it serves, one `define…` per engine. `contribute.go` only hands it to `contrib/migrate`. A new table gets its own `table_<name>.go` in the same shape. A layout change must leave every database byte-identical: `testdata/generations.txt` unchanged and a fresh database's `pg_dump --schema-only` / SQLite schema the same before and after. Every table, index and constraint follows the naming convention ([Naming convention](docs/schema.md#naming-convention): plural snake_case tables, index `<type>_<columns>`, constraints as before); a name that changes keeps a rename hint from its former name (`renames` in `table_cache_entries.go`), so an existing database is renamed in place, and a raised `Generation`.

## Docker-free tests (in-memory SQLite)

`pgcache_test.go` opens `file::memory:?cache=shared&_pragma=busy_timeout(5000)` with `SetMaxOpenConns(1)` (serialises writes, avoids in-memory lock churn) and runs the adapter with `WithDialect(pgcache.SQLite)`. SQL is authored once in Postgres `$N` syntax; `rebind` rewrites `$N → ?` for SQLite. So a single query string is exercised on both dialects — do not fork queries per dialect; extend `rebind` if a real syntax difference appears.

The Postgres tests (conformance on Postgres, the migration tests) run when `PGCACHE_TEST_DSN` names a Postgres server, each in a schema of its own that is dropped afterwards, and are skipped without it, so the gate needs no server. Run them before a change to SQL or to the table: `PGCACHE_TEST_DSN='postgres://user@localhost/db?sslmode=disable' go test -race ./...`. The test workflow runs them on Postgres 17 and 18.

## Dependencies

`go.mod` requires released versions only: `github.com/ubgo/cache` (the contract and `cachetest`), and `github.com/ubgo/sqlb` with `github.com/ubgo/sqlb/contrib/migrate` (the table declaration and auto mode; neither has a third-party dependency). `modernc.org/sqlite` and `github.com/jackc/pgx/v5` are test drivers only; the package imports no driver. Keep it so: no `replace` lines, and a new dependency of the package itself needs a strong reason.

## Doc-comment style

- Every exported symbol has a doc comment starting with its name (`revive`).
- Comments explain **why** / invariants / edge cases — e.g. why `expires_at` is unix-nanos, why `SetNX` deletes the expired row first, why `LIKE` uses `ESCAPE '\'`. Preserve these on refactor.
- `ctx` stays a named parameter even when unused (contract compliance); `.golangci.yml` already excludes that revive warning. Never rename it to `_`.
- Keep `doc.go` accurate, including the `database/sql`-vs-Ent rationale — that paragraph is load-bearing context.

## Private names

This repository is public: code, docs, tests and commit messages use synthetic names only (acme, example.com, alice). `scripts/check-names.sh` refuses a private name (read from `~/.config/names-guard/terms.txt`, never from the repo) in staged lines, commit messages and pushed commits; activate its hooks once per clone with `git config core.hooksPath .githooks`.

## Pull requests

1. Keep the gate green.
2. Add/extend a test for any behaviour change (conformance first).
3. Update `README.md` / `CHANGELOG.md` on public behaviour changes.
4. One logical change per PR.
