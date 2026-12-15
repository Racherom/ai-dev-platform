#!/usr/bin/env bash
# control's start checks against the fake GitHub (spec 0003, AC-3), on the booted stack. CI only:
# it writes the fake's scenario file and recreates control, so never run it on a real host.
#   - a bad token (401), a token of another login, a repo the token cannot see (404) and a token
#     without push permission each stop control with exit 1 and one line naming the failed check
#   - an outage (503 three times) and a rate limit (403, x-ratelimit-remaining 0) keep control up:
#     it retries after 1s, 2s and 4s, or after the reset time, and then turns healthy
# It ends with the scenario back at ok and control healthy.
set -euo pipefail

here=$(cd "$(dirname "$0")" && pwd)
stack=(docker compose -f "$here/../compose.yaml" -f "$here/compose.yaml")
failed=0
fail() {
	echo "FAIL $*" >&2
	failed=1
}
pass() { echo "ok   $*"; }
scenario() { echo "$1" >"$here/scenario/name"; }
control_logs() { "${stack[@]}" logs --no-color --no-log-prefix control; }

[ "${ADP_GITHUB_API_URL:-}" = http://fake-github:8080/ ] ||
	{ echo "start-checks: CI only; ADP_GITHUB_API_URL must point at the fake GitHub" >&2; exit 1; }

# stops <scenario> <check>: a new control exits 1 and names the check
stops() {
	local name=$1 check=$2 id code logs line
	scenario "$name"
	# create, set no restart, then start: updating a container that restarts races its restart
	"${stack[@]}" up --no-start --no-deps --force-recreate control
	id=$("${stack[@]}" ps -a -q control)
	docker update --restart=no "$id" >/dev/null
	docker start "$id" >/dev/null
	code=$(timeout 180 docker wait "$id" || echo "still running after 180s")
	if [ "$code" = 1 ]; then pass "$name: control exits 1"; else fail "$name: control exit $code, want 1"; fi
	logs=$(control_logs)
	line=$(grep -F '"msg":"start check failed; control stops"' <<<"$logs" | tail -n1 || true)
	if grep -qF "\"check\":\"$check\"" <<<"$line"; then
		pass "$name: control names the failed check: $check"
	else
		fail "$name: no 'start check failed' line naming $check; last one: ${line:-none}"
	fi
	if grep -qF '"msg":"start checks passed; control is ready"' <<<"$logs"; then
		fail "$name: control turned ready"
	fi
}

# retries <scenario>: a new control turns healthy; prints the waits it logged, in seconds
retries() {
	local name=$1
	scenario "$name"
	if "${stack[@]}" up -d --no-deps --force-recreate --wait --wait-timeout 300 control; then
		pass "$name: control turned healthy" >&2 # stdout carries only the waits
	else
		fail "$name: control did not turn healthy"
	fi
	# slog writes a duration in nanoseconds
	control_logs | grep -F '"msg":"start check not passed yet; retrying"' |
		grep -oE '"wait":[0-9]+' | cut -d: -f2 | awk '{ printf "%d ", $1 / 1e9 }'
}

stops unauthorized "token login"
stops other-login "token login"
stops no-repo "repo"
stops no-push "repo push permission"

waits=$(retries "outage 3")
if [ "$waits" = "1 2 4 " ]; then
	pass "outage: control waited 1s, 2s and 4s"
else
	fail "outage: control waited ${waits:-never} (seconds), want 1 2 4"
fi

waits=$(retries "ratelimit 30")
read -r -a w <<<"$waits"
if [ "${#w[@]}" = 1 ] && [ "${w[0]}" -ge 20 ] && [ "${w[0]}" -le 30 ]; then
	pass "rate limit: control waited ${w[0]}s, until the reset time"
else
	fail "rate limit: control waited ${waits:-never} (seconds), want once, near 30"
fi

scenario ok
if "${stack[@]}" up -d --no-deps --force-recreate --wait --wait-timeout 300 control; then
	pass "control is healthy again with every answer good"
else
	fail "control did not turn healthy again"
fi

exit "$failed"
