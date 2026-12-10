// Command gen makes the upgrade fixtures' databases with a released
// github.com/ubgo/cache-pg (the version go.mod requires): the default
// table, "kv" and "my_cache", each holding three rows, migrated by that
// release's Migrate; on Postgres also "pgcache_upgrade_app.my_cache", a
// schema-qualified table with its own ledger in that schema. gen.sh runs it
// and dumps the result; see testdata/upgrade/README.md.
//
// Usage: gen postgres <dsn> | gen sqlite <file>
package main

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"strings"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	pgcache "github.com/ubgo/cache-pg"
	_ "modernc.org/sqlite"
)

// SchemaApp is the schema of the schema-qualified table on Postgres. The
// ledger owner and state name it, so the test loads the fixture under this
// same name.
const SchemaApp = "pgcache_upgrade_app"

func main() {
	if len(os.Args) != 3 {
		fail(fmt.Errorf("usage: gen postgres <dsn> | gen sqlite <file>"))
	}
	eng, dsn := os.Args[1], os.Args[2]
	driver, dialect := "pgx", pgcache.Postgres
	tables := []string{pgcache.DefaultTable, "kv", "my_cache"}
	if eng == "sqlite" {
		driver, dialect = "sqlite", pgcache.SQLite
	}
	db, err := sql.Open(driver, dsn)
	fail(err)
	defer db.Close()
	if eng == "postgres" {
		_, err = db.Exec(`CREATE SCHEMA ` + SchemaApp)
		fail(err)
		tables = append(tables, SchemaApp+".my_cache")
	}
	ctx := context.Background()
	// A fixed clock, so the rows' expires_at is the same on every run.
	clock := func() time.Time { return time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC) }
	for _, table := range tables {
		c := pgcache.New(db, pgcache.WithDialect(dialect), pgcache.WithTable(table), pgcache.WithClock(clock))
		fail(c.Migrate(ctx))
		fail(c.Set(ctx, "alpha", []byte("first value"), 0))
		fail(c.Set(ctx, "beta", []byte("second value"), 24*time.Hour))
		_, err := c.Incr(ctx, "hits", 3)
		fail(err)
	}
	if eng == "sqlite" {
		dumpSQLite(db)
	}
}

// dumpSQLite prints db as one SQL script: every table as SQLite stores its
// CREATE TABLE, its rows as INSERTs written with SQLite's own quote(), then
// every index that is not a primary key's, each in the order it was made.
func dumpSQLite(db *sql.DB) {
	var tables, indexes []string
	var creates = map[string]string{}
	rows, err := db.Query(`SELECT type, name, sql FROM sqlite_master WHERE sql IS NOT NULL ORDER BY rowid`)
	fail(err)
	for rows.Next() {
		var kind, name, ddl string
		fail(rows.Scan(&kind, &name, &ddl))
		creates[name] = ddl
		if kind == "table" {
			tables = append(tables, name)
		} else {
			indexes = append(indexes, name)
		}
	}
	fail(rows.Err())
	fail(rows.Close())
	for _, table := range tables {
		fmt.Printf("%s;\n", creates[table])
		var cols []string
		info, err := db.Query(`SELECT name FROM pragma_table_info(?) ORDER BY cid`, table)
		fail(err)
		for info.Next() {
			var col string
			fail(info.Scan(&col))
			cols = append(cols, "quote(\""+col+"\")")
		}
		fail(info.Err())
		fail(info.Close())
		data, err := db.Query(`SELECT ` + strings.Join(cols, ` || ',' || `) + ` FROM "` + table + `" ORDER BY rowid`)
		fail(err)
		for data.Next() {
			var values string
			fail(data.Scan(&values))
			fmt.Printf("INSERT INTO \"%s\" VALUES (%s);\n", table, values)
		}
		fail(data.Err())
		fail(data.Close())
	}
	for _, index := range indexes {
		fmt.Printf("%s;\n", creates[index])
	}
}

func fail(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
