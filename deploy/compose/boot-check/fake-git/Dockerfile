# The boot check's fake GitHub SSH endpoint (spec 0003, AC-3): sshd that lets the user `git` run
# git-shell against the bare repos fixtures.sh makes. Tests only; never on a real host.
FROM alpine:3.25@sha256:69447917796609cfd4bc55d0e4989e311549510ca3c5ee4eb768e25dce5f78bc
# adduser locks the account with "!", and sshd refuses a locked account even for a key, so the
# sed unlocks it without a password; the repos belong to the runner's user, hence safe.directory.
# GitHub serves git@github.com:o/n.git and ssh://git@github.com/o/n.git alike; here the first is
# relative to the home /srv/git and the second absolute, so /ci links to the same repos
RUN apk add --no-cache git openssh-server \
	&& adduser -D -h /srv/git -s /usr/bin/git-shell git \
	&& sed -i 's/^git:!/git:*/' /etc/shadow \
	&& git config --system --add safe.directory '*' \
	&& ln -s /srv/git/ci /ci
COPY sshd_config /etc/ssh/sshd_config
COPY entrypoint.sh /entrypoint.sh
EXPOSE 22
ENTRYPOINT ["/entrypoint.sh"]
