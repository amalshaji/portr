#!/bin/bash
# Check the setup files with Docker: the configs parse, and a backup uploads and
# restores into an empty database. SKIP_BUILD=1 uses images that already exist.
set -euo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
work="$(mktemp -d)"
project="portr-test-$$"

cleanup() {
	docker rm -f "$project-old" "$project-new" "$project-store" >/dev/null 2>&1 || true
	docker network rm "$project" >/dev/null 2>&1 || true
	[ -z "${heartbeats:-}" ] || kill "$heartbeats" 2>/dev/null || true
	rm -rf "$work"
}
trap cleanup EXIT

if [ -z "${SKIP_BUILD:-}" ]; then
	docker build -q -t portr-caddy "$here/caddy"
	docker build -q -t portr-backup "$here/backup"
fi

echo "== compose.yaml"
cp "$here/compose.yaml" "$work/"
for name in server caddy backup; do cp "$here/$name.env.example" "$work/$name.env"; done
DASHBOARD_VERSION=1.0.0 TUNNEL_VERSION=1.0.0 docker compose -f "$work/compose.yaml" --profile backup --profile canary config >"$work/config"
tunnel="$(sed -n '/^  tunnel:/,/^  [a-z]/p' "$work/config")"
for limit in PORTR_MAX_TCP_CONNECTIONS_PER_TUNNEL PORTR_MAX_HTTP_REQUESTS_PER_TUNNEL PORTR_MAX_CLIENTS_PER_TUNNEL; do
	# The tunnel server enforces the limits. Missing or 0 means no limit.
	grep -qE "^ +$limit: \"?[1-9]" <<<"$tunnel" || {
		echo "set $limit in compose.yaml" >&2
		exit 1
	}
done

echo "== Caddyfile"
docker run --rm -e CLOUDFLARE_API_TOKEN="$(printf 'x%.0s' {1..40})" \
	-v "$here/caddy/Caddyfile:/etc/caddy/Caddyfile:ro" portr-caddy \
	caddy validate --config /etc/caddy/Caddyfile

echo "== backup and restore"
docker network create "$project" >/dev/null
for name in old new; do
	docker run -d --name "$project-$name" --network "$project" \
		-e POSTGRES_PASSWORD=test postgres:18-alpine >/dev/null
done
mkdir -m 777 "$work/store"
cat >"$work/store.py" <<'PY'
import base64, hashlib, http.server

class Store(http.server.BaseHTTPRequestHandler):
    def do_PUT(self):
        body = self.rfile.read(int(self.headers["Content-Length"]))
        assert base64.b64encode(hashlib.md5(body).digest()).decode() == self.headers["Content-MD5"]
        assert self.headers["Authorization"].startswith("AWS4-HMAC-SHA256 Credential=id/")
        with open("/store/" + self.path.rsplit("/", 1)[1], "wb") as file:
            file.write(body)
        self.send_response(200)
        self.end_headers()

http.server.HTTPServer(("", 9000), Store).serve_forever()
PY
docker run -d --name "$project-store" --network "$project" -v "$work/store:/store" \
	-v "$work/store.py:/store.py:ro" python:3-alpine python /store.py >/dev/null

wait_for() {
	for _ in $(seq 30); do
		# The image restarts PostgreSQL once during setup, so ask over TCP.
		docker exec "$1" pg_isready -q -h 127.0.0.1 -U postgres && return
		sleep 1
	done
	echo "$1 did not start" >&2
	return 1
}
wait_for "$project-old"
wait_for "$project-new"

admin() { docker exec -i "$project-$1" psql -qAt -v ON_ERROR_STOP=1 -U postgres "${@:2}"; }
admin old -c "create role doadmin login createdb createrole"
docker cp -q "$here/database.sql" "$project-old:/tmp/"
printf 'app\nread\n' | docker exec -i "$project-old" psql -q -U doadmin -d postgres -f /tmp/database.sql >/dev/null
docker exec "$project-old" psql -q -U portr -d portr \
	-c "create table item (id serial primary key, name text); insert into item (name) values ('kept')"
admin new -c "create role portr login password 'app'" -c "create database portr owner portr"

docker run --rm --entrypoint age-keygen portr-backup >"$work/age.key" 2>/dev/null
recipient="$(sed -n 's/^# public key: //p' "$work/age.key")"
run() { docker run --rm --network "$project" -e PGDATABASE=portr "$@"; }

run -e PGHOST="$project-old" -e PGUSER=portr_backup -e PGPASSWORD=read \
	-e AGE_RECIPIENT="$recipient" -e BACKUP_ENDPOINT="http://$project-store:9000" \
	-e BACKUP_REGION=test -e BACKUP_BUCKET=bucket -e BACKUP_KEY_ID=id -e BACKUP_KEY_SECRET=secret \
	portr-backup
backup="$(ls "$work"/store/*.dump.age)"
if grep -q kept "$backup"; then
	echo "the backup is not encrypted" >&2
	exit 1
fi

restore=(-e PGHOST="$project-new" -e PGUSER=portr -e PGPASSWORD=app
	-v "$backup:/backup.age:ro" -v "$work/age.key:/age.key:ro"
	portr-backup restore.sh /backup.age /age.key)
run "${restore[@]}"
[ "$(admin new -d portr -c 'select name from item')" = kept ]
if run "${restore[@]}" 2>/dev/null; then
	echo "restore overwrote a database that has data" >&2
	exit 1
fi

echo "== monitor.sh reports a failure"
cat >"$work/heartbeats.py" <<'PY'
import http.server, sys

class Heartbeats(http.server.BaseHTTPRequestHandler):
    def do_POST(self):
        body = self.rfile.read(int(self.headers["Content-Length"])).decode()
        with open(sys.argv[1] + "/heartbeats", "a") as file:
            print(self.path, body, file=file)
        self.send_response(200)
        self.end_headers()

server = http.server.HTTPServer(("127.0.0.1", 0), Heartbeats)
with open(sys.argv[1] + "/port", "w") as file:
    print(server.server_port, file=file)
server.serve_forever()
PY
python3 "$work/heartbeats.py" "$work" &
heartbeats=$!
until [ -s "$work/port" ]; do sleep 0.1; done
cp "$here/monitor.sh" "$work/"
# There is no Portr project in this folder, so its services are missing.
if (cd "$work" && DASHBOARD_VERSION=1.0.0 TUNNEL_VERSION=1.0.0 COMPOSE_PROJECT_NAME="$project" \
	HEARTBEAT_SERVER="http://127.0.0.1:$(cat port)/server" ./monitor.sh server 2>/dev/null); then
	echo "monitor.sh passed without a running server" >&2
	exit 1
fi
grep -q '^/server/fail .*' "$work/heartbeats"
grep -q 'caddy is not created' "$work/heartbeats"

echo "ok"
