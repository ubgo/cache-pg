# Upgrade fixtures

Each folder holds databases a released `github.com/ubgo/cache-pg` made, for `upgrade_test.go`, which loads them and checks that this release upgrades them in place, rows intact, to exactly what a fresh install makes.

- `v0.1.3/postgres.sql.gz`: made on Postgres 17 by v0.1.3's `Migrate`, dumped with `pg_dump --inserts` (schema, rows and the `sqlb_migrations` ledger). The tables `cache_entries`, `kv` and `my_cache` are written without a schema, so the test loads them into a schema of its own; `pgcache_upgrade_app.my_cache` (with its own ledger in that schema) keeps its schema, because the ledger owner and state name it, so the test creates and drops that schema.
- `v0.1.3/sqlite.sql.gz`: the same three unqualified tables on SQLite, written by the generator itself (each `CREATE` as SQLite stores it, rows with SQLite's `quote()`).

Every table holds three rows: `alpha` with no expiry, `beta` expiring 24 hours after a fixed clock, and the counter `hits` at 3.

## Rebuild

`gen/` is a module of its own that requires the release to make the fixtures with (its `go.mod`); `gen.sh` builds it, makes the SQLite fixture, starts a throwaway `postgres:17` container, makes and dumps the Postgres fixture, and removes the container. It needs Go and Docker.

```sh
cd testdata/upgrade/gen
go get github.com/ubgo/cache-pg@v0.1.3   # the release the fixtures come from
./gen.sh                                 # writes ../v0.1.3/{postgres,sqlite}.sql.gz
```

For fixtures of another release, require it in `gen/go.mod`, run `gen.sh` (it writes `../<version>/`), and point `fixtureRelease` in `upgrade_test.go` at the folder.
