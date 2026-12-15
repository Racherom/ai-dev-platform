#!/usr/bin/env bash
# The task setup checks of spec 0003 that need a fresh host. CI only: it deletes .env and secrets/
# between runs, so never run it on a real host.
#   setup-checks.sh no-runsc         before gVisor is installed: setup stops early with the install
#                                    hint and writes nothing (AC-1)
#   setup-checks.sh values <dir>     after fixtures.sh <dir>: a bad repo URL, a bad login and a key
#                                    with a passphrase each stop setup with a hint naming the value;
#                                    then setup on a terminal asks exactly four things, never shows
#                                    the token, copies the key (adding the final newline) and writes
#                                    .env with three values; a rerun asks nothing and keeps all
#                                    (AC-2). It leaves no .env and no secrets/ behind.
set -euo pipefail

here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../../.." && pwd)
env_file="$here/../.env"
failed=0
fail() {
	echo "FAIL $*" >&2
	failed=1
}
pass() { echo "ok   $*"; }
clean() { sudo rm -rf "$root/secrets" "$env_file"; }
# plain <file>: a terminal transcript without colour codes and carriage returns
plain() { sed -e 's/\x1b\[[0-9;]*m//g' -e 's/\r$//' "$1"; }

[ "${ADP_GITHUB_API_URL:-}" = http://fake-github:8080/ ] ||
	{ echo "setup-checks: CI only; ADP_GITHUB_API_URL must point at the fake GitHub" >&2; exit 1; }

# setup_fails <name> <hint> [-u VAR] <VAR=value...>: setup without a terminal and with that env
# stops with exit 1 and prints the hint (env takes -u only before the assignments)
setup_fails() {
	local name=$1 hint=$2 out code=0
	shift 2
	clean
	out=$(env "$@" task setup </dev/null 2>&1) || code=$?
	if [ "$code" != 0 ] && grep -qF -- "$hint" <<<"$out"; then
		pass "$name stops setup with: $hint"
	else
		fail "$name: exit $code, want a stop with '$hint'; output: $out"
	fi
}

case "${1:-}" in
no-runsc)
	if docker info --format '{{json .Runtimes}}' | grep -q '"runsc"'; then
		echo "setup-checks: Docker lists runsc; run this before gVisor is installed" >&2
		exit 1
	fi
	setup_fails "a host without runsc" "Docker does not list the gVisor runtime runsc" \
		ADP_SETUP_REPO_URL=file:///srv/git/ci/boot.git ADP_SETUP_PLATFORM_LOGIN=adp-ci
	if grep -qF "https://gvisor.dev/docs/user_guide/install/" <<<"$(env task setup </dev/null 2>&1 || true)"; then
		pass "the hint links the gVisor install guide"
	else
		fail "the hint does not link the gVisor install guide"
	fi
	if [ -e "$env_file" ] || sudo test -e "$root/secrets"; then
		fail "setup wrote .env or secrets/ before it stopped"
	else
		pass "setup wrote nothing before it stopped"
	fi
	;;
values)
	dir=${2:?usage: setup-checks.sh values <dir fixtures.sh wrote>}
	good=(ADP_SETUP_GITHUB_TOKEN_FILE="$dir/github_token" ADP_SETUP_SSH_KEY_FILE="$dir/ssh_key")
	setup_fails "an https repo URL" "repo URL 'https://github.com/o/n.git'" "${good[@]}" \
		ADP_SETUP_REPO_URL=https://github.com/o/n.git ADP_SETUP_PLATFORM_LOGIN=adp-ci
	# without ADP_GITHUB_API_URL setup takes only GitHub URLs, as on a real host
	setup_fails "a repo URL on another host" "repo URL 'git@gitlab.com:o/n.git'" \
		-u ADP_GITHUB_API_URL "${good[@]}" ADP_SETUP_REPO_URL=git@gitlab.com:o/n.git ADP_SETUP_PLATFORM_LOGIN=adp-ci
	setup_fails "the login adp-" "login 'adp-'" "${good[@]}" \
		ADP_SETUP_REPO_URL=file:///srv/git/ci/boot.git ADP_SETUP_PLATFORM_LOGIN=adp-
	ssh-keygen -q -t ed25519 -N "a passphrase" -C adp-passphrase -f "$dir/ssh_key_passphrase"
	setup_fails "a key with a passphrase" "it has a passphrase" \
		ADP_SETUP_GITHUB_TOKEN_FILE="$dir/github_token" ADP_SETUP_SSH_KEY_FILE="$dir/ssh_key_passphrase" \
		ADP_SETUP_REPO_URL=file:///srv/git/ci/boot.git ADP_SETUP_PLATFORM_LOGIN=adp-ci
	clean

	# the same key without its final newline, so the copy must add it
	head -c -1 "$dir/ssh_key" >"$dir/ssh_key_nonl"
	token=$(head -n1 "$dir/github_token")
	printf '%s\n' file:///srv/git/ci/boot.git adp-ci "$token" "$dir/ssh_key_nonl" >"$dir/answers"
	code=0
	python3 -I "$here/prompt-check.py" "$dir/answers" "$dir/transcript" || code=$?
	if [ "$code" = 0 ]; then pass "setup on a terminal finished"; else fail "setup on a terminal: exit $code"; fi
	prompts=$(plain "$dir/transcript" | grep -aoE '(Repo SSH URL|GitHub login of the platform account|API token of the platform account|Path to the SSH private key)[^:]*:' | sed -E 's/ \(.*//; s/:$//' | paste -sd '|')
	if [ "$prompts" = "Repo SSH URL|GitHub login of the platform account|API token of the platform account|Path to the SSH private key" ]; then
		pass "setup asked exactly four things: $prompts"
	else
		fail "setup asked: ${prompts:-nothing}"
	fi
	if grep -qaF -- "$token" "$dir/transcript"; then fail "the terminal showed the token"; else pass "the terminal never showed the token"; fi
	if [ -f "$dir/ssh_key_nonl" ]; then pass "the key is still at the path given (copied, not moved)"; else fail "the key is gone from the path given"; fi
	if [ -z "$(sudo tail -c1 "$root/secrets/control/ssh_key")" ]; then
		pass "secrets/control/ssh_key ends in a newline"
	else
		fail "secrets/control/ssh_key does not end in a newline"
	fi
	keys=$(grep -v '^#' "$env_file" | cut -d= -f1 | paste -sd ' ')
	if [ "$keys" = "ADP_REPO_URL ADP_PLATFORM_LOGIN DOCKER_GID" ]; then
		pass ".env holds only ADP_REPO_URL, ADP_PLATFORM_LOGIN and DOCKER_GID"
	else
		fail ".env holds: $keys"
	fi
	cp "$env_file" "$dir/env.before"

	: >"$dir/answers"
	code=0
	python3 -I "$here/prompt-check.py" "$dir/answers" "$dir/transcript.rerun" || code=$?
	if [ "$code" = 0 ]; then pass "the rerun finished"; else fail "the rerun: exit $code"; fi
	if grep -qaE 'Repo SSH URL|GitHub login|API token|Path to the SSH' "$dir/transcript.rerun"; then
		fail "the rerun asked: $(cat "$dir/transcript.rerun")"
	else
		pass "the rerun asked nothing"
	fi
	if [ "$(plain "$dir/transcript.rerun" | grep -ac '^kept ')" = 3 ]; then
		pass "the rerun printed kept for every secret file"
	else
		fail "the rerun did not keep every secret file: $(cat "$dir/transcript.rerun")"
	fi
	if diff -q "$dir/env.before" "$env_file" >/dev/null; then pass "the rerun kept .env"; else fail "the rerun changed .env"; fi
	rm -f "$dir/answers" "$dir/transcript" "$dir/transcript.rerun" "$dir/env.before" "$dir/ssh_key_nonl" "$dir"/ssh_key_passphrase*
	clean
	;;
*)
	echo "usage: setup-checks.sh no-runsc | values <dir>" >&2
	exit 2
	;;
esac

exit "$failed"
