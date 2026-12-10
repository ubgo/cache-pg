#!/usr/bin/env bash
# gen.sh: rebuild the upgrade fixtures in testdata/upgrade/ from the release
# go.mod requires (see ../README.md). Needs docker and Go; starts a
# throwaway postgres:17 container and removes it at exit.
#   cd testdata/upgrade/gen && ./gen.sh
set -euo pipefail
cd "$(dirname "$0")"
ver=$(go list -m -f '{{.Version}}' github.com/ubgo/cache-pg)
out=../$ver
work=$(mktemp -d)
name=pgcache-fixture-$$
trap 'docker rm -f "$name" >/dev/null 2>&1 || true; rm -rf "$work"' EXIT
mkdir -p "$out"
go build -o "$work/gen" .

# SQLite: the generator makes the file and prints it as one script.
"$work/gen" sqlite "file:$work/cache.db" | gzip -n > "$out/sqlite.sql.gz"

# Postgres 17 (the oldest supported here; its dump loads on 18 too).
docker run -d --rm --name "$name" -e POSTGRES_USER=t -e POSTGRES_PASSWORD=t -e POSTGRES_DB=t -p 127.0.0.1::5432 postgres:17 >/dev/null
until docker exec "$name" pg_isready -qU t -d t; do sleep 1; done
sleep 2
port=$(docker port "$name" 5432 | head -1 | cut -d: -f2)
"$work/gen" postgres "postgres://t:t@127.0.0.1:$port/t?sslmode=disable"
# The unqualified tables are written without "public." so the test loads
# them into a schema of its own; the schema-qualified one keeps its schema.
docker exec "$name" pg_dump -U t -d t --inserts --no-owner --no-privileges --no-comments -n public -n pgcache_upgrade_app |
  grep -v -E '^(SET [a-z_]+ = .*;|SELECT pg_catalog\.set_config\(.*;|-- .*|--|\\(un)?restrict .*|CREATE SCHEMA public;)$' |
  sed -e 's/\bpublic\.//g' | gzip -n > "$out/postgres.sql.gz"
ls -l "$out"
