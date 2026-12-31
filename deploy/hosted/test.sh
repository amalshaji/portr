#!/bin/bash
# Check the setup files with Docker: the configs parse, and a backup uploads and
# restores into an empty database. SKIP_BUILD=1 uses images that already exist.
set -euo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
work="$(mktemp -d)"
project="portr-test-$$"

cleanup() {
	docker rm -f "$project-old" "$project-new" "$project-store" "$project-net" "$project-ca" \
		"$project-portr" "$project-caddy" >/dev/null 2>&1 || true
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

docker network create "$project" >/dev/null

echo "== customers' domains"
# A second Caddy plays the certificate authority, and a small server plays Portr.
cat >"$work/ca.Caddyfile" <<EOF
{
	skip_install_trust
}
ca.test {
	tls internal
	acme_server {
		allow {
			domains *.customer.test
		}
	}
}
EOF
cat >"$work/portr.py" <<'PY'
import http.server

class Portr(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        check = "/_portr/certificate-check?domain="
        if self.path.startswith(check):
            # Portr also refuses requests that a proxy passed on for a visitor.
            known = self.path == check + "dev.customer.test"
            self.send_response(200 if known and "X-Forwarded-For" not in self.headers else 403)
            self.end_headers()
            return
        self.send_response(200)
        self.end_headers()
        self.wfile.write(f"tunnel for {self.headers['Host']}".encode())

http.server.ThreadingHTTPServer(("127.0.0.1", 8001), Portr).serve_forever()
PY
sed "1a acme_ca https://ca.test/acme/local/directory\nacme_ca_root /ca.crt" "$here/caddy/Caddyfile" >"$work/Caddyfile"
docker run -d --name "$project-ca" --network "$project" --network-alias ca.test \
	-v "$work/ca.Caddyfile:/etc/caddy/Caddyfile:ro" portr-caddy >/dev/null
# Caddy and Portr share one network, as they do on the server.
docker run -d --name "$project-net" --network "$project" --network-alias dev.customer.test \
	--network-alias unknown.customer.test alpine:3.22 sleep 600 >/dev/null
docker run -d --name "$project-portr" --network "container:$project-net" \
	-v "$work/portr.py:/portr.py:ro" python:3-alpine python /portr.py >/dev/null
until docker cp -q "$project-ca:/data/caddy/pki/authorities/local/root.crt" "$work/ca.crt" 2>/dev/null; do sleep 0.5; done
chmod 644 "$work/ca.crt"
docker run -d --name "$project-caddy" --network "container:$project-net" --tmpfs /run/caddy \
	-e CLOUDFLARE_API_TOKEN="$(printf 'x%.0s' {1..40})" -v "$work/ca.crt:/ca.crt:ro" \
	-v "$work/Caddyfile:/etc/caddy/Caddyfile:ro" portr-caddy >/dev/null

visit() { docker run --rm --network "$project" -v "$work/ca.crt:/ca.crt:ro" curlimages/curl:latest -sS --cacert /ca.crt "$@"; }
works() {
	for _ in $(seq 30); do
		[ "$(visit https://dev.customer.test 2>/dev/null)" != "tunnel for dev.customer.test" ] || return 0
		sleep 1
	done
	echo "the customer's domain does not work $1" >&2
	docker logs --tail 20 "$project-caddy" >&2
	return 1
}
certificate() { docker exec "$project-caddy" sh -c 'cat $(find /data -name dev.customer.test.crt)' | sha256sum; }
works "at first"
first="$(certificate)"
docker restart -t 5 "$project-caddy" >/dev/null
works "after Caddy restarts"
docker restart -t 1 "$project-portr" >/dev/null
works "after Portr restarts"
docker stop -t 1 "$project-portr" >/dev/null
docker restart -t 5 "$project-caddy" >/dev/null
visit https://dev.customer.test >/dev/null 2>&1 || true # Caddy starts first and gets no answer
docker start "$project-portr" >/dev/null
works "after both restart"
[ "$(certificate)" = "$first" ] || {
	echo "a restart asked for a new certificate" >&2
	exit 1
}
if visit https://unknown.customer.test 2>/dev/null; then
	echo "Caddy got a certificate for a domain that Portr doesn't know" >&2
	exit 1
fi
if docker exec "$project-caddy" find /data -name 'unknown*' | grep -q .; then
	echo "Caddy asked for a certificate for a domain that Portr doesn't know" >&2
	exit 1
fi
status="$(visit -o /dev/null -w '%{http_code}' -H 'Host: 127.0.0.1:8001' \
	'https://dev.customer.test/_portr/certificate-check?domain=dev.customer.test')"
[ "$status" = 421 ] || {
	echo "visitors can reach Portr's internal address ($status)" >&2
	exit 1
}

echo "== backup and restore"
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

echo "== monitor.sh reports payment problems"
# Stand-ins for the dashboard's command and for its log, which reads on from the
# place in the cursor file like the real one.
mkdir "$work/bin"
cat >"$work/bin/docker" <<'SH'
#!/bin/sh
cat missing
SH
cat >"$work/bin/journalctl" <<'SH'
#!/bin/bash
for option; do [[ $option != --cursor-file=* ]] || cursor="${option#*=}"; done
seen="$(cat "$cursor" 2>/dev/null || echo 0)"
tail -n "+$((seen + 1))" log
[ ! -f broken ] || exit 1
wc -l <log >"$cursor"
SH
chmod +x "$work/bin/"*
: >"$work/missing"
cat >"$work/log" <<'LOG'
2026/12/29 06:00:00 INFO Ended a subscription team_id=7 subscription=sub_1 status=cancelled
2026/12/29 06:00:01 WARN Refused a payment message with a wrong signature
2026/12/29 06:00:02 ERRO Failed to load plans team_id=7 error="x ERRO y alert=payments"
LOG
payments() {
	: >"$work/heartbeats"
	(cd "$work" && PATH="$work/bin:$PATH" STATE_DIRECTORY="$work/state" \
		HEARTBEAT_PAYMENTS="http://127.0.0.1:$(cat port)/payments" ./monitor.sh payments 2>/dev/null) || true
}
expect() {
	[ "$(cat "$work/heartbeats")" = "$1" ] || {
		echo "expected: $1" >&2
		echo "got: $(cat "$work/heartbeats")" >&2
		exit 1
	}
}
payments
expect "" # no Razorpay keys yet
echo "PORTR_RAZORPAY_KEY_ID=rzp_test_1" >>"$work/server.env"
payments
expect "/payments "
error='2026/12/29 06:01:00 ERRO Failed to handle a payment message alert=payments error="database is down"'
echo "$error" >>"$work/log"
touch "$work/broken"
payments # the log can't be read, so the place in it must stay
expect "/payments/fail could not read the dashboard's log"
rm "$work/broken"
payments
expect "/payments/fail 1x Failed to handle a payment message"
payments # nothing new, but nobody has seen it yet
expect "/payments/fail 1x Failed to handle a payment message"
echo "$error" >>"$work/log"
echo '2026/12/29 06:02:00 ERRO A replaced subscription was charged, refund the payment alert=payments team_id=7 payment=pay_1' >>"$work/log"
payments
expect "/payments/fail 1x A replaced subscription was charged, refund the payment
2x Failed to handle a payment message"
rm "$work/state/payment-problems"
payments
expect "/payments "
echo "1x no message from Razorpay about a payment that was due" >"$work/missing"
payments
expect "/payments/fail 1x no message from Razorpay about a payment that was due"

echo "ok"
