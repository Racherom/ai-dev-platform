#!/usr/bin/env bash
# The SSH start checks on the booted stack (spec 0003, AC-3 and AC-4), after check.sh. CI only: it
# rewrites ADP_REPO_URL in .env and overwrites secrets/control/ssh_key, so never run it on a real
# host. Needs sudo for the key and the fake GitHub (ADP_GITHUB_API_URL, ADP_COMPOSE_OVERRIDE).
#   1. ADP_REPO_URL moves to git@fake-git:ci/boot.git: control passes ls-remote over SSH with the
#      key task setup placed, trusting the host key the fake /meta names, and clones the repo
#      again because origin changed (AC-4)
#   1b. the same repo as ssh://git@fake-git/ci/boot.git: control asks GitHub for ci/boot, the
#      owner and name of that URL form, and passes ls-remote again
#   2. a key the git host does not know: control logs the failed check "ssh ls-remote" and
#      exits 1 (AC-3)
set -euo pipefail

here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../../.." && pwd)
env_file="$here/../.env"
ssh_url=git@fake-git:ci/boot.git

[ "${ADP_GITHUB_API_URL:-}" = http://fake-github:8080/ ] ||
	{ echo "ssh-check: CI only; ADP_GITHUB_API_URL must point at the fake GitHub" >&2; exit 1; }
stack=(docker compose -f "$here/../compose.yaml" -f "$here/compose.yaml")
failed=0
fail() {
	echo "FAIL $*" >&2
	failed=1
}
pass() { echo "ok   $*"; }
# has <logs> <fixed string>: one JSON log line holds the string
has() { grep -qF -- "$2" <<<"$1"; }

# 1. the repo over SSH, with the key setup placed
sed -i "s|^ADP_REPO_URL=.*|ADP_REPO_URL=$ssh_url|" "$env_file"
if "${stack[@]}" up -d --wait --wait-timeout 300 control; then
	pass "control is healthy with ADP_REPO_URL=$ssh_url"
else
	fail "control did not turn healthy with ADP_REPO_URL=$ssh_url"
fi
logs=$("${stack[@]}" logs --no-color --no-log-prefix control)
for want in '"msg":"ls-remote passed"' \
	'"msg":"workspace origin differs from ADP_REPO_URL; cloning again"' \
	'"msg":"start checks passed; control is ready"'; do
	if has "$logs" "$want"; then pass "control logged $want"; else fail "control did not log $want"; fi
done
if grep -qE '"msg":"workspace cloned".*"branch":"trunk"' <<<"$logs"; then
	pass "control cloned the repo over SSH at trunk"
else
	fail "no 'workspace cloned' line with branch trunk after the switch to SSH"
fi

# 1b. the same repo in the ssh:// form: owner and name come from that URL too (Value sourcing)
ssh_form=ssh://git@fake-git/ci/boot.git
sed -i "s|^ADP_REPO_URL=.*|ADP_REPO_URL=$ssh_form|" "$env_file"
if "${stack[@]}" up -d --wait --wait-timeout 300 control; then
	pass "control is healthy with ADP_REPO_URL=$ssh_form"
else
	fail "control did not turn healthy with ADP_REPO_URL=$ssh_form"
	"${stack[@]}" logs --no-color --no-log-prefix control | tail -n 20 >&2
fi
logs=$("${stack[@]}" logs --no-color --no-log-prefix control)
for want in '"msg":"github call","method":"GET","path":"/repos/ci/boot","status":200' \
	'"msg":"ls-remote passed"' \
	'"msg":"start checks passed; control is ready"'; do
	if has "$logs" "$want"; then pass "control logged $want"; else fail "control did not log $want"; fi
done

# 2. a key the git host does not know
key_dir=$(mktemp -d)
trap 'rm -rf "$key_dir"' EXIT
ssh-keygen -q -t ed25519 -N "" -C adp-unknown -f "$key_dir/ssh_key"
sudo install -m 0400 -o 65532 -g 65532 "$key_dir/ssh_key" "$root/secrets/control/ssh_key"
# a new container, so compose mounts the new key file; no restart, so it stays exited with its code
# create, set no restart, then start: updating a container that restarts races its restart
"${stack[@]}" up --no-start --no-deps --force-recreate control
id=$("${stack[@]}" ps -a -q control)
docker update --restart=no "$id" >/dev/null
docker start "$id" >/dev/null
code=$(timeout 180 docker wait "$id" || echo "still running after 180s")
if [ "$code" = 1 ]; then pass "control exits 1 with an unknown SSH key"; else fail "control exit: $code, want 1"; fi
logs=$("${stack[@]}" logs --no-color --no-log-prefix control)
line=$(grep -F '"msg":"start check failed; control stops"' <<<"$logs" | tail -n1 || true)
if has "$line" '"check":"ssh ls-remote"'; then
	pass "control names the failed check: ssh ls-remote"
else
	fail "no 'start check failed' line naming ssh ls-remote; last one: ${line:-none}"
fi
if has "$line" 'unable to authenticate'; then
	pass "the git host refused the key (an auth failure, not a network error)"
else
	fail "the failed check is not an SSH auth failure: ${line:-none}"
fi
if has "$logs" '"msg":"start checks passed; control is ready"'; then
	fail "control turned ready with an unknown SSH key"
fi

exit "$failed"
