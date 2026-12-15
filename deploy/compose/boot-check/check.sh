#!/usr/bin/env bash
# Checks the booted stack (spec 0003, Critical test scenarios, Boot), after task setup and task up
# with this folder's compose.yaml added:
#   - the stack alone (compose.yaml) has exactly control, runner and socket-proxy outside the checks
#     profile, and the booted stack publishes no host port (AC-1)
#   - control, runner and socket-proxy each pass their health check (AC-1)
#   - control passed its start checks and cloned the repo at the default branch the API named (AC-3, AC-4)
#   - one GitHub call each for GET /user, /repos/ci/boot and /meta, then ls-remote, the clone and
#     ready, in that order (AC-3, AC-4)
set -euo pipefail

here=$(cd "$(dirname "$0")" && pwd)
base=(docker compose -f "$here/../compose.yaml")
stack=("${base[@]}" -f "$here/compose.yaml")
failed=0
fail() {
	echo "FAIL $*" >&2
	failed=1
}
pass() { echo "ok   $*"; }

services=$("${base[@]}" config --services | sort | paste -sd ' ')
if [ "$services" = "control runner socket-proxy" ]; then
	pass "the stack has exactly control, runner and socket-proxy"
else
	fail "the stack has these services outside the checks profile: $services"
fi

published=$("${stack[@]}" config --format json | jq -r '[.services[] | select(.ports) | .ports[]] | length')
if [ "$published" = 0 ]; then pass "no published host port"; else fail "$published published host ports"; fi

for svc in control runner socket-proxy; do
	id=$("${stack[@]}" ps -q "$svc")
	health=$([ -n "$id" ] && docker inspect -f '{{.State.Health.Status}}' "$id" || echo "not running")
	if [ "$health" = healthy ]; then pass "$svc is healthy"; else fail "$svc is $health"; fi
done

# control logs one JSON object per line
logs=$("${stack[@]}" logs --no-color --no-log-prefix control)
if grep -qE '"msg":"workspace cloned".*"branch":"trunk"' <<<"$logs"; then
	pass "control cloned the repo at trunk, the default branch the API named"
else
	fail "no 'workspace cloned' line with branch trunk in control's logs"
fi
if grep -qF '"msg":"start checks passed; control is ready"' <<<"$logs"; then
	pass "control passed its start checks"
else
	fail "no 'start checks passed' line in control's logs"
fi

# the start sequence: one GitHub call each for the login, the repo and the host keys, then the SSH
# check, the clone and ready, in that order (AC-3, AC-4)
want=('"msg":"github call","method":"GET","path":"/user","status":200'
	'"msg":"github call","method":"GET","path":"/repos/ci/boot","status":200'
	'"msg":"github call","method":"GET","path":"/meta","status":200'
	'"msg":"ls-remote passed"'
	'"msg":"workspace cloned"'
	'"msg":"start checks passed; control is ready"')
last=0
for w in "${want[@]}"; do
	lines=$(grep -nF -- "$w" <<<"$logs" | cut -d: -f1)
	count=$(grep -c . <<<"$lines" || true)
	if [ "$count" != 1 ]; then
		fail "control logged $w $count times, want once"
		continue
	fi
	if [ "$lines" -gt "$last" ]; then pass "control logged $w once, in order"; else fail "control logged $w out of order"; fi
	last=$lines
done

exit "$failed"
