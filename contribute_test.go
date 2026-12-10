// contribute_test.go — the cache table in sqlb's auto mode: an install the released Migrate made is adopted (its index renamed to the naming convention's name), a fresh install, a second run that writes nothing, custom table names, the application's one Auto, and on Postgres the conformance suite and the BLOB bug.

package pgcache_test

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"strings"
	"testing"

	_ "github.com/jackc/pgx/v5/stdlib" // test-only Postgres driver; the module imports none
	"github.com/ubgo/cache"
	pgcache "github.com/ubgo/cache-pg"
	"github.com/ubgo/cache/cachetest"
	"github.com/ubgo/sqlb"
	"github.com/ubgo/sqlb/contrib/migrate"
	"github.com/ubgo/sqlb/contrib/migrate/migratetest"
	"github.com/ubgo/sqlb/ddl"
	"github.com/ubgo/sqlb/pg"
	"github.com/ubgo/sqlb/render"
	"github.com/ubgo/sqlb/sqlite"
)

// releasedMigrate is what v0.1.0's Migrate ran, frozen, with the table name
// for %[1]s: the database an existing SQLite install has. On Postgres it
// fails, since Postgres has no BLOB type. It is never edited.
var releasedMigrate = []string{
	`CREATE TABLE IF NOT EXISTS %[1]s (
			key        TEXT PRIMARY KEY,
			value      BLOB NOT NULL,
			expires_at BIGINT
		)`,
	`CREATE INDEX IF NOT EXISTS %[1]s_expires_at ON %[1]s (expires_at)`,
}

// runReleased runs releasedMigrate for table on db and returns the first
// error.
func runReleased(db *sql.DB, table string) error {
	for _, s := range releasedMigrate {
		if _, err := db.Exec(fmt.Sprintf(s, table)); err != nil {
			return err
		}
	}
	return nil
}

// fileSQLite is a SQLite database in a file of the test's own, so the
// ledger and the tables outlive any one connection.
func fileSQLite(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+t.TempDir()+"/cache.db?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// pgDSN is the Postgres server for the tests that need one, or a skip.
// Run them with
// `PGCACHE_TEST_DSN='postgres://user@localhost/db?sslmode=disable' go test`.
func pgDSN(t *testing.T) string {
	t.Helper()
	v := os.Getenv("PGCACHE_TEST_DSN")
	if v == "" {
		t.Skip("PGCACHE_TEST_DSN not set; skipping Postgres test")
	}
	return v
}

// postgresDB is a pool on a schema of the test's own, set as every
// connection's search_path and dropped with everything in it at the end.
func postgresDB(t *testing.T) *sql.DB {
	t.Helper()
	return migratetest.Postgres(t, func(dsn string) (*sql.DB, error) { return sql.Open("pgx", dsn) }, pgDSN(t))
}

// engine is one engine the tests run on: a fresh database, its Dialect
// and its sqlb dialect.
type engine struct {
	name    string
	open    func(t *testing.T) *sql.DB
	dialect pgcache.Dialect
	sqlb    render.Dialect
}

var engines = []engine{
	{"sqlite", fileSQLite, pgcache.SQLite, sqlite.Dialect{}},
	{"postgres", postgresDB, pgcache.Postgres, pg.Dialect{}},
}

// ledger is each row of the ledger table (a bare name, or one already
// quoted) as "owner:kind", in order.
func ledger(t *testing.T, db *sql.DB, table string) string {
	t.Helper()
	if !strings.HasPrefix(table, `"`) {
		table = `"` + table + `"`
	}
	rows, err := db.Query(`SELECT owner, kind FROM ` + table + ` ORDER BY seq`)
	if err != nil {
		t.Fatalf("read ledger: %v", err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var o, k string
		if err := rows.Scan(&o, &k); err != nil {
			t.Fatal(err)
		}
		out = append(out, o+":"+k)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return strings.Join(out, " ")
}

// roundTrip writes, reads and counts through c, so a migrated table is
// shown to work with this release's queries.
func roundTrip(t *testing.T, c *pgcache.Cache) {
	t.Helper()
	ctx := context.Background()
	if err := c.Set(ctx, "k", []byte("v"), 0); err != nil {
		t.Fatalf("set: %v", err)
	}
	if v, err := c.Get(ctx, "k"); err != nil || string(v) != "v" {
		t.Fatalf("get: %q, %v", v, err)
	}
	if n, err := c.Incr(ctx, "n", 2); err != nil || n != 2 {
		t.Fatalf("incr: %d, %v", n, err)
	}
}

// TestMigrate_TheReleasedTableIsAdopted runs Migrate on SQLite tables
// v0.1.0's Migrate made (no ledger), under the default name and custom
// ones: each is adopted as it is, its index renamed in place to the naming convention's name
// when that differs (cache_entries_expires_at -> cacheentry_expires_at,
// my_cache_expires_at -> mycache_expires_at; kv_expires_at keeps), with a
// change row for the rename and one state row; the tables are then what a
// fresh install makes, and a second Migrate writes nothing.
func TestMigrate_TheReleasedTableIsAdopted(t *testing.T) {
	ctx := context.Background()
	sqliteEngine := engines[0]
	db := fileSQLite(t)
	var want, tables []string
	for _, c := range []struct{ table, owner string }{
		{pgcache.DefaultTable, pgcache.Owner},
		{"kv", pgcache.Owner + "@kv"},
		{"my_cache", pgcache.Owner + "@my_cache"},
	} {
		if err := runReleased(db, c.table); err != nil {
			t.Fatal(err)
		}
		cc := pgcache.New(db, pgcache.WithDialect(pgcache.SQLite), pgcache.WithTable(c.table))
		changes, err := migrate.PlanDB(ctx, db, migrate.Config{Dialect: sqlite.Dialect{}}, cc.Contribution())
		if err != nil {
			t.Fatalf("%s: plan before Migrate: %v", c.table, err)
		}
		wantRenames(t, c.table, changes)
		if err := cc.Migrate(ctx); err != nil {
			t.Fatalf("%s: Migrate: %v", c.table, err)
		}
		if len(changes) != 0 {
			want = append(want, c.owner+":change")
		}
		want = append(want, c.owner+":state")
		if got := ledger(t, db, migrate.DefaultLedgerTable); got != strings.Join(want, " ") {
			t.Fatalf("%s: ledger after adoption:\n got %s\nwant %s", c.table, got, strings.Join(want, " "))
		}
		if err := cc.Migrate(ctx); err != nil {
			t.Fatal(err)
		}
		if got := ledger(t, db, migrate.DefaultLedgerTable); got != strings.Join(want, " ") {
			t.Fatalf("%s: a second Migrate wrote rows:\n got %s", c.table, got)
		}
		roundTrip(t, cc)
		tables = append(tables, c.table)
	}
	if got, want := schemaOf(t, db, sqliteEngine, tables, ""), freshSchemaOf(t, sqliteEngine, tables); got != want {
		t.Errorf("the adopted tables differ from a fresh install's:\n got %s\nwant %s", got, want)
	}
}

// TestMigrate_Fresh creates the table and its index on an empty database,
// on each engine, under the default name and a custom one (on Postgres a
// schema-qualified one too), and a second Migrate writes nothing.
func TestMigrate_Fresh(t *testing.T) {
	for _, e := range engines {
		t.Run(e.name, func(t *testing.T) {
			ctx := context.Background()
			db := e.open(t)
			tables := []string{pgcache.DefaultTable, "kv"}
			if e.dialect == pgcache.Postgres {
				var schema string
				if err := db.QueryRow(`SELECT current_schema()`).Scan(&schema); err != nil {
					t.Fatal(err)
				}
				if _, err := db.Exec(`CREATE SCHEMA ` + schema + `_app`); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _, _ = db.Exec(`DROP SCHEMA ` + schema + `_app CASCADE`) })
				tables = append(tables, schema+"_app.kv")
			}
			want := map[string][]string{}
			for _, table := range tables {
				c := pgcache.New(db, pgcache.WithDialect(e.dialect), pgcache.WithTable(table))
				if err := c.Migrate(ctx); err != nil {
					t.Fatalf("%s: %v", table, err)
				}
				owner := pgcache.Owner
				if table != pgcache.DefaultTable {
					owner += "@" + table
				}
				// One change creates the table with its index, then the state,
				// in the ledger beside the table: in its schema when it has one.
				lt := `"` + migrate.DefaultLedgerTable + `"`
				if s, _, ok := strings.Cut(table, "."); ok {
					lt = `"` + s + `".` + lt
				}
				want[lt] = append(want[lt], owner+":change", owner+":state")
				if got := ledger(t, db, lt); got != strings.Join(want[lt], " ") {
					t.Fatalf("%s: ledger %s:\n got %s\nwant %s", table, lt, got, strings.Join(want[lt], " "))
				}
				if err := c.Migrate(ctx); err != nil {
					t.Fatal(err)
				}
				if got := ledger(t, db, lt); got != strings.Join(want[lt], " ") {
					t.Fatalf("%s: a second Migrate wrote rows:\n got %s", table, got)
				}
				roundTrip(t, c)
			}
		})
	}
}

// TestContribution_InTheApplicationsOneAuto is an application that runs
// one migrate.Auto with a ledger of its own, on each engine: its own table
// and the cache's are on that one ledger, and a second start applies
// nothing.
func TestContribution_InTheApplicationsOneAuto(t *testing.T) {
	for _, e := range engines {
		t.Run(e.name, func(t *testing.T) {
			ctx := context.Background()
			db := e.open(t)
			notes := sqlb.Table{Name: "notes"}
			id := sqlb.Col[int64](notes, "id")
			var nt migrate.Table = pg.CreateTable(notes).Columns([]ddl.ColumnSpec{ddl.Column(id)}).Clause(pg.PrimaryKey(id))
			if e.dialect == pgcache.SQLite {
				nt = sqlite.CreateTable(notes).Columns([]ddl.ColumnSpec{ddl.Column(id)}).Clause(sqlite.PrimaryKey(id))
			}
			app := migrate.Contribution{Owner: "acme/notes", Generation: 1, Tables: []migrate.Table{nt}}
			c := pgcache.New(db, pgcache.WithDialect(e.dialect))
			cfg := migrate.Config{Dialect: e.sqlb, Ledger: migrate.LedgerConfig{Table: "acme_migrations"}}
			if _, err := migrate.Auto(ctx, db, cfg, app, c.Contribution()); err != nil {
				t.Fatal(err)
			}
			want := "acme/notes:change acme/notes:state " + pgcache.Owner + ":change " + pgcache.Owner + ":state"
			if got := ledger(t, db, "acme_migrations"); got != want {
				t.Fatalf("ledger:\n got %s\nwant %s", got, want)
			}
			res, err := migrate.Auto(ctx, db, cfg, app, c.Contribution())
			if err != nil || len(res.Applied) != 0 {
				t.Fatalf("second start: %v, applied %v", err, res.Applied)
			}
			if got := ledger(t, db, "acme_migrations"); got != want {
				t.Fatalf("a second start wrote rows:\n got %s", got)
			}
			roundTrip(t, c)
		})
	}
}

// TestPostgres_TheReleasedMigrateFailed records the bug this release fixes:
// v0.1.0's Migrate declared value BLOB, which Postgres does not have, so it
// failed on every Postgres database and no Postgres install made by it can
// exist.
func TestPostgres_TheReleasedMigrateFailed(t *testing.T) {
	db := postgresDB(t)
	err := runReleased(db, pgcache.DefaultTable)
	if err == nil || !strings.Contains(err.Error(), `type "blob" does not exist`) {
		t.Fatalf("the released Migrate on Postgres: want type \"blob\" does not exist, got %v", err)
	}
}

// TestPostgres_AHandMadeTableIsAdopted is a Postgres install made by hand
// around that bug, with BYTEA and the released index name: it is adopted
// with its index renamed in place to the naming convention's name, one
// change row for the rename and one state row, and is then what a fresh
// install makes.
func TestPostgres_AHandMadeTableIsAdopted(t *testing.T) {
	ctx := context.Background()
	db := postgresDB(t)
	for _, s := range []string{
		`CREATE TABLE cache_entries (key TEXT PRIMARY KEY, value BYTEA NOT NULL, expires_at BIGINT)`,
		`CREATE INDEX cache_entries_expires_at ON cache_entries (expires_at)`,
	} {
		if _, err := db.Exec(s); err != nil {
			t.Fatal(err)
		}
	}
	c := pgcache.New(db)
	changes, err := migrate.PlanDB(ctx, db, migrate.Config{Dialect: pg.Dialect{}}, c.Contribution())
	if err != nil {
		t.Fatal(err)
	}
	wantRenames(t, pgcache.DefaultTable, changes)
	if err := c.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if got, want := ledger(t, db, migrate.DefaultLedgerTable), pgcache.Owner+":change "+pgcache.Owner+":state"; got != want {
		t.Fatalf("ledger:\n got %s\nwant %s", got, want)
	}
	roundTrip(t, c)
	postgresEngine := engines[1]
	tables := []string{pgcache.DefaultTable}
	if got, want := schemaOf(t, db, postgresEngine, tables, ""), freshSchemaOf(t, postgresEngine, tables); got != want {
		t.Errorf("the adopted table differs from a fresh install's:\n got %s\nwant %s", got, want)
	}
}

// TestPostgres_Conformance runs the shared cache.Cache contract on Postgres,
// each case on a fresh schema migrated by Migrate: the test that would have
// caught the BLOB bug.
func TestPostgres_Conformance(t *testing.T) {
	pgDSN(t)
	cachetest.Run(t, func(t *testing.T) cache.Cache {
		c := pgcache.New(postgresDB(t))
		if err := c.Migrate(context.Background()); err != nil {
			t.Fatalf("migrate: %v", err)
		}
		return c
	})
}

// TestGenerations fails when either engine's declaration changes under the
// same Generation (rewrite testdata/generations.txt with
// SQLB_UPDATE_GENERATIONS=1 after raising it).
func TestGenerations(t *testing.T) {
	for _, e := range engines {
		c := pgcache.New(nil, pgcache.WithDialect(e.dialect))
		migratetest.Generations(t, "testdata/generations.txt", e.sqlb, c.Contribution())
	}
}
