# 0003. Stack without a database

**Date**: 2026-11-28 · **Updated**: 2026-11-28 (spec 0004 refines R-2's branch rule and R-3: only a run that ends `done` commits); 2026-12-06 (toolchain `go1.27.4` for GO-2026-6859; AC-8 checks our `go.mod` files and `go list -deps`, since the sdk itself requires pgx); 2026-12-15 (toolchain `go1.27.5` for GO-2026-7038, GO-2026-7049, GO-2026-7051 and GO-2026-7052)
**Status**: In Progress
**Supersedes**: [0001](../0001-stack-architecture/index.md)

## Summary

The platform shrinks to two Go services and holds no database at all. `control` holds the whole GitHub identity of the platform account (the API token and the SSH key), polls GitHub for work, keeps one checkout of the repo, and does every git step in code. `runner` holds only access to Docker and starts each agent run in a gVisor sandbox (a container with its own user space kernel), which sees the checkout with its `.git` folder read only. Postgres, the job queue, migrations, `provision` and Caddy leave the stack, so `task up` needs only four settings: the repo URL, the SSH key, the API token and the platform account's login. All lasting state lives in the repo and its GitHub issues, so a fresh host with those four values carries on where the last one stopped.

## Rationale

Reasoning and options: see [rationale.md](rationale.md).

## Requirements

**User stories**:
- As the admin, I want the stack to need only the repo URL, an SSH key, an API token and a login, so that setting up or replacing a host takes minutes and nothing local is worth backing up.
- As the admin, I want the server as a whole to act like one person on GitHub, so that every branch, commit and comment it makes is one I could have made by hand.
- As a later feature builder (#4 to #9), I want the git, run call and polling rules already fixed, so that I build on them instead of deciding them again.

**Acceptance criteria** (feature #27 builds and `/check verify` checks these):
- **AC-1**: After `task setup` and `task up`, exactly three services outside the `checks` profile run, `control`, `runner` and `socket-proxy`, and each passes its check in *Health checks*. `docker compose config` names no `postgres`, `provision`, `*-migrate` or `caddy` service, no `pgdata` or Caddy volume, and no published host port. On a host without `runsc`, `task setup` stops early with a hint.
- **AC-2**: `task setup` asks for exactly four values: the repo URL, the platform login, the API token (read without echo) and the path to the SSH private key (copied, never moved). It checks format only and makes no network call: the repo URL and login patterns, and the key with `ssh-keygen -y -P ""` (which fails on a key with a passphrase), ed25519 or RSA only. It writes `deploy/compose/.env` with `ADP_REPO_URL`, `ADP_PLATFORM_LOGIN` and `DOCKER_GID` and nothing else (compose passes the first two to `control` as environment), plus the secret files in *Secrets and config* with `install -m 0400 -o <uid> -g <uid>`, the key file ending in a newline. A rerun asks only for a file that does not exist, never reads an existing one, and keeps every value. With `ADP_SETUP_REPO_URL`, `ADP_SETUP_PLATFORM_LOGIN`, `ADP_SETUP_GITHUB_TOKEN_FILE` and `ADP_SETUP_SSH_KEY_FILE` set, it runs with no prompt. A value that fails a check stops setup with a hint.
- **AC-3**: At start `control` runs one sequence in one goroutine and turns ready (`AddReady`) once at its end: first `GET /v1/runs` on `runner` (any run listed means reattach, and the workspace is not touched, R-5); then the token's login equals `ADP_PLATFORM_LOGIN` (ignoring case), the repo answers with push permission, `GET /meta` gives the SSH host keys, and the SSH key passes an `ls-remote` against `ADP_REPO_URL`; then the open or clone in AC-4. A 401, a 403 that is not a rate limit, a 404, a login mismatch, a missing push permission, an SSH auth failure, or a host key mismatch that remains after reading `/meta` once more stops `control` with exit 1 and one problem line naming the check. A network error, a GitHub 5xx or a rate limit (a 429, or a 403 with `x-ratelimit-remaining: 0` or `Retry-After`) keeps `control` running with `/readyz` at 503 and retries: after `Retry-After` or the reset time for a rate limit, else with backoff from 1 second doubling to 60 seconds. A retry that later finds a bad value stops with exit 1.
- **AC-4**: Nothing on any volume is needed. After `docker compose down -v` (volumes gone, `secrets/` and `.env` kept), `task up` reaches healthy within its 10 minute wait. `control` clones `ADP_REPO_URL` in full (not shallow) into `adp-gitdir` and `adp-workspace` at the default branch head, and reads its first work from GitHub only. When no run is live, a workspace that `control` cannot open, or whose `origin` URL differs from `ADP_REPO_URL`, is emptied and cloned again. While `runner` lists a run, the start never empties, resets or clones.
- **AC-5**: The API token and the SSH key exist only in the `control` container. `runner` holds only its clients token (and the Claude credential once #6 adds it). `task check-secrets` finds no secret value in `docker compose config`, in `docker history` of either image, in the `docker inspect` environment of any container, or in `docker compose logs`. Each secret file has mode `0400` and the reader's uid.
- **AC-6**: The catalog declares only `control` uses `runner`, and `runner` uses nothing. `task check-bindings` calls `GET /v1/binding-check` on `runner` with `control`'s token and gets 404 (token accepted, no route). No token or a wrong token gets 401, and `/healthz` answers 200 without a token (the sdk checks, unchanged from spec 0001).
- **AC-7**: When `GET /info` does not list `runsc`, `runner` logs `runsc runtime not registered; run setup.sh` and exits 1. `task check-proxy` shows `POST /v1.47/containers/x/exec` failing with 403 and `GET /_ping` succeeding (unchanged from spec 0001).
- **AC-8**: The database code is gone. `go.work` lists only `libs`, `services/control` and `services/runner`. No `go.mod` of ours (`libs`, `services/control`, `services/runner`) names pgx, goose or River, and `go list -deps ./...` in each module lists no package from them, so none is linked into a binary. The module graph may still show pgx, because the ModularPlatform sdk requires it for its `postgresql` binding; that is expected and not a failure. Every `go.mod` and `go.work` names toolchain `go1.27.5`. No `migrations/`, `cmd/migrate`, `libs/dbmigrate`, `provision.sh` or `Caddyfile` remains, and `services/scheduler` and `services/forge` are gone. `task build` builds `adp/control:dev` and `adp/runner:dev`, `task generate` leaves no diff, `task lint` is clean, `task test` passes with `-race`, and `govulncheck` reports nothing for either module.

**Rules for later features** (normative: #4, #5, #6, #7 and #28 build these, and their specs cite them by ID; #27 builds none of them beyond the start sequence in AC-3 and AC-4):
- **R-1, the server is the person**: every git and GitHub action is done by `control` in code, as the platform account. The sandbox never gets the SSH key or the API token. The agent edits files and returns a structured outcome, nothing else.
- **R-2, before a run**: `control` runs `ls-remote` to learn whether the run's branch exists on GitHub (as data, never by matching an error text). It fetches with explicit refspecs, `+refs/heads/<branch>:refs/remotes/origin/<branch>` and the same for the default branch. It empties `adp-workspace` (the tree; `.git` is a separate volume) and force checks out the branch head, or creates the branch at the default branch head when it does not exist. No file from an earlier run survives, ignored ones included (skill folders, Task's cache, anything `task setup` wrote). The head commit is the run's base, sent as `meta.base_sha`.
- **R-3, after a run**: R-3 starts only when `runner` reports the run `exited`, so the agent can no longer write. `control` takes the base from the run's `meta.base_sha` label (never from memory, so a restart changes nothing), runs the tree scan (R-4), stages every change with `AddWithOptions{All: true}` (deletions included, `.gitignore` respected), and lands exactly one commit on the base as the platform account. It pushes to `origin` with the refspec `refs/heads/<branch>:refs/heads/<branch>`, never with force. A push that is not a fast forward fails the run with `push_rejected`, and R-2 drops the commit before the next run.
- **R-4, `.git` read only, tree untrusted**: the sandbox mounts `adp-workspace` read write at `/workspace` and `adp-gitdir` read only at `/workspace/.git`. Only `control` can write `adp-gitdir`, so its config (`origin`), refs, hooks and objects stay as `control` wrote them; the push to `origin` relies on that mount staying read only. The tree is untrusted. `control` runs git only through go-git, which runs no hook, filter, fsmonitor or credential helper and ignores `ssh_config`, `core.sshCommand` and `GIT_SSH_COMMAND`. It opens the tree with a filesystem bound to the workspace folder (go-git `osfs` with `BoundOS`). Before each commit, a scan with `Lstat` (never following a link) fails the run with `tree_rejected` for any symlink whose target is absolute or leaves the tree, and for any change under `.github/workflows/`, to `.gitmodules`, or to any other `.git*` file, unless #7 allows a path. Every go-git call has a timeout (10 minutes for a clone, 2 minutes for anything else).
- **R-5, one checkout, one run**: Release 1 runs one agent at a time against one persistent checkout. `control` never empties, resets or clones while `runner` reports a live run, or an exited one it has not yet confirmed with `DELETE`.
- **R-6, run calls**: `control` starts a run with `POST /v1/runs` and follows it with `GET /v1/runs/{id}?wait=15s` (see *Run calls*). Docker is `runner`'s only state (container labels, exit code), plus the log file. A restarted `runner` rebuilds everything from them. A restarted `control` lists `GET /v1/runs`, reattaches to each run, and finishes R-3.
- **R-7, polling**: `control` reads GitHub once right after each run ends, and every `poll-interval` (default 30 seconds, at least 10) while no run is live. Every repeated read is a conditional request: a small `RoundTripper` keeps the last ETag and body per URL, sends `If-None-Match`, and serves the stored body on a 304, which GitHub does not count against the rate limit. A rate limit answer is waited out (AC-3's rule), never treated as a bad value. No agent ever starts just to look for work. What it reads, and how it picks a task, is #28's decision.
- **R-8, sandbox user and mounts**: the volumes belong to uid 65532, so every sandbox runs as uid 65532 (or #5 changes both together). `runner` builds both mounts as `HostConfig.Mounts` entries with `Type: volume` and the volume name as `Source`, never a `Binds` string, and a code check rejects any `Source` that starts with `/` or holds a `.` or `..` segment. No `/volumes` endpoint is allowed in the socket proxy, and none is needed.

## Decision

**Chosen option**: Option 3: two stateless services cut along the two credentials that remain, `control` (the GitHub identity: API token and SSH key) and `runner` (root equivalent engine access), with GitHub and the repo as the only lasting state.

Rebuild the stack as `control`, `runner` and `socket-proxy`. Merge `forge` and `scheduler` into `control`. Remove Postgres, River, goose, sqlc, pgx, `provision`, every `migrate` step and Caddy. Poll GitHub instead of taking webhooks. Do all git work in `control` with go-git, on a tree volume the sandbox may write and a git folder volume it may only read.

**Implementation skills**: `golang-project-layout` · `golang-code-style` · `golang-naming` · `golang-error-handling` · `golang-context` · `golang-concurrency` · `golang-structs-interfaces` · `golang-security` · `golang-observability` · `golang-testing` · `golang-dependency-management` · `golang-lint` · `golang-continuous-integration` (all `samber/cc-skills-golang`, `.claude/skills/<name>/`) · `code-go-git` (`tstapler/dotfiles`, `.agents/skills/code-go-git/`, linked into `.claude/skills/`) · `docker-compose-patterns` · `docker-build-strategies` (`docker/skills`, `.claude/skills/<name>/`) · `multi-stage-dockerfile` (`github/awesome-copilot`, `.claude/skills/multi-stage-dockerfile/`)

## Proposed stack

| Layer | Choice | Reason |
|---|---|---|
| Architecture pattern | Two services, each a ModularPlatform module: `control` (GitHub identity, the loop, git) and `runner` (engine access, sandboxes). Inside each, bounded contexts are packages | Each remaining credential lives in exactly one process. `scheduler` had no credential and no state left to guard once run state moved to GitHub |
| Language | Go, language `go 1.26.8`, toolchain `go1.27.5` | Language unchanged from spec 0001; the toolchain moves from `go1.27.3` to `go1.27.4` because 1.27.3 carries GO-2026-6859, then to `go1.27.5` because 1.27.4 carries GO-2026-7038, GO-2026-7049, GO-2026-7051 and GO-2026-7052; each would fail AC-8's `govulncheck` |
| Framework | Standard library `net/http` ServeMux on `sdk.Run` (same pin as spec 0001) | Config, secret files, health, readiness (`Module.AddReady`), shutdown, the binding client and the binding token check come from the sdk |
| Persistence | None. Lasting state lives in the repo (branches, commits, specs, scope) and its GitHub issues (#28). Local volumes (`adp-workspace`, `adp-gitdir`, `run-logs`) are caches that a fresh host does without | #27's done when: a fresh host with four settings carries on. Specs 0001 and 0002 stay the design to start from when a later slice brings a database back |
| Event intake | Polling the GitHub REST API with ETag conditional requests (R-7). No webhooks | No public address, no DNS, no webhook secret, and a restart misses nothing because each poll reads the current state |
| Ingress | None. No service publishes a host port | Nothing calls in from outside. Caddy returns with the admin console (#10, #11) |
| GitHub API client | `google/go-github` (current major, pinned at build) with a static token transport and the ETag `RoundTripper`, in `control` only. Base URL from `ADP_GITHUB_API_URL` | The standard Go client. No GitHub App, so no `ghinstallation`. The base URL lets CI use a fake |
| Git | `go-git/go-git/v5` (a release with the known path traversal fixes, pinned at build) with SSH auth from `golang.org/x/crypto/ssh`, in `control` only. Storage in `adp-gitdir`, worktree in `adp-workspace` | Pure Go: no hooks, no helpers, fits the distroless image (R-4) |
| SSH host keys | Read from `GET /meta` (`ssh_keys`) at start, over TLS. The callback accepts any of those keys, and the client offers only their key types. On a mismatch `control` reads `/meta` once more before failing | No `known_hosts` setting, no blind trust on first use, and a GitHub key rotation heals without a restart |
| Service to service | `control` uses `runner` over REST with the sdk's binding token. Synchronous start plus a long poll for status (R-6). No outbox, no feed table | One binding, one direction, so the graph stays free of cycles for Slice 7 |
| Background work | Plain goroutines in `control` (the start sequence, the poll loop, the run follower), with context cancellation at shutdown. No job queue | Release 1 runs one thing at a time, and GitHub holds the state a queue would protect |
| Agent loop | Claude Code CLI inside the sandbox, `claude -p … --output-format stream-json`; `runner` reads the final `result` event | Unchanged from spec 0001 (detail: #6) |
| Sandbox runtime | gVisor `runsc`. `runner` sets `runtime: runsc` on every sandbox and refuses to start without it | Unchanged from spec 0001 (detail: #5) |
| Engine access | `wollomatic/socket-proxy:1.14.0` with the spec 0001 allowlist (no `/volumes` endpoint), reachable only from `runner` on the internal `engine` network | Unchanged |
| Run logs | `runner` writes each run's `stream-json` to `run-logs/<run id>.jsonl`. The file name comes from the run id, so no index is needed. Lost with the host | Accepted like the lost run history |
| Secrets | `setup.sh` (run once with `sudo`) writes the user's two secrets and one generated binding token pair, mode `0400`, owned by the reader's uid; never overwritten on rerun | ModularPlatform principle 6. Detail: *Secrets and config* |
| Images | `adp/control:dev`, `adp/runner:dev`, built on the host from the repo root context, multi stage, distroless static nonroot (uid 65532), bases pinned by tag and digest. Each image creates its mount folders owned by 65532 (`COPY --chown=65532:65532`), so a fresh volume takes that owner | Unchanged from spec 0001, one image fewer |
| Hosting | One always on Linux box with Docker Engine, the compose plugin and `runsc` registered. Outbound HTTPS (443) to `api.github.com` and SSH (22) to `github.com`. No inbound port | No DNS name, no tunnel, works behind NAT |
| Observability | `log/slog` JSON plus the sdk's `/healthz` and `/readyz`. Every GitHub call logs method, path and status (`304` included), every git step logs branch and commit, every run call logs the run id; never a body, token or key | One line per hop traces a run end to end |
| Internal TLS | Off. The one binding token crosses the internal `backend` network in plain text until #26 | Unchanged tradeoff, now one hop |
| CI | The spec 0001 and #2 jobs, minus Postgres, plus `govulncheck` on both modules | A pinned go-git with a known CVE must fail the build |
| Task runner | Task: `setup`, `generate`, `build`, `test`, `lint`, `fmt`, `hooks`, `skills`, `up` (`docker compose up -d --wait --wait-timeout 600`), `down`, `ps`, `logs`, `check-proxy`, `check-secrets`, `check-bindings` | `test:integration` goes (it ran Postgres tests only) |

### Services and boundaries

| Service | Boundary it owns | Bounded contexts inside | Holds |
|---|---|---|---|
| `control` | The platform account's identity: the API token and the SSH key. The only service that talks to GitHub | `forge` (the thin GitHub interface: reads, comments, assignees, PRs; GitLab can follow behind it), `workspace` (go-git: clone, R-2, R-3, the tree scan), `runloop` (start sequence, poll, pick, start, follow, apply), `board` (questions, from #8) | No state of its own. The two workspace volumes, in memory caches (ETags) |
| `runner` | Root equivalent engine access through the socket proxy; the run logs | `sandbox`, `agent`, `logstore` | No state of its own beyond Docker and the log files |

### Run calls (`control` uses `runner`, capability `adp-runner` version `"1.0"`)

| Endpoint | Method | Key inputs | Key outputs | Auth | Key errors |
|---|---|---|---|---|---|
| `/v1/runs` | POST | `run_id` (UUIDv7), `command`, `deadline` (RFC3339, UTC), `meta` (`branch`, `base_sha`, `issue`; each at most 200 characters, stored as `adp.meta.*` labels) | 202 with `run_id`, `state` | binding token | 400 bad input or a deadline in the past, 409 another run is live, 503 engine unreachable |
| `/v1/runs/{id}` | GET | `wait` (at most 15 seconds) | `state` (`starting`, `running`, `exited`), `exit_code`, `finished_at`, `outcome` (the agent's final result, shape per #6), `usage`, `log_path`, `meta` | binding token | 404 unknown run |
| `/v1/runs` | GET | none | every run with label `adp.managed=true`, each as above | binding token | none |
| `/v1/runs/{id}` | DELETE | none | 204; kills a live sandbox, removes the container | binding token | 404 unknown run |

- A `POST` with a `run_id` that already has a container answers that run's state and creates nothing (idempotent by the `adp.run` label). A second run while one is live answers 409. Because `deadline` is an absolute time, a retried `POST` cannot extend it.
- Each sandbox gets two mounts (R-8): `adp-workspace` read write at `/workspace`, `adp-gitdir` read only at `/workspace/.git`.
- `GET /v1/runs/{id}` answers at once when the state differs from what the caller last saw, otherwise after `wait`. The long poll limits of spec 0001 hold (15 second sdk read timeout, client timeout `wait` plus 10 seconds).
- `runner` keeps an exited container until `control` sends `DELETE`, so a restarted `control` can still read the outcome and the base. `runner` kills a sandbox at its `deadline`.
- The exact payloads, and the OpenAPI contract `contracts/openapi/adp-runner.yaml`, arrive with #5 and #7.

### Services and networks

| Service | Image | Networks | Mounts and secrets | Publishes |
|---|---|---|---|---|
| `control` | built here | `egress`, `backend` | `adp-workspace` at `/var/lib/adp/workspace` and `adp-gitdir` at `/var/lib/adp/workspace/.git` (both read write); `github_token`, `ssh_key`, `runner_token`; `mem_limit: 1g` | nothing; `:8080` |
| `runner` | built here | `backend`, `engine` | `run-logs` at `/var/lib/adp/run-logs`; `clients/control` | nothing; `:8080` |
| `socket-proxy` | `wollomatic/socket-proxy:1.14.0` | `engine` (internal) | Docker socket; runs as `65534:65534` with the host's docker gid | nothing; `:2375` |

- `egress` is a normal bridge network and only `control` joins it. `backend` and `engine` are `internal: true`. `runner` has no internet access. The sandbox network and its egress are #5's; "no published port" in AC-1 says nothing about them.
- The two workspace volumes carry fixed names, `adp-workspace` and `adp-gitdir` (compose `name:`), so `runner` can name them in a sandbox create body. A named volume is not a host bind, so the sandbox safety rule holds.
- Start order: `socket-proxy` healthy → `runner` healthy → `control` healthy. The sdk's readiness rule (RDY-1, spec 0001) keeps `control` unready until `runner` answered once.
- `proxy-check` and `binding-check` (`curlimages/curl:8.23.0`, profile `checks`) stay. `binding-check` joins `backend` as uid 65532 and reads `secrets/control/runner_token`.
- Container hardening from spec 0001 stays on every service: `read_only`, `cap_drop: [ALL]`, `no-new-privileges`, a `/tmp` tmpfs. All three use `restart: unless-stopped`; a bad value then loops with one clear line per start, which you accept over a silent stop.

### Health checks

| Service | Check |
|---|---|
| `control` | `/app/control healthcheck` (sdk, calls `/readyz`); `interval: 10s`, `start_period: 5m`, `retries: 6`; ready only after the AC-3 sequence and the AC-4 clone passed, through `AddReady` |
| `runner` | `/app/runner healthcheck`; ready only after the `runsc` check and the run logs write check passed |
| `socket-proxy` | `-allowhealthcheck` plus the bundled `/healthcheck` binary |

### Secrets and config

| File | Read by (uid) | Mounted at | Comes from |
|---|---|---|---|
| `secrets/control/github_token` | `control` (65532) | `/run/secrets/github_token` | you, at `task setup` (a fine grained token for this one repo; #4 names the permissions) |
| `secrets/control/ssh_key` | `control` (65532) | `/run/secrets/ssh_key` | you, at `task setup` (an unencrypted ed25519 or RSA private key; #4 decides deploy key or account key) |
| `secrets/control/runner_token` | `control`, `binding-check` (65532) | `/run/secrets/runner_token` | `openssl rand -hex 32` at first setup |
| `secrets/runner/clients/control` | `runner` (65532) | `/run/secrets/clients/control` | the same value as `control/runner_token` |

- `control` trims trailing whitespace from the token, and passes the key bytes unchanged to `ssh.ParsePrivateKey`.
- #6 adds the Claude credential under `secrets/runner/`. Nothing else is secret.
- Catalog `catalog/modules/control/module.yaml`: `uses: runner` (capability `adp-runner`, `client: http`, `ADP_RUNNER_URL` = `http://runner:8080`, `ADP_RUNNER_TOKEN_FILE`); config `repo-url` (`ADP_REPO_URL`, string: `git@github.com:<owner>/<name>.git` or `ssh://git@github.com/<owner>/<name>.git`; a `file://` path only when `github-api-url` is not the default), `github-api-url` (`ADP_GITHUB_API_URL`, url, default `https://api.github.com/`, set only by tests), `platform-login` (`ADP_PLATFORM_LOGIN`, string, a GitHub login pattern), `github-token` (`ADP_GITHUB_TOKEN_FILE`, secret), `ssh-key` (`ADP_SSH_KEY_FILE`, secret), `poll-interval` (`ADP_POLL_INTERVAL`, duration, default `30s`, at least `10s`), `workspace-dir` (`ADP_WORKSPACE_DIR`, default `/var/lib/adp/workspace`; the git folder is its `.git`). It provides nothing.
- Catalog `catalog/modules/runner/module.yaml`: `provides: runner` (capability `adp-runner`, version `"1.0"`, `auth: binding-token`, `ADP_CLIENTS_DIR`); config `docker-host`, `sandbox-runtime`, `run-logs-dir` (unchanged), `workspace-volume` (`ADP_WORKSPACE_VOLUME`, string, default `adp-workspace`) and `gitdir-volume` (`ADP_GITDIR_VOLUME`, string, default `adp-gitdir`). No `uses: postgresql`.
- `catalog/capabilities/adp-scheduler.yaml` and `postgresql.yaml` are removed; `adp-runner.yaml` stays.

**Value sourcing**:

| Action | Value | Source |
|---|---|---|
| Start check | repo owner and name | parsed from `ADP_REPO_URL`; any host but `github.com` stops `control` while `ADP_GITHUB_API_URL` is the default (GitHub Enterprise is out of scope) |
| Start check | the API base | `ADP_GITHUB_API_URL` |
| Start check | the token's login, the repo's push permission | `GET /user`, `GET /repos/{owner}/{name}` (`permissions.push`) |
| Start check | live runs | `GET /v1/runs` on `runner` |
| Start check, every SSH connection | GitHub's SSH host keys and their key types | `GET /meta` field `ssh_keys`, read at start and once more on a mismatch |
| Start check, retry | rate limit or not, when to retry | the status, `x-ratelimit-remaining`, `x-ratelimit-reset` and `Retry-After` headers |
| Clone (AC-4), R-2 | the default branch | `GET /repos/{owner}/{name}` field `default_branch` |
| R-2 | the run's branch | spec [0004](../0004-work-like-human-github/index.md) AC-4: any branch matching `^[a-z][a-z0-9-]*/<n>-`, else `<prefix><n>-<slug>` with the prefix from `AGENTS.md` (fallback `adp/`); never the default branch |
| R-2 | whether the branch exists | `ls-remote` against `ADP_REPO_URL` |
| R-2 | the base commit | the branch head after the checkout, sent as `meta.base_sha` |
| R-3 | the base commit | the run's `meta.base_sha` label from `GET /v1/runs/{id}` |
| R-3 | commit author and committer | `GET /user`: name = login, email = `<id>+<login>@users.noreply.github.com` |
| R-3 | the commit message | the agent's outcome (#6), checked by code as a conventional commit (#7 owns the rule) |
| R-3 | the push target | `origin` in `adp-gitdir`, written by `control`'s clone from `ADP_REPO_URL`, plus the run's branch as refspec |
| R-3 | paths the scan allows | none by default; #7 may add an allowlist |
| Run call | `run_id` | UUIDv7 made by `control`; #28 decides where it is shown on GitHub |
| Run call | `deadline` | #7 (the longest run allowed), sent as RFC3339 UTC |
| Run call | the two mounts | `ADP_WORKSPACE_VOLUME` and `ADP_GITDIR_VOLUME` (R-8), uid 65532 |
| Run status | `state`, `exit_code`, `finished_at`, `meta` | Docker: container state and the `adp.*` labels |
| Run status | `outcome`, `usage` | the final `result` event in the run's log file (#6) |
| Run status | `log_path` | `<run id>.jsonl`, relative to `run-logs` |
| Poll | when to read | right after a run ends, then every `ADP_POLL_INTERVAL` while idle (R-7) |
| Poll | `If-None-Match`, the body on a 304 | the ETag `RoundTripper`'s memory per URL (lost on restart, so the first read after a restart is a full read) |
| Setup | `DOCKER_GID` | the group id of `/var/run/docker.sock` on the host (unchanged) |

**Key invariants**:
- Only `control` holds the API token and the SSH key, and only `control` talks to GitHub. No sandbox ever gets either (R-1).
- Only `control` can write `adp-gitdir`. The sandbox sees it read only (R-4).
- No service keeps lasting state. Deleting every volume costs run logs and the workspace, nothing else (AC-4).
- `control` never runs code from the workspace, never pushes with force, never commits a symlink leaving the tree or a workflow file it was not allowed to (R-3, R-4).
- One run at a time; the workspace is never emptied, reset or cloned under a live or unconfirmed run, and R-3 never starts before the run has exited (R-3, R-5).
- The binding graph has one edge, `control` uses `runner`, so it cannot form a cycle.

**Security model**: The two credentials stay apart: a bug in `runner` reaches the engine but no GitHub credential, and a bug in `control` reaches GitHub but not the Docker socket. The sandbox is untrusted. It sees the tree read write, the git folder read only, and nothing else from the platform. Because the git folder is read only, the agent cannot plant a hook, change `origin` or rewrite refs. The tree stays untrusted, so `control` scans it before every commit (R-4) and refuses symlinks that leave it and workflow changes, which would otherwise run with the repo's secrets. A memory limit and timeouts keep a huge or corrupt file from starving `control`. Issue and comment text stays untrusted input to the agent (#5, #8). The platform account can push to every branch its key allows. Code only pushes `adp/` branches, never with force, and #4 narrows the credentials to this one repo (a fine grained token; a deploy key or branch protection on `main`).

**Critical test scenarios** (each maps to an acceptance criterion):
- Boot: `task setup` without prompts in CI, then `task up` with `ADP_GITHUB_API_URL` pointing at a fake GitHub container on `egress` and `ADP_REPO_URL` a `file://` bare repo; three healthy services, no published port, verifies **AC-1**, **AC-2**.
- Setup checks: a key with a passphrase, a bad repo URL and a bad login each stop setup; a rerun leaves every file untouched, verifies **AC-2**.
- Start checks: a fake GitHub answers 401, a different login, 404, no push permission, then 503 for a while, then a rate limit 403 with `x-ratelimit-remaining: 0`; each bad value exits 1 with its line, and the 503 and rate limit cases turn ready after recovery, verifies **AC-3**.
- Fresh host: `docker compose down -v`, `task up`, the workspace is cloned at the default branch; a workspace with a changed `origin` URL is cloned again when no run is live and left alone while one is, verifies **AC-3**, **AC-4**.
- Secrets: `task check-secrets` with the stack up, verifies **AC-5**.
- Bindings: `task check-bindings`, verifies **AC-6**.
- Sandbox guard: `task check-proxy`, and `runner` started without `runsc`, verifies **AC-7**.
- Cleanup: the module and file checks in AC-8 (a grep of our three `go.mod` files, `go list -deps ./...` in each module, the toolchain line in each `go.mod` and `go.work`), plus `task build`, `task generate`, `task lint`, `task test` and `govulncheck`, verifies **AC-8**.
- Later features carry their own tests for R-1 to R-8. #7's must include a symlink to `/run/secrets/github_token`, a symlink with `..` leaving the tree, a change to `.github/workflows/`, a leftover ignored skill file from the last run, a write attempt into `/workspace/.git`, a moved remote branch, and a `control` restart between `exited` and the push.

## Build plan

Approach: Skateboard. One thin whole first: the smaller stack boots, checks its four settings and clones, before any feature code. The removals and the merge land as one change, because the old pieces depend on each other.

1. Remove the database layer: delete `libs/dbmigrate`, every `cmd/migrate` and `migrations/`, `deploy/compose/provision.sh`, the River schema check in each `main.go`, `test:integration` in `Taskfile.yml`, and pgx, goose and River from every `go.mod`; run `go mod tidy` and `go work sync`, satisfies **AC-8**.
2. Merge `services/forge` and `services/scheduler` into `services/control` (module path `…/services/control`, binary `/app/control`, image `adp/control:dev`); delete both old folders and `catalog/capabilities/adp-scheduler.yaml` and `postgresql.yaml`; update `go.work`, satisfies **AC-8**.
3. Write `catalog/modules/control/module.yaml` and update `catalog/modules/runner/module.yaml` as in *Secrets and config*; run `task generate`, satisfies **AC-6**, **AC-8**.
4. Dockerfiles: `control` creates `/var/lib/adp/workspace` and `runner` creates `/var/lib/adp/run-logs`, both owned by 65532, satisfies **AC-4**.
5. Rewrite `deploy/compose/compose.yaml`: drop `postgres`, `provision`, the three migrate steps and `caddy`; add the `egress` network, the `adp-workspace`, `adp-gitdir` and `run-logs` volumes, `mem_limit` on `control`, the healthchecks, restart policy, start order and mounts in *Services and networks*; set `task up` to `--wait-timeout 600`. Delete `Caddyfile`, satisfies **AC-1**, **AC-4**.
6. Rewrite `deploy/compose/setup.sh` for the four values (prompts, the `ADP_SETUP_*` path for CI, the format checks, `install -m 0400`, keep on rerun) and the four secret files; update `check-secrets.sh` (four files, two images) and `check-bindings.sh` (`control` to `runner`), satisfies **AC-2**, **AC-5**, **AC-6**.
7. `control` start sequence: ask `runner` for live runs; parse `ADP_REPO_URL`; add go-github with the token transport, the rate limit rule and the ETag `RoundTripper`; run the login and repo checks; read `GET /meta` and build the host key callback; add go-git and run the SSH `ls-remote`; bad value stops, outage and rate limit retry behind `AddReady`, satisfies **AC-3**.
8. `control` workspace: open or clone `ADP_REPO_URL` (full clone, 10 minute timeout) with storage in `.git` and a `BoundOS` worktree; empty and clone again when it cannot open or `origin` differs, only while no run is live, satisfies **AC-4**.
9. `runner`: drop Postgres, add the `workspace-volume` and `gitdir-volume` config; keep the `runsc` and log checks, satisfies **AC-7**, **AC-8**.
10. Tests and CI: bump the toolchain to `go1.27.5` in `go.work`, every `go.mod`, the CI `go-version` and both Dockerfile build bases (`golang:1.27.5-alpine` pinned by digest), and record it in *Scaffold pins*; table tests for URL parsing, the bad value vs outage vs rate limit decision and the host key callback, against an `httptest` fake GitHub; a go-git test that clones from a local bare repo over a file transport; keep the allowlist test; add `govulncheck` to CI; record the go-github and go-git pins in *Scaffold pins*, satisfies **AC-3**, **AC-4**, **AC-8**.
11. Write `verify.md` in this spec folder with the AC-1 to AC-8 steps and run `/check verify`, satisfies **AC-1** to **AC-8**.

### Scaffold pins

Carried over from spec 0001 unless named here. Bump a pin only together with this table.

| What | Pin |
|---|---|
| Go | language `go 1.26.8`, toolchain `go1.27.5` (was `go1.27.3`; bumped to `go1.27.4` for GO-2026-6859, then to `go1.27.5` for GO-2026-7038, GO-2026-7049, GO-2026-7051 and GO-2026-7052) |
| ModularPlatform sdk | `v0.0.0-20261120145312-1eea5a896d43` (commit `1eea5a8`) |
| go-github | `github.com/google/go-github/v93` `v93.0.0` |
| go-git | `github.com/go-git/go-git/v5` `v5.19.4` (go-billy `v5.9.2`; `govulncheck` clean) |
| x/crypto | `golang.org/x/crypto` `v0.60.0` |
| Build base | `golang:1.27.5-alpine@sha256:116c17d8c68fa18fe4d06e6701246279c4640780f2b45d91282fa33b3bc8e3b1` (replaces spec 0001's `golang:1.27.3-alpine@sha256:fa3d…`) |
| Runtime base | as spec 0001 (`distroless/static-debian12:nonroot@sha256:afa5…`) |
| Socket proxy | `wollomatic/socket-proxy:1.14.0` |
| Check client | `curlimages/curl:8.23.0` |
| Removed | Postgres, River, pgx, goose, Caddy (from our code and binaries; pgx stays in the module graph through the sdk) |

## Migration plan

**Strategy**: replace directly. There is no live data, and the scaffold holds empty services, so running old and new side by side would only add work.
**Phases**:
1. Land Build plan steps 1 to 10 as one change on a `feat/` branch.
2. On a host that ran the old stack, run `docker compose down -v` once (it drops `pgdata`, the Caddy volumes and the old networks), then `task setup` (asks for the four values) and `task up`. You may delete `secrets/postgres/`, `secrets/provision/`, `secrets/forge/` and `secrets/scheduler/`.
3. Write `verify.md` and run `/check verify`.
**Rollback**: revert the commit and run `docker compose down -v`; no data exists to lose. The old secret files stay usable if you have not deleted them.
**Risks**: a leftover compose project name makes a volume name differ (prevented by the fixed `name:` on both workspace volumes). Docs and the scope still name `forge`, `scheduler`, Postgres and Caddy until `/sync` and `/scope` run.

## Consequences

**Positive**:
- Three containers instead of ten (counting one shot steps), four secret files instead of twelve, no database to back up, migrate or secure.
- A lost host costs only its run logs. A new host needs the four values and `task up`.
- No inbound port and no DNS name: the box can sit behind NAT, and nothing on the internet can reach it.
- The platform behaves like one person: you can do every step by hand with the same git and GitHub actions, and take over a branch midway.
- Each credential still lives in one process, and the read only git folder keeps the agent's reach to the files of the tree.
- Every run starts from exactly its commit: no file from an earlier run survives.

**Negative / tradeoffs**:
- Polling adds up to 30 seconds between your action on GitHub and the platform's reaction while idle.
- `control` now holds both the API token and the SSH key: one bug there exposes the whole GitHub identity (but never the Docker socket). It also parses files the agent wrote, so the tree scan, the bound filesystem, the memory limit and the go-git timeouts carry real weight.
- The push trusts `origin` in `adp-gitdir`, which is safe only while that volume stays read only for every sandbox. A change to the mount in #5 must keep it so.
- Inside the sandbox, `git add`, `commit` and `checkout` fail. Skills that commit on their own must be told (in #6 or #7) that the platform commits.
- Emptying the tree before every run throws away dependency caches inside the repo. For this repo that costs almost nothing; a repo with a heavy ignored folder would pay a rebuild per run.
- One persistent checkout means one run at a time. Parallel runs (Deferred) need a workspace per run and a new R-5.
- A push that loses a race with your own push drops the agent's commit (`push_rejected`); the run repeats from the new head.
- `restart: unless-stopped` turns a bad value into a restart loop with one clear line each time, not a quiet stop.
- Run history, token usage and logs are not kept across hosts until a later slice adds storage (#14 owes where usage goes).
- With the exited container kept until `DELETE`, a `control` that never comes back leaves one stopped container; the `runner` start sweep (#5) clears it.
- The modular platform move (Slice 7) loses the `postgresql` binding pattern that 0001 rehearsed. It comes back with the first slice that needs a database.

**Neutral**:
- Specs 0001 and 0002 stay as history and as the starting design for a later database.
- `forge` survives as a bounded context name inside `control`, the thin GitHub interface GitLab can follow.
- The internal TLS feature (#26) now covers one hop; Postgres TLS (#24) has nothing to protect until a database returns.

## Follow-up

- [ ] Spec 0001's status is set to `Superseded by 0003`. `docs/specs/0001-stack-architecture/verify.md` no longer applies; this spec gets its own `verify.md` at Build plan step 11.
- [ ] Spec 0002 (data model, `Proposed`) assumes Postgres per service, webhooks, a claim TTL and the `scheduler` uses `forge` direction, and its Follow-up asks to edit 0001. It stays parked per scope #3. Its GitHub half moves to #28, which should cite R-1 to R-8 rather than 0002's flows.
- [ ] Scope: #1 still says Postgres as a capability binding and one HTTP ingress, and its pointer links 0001; #3, #4 (webhook redelivery in its done when, GitHub App wording), #7 and #25 say webhooks or a database. #24 is moot. Run `/scope` to reword them against this spec.
- [ ] Root `AGENTS.md` names pgx, sqlc, goose, River, Caddy, `forge`, `scheduler`, `provision` and the old call direction, and its Source of truth line points at 0001. Its skills list keeps `go-goose`, `supabase-postgres-best-practices` and `github-webhooks`, which no feature in Release 1 now needs. `code-go-git` (`tstapler/dotfiles`) is installed but not yet listed. `.gitignore` already covers `.agents/skills/`. Its Stack line still says toolchain `go1.27.3`. Run `/sync` after the build lands.
- [ ] #4 decides the token type and its permissions (contents, issues, pull requests, metadata; no workflows permission, matching the R-4 scan), deploy key or account key, whether `main` gets branch protection, and confirms the platform account can be assigned.
- [ ] #5 decides the sandbox image, uid 65532 (R-8), the per run network and egress (the sandbox needs only the model API, no GitHub), the `deadline` kill, the start sweep of leftover containers, and keeps `adp-gitdir` read only.
- [ ] #6 decides where the Claude credential lives under `secrets/runner/`, the outcome shape `runner` returns, and how the skills learn that they must not commit.
- [ ] #7 builds R-2 to R-6, the commit message rule, the scan allowlist (if any), the run deadline and the restart reattach, with the tests listed in *Critical test scenarios*.
- [ ] #28 decides what `control` reads on each poll (issues, comments, assignees), the claim, how the run id shows on GitHub, and whether a task you take over midway needs a check during a live run (R-7 polls only while idle).
- [ ] #14 decides where token usage goes with no database (for example the run's result comment).
- [ ] Commit signing for the platform account is not decided; add it with #4 if you want signed commits.
