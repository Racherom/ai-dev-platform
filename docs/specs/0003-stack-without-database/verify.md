# Verify: Stack without a database · spec 0003 · updated 2026-12-15
_Steps derived from spec 0003 acceptance criteria and its Value sourcing table. `/check verify` runs these; `/test` locks the durable ones. The runtime steps need a host with Docker, the compose plugin and gVisor (`runsc`) registered. A step marked `CI: Boot job` runs in the Boot job of `.github/workflows/ci.yml` against the fake GitHub in `deploy/compose/boot-check/`; its log is the evidence._

## UI / manual
- [x] On a host without `runsc`, run `task setup` → it stops before asking anything, with the gVisor install hint → AC-1 (CI: Boot job, `setup-checks.sh no-runsc`)
- [x] Run `task setup` with a terminal and no `ADP_SETUP_*` set → it asks exactly four things: the repo URL, the platform login, the API token (typed text not shown) and the path to the SSH key → AC-2 (CI: Boot job, `setup-checks.sh values`)
- [x] In that run, give `https://github.com/o/n.git`, then (on a rerun) `git@gitlab.com:o/n.git`, a login `adp-`, and a key with a passphrase → each stops setup with a hint naming the value → AC-2 (CI: Boot job, `setup-checks.sh values`)
- [x] After a good run, check the key you pointed at is still in place (copied, not moved) and `secrets/control/ssh_key` ends in a newline → AC-2 (CI: Boot job, `setup-checks.sh values`)
- [x] Rerun `task setup` → it asks nothing, prints `kept` for every secret file, and `.env` keeps the same three values → AC-2 (CI: Boot job, `setup-checks.sh values`)

## Commands
- [x] `cat deploy/compose/.env` → only `ADP_REPO_URL`, `ADP_PLATFORM_LOGIN` and `DOCKER_GID` (plus the comment line) → AC-2 (CI: Boot job, `setup-checks.sh values`)
- [x] `sudo stat -c '%n %a %u' secrets/control/* secrets/runner/clients/control` → four files, each `400 65532` → AC-2, AC-5
- [x] CI path: `ADP_SETUP_REPO_URL=… ADP_SETUP_PLATFORM_LOGIN=… ADP_SETUP_GITHUB_TOKEN_FILE=… ADP_SETUP_SSH_KEY_FILE=… task setup` with stdin closed → no prompt, setup done → AC-2 (CI: Boot job, `Set up without a prompt`)
- [x] `task build && task up` → returns within 10 minutes; `docker compose -f deploy/compose/compose.yaml ps` shows `control`, `runner` and `socket-proxy`, each healthy → AC-1 (CI: Boot job, `task up`, `check.sh`)
- [x] `docker compose -f deploy/compose/compose.yaml config` → no `postgres`, `provision`, `*-migrate` or `caddy` service, no `pgdata` or Caddy volume, no `ports:` anywhere → AC-1 (CI: Boot job, `check.sh`)
- [x] `docker compose logs control` → one `github call` line each for `GET /user`, `GET /repos/<owner>/<name>` and `GET /meta`, then `ls-remote passed`, `workspace cloned` with the default branch and its commit, then `start checks passed` → AC-3, AC-4 (CI: Boot job, `check.sh`)
- [x] Value sourcing, default branch: on a repo whose default branch is not `main`, read the `workspace cloned` log line (the image has no shell) → its `branch` is the repo's `default_branch` → AC-4 (CI: Boot job, `check.sh`: the fake repo's default branch is `trunk`)
- [x] Value sourcing, owner and name: set `ADP_REPO_URL` to `ssh://git@github.com/<owner>/<name>.git` in `.env`, `task up` → the `GET /repos/<owner>/<name>` line names the same repo → AC-3 (CI: Boot job, `ssh-check.sh`, with `ssh://git@fake-git/ci/boot.git`)
- [x] Put another account's token in `secrets/control/github_token`, restart `control` → it logs `start check failed; control stops` with `"check":"token login"` and restarts in a loop; `/readyz` never turns 200 → AC-3 (CI: Boot job, `start-checks.sh`, `unauthorized` and `other-login`)
- [x] Use a token without push access to the repo → `"check":"repo push permission"`, exit 1 → AC-3 (CI: Boot job, `start-checks.sh`, `no-push`)
- [x] Use an SSH key GitHub does not know → `"check":"ssh ls-remote"` with a bad value, exit 1 → AC-3 (CI: Boot job, `boot-check/ssh-check.sh`, against a fake git host)
- [x] Value sourcing, rate limit: point `ADP_GITHUB_API_URL` at a fake that answers `/user` with `403` and `x-ratelimit-remaining: 0`, `x-ratelimit-reset: <now+60>` → `control` stays up, logs `retrying` with `wait` near 60s, then turns ready when the fake answers 200 → AC-3 (CI: Boot job, `start-checks.sh`, `ratelimit 30`)
- [x] Value sourcing, outage: the same fake answering `503` three times → `retrying` waits of 1s, 2s, 4s, then ready → AC-3 (CI: Boot job, `start-checks.sh`, `outage 3`)
- [x] `docker compose down -v` (secrets and `.env` kept), then `task up` → healthy again, a fresh clone in the log → AC-4 (CI: Boot job, `stack-checks.sh`)
- [x] Changed origin: with the stack down, swap the repo URL in `.env` to another repo you own, `task up` → `workspace origin differs from ADP_REPO_URL; cloning again` and a clone of the new repo → AC-4 (CI: Boot job, `ssh-check.sh`)
- [x] Live run: start a container labelled `adp.managed=true` and `adp.run=test` (any image), restart `control` → `runner lists a run; the workspace is left as it is`, no `workspace emptied` line; remove the container afterwards → AC-4, R-5 (CI: Boot job, `stack-checks.sh`)
- [x] `task check-secrets` → every line `ok`, exit 0 (no value in compose config, image history, container env or logs; modes and uids; rerun keeps values) → AC-5 (CI: Boot job)
- [x] `docker inspect adp-runner-1 --format '{{json .Mounts}}'` and the runner secrets → only `run-logs` and `clients/control`; no API token or SSH key in `runner` → AC-5 (CI: Boot job, `stack-checks.sh`)
- [x] `task check-bindings` → `404` with control's token, `401` without or with a wrong token, `200` on `/healthz` → AC-6 (CI: Boot job, `task check-bindings`)
- [x] `grep -A3 '^uses:' catalog/modules/*/module.yaml` → only `control` has `uses:` (runner); `runner` has none → AC-6
- [x] `task check-proxy` → `POST /v1.47/containers/x/exec` answers 403 and `GET /_ping` succeeds → AC-7 (CI: Boot job, `task check-proxy`)
- [x] Unregister `runsc` (or point `ADP_SANDBOX_RUNTIME` checks at an engine without it) and start `runner` → it logs `runsc runtime not registered; run setup.sh` and exits 1 → AC-7 (CI: Boot job, `runsc-check.sh`)
- [x] `grep -nE 'pgx|goose|riverqueue' libs/go.mod services/*/go.mod` → nothing; `go list -deps ./...` in each of `libs`, `services/control`, `services/runner` → no `jackc/pgx`, `pressly/goose` or `riverqueue` package → AC-8
- [x] `grep -n toolchain go.work libs/go.mod services/*/go.mod` → each says `go1.27.5`; `go.work` lists only `./libs`, `./services/control`, `./services/runner` → AC-8
- [x] `git ls-files | grep -E 'migrations/|cmd/migrate|dbmigrate|provision.sh|Caddyfile|services/(forge|scheduler)/'` → nothing → AC-8
- [x] `task generate && git diff --exit-code`, `task lint`, `task test`, `task vulncheck`, `task build` → each passes; the build makes `adp/control:dev` and `adp/runner:dev` → AC-8

## Acceptance-criteria coverage
- AC-1: `task setup` without `runsc`, `task up` plus `ps`, `compose config`
- AC-2: the four prompts, bad values, copy not move, rerun, `.env` content, file modes, the `ADP_SETUP_*` path
- AC-3: the start log, bad token, no push, unknown key, rate limit, outage, owner and name sourcing (also covered by `go test` in `services/control`: `runloop`, `forge`, `workspace`, `cmd/control`)
- AC-4: clone at the default branch, `down -v` then `up`, changed origin, live run left alone
- AC-5: `task check-secrets`, the runner mounts
- AC-6: `task check-bindings`, the catalog `uses:` lines
- AC-7: `task check-proxy`, `runner` without `runsc`
- AC-8: the `go.mod` and `go list -deps` checks, the toolchain lines, the removed files, the five task gates
