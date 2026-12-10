// upgrade_test.go — the move to the naming convention's index name: a database an earlier release made (v0.1.3's fixtures, v0.1.0's SQLite DDL, a hand-made Postgres table) is renamed in place, rows intact, to exactly what a fresh install makes.

package pgcache_test

import (
	"compress/gzip"
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	pgcache "github.com/ubgo/cache-pg"
	"github.com/ubgo/sqlb/catalog"
	"github.com/ubgo/sqlb/contrib/migrate"
)

// fixtureRelease is the release whose databases testdata/upgrade holds,
// made by testdata/upgrade/gen (see testdata/upgrade/README.md): the
// default table, kv and my_cache, three rows each, and on Postgres
// fixtureSchema.my_cache with its own ledger in that schema.
const fixtureRelease = "v0.1.3"

// fixtureSchema is the schema of the fixture's schema-qualified table. The
// ledger owner and state name it, so the fixture loads under this name.
const fixtureSchema = "pgcache_upgrade_app"

// fixtureTables are the cache tables the fixture of e holds, as WithTable
// takes them.
func fixtureTables(e engine) []string {
	tables := []string{pgcache.DefaultTable, "kv", "my_cache"}
	if e.dialect == pgcache.Postgres {
		tables = append(tables, fixtureSchema+".my_cache")
	}
	return tables
}

// loadFixture runs the fixture of e on db: tables, rows and ledger as
// fixtureRelease left them.
func loadFixture(t *testing.T, db *sql.DB, e engine) {
	t.Helper()
	f, err := os.Open(filepath.Join("testdata", "upgrade", fixtureRelease, e.name+".sql.gz"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	z, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	script, err := io.ReadAll(z)
	if err != nil {
		t.Fatal(err)
	}
	if e.dialect == pgcache.Postgres {
		dropFixtureSchema(t, db)
		t.Cleanup(func() { dropFixtureSchema(t, db) })
	}
	if _, err := db.Exec(string(script)); err != nil {
		t.Fatalf("loading the %s fixture: %v", fixtureRelease, err)
	}
}

// dropFixtureSchema drops fixtureSchema and everything in it, if it is there.
func dropFixtureSchema(t *testing.T, db *sql.DB) {
	t.Helper()
	if _, err := db.Exec(`DROP SCHEMA IF EXISTS ` + fixtureSchema + ` CASCADE`); err != nil {
		t.Fatal(err)
	}
}

// quoted is table, a bare or "schema.table" name, quoted for a query.
func quoted(table string) string {
	parts := strings.Split(table, ".")
	for i, p := range parts {
		parts[i] = `"` + p + `"`
	}
	return strings.Join(parts, ".")
}

// rowsOf is every row of table, by key: its value in hex and its expiry.
func rowsOf(t *testing.T, db *sql.DB, table string) string {
	t.Helper()
	rows, err := db.Query(`SELECT key, value, expires_at FROM ` + quoted(table) + ` ORDER BY key`)
	if err != nil {
		t.Fatalf("%s: %v", table, err)
	}
	defer func() { _ = rows.Close() }()
	var b strings.Builder
	for rows.Next() {
		var key string
		var value []byte
		var expires sql.NullInt64
		if err := rows.Scan(&key, &value, &expires); err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(&b, "%s=%s exp=%v;", key, hex.EncodeToString(value), expires)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// migrateConfig is the configuration Migrate runs Auto with for table on
// e: the default ledger, in the table's schema for a schema-qualified
// Postgres name.
func migrateConfig(e engine, table string) migrate.Config {
	cfg := migrate.Config{Dialect: e.sqlb}
	if s, _, ok := strings.Cut(table, "."); ok && e.dialect == pgcache.Postgres {
		cfg.Ledger.Schema = s
	}
	return cfg
}

// schemaOf is each of tables on db as sqlb's catalogue reads it (columns,
// key, indexes and constraints, by name), with the test's own schema
// written S and the schema of a schema-qualified table A, so two databases
// in different schemas compare.
func schemaOf(t *testing.T, db *sql.DB, e engine, tables []string, appSchema string) string {
	t.Helper()
	ctx := context.Background()
	var names []string
	current := ""
	if e.dialect == pgcache.Postgres {
		if err := db.QueryRow(`SELECT current_schema()`).Scan(&current); err != nil {
			t.Fatal(err)
		}
	}
	for _, table := range tables {
		if current != "" && !strings.Contains(table, ".") {
			table = current + "." + table
		}
		names = append(names, table)
	}
	snap, err := catalog.Read(ctx, db, e.sqlb, names)
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, name := range names {
		lt, ok := snap.Tables[name]
		if !ok {
			t.Fatalf("the catalogue has no table %s", name)
		}
		// Statistics, not shape.
		lt.EstimatedRows = 0
		js, err := json.Marshal(lt)
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(&b, "%s: %s\n", name, js)
	}
	out := b.String()
	if appSchema != "" {
		out = strings.ReplaceAll(out, appSchema, "A")
	}
	if current != "" {
		out = strings.ReplaceAll(out, current, "S")
	}
	return out
}

// freshSchemaOf is schemaOf on a fresh database of e where this release's
// Migrate made the same tables, a schema-qualified one in a schema of the
// test's own.
func freshSchemaOf(t *testing.T, e engine, tables []string) string {
	t.Helper()
	db := e.open(t)
	appSchema := ""
	var made []string
	for _, table := range tables {
		if _, name, ok := strings.Cut(table, "."); ok {
			if err := db.QueryRow(`SELECT current_schema() || '_app'`).Scan(&appSchema); err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec(`CREATE SCHEMA ` + appSchema); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _, _ = db.Exec(`DROP SCHEMA ` + appSchema + ` CASCADE`) })
			table = appSchema + "." + name
		}
		c := pgcache.New(db, pgcache.WithDialect(e.dialect), pgcache.WithTable(table))
		if err := c.Migrate(context.Background()); err != nil {
			t.Fatalf("fresh %s: %v", table, err)
		}
		made = append(made, table)
	}
	return schemaOf(t, db, e, made, appSchema)
}

// indexName is the name this release gives table's expires_at index:
// cacheentry_expires_at for the default table, else the bare table name
// lower-cased without underscores, then _expires_at.
func indexName(table string) string {
	if _, name, ok := strings.Cut(table, "."); ok {
		table = name
	}
	if table == pgcache.DefaultTable {
		return "cacheentry_expires_at"
	}
	return strings.ReplaceAll(strings.ToLower(table), "_", "") + "_expires_at"
}

// wantRenames fails t unless plan, the plan of the upgrade of table, is
// only the rename of its index from the name an earlier release gave it:
// one rename when the name changes, nothing when it does not (kv).
func wantRenames(t *testing.T, table string, plan migrate.Changes) {
	t.Helper()
	bare := table
	if _, name, ok := strings.Cut(table, "."); ok {
		bare = name
	}
	if bare+"_expires_at" == indexName(table) {
		if len(plan) != 0 {
			t.Fatalf("%s keeps its index name, yet the upgrade plans:\n%s", table, plan.Text())
		}
		return
	}
	if len(plan) != 1 || plan[0].Kind != migrate.ChangeRenameIndex ||
		!strings.Contains(plan[0].Object, `"`+indexName(table)+`"`) ||
		!strings.Contains(plan[0].Detail, `"`+bare+`_expires_at"`) {
		t.Fatalf("%s: the upgrade must only rename %s_expires_at to %s, it plans:\n%s", table, bare, indexName(table), plan.Text())
	}
}

// TestUpgrade_FromTheLastReleaseRenamesTheIndexInPlace is the next start of
// this release on a database fixtureRelease made, on every engine, under
// the default table, kv, my_cache and (Postgres) a schema-qualified table:
// the plan is only the index's rename (none for kv, whose name keeps), the
// rows stay as they were, the tables are then exactly what a fresh install
// makes, and a second start changes nothing.
func TestUpgrade_FromTheLastReleaseRenamesTheIndexInPlace(t *testing.T) {
	for _, e := range engines {
		t.Run(e.name, func(t *testing.T) {
			ctx := context.Background()
			db := e.open(t)
			loadFixture(t, db, e)
			tables := fixtureTables(e)
			before := map[string]string{}
			for _, table := range tables {
				before[table] = rowsOf(t, db, table)
				if strings.Count(before[table], ";") != 3 {
					t.Fatalf("%s: the fixture holds %q, want three rows", table, before[table])
				}
			}
			for _, table := range tables {
				c := pgcache.New(db, pgcache.WithDialect(e.dialect), pgcache.WithTable(table))
				plan, err := migrate.PlanDB(ctx, db, migrateConfig(e, table), c.Contribution())
				if err != nil {
					t.Fatalf("%s: plan: %v", table, err)
				}
				wantRenames(t, table, plan)
				if err := c.Migrate(ctx); err != nil {
					t.Fatalf("%s: the upgrade: %v", table, err)
				}
				res, err := migrate.Auto(ctx, db, migrateConfig(e, table), c.Contribution())
				if err != nil || len(res.Applied) != 0 {
					t.Fatalf("%s: a second start applied\n%s: %v", table, res.Applied.Text(), err)
				}
				if got := rowsOf(t, db, table); got != before[table] {
					t.Errorf("%s: rows after the upgrade\n got %s\nwant %s", table, got, before[table])
				}
				roundTrip(t, c)
			}
			got := schemaOf(t, db, e, tables, fixtureSchema)
			if want := freshSchemaOf(t, e, tables); got != want {
				t.Errorf("the upgraded tables differ from a fresh install's:\n got %s\nwant %s", got, want)
			}
		})
	}
}

// TestMigrate_AnIndexNameHeldByAnotherCacheIsRefused is two caches in one
// database whose index names coincide under the naming convention:
// cache_entry beside the default cache_entries both want
// cacheentry_expires_at. The second Migrate is refused with
// migrate.ErrNameTaken, naming the table that holds the name, instead of
// leaving the second table without its index; nothing of it is created.
func TestMigrate_AnIndexNameHeldByAnotherCacheIsRefused(t *testing.T) {
	for _, e := range engines {
		t.Run(e.name, func(t *testing.T) {
			ctx := context.Background()
			db := e.open(t)
			if err := pgcache.New(db, pgcache.WithDialect(e.dialect)).Migrate(ctx); err != nil {
				t.Fatal(err)
			}
			second := pgcache.New(db, pgcache.WithDialect(e.dialect), pgcache.WithTable("cache_entry"))
			err := second.Migrate(ctx)
			if !errors.Is(err, migrate.ErrNameTaken) || !strings.Contains(err.Error(), `"cacheentry_expires_at"`) || !strings.Contains(err.Error(), "cache_entries") {
				t.Fatalf("the second cache's Migrate: want ErrNameTaken naming cacheentry_expires_at on cache_entries, got %v", err)
			}
			if _, err := db.Exec(`SELECT 1 FROM cache_entry`); err == nil {
				t.Fatal("the refused Migrate created the table cache_entry")
			}
		})
	}
}
