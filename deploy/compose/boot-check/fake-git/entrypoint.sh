#!/bin/sh
# Copies the host key and the authorized key fixtures.sh made into place with the owner and modes
# sshd demands, then runs sshd in the foreground, logging to stderr.
set -eu
install -m 0600 /fixtures/host_ed25519 /etc/ssh/ssh_host_ed25519_key
install -d -m 0755 /etc/ssh/authorized
install -m 0644 /fixtures/authorized_keys /etc/ssh/authorized/git
exec /usr/sbin/sshd -D -e
