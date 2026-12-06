#!/usr/bin/env bash
# One time host setup for the stack (spec 0003, AC-2). Run it with sudo, through `task setup`:
#   - stops early unless Docker lists the gVisor runtime (runsc)
#   - asks for four values: the repo URL, the platform login, the API token (no echo) and the path
#     to the SSH private key (copied, never moved); it checks their format only, with no network call
#   - writes deploy/compose/.env with ADP_REPO_URL, ADP_PLATFORM_LOGIN and DOCKER_GID (none secret)
#   - writes four secret files under secrets/, mode 0400, owned by the uid of the one container that
#     reads each; an existing file is never read and never overwritten
# A rerun asks only for what is missing. For CI, set ADP_SETUP_REPO_URL, ADP_SETUP_PLATFORM_LOGIN,
# ADP_SETUP_GITHUB_TOKEN_FILE and ADP_SETUP_SSH_KEY_FILE and it asks nothing. ADP_GITHUB_API_URL
# (tests only) allows a repo URL on another host or a file:// URL, as control does.
set -euo pipefail

here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../.." && pwd)
env_file="$here/.env"
secrets="$root/secrets"

APP_UID=65532 # distroless nonroot: control, runner, binding-check
DEFAULT_API=https://api.github.com/

# the patterns of catalog/modules/control/module.yaml
login_re='^[A-Za-z0-9]([A-Za-z0-9-]{0,37}[A-Za-z0-9])?$'
github_url_re='^(git@github\.com:|ssh://git@github\.com/)[A-Za-z0-9-]+/[A-Za-z0-9._-]+\.git$'
test_url_re='^(git@[a-z0-9.-]+:[A-Za-z0-9-]+/[A-Za-z0-9._-]+\.git|ssh://git@[a-z0-9.-]+(:[0-9]+)?/[A-Za-z0-9-]+/[A-Za-z0-9._-]+\.git|file:///.+)$'

die() { echo "setup: $*" >&2; exit 1; }

[ "$(id -u)" -eq 0 ] || die "run me with sudo (task setup), so each secret can be owned by its reader's uid"
for cmd in openssl docker ssh-keygen install; do
	command -v "$cmd" >/dev/null || die "$cmd is required"
done

# ask <var> <prompt> [silent]: reads one line from the terminal; stops when there is none
ask() {
	local __var=$1 prompt=$2 silent=${3:-} value
	[ -t 0 ] || die "no terminal to ask for: $prompt. Set the ADP_SETUP_* variables (see the top of setup.sh)"
	if [ -n "$silent" ]; then
		read -r -s -p "$prompt: " value
		echo
	else
		read -r -p "$prompt: " value
	fi
	printf -v "$__var" '%s' "$value"
}

# 1. the sandbox runtime
runtimes=$(docker info --format '{{json .Runtimes}}') || die "docker info failed; is the Docker engine running?"
case "$runtimes" in
*'"runsc"'*) ;;
*) die "Docker does not list the gVisor runtime runsc. Install gVisor and register it:
  https://gvisor.dev/docs/user_guide/install/   (then: sudo runsc install && sudo systemctl restart docker)
and run task setup again." ;;
esac

# 2. .env: the repo URL and the login (kept on a rerun), and the docker group id
env_value() { [ -f "$env_file" ] && sed -n "s/^$1=//p" "$env_file" | tail -n1; }
repo_url=$(env_value ADP_REPO_URL || true)
login=$(env_value ADP_PLATFORM_LOGIN || true)
[ -n "$repo_url" ] || repo_url=${ADP_SETUP_REPO_URL:-}
[ -n "$repo_url" ] || ask repo_url "Repo SSH URL (like git@github.com:owner/name.git)"
[ -n "$login" ] || login=${ADP_SETUP_PLATFORM_LOGIN:-}
[ -n "$login" ] || ask login "GitHub login of the platform account"

api=${ADP_GITHUB_API_URL:-$DEFAULT_API}
if [ "$api" = "$DEFAULT_API" ]; then
	[[ "$repo_url" =~ $github_url_re ]] ||
		die "repo URL '$repo_url' is not git@github.com:<owner>/<name>.git or ssh://git@github.com/<owner>/<name>.git"
else
	[[ "$repo_url" =~ $test_url_re ]] || die "repo URL '$repo_url' is not an SSH or file:// URL"
fi
[[ "$login" =~ $login_re ]] || die "login '$login' is not a GitHub login (letters, digits and inner hyphens, at most 39)"
docker_gid=$(stat -c %g /var/run/docker.sock) || die "cannot stat /var/run/docker.sock"

{
	echo "# written by deploy/compose/setup.sh; not secret. Rerun setup to fill what is missing."
	echo "ADP_REPO_URL=$repo_url"
	echo "ADP_PLATFORM_LOGIN=$login"
	echo "DOCKER_GID=$docker_gid"
} >"$env_file.tmp"
mv "$env_file.tmp" "$env_file"
chmod 0644 "$env_file"
[ -n "${SUDO_UID:-}" ] && chown "$SUDO_UID:${SUDO_GID:-$SUDO_UID}" "$env_file"

# 3. secrets
umask 077
install -d -m 0700 -o 0 -g 0 "$secrets" "$secrets/control" "$secrets/runner" "$secrets/runner/clients"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

# place <tmp> <secret path>: installs tmp as the secret file, mode 0400, owned by the reader
place() {
	install -m 0400 -o "$APP_UID" -g "$APP_UID" "$1" "$secrets/$2"
	echo "created  secrets/$2"
}

# the API token: one line, no spaces
if [ -f "$secrets/control/github_token" ]; then
	echo "kept     secrets/control/github_token"
else
	if [ -n "${ADP_SETUP_GITHUB_TOKEN_FILE:-}" ]; then
		[ -f "$ADP_SETUP_GITHUB_TOKEN_FILE" ] || die "ADP_SETUP_GITHUB_TOKEN_FILE '$ADP_SETUP_GITHUB_TOKEN_FILE' is no file"
		token=$(head -n1 "$ADP_SETUP_GITHUB_TOKEN_FILE")
	else
		ask token "API token of the platform account (not shown)" silent
	fi
	token=${token%$'\r'}
	[[ "$token" =~ ^[A-Za-z0-9_]+$ ]] || die "the API token is empty or holds characters a GitHub token never has"
	printf '%s' "$token" >"$work/github_token"
	unset token
	place "$work/github_token" control/github_token
fi

# the SSH key: copied, checked unencrypted and of type ed25519 or RSA, ending in a newline
if [ -f "$secrets/control/ssh_key" ]; then
	echo "kept     secrets/control/ssh_key"
else
	key_path=${ADP_SETUP_SSH_KEY_FILE:-}
	[ -n "$key_path" ] || ask key_path "Path to the SSH private key (it is copied, not moved)"
	[ -f "$key_path" ] || die "'$key_path' is no file"
	cp "$key_path" "$work/ssh_key"
	[ -z "$(tail -c1 "$work/ssh_key")" ] || echo >>"$work/ssh_key"
	chmod 0600 "$work/ssh_key"
	pub=$(ssh-keygen -y -P "" -f "$work/ssh_key" 2>/dev/null) ||
		die "'$key_path' is no private key, or it has a passphrase; give an unencrypted ed25519 or RSA key"
	case "$pub" in
	ssh-ed25519\ * | ssh-rsa\ *) ;;
	*) die "'$key_path' is a ${pub%% *} key; give an ed25519 or RSA key" ;;
	esac
	place "$work/ssh_key" control/ssh_key
fi

# the binding token control sends to runner: one value, one file on each side, made once
consumer="$secrets/control/runner_token" provider="$secrets/runner/clients/control"
if [ -f "$consumer" ] && [ -f "$provider" ]; then
	echo "kept     secrets/control/runner_token and secrets/runner/clients/control"
elif [ -f "$consumer" ] || [ -f "$provider" ]; then
	die "only one side of the binding token exists; delete secrets/control/runner_token and
  secrets/runner/clients/control, then run task setup again"
else
	openssl rand -hex 32 | tr -d '\n' >"$work/runner_token"
	place "$work/runner_token" control/runner_token
	place "$work/runner_token" runner/clients/control
fi

# every folder must be traversable by the daemon only; it mounts the files as root
find "$secrets" -type d -exec chown 0:0 {} + -exec chmod 0700 {} +

echo "setup done: ADP_REPO_URL=$repo_url ADP_PLATFORM_LOGIN=$login DOCKER_GID=$docker_gid. Next: task up"
