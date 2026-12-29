#!/bin/bash
# monitor.sh <check>...
# Run checks on the server and report each one to its heartbeat address in
# monitor.env. A failed check reports what is wrong. If the whole server is down,
# the heartbeats stop, and the monitoring service alerts because of that.
# shellcheck disable=SC2329 # the checks are called by name
set -uo pipefail
cd "$(dirname "$0")" || exit 1

set -a
# shellcheck source=/dev/null
[ ! -f monitor.env ] || . ./monitor.env
set +a

DISK_LIMIT="${DISK_LIMIT:-85}"
MEMORY_LIMIT="${MEMORY_LIMIT:-90}"
CERTIFICATE_DAYS="${CERTIFICATE_DAYS:-10}"
STATE_DIRECTORY="${STATE_DIRECTORY:-/var/lib/portr-monitor}"

# Each check prints one line per problem and nothing when all is well.

check_server() {
	local used total available service state
	used="$(df --output=pcent / | tr -dc 0-9)"
	[ "$used" -lt "$DISK_LIMIT" ] || echo "disk is $used% full"

	total="$(awk '$1 == "MemTotal:" {print $2}' /proc/meminfo)"
	available="$(awk '$1 == "MemAvailable:" {print $2}' /proc/meminfo)"
	used=$((100 - available * 100 / total))
	[ "$used" -lt "$MEMORY_LIMIT" ] || echo "memory is $used% used"

	for service in dashboard tunnel caddy; do
		state="$(docker compose ps --all --format '{{.State}} {{.Health}}' "$service" 2>/dev/null)"
		case "$state" in
		"running healthy" | "running starting" | "running ") ;;
		*) echo "$service is ${state:-not created}" ;;
		esac
	done
}

check_database() {
	curl --fail --silent --show-error --max-time 15 --output /dev/null \
		http://127.0.0.1:8000/api/v1/readiness 2>&1 || true
}

check_certificates() {
	local name certificate
	for name in app.portr.dev portr.space tunnel.portr.space; do
		if ! certificate="$(timeout 15 openssl s_client -connect 127.0.0.1:443 -servername "$name" \
			-verify_hostname "$name" -verify_return_error </dev/null 2>/dev/null)"; then
			echo "$name has no valid certificate"
		elif ! openssl x509 -noout -checkend $((CERTIFICATE_DAYS * 86400)) <<<"$certificate" >/dev/null; then
			echo "$name's certificate expires in less than $CERTIFICATE_DAYS days"
		fi
	done
}

check_email() {
	local output
	if ! output="$(docker compose exec -T dashboard ./portrd send-test-email "${MONITOR_EMAIL:?}" 2>&1)"; then
		echo "could not send an email: $output"
	fi
}

# Without Razorpay's keys, as in the beta, there are no payments to check.
takes_payments() {
	grep -qE '^PORTR_RAZORPAY_KEY_ID=.' server.env 2>/dev/null
}

# The monitoring service is another company, so tell it only the kind of problem
# and how often. The ids are in the log and in payment-problems.
check_payments() {
	local log="$STATE_DIRECTORY/payment-log" problems="$STATE_DIRECTORY/payment-problems"
	docker compose exec -T dashboard ./portrd check-payments 2>/dev/null ||
		echo "could not look for missing payment messages"

	# An error is logged once, so keep it until staff delete the file. The place in
	# the log moves on only after the errors are saved.
	mkdir -p "$STATE_DIRECTORY"
	touch "$problems"
	[ ! -f "$log" ] || cp "$log" "$log.new"
	if journalctl --quiet --output=cat --cursor-file="$log.new" CONTAINER_NAME=portr-dashboard-1 >"$log.lines" &&
		{ grep -E '^[0-9/]+ [0-9:]+ ERRO [^=]+ alert=payments( |$)' "$log.lines" >>"$problems" || [ $? = 1 ]; }; then
		[ ! -f "$log.new" ] || mv "$log.new" "$log"
	else
		echo "could not read the dashboard's log"
	fi
	rm -f "$log.lines"
	sed -E 's/^[^ ]+ [^ ]+ ERRO ([^=]+) alert=payments.*/\1/' "$problems" | sort | uniq -c | sed -E 's/^ *([0-9]+) /\1x /'
}

failed=0
for check in "$@"; do
	if ! declare -F "check_$check" >/dev/null; then
		echo "unknown check: $check" >&2
		exit 2
	fi
	[ "$check" != payments ] || takes_payments || continue
	problems="$("check_$check")"
	heartbeat="HEARTBEAT_${check^^}"
	url="${!heartbeat:-}"

	if [ -n "$problems" ]; then
		failed=1
		echo "$check: $problems" >&2
		url="${url:+$url/fail}"
	fi
	if [ -z "$url" ]; then
		echo "$check: $heartbeat is not set, so nobody was told" >&2
		failed=1
	elif ! curl --fail --silent --show-error --retry 3 --max-time 20 --output /dev/null \
		--data-raw "$problems" "$url"; then
		echo "$check: could not reach the monitoring service" >&2
		failed=1
	fi
done
exit "$failed"
