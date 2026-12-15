#!/usr/bin/env bash
# runner on an engine without gVisor (spec 0003, AC-7). CI only: it removes runsc from the Docker
# engine and restarts the engine, so run it last and never on a real host.
#   - runner logs "runsc runtime not registered; run setup.sh" and exits 1
set -euo pipefail

here=$(cd "$(dirname "$0")" && pwd)
stack=(docker compose -f "$here/../compose.yaml" -f "$here/compose.yaml")
failed=0
fail() {
	echo "FAIL $*" >&2
	failed=1
}
pass() { echo "ok   $*"; }

[ "${ADP_GITHUB_API_URL:-}" = http://fake-github:8080/ ] ||
	{ echo "runsc-check: CI only; ADP_GITHUB_API_URL must point at the fake GitHub" >&2; exit 1; }

sudo runsc uninstall
sudo systemctl restart docker
if docker info --format '{{json .Runtimes}}' | grep -q '"runsc"'; then
	echo "runsc-check: Docker still lists runsc" >&2
	exit 1
fi
pass "Docker no longer lists runsc"

"${stack[@]}" up -d --wait --wait-timeout 120 socket-proxy
# create, set no restart, then start: updating a container that restarts races its restart
"${stack[@]}" up --no-start --no-deps --force-recreate runner
id=$("${stack[@]}" ps -a -q runner)
docker update --restart=no "$id" >/dev/null
docker start "$id" >/dev/null
code=$(timeout 120 docker wait "$id" || echo "still running after 120s")
if [ "$code" = 1 ]; then pass "runner exits 1 without runsc"; else fail "runner exit $code, want 1"; fi
if "${stack[@]}" logs --no-color --no-log-prefix runner | grep -qF '"msg":"runsc runtime not registered; run setup.sh"'; then
	pass "runner logged: runsc runtime not registered; run setup.sh"
else
	fail "runner did not log the runsc hint"
fi

exit "$failed"
