#!/bin/sh
# Dump the database, encrypt it and upload it to the backup provider.
# The connection comes from the PG* variables that libpq reads.
set -eu
set -o pipefail

: "${AGE_RECIPIENT:?}" "${BACKUP_ENDPOINT:?}" "${BACKUP_REGION:?}" "${BACKUP_BUCKET:?}"
: "${BACKUP_KEY_ID:?}" "${BACKUP_KEY_SECRET:?}"

name="portr-$(date -u +%Y%m%dT%H%M%SZ).dump.age"
file="/work/$name"
rm -f /work/*.age
trap 'rm -f "$file"' EXIT

pg_dump --format=custom --no-owner --no-privileges |
	age --encrypt --recipient "$AGE_RECIPIENT" --output "$file"

md5="$(openssl md5 -binary "$file" | base64)"

# --config keeps the key out of the process list. Buckets with a default
# retention refuse uploads without Content-MD5.
printf 'user = "%s:%s"\n' "$BACKUP_KEY_ID" "$BACKUP_KEY_SECRET" |
	curl --config - --fail-with-body --silent --show-error \
		--retry 5 --retry-connrefused --max-time 1800 \
		--aws-sigv4 "aws:amz:$BACKUP_REGION:s3" \
		--header "Content-MD5: $md5" \
		--upload-file "$file" \
		"$BACKUP_ENDPOINT/$BACKUP_BUCKET/$name"

echo "uploaded $name ($(wc -c <"$file") bytes)"

if [ -n "${BACKUP_PING_URL:-}" ]; then
	curl --fail --silent --show-error --retry 5 --max-time 30 --output /dev/null "$BACKUP_PING_URL"
fi
