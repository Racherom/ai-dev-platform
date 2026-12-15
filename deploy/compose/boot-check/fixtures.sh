#!/usr/bin/env bash
# Makes what the boot check needs (spec 0003, Critical test scenarios, Boot):
#   - a bare repo at boot-check/repos/ci/boot.git with one commit on `trunk`, the repo the fake
#     GitHub names (owner ci, name boot, default branch trunk); compose mounts it into control
#   - a throwaway API token and SSH key in <dir>, for task setup's ADP_SETUP_* variables
# Neither the token nor the key reaches a real service. A rerun replaces everything.
# Usage: fixtures.sh <dir>
set -euo pipefail

out=${1:?usage: fixtures.sh <dir for the token and the key>}
here=$(cd "$(dirname "$0")" && pwd)
repos="$here/repos"

rm -rf "$repos"
src=$(mktemp -d)
trap 'rm -rf "$src"' EXIT
git init -q -b trunk "$src"
echo "# boot check" >"$src/README.md"
git -C "$src" add README.md
git -C "$src" -c user.name=adp-ci -c user.email=adp-ci@example.invalid commit -q -m "chore: seed the boot check repo"
mkdir -p "$repos/ci"
git clone -q --bare "$src" "$repos/ci/boot.git"
# control reads the repo as uid 65532
chmod -R a+rX "$repos"

mkdir -p "$out"
rm -f "$out/github_token" "$out/ssh_key" "$out/ssh_key.pub"
echo "ghp_bootcheck" >"$out/github_token"
ssh-keygen -q -t ed25519 -N "" -C adp-boot-check -f "$out/ssh_key"
echo "fixtures: repo file:///srv/git/ci/boot.git (in control), token and key in $out"
