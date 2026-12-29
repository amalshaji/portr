#!/bin/sh
# restore.sh <backup.dump.age> <age-key-file>
# Restore a backup into the empty database that the PG* variables point to.
set -eu
set -o pipefail

if [ $# -ne 2 ]; then
	echo "usage: restore.sh <backup.dump.age> <age-key-file>" >&2
	exit 2
fi

tables="$(psql --no-psqlrc --tuples-only --no-align --command \
	"select count(*) from pg_catalog.pg_tables where schemaname = 'public'")"
if [ "$tables" != "0" ]; then
	echo "refusing: database ${PGDATABASE:-} on ${PGHOST:-} already has $tables tables" >&2
	exit 1
fi

dump="$(mktemp)"
trap 'rm -f "$dump"' EXIT

age --decrypt --identity "$2" --output "$dump" "$1"
pg_restore --no-owner --no-privileges --exit-on-error --single-transaction \
	--dbname "${PGDATABASE:?}" "$dump"
echo "restored $1"
