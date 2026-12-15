# 0003. Stack without a database: rationale

Decision record for [index.md](index.md). `/develop` builds from the index; this file explains why.

## Context

> ⚠️ Premise note: #27's done when says "a fresh host with those values picks up where the last one stopped". The stack can only guarantee half of that: it keeps nothing local that matters (AC-4). The other half, that every bit of work state is readable from GitHub, belongs to #28. Until #28 is designed, AC-4 proves a clean restart, not a full resume.

Spec 0001 built the platform as three services (`forge`, `scheduler`, `runner`), each with its own Postgres database, a `provision` step, a migrate step per service, River as a job queue with a transactional outbox, a cursor feed between services, and Caddy taking GitHub webhooks on a public hostname. Spec 0002 then moved every piece of work state it could onto GitHub (issues, assignees, comments, claims), which left the databases holding only a run ledger, outboxes and dedupe keys.

The scope then set a sharper rule, "work like a human": everything needed to understand or continue the work lives in the repo or its issues, and Release 1 has no database at all. The only settings allowed are the repo URL, an SSH key, an API token and the platform account's login (plus the Claude credential from #6). A webhook secret, a public hostname and a GitHub App are not among them.

The forces are these. The credential split still matters: the GitHub identity and root equivalent Docker access must not share a process. Run state now lives on GitHub, so a service that owned only run state guards nothing. With no database, every reliability pattern that rested on a local transaction (outbox, feed cursor, idempotency table) needs another anchor. The agent edits a checkout that code must later commit, so whoever holds the push credential handles files an untrusted agent wrote. One admin runs this on one box, and every container, secret and step is something they operate.

If nothing is decided, the scaffold keeps ten containers and twelve secret files that no feature in Release 1 uses, and each Release 1 spec (#4 to #9) would either build on a database the scope forbids or redesign the stack piece by piece.

## Options considered

### Option 1: Fix in place, keep the stack and leave the databases empty

Keep the three services, Postgres, River and the migrate steps exactly as built, and simply store nothing in them.

**Pros**:
- No rework now, and the outbox and feed patterns stay ready for the slice that needs them.
- Slice 7 keeps rehearsing the `postgresql` binding.

**Cons**:
- Breaks the four settings rule: the database passwords, `provision` and the migrate steps stay, and so does the public host for webhooks.
- River needs Postgres, so the job queue cannot be used without storing state, and every feature would be tempted to put "just one table" back.
- Ten containers and twelve secrets to operate for no function.

### Option 2: Three stateless services

Keep `forge`, `scheduler` and `runner`, drop every database, and replace the outbox and feed with synchronous calls.

**Pros**:
- The least rework of names, folders and catalog entries; maps one to one to the 0001 design for Slice 7.
- Keeps `scheduler` free of any credential.

**Cons**:
- `scheduler` holds no state and no credential any more, so its boundary protects nothing; it is a network hop with a token, a contract and a readiness dependency.
- Two bindings and their failure modes (`scheduler` to `forge`, `scheduler` to `runner`) instead of one.
- The loop logic splits from the GitHub reads it depends on, so the work list and the next pick can disagree across a hop.

### Option 3: Two stateless services, `control` and `runner` (chosen)

Merge `forge` and `scheduler` into `control`, which holds the whole GitHub identity (API token and SSH key), polls GitHub, does all git work with go-git and runs the loop. `runner` keeps only engine access. No database, no queue, no ingress.

**Pros**:
- Each of the two remaining credentials lives in exactly one process.
- Three containers, four secret files, four settings; nothing local worth a backup.
- One binding, so no cycle is possible, and no outbox is needed: the start call is idempotent by run id, and `runner`'s truth is Docker itself.
- Git and GitHub sit in one place, so the server acts as one person.

**Cons**:
- `control` holds both halves of the GitHub identity, so a bug in it exposes both.
- The merge renames folders, images and the catalog, and the docs need a sweep.
- Polling adds latency compared with webhooks.

### Option 4: One service

Fold `runner` into `control` too: one process reads GitHub, does git and starts sandboxes.

**Pros**:
- The least to run: two containers (the service and the socket proxy), no binding token, no run API.
- Function calls instead of HTTP for start and status.

**Cons**:
- The process with the API token and the SSH key also reaches the Docker socket proxy, which can create containers: one bug there is root on the host and the GitHub identity together.
- Undoes the boundary every later security feature (#5, #12) was designed around.

## Rationale

Option 3 keeps the one boundary that still carries weight, GitHub identity versus engine access, and drops the one that no longer does. Spec 0001 cut services along credentials and root equivalent access, not scale. Once run state moved to GitHub, `scheduler` had neither, so keeping it (Option 2) pays for a contract, a token and a failure mode with nothing to guard. Merging it the other way, into `runner` or into one service (Option 4), would put the GitHub identity beside Docker access, the exact mix the original cut exists to prevent. Option 1 fails the scope's four settings rule outright.

**Event intake.** Polling with conditional requests replaces webhooks. A webhook needs a public hostname, DNS, Caddy and a webhook secret, all outside the four settings, and with no database a webhook missed while the box was down is lost for good. A poll reads current state, so a restart misses nothing. GitHub does not count a 304 answer against the rate limit, so an idle repo costs almost nothing. The tradeoff is up to 30 seconds of delay while idle, and you chose to also poll right after each run so the next task starts at once. Runner up: webhooks plus a slow poll, which reacts within seconds but brings back the ingress.

**Git belongs to the server, not the agent.** You pointed out that a key inside the sandbox makes the checkout the agent's choice, not code's. So `control` clones, resets, commits and pushes, and the agent only edits files. `control` already holds the API token, and the SSH key is the other half of the same identity, so both sit there. `runner` would have mixed a push credential with engine access. go-git over the git CLI: the sandbox writes the checkout, and real git would run any hook or config entry the agent planted, right next to the credentials. go-git runs no hooks or helpers and fits the distroless image. Runner up: the git CLI with every hook and config feature turned off, which is a long list to get right forever.

**One persistent checkout.** You chose one checkout with a hard reset before each run over a folder per run. It is simpler and fits one run at a time. It forces R-5 (never reset under a live run) and makes parallel runs a later redesign.

**`.git` read only in the sandbox.** You first chose to let the sandbox see a writable `.git`, so the workflow skills can use git as usual. The cross check named that the riskiest part of the draft: the agent could rewrite refs, objects and config that `control` then reads next to both credentials. You then asked whether `.git` could be read only, and it can: the git folder gets its own volume (`adp-gitdir`), which `control` mounts read write and every sandbox mounts read only over `/workspace/.git`. The skills keep `git status`, `log` and `diff`, the agent cannot change anything git stores, and the gVisor kernel enforces the mount whatever the agent's uid. Options weighed: hide `.git` completely (skills lose git), a throwaway copy per run (an object store copy each run), a fresh clone per run (bandwidth, and `control` still reads a writable `.git`). The read only volume removes the whole class at the cost of one more volume.

**The push trusts `origin`.** With the git folder read only for the sandbox, you chose to push to `origin` as `control` wrote it at clone time, over building the remote in memory from `ADP_REPO_URL`. It is simpler and correct today. It leans on the mount staying read only, so #5 must keep it so, and the spec says that in R-4 and in Consequences.

**An empty tree before every run.** go-git's force checkout and `Clean` restore tracked files and remove untracked ones, but leave ignored files. In this repo those are the skill folders, Task's checksum cache and anything `task setup` wrote. A skill file one run changed would steer every later run without showing in any commit. Emptying the tree and checking out again costs almost nothing for this repo, and gives every run the exact same start.

**Smaller calls made while writing.**
- SSH host keys from `GET /meta` over TLS, rather than a `known_hosts` file baked into the image (which goes stale when GitHub rotates keys) or trust on first use (blind on a fresh host).
- A start check that stops on a bad value but waits out an outage: you chose this so a typo fails loudly while a GitHub outage at boot does not cause a restart loop. The sdk's `AddReady` holds `/readyz` at 503 during the retry.
- `runner` keeps an exited container until `control` confirms with `DELETE`, so a `control` restart never loses an outcome. Runner up: remove at exit and keep the outcome in memory, which a `runner` restart would lose.
- `meta` labels on the container (branch, base commit, issue), so a restarted `control` can finish a run without asking GitHub first. They are not security fields and are length capped.
- The commit email is the account's GitHub noreply address, built from `GET /user`, so no setting is needed and no real address appears in history.
- `adp-workspace` gets a fixed volume name, so `runner` can mount it in a sandbox without knowing the compose project name.
- AC-8 checks what we own and what we link, not the whole module graph (amended 2026-12-06). The ModularPlatform sdk requires pgx for its `postgresql` binding, so `go mod graph` shows pgx in every module and the first wording could never pass. A grep of our `go.mod` files proves we added nothing, and `go list -deps ./...` proves no pgx, goose or River package reaches a binary. Runner up: patch or fork the sdk to drop pgx, which is ModularPlatform's call, not this repo's.
- Toolchain `go1.27.4` instead of `go1.27.3` (amended 2026-12-06): 1.27.3 carries GO-2026-6859, and AC-8 requires a clean `govulncheck`. Only the toolchain moves; the language version `go 1.26.8` stays, so no code changes meaning.
- Toolchain `go1.27.5` instead of `go1.27.4` (amended 2026-12-15): 1.27.4 carries GO-2026-7038 (`encoding/json`), GO-2026-7049, GO-2026-7051 and GO-2026-7052 (`net/http`), all reachable from `control`, so AC-8's `govulncheck` fails. Same move as before: only the toolchain and build base change.

## What leaves the stack, and what it did

| Removed | It gave | Now covered by |
|---|---|---|
| Postgres, one database per service | run ledger, outboxes, dedupe keys | GitHub (#28) and Docker labels; nothing local lasts |
| River and the outbox | retries for calls between services | idempotent start by run id; the long poll; GitHub state rechecked before each action |
| The cursor feed | outcomes from `runner` in order | `GET /v1/runs/{id}` long poll, one run at a time |
| `provision`, three migrate steps, goose, sqlc, pgx | schema and logins | nothing needed |
| Caddy, the public host, webhooks | inbound events, HTTPS | polling (R-7); Caddy returns with #10 and #11 |
| `scheduler` | run state and the next pick | `control`'s `runloop` context |
