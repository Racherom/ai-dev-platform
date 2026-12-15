#!/usr/bin/env bash
# Checks on the booted stack that need no fake answer (spec 0003). CI only: it deletes the volumes
# and starts a labelled container, so never run it on a real host.
#   - runner mounts only run-logs and its clients token, never the API token or the SSH key (AC-5)
#   - after docker compose down -v, task up turns healthy again and control clones afresh (AC-4)
#   - while runner lists a run, a new control leaves the workspace as it is (AC-4, R-5)
set -euo pipefail

here=$(cd "$(dirname "$0")" && pwd)
stack=(docker compose -f "$here/../compose.yaml" -f "$here/compose.yaml")
failed=0
fail() {
	echo "FAIL $*" >&2
	failed=1
}
pass() { echo "ok   $*"; }
control_logs() { "${stack[@]}" logs --no-color --no-log-prefix control; }

[ "${ADP_GITHUB_API_URL:-}" = http://fake-github:8080/ ] ||
	{ echo "stack-checks: CI only; ADP_GITHUB_API_URL must point at the fake GitHub" >&2; exit 1; }

# 1. runner's mounts
id=$("${stack[@]}" ps -q runner)
mounts=$(docker inspect "$id" --format '{{range .Mounts}}{{.Destination}}{{"\n"}}{{end}}' | sed '/^$/d' | sort | paste -sd ' ')
if [ "$mounts" = "/run/secrets/clients/control /var/lib/adp/run-logs" ]; then
	pass "runner mounts only run-logs and its clients token"
else
	fail "runner mounts: $mounts"
fi
sources=$(docker inspect "$id" --format '{{range .Mounts}}{{.Source}} {{end}}')
if grep -qE 'github_token|ssh_key|runner_token' <<<"$sources"; then
	fail "runner mounts a control secret: $sources"
else
	pass "runner holds no API token, SSH key or control side token"
fi

# 2. a fresh host: no volume survives
"${stack[@]}" down -v
if docker volume ls -q | grep -qxE 'adp-workspace|adp-gitdir'; then
	fail "a workspace volume survived down -v: $(docker volume ls -q | paste -sd ' ')"
else
	pass "down -v removed the workspace volumes"
fi
if timeout 660 task up; then pass "task up turned healthy after down -v"; else fail "task up after down -v"; fi
if control_logs | grep -qE '"msg":"workspace cloned".*"branch":"trunk"'; then
	pass "control cloned the repo afresh at trunk"
else
	fail "no 'workspace cloned' line after down -v"
fi

# 3. a live run: runner lists containers labelled adp.managed=true
live=adp-boot-check-live-run
docker rm -f "$live" >/dev/null 2>&1 || true
docker run -d --name "$live" --label adp.managed=true --label adp.run=test busybox:1.37.0 sleep 600 >/dev/null
if "${stack[@]}" up -d --no-deps --force-recreate --wait --wait-timeout 300 control; then
	pass "control turned healthy with a live run"
else
	fail "control did not turn healthy with a live run"
fi
logs=$(control_logs)
if grep -qF '"msg":"runner lists a run; the workspace is left as it is"' <<<"$logs"; then
	pass "control saw the live run and left the workspace"
else
	fail "no 'runner lists a run' line"
fi
if grep -qE '"msg":"workspace (emptied|cloned)"' <<<"$logs"; then
	fail "control touched the workspace while a run was live"
else
	pass "no 'workspace emptied' or 'workspace cloned' line while the run was live"
fi
docker rm -f "$live" >/dev/null

exit "$failed"
