# 0002. Data model for Release 1

**Date**: 2026-11-22 (reworked 2026-11-23, gaps filled 2026-11-28)
**Status**: Proposed

## Summary

GitHub holds everything it can: the work items (issues, milestones, sub issues, blocked by links, issue types), who acts on each one (the assignee), each feature's branch key, the questions (comments on the issue) and a claim that says which server is working on an issue. The platform's three databases hold only what GitHub cannot: the run ledger, the outboxes and the dedupe keys. No table copies an issue, a question or a repository list. `forge` reads the open issues from GitHub when it starts and keeps its own list current from webhooks, and `scheduler` asks it for the next item when idle, one run after another, with no heartbeat. If the server is lost, you start a new one with the same GitHub App credentials and it continues from GitHub. Run history and usage stay on the server, so another server keeps its own history and limits. This spec also turns the call direction round (`scheduler` uses `forge`), and spec 0001 is updated to match.

## Structure

One migration per service, `00002_data_model.sql`, each in that service's own `migrations/` folder. Each child is complete enough to build from on its own.

- [0002-forge-data.md](0002-forge-data.md): `forge` tables (webhook delivery, idempotency), the live work list it keeps in memory, the claim, the markers and whom it trusts, and how it applies or rejects a run result on GitHub. Supports AC-1, AC-2, AC-3, AC-5, AC-8 to AC-11, AC-14 to AC-16.
- [0002-scheduler-data.md](0002-scheduler-data.md): `scheduler` tables (run, runner cursor, idempotency) and the rules for claiming work, finishing runs and handling a rejected or failed result. Supports AC-1, AC-2, AC-4, AC-5, AC-9, AC-10, AC-12, AC-14, AC-17.
- [0002-runner-data.md](0002-runner-data.md): `runner` tables (execution, usage, outcome feed, feed counter). Supports AC-6, AC-7, AC-17.

## Rationale

Reasoning and options: see [rationale.md](rationale.md).

## Requirements

**User stories**:
- As the admin, I want GitHub to be the one place for tasks, questions and their state, so that I plan, answer and review from GitHub, including my phone.
- As the admin, I want to start a new server after losing the old one and continue from GitHub without re-entering anything, so that a lost host costs me only the run history.
- As a later feature builder, I want the tables and keys already named, so that I add queries and columns, not a redesign.

**Acceptance criteria**:
- **AC-1**: After `task up`, each of `forge`, `scheduler` and `runner` has applied `00002_data_model.sql` in its own database, and a rerun applies nothing new. The tables, columns, keys, CHECK constraints and indexes match the child specs. `goose down` of `00002` leaves the baseline state.
- **AC-2**: No table holds a copy of GitHub data: no issue title, body, state, assignee, milestone, type or relation, no repository or installation list, no question or answer text. GitHub objects appear only as plain ids (repository id, issue number, node id) and the branch name. Text in transit lives only in the named transit places: `outcome_feed.payload` in `runner` (pruned after 30 days) and River job arguments (River's retention). A test lists every column of the three databases against an allowlist that names those places.
- **AC-3**: `forge` offers an issue as work only when it is ready: open, one of the seven task types, assigned to the platform account (an admin assignee always wins), a branch key on the issue or a parent, every blocker closed (a blocker `forge` cannot read counts as open), no unanswered question as its newest state comment (a question, or a `done` result comment), and no live claim. Items come in a fixed order. `forge` writes the claim on GitHub before it answers the claim call, so an issue handed out is not offered again until its result releases the claim or the claim expires. `scheduler` claims only when it has no active run.
- **AC-4**: There is never more than one active run in total (`dispatched`). `(github_repo_id, issue_number, attempt)` is unique. Two concurrent claims leave one run, and a claim repeated with the same run id answers the same issue and writes nothing new.
- **AC-5**: Recovery. With all three databases deleted and recreated empty, the same GitHub App credentials and `task up`, `forge` reads GitHub on start, and after at most `claim_ttl` (for claims left by the lost server) every ready issue is offered and run one at a time. An unanswered question keeps its issue waiting for you. An answered question that is still the newest state comment on its issue starts an answer run on the issue's branch, even when the lost server had already started one. An issue already assigned to the admin or closed is not run again.
- **AC-6**: A run id made by `scheduler` is the `execution` id in `runner`. A repeated start request (same run id, with the same or a different idempotency key) creates one `execution` and one container, never two.
- **AC-7**: Applying a `runner` outcome feed item and advancing `runner_cursor` happen in one transaction. Items come in `seq` order, a replayed item changes nothing, and no `seq` is skipped under concurrent writers. If `runner`'s database is lost alone, its new feed epoch makes `scheduler` reset its cursor instead of skipping every new item.
- **AC-8**: A webhook redelivery (same `delivery_id`) records nothing twice. `forge` reads and writes only repositories the GitHub App installation can reach.
- **AC-9**: A question is a comment on the task issue with a checklist of options and a hidden marker (run id, branch, commit). An issue has at most one unanswered question. Only `admin_login` can answer: by ticking exactly one option, or by a reply comment (free text, which wins over ticks). A tick counts only when `admin_login` made the last edit, both from a webhook and at the start read. An answer hands the issue back to the platform account. The answer is carried by every run of that issue until a newer question or a `done` result ends it, so a failed, rejected or retried run keeps it. No answer run starts on a closed issue.
- **AC-10**: Applying a run result is idempotent: a repeated push of the same result adds no second comment, issue or link on GitHub. Every applied result leaves exactly one comment with its run id (the question, or a short result comment), posted after the assignee change. Each assign sets the assignee set to exactly one login. `done` with `needs_review` assigns the admin, `done` without it closes the issue, `question` posts the question and assigns the admin, `failed` assigns the admin with a coded comment (except a first `swept`, which `forge` retries once from the issue's comments and marks with a `retried` comment). Requests are allowed only with `done`: each becomes a new issue of that type, assigned to the platform account, that the asking issue is blocked by, and the asking issue stays open and assigned to the platform account so it runs again when they close. Request chains stop at depth 3.
- **AC-11**: The claim on an issue is a hidden marker comment with `server_id`, run id and an expiry (`until` = the claim time plus `claim_ttl`). `forge` writes it once when it hands the issue to `scheduler`, and the result releases it. There is no heartbeat. A live claim, from this server or another, keeps the issue from being offered until it is released or `until` passes. `server_id` is unique per server instance: `task setup` makes it once from `ADP_PUBLIC_HOST` and a random suffix.
- **AC-12**: No table stores a secret, token, private key, request body or log text. Statuses, kinds, failure reasons and result codes accept only the values in the child specs (`CHECK`); `failure_reason` and `result_code` are coded values plus a short detail that code cuts to 200 characters and never fills from agent or log output. Unknown pricing is `NULL`, never `0`.
- **AC-13**: No login can read another service's database (spec 0001 AC-4 still holds), and no foreign key crosses databases.
- **AC-14**: A result `forge` cannot apply as sent never leaves the issue waiting on the platform. For `sha_missing`, `question_invalid`, `question_open` and `request_invalid`, `forge` itself assigns the admin, posts a result comment with the code, releases the claim and answers `rejected` with the code, which `scheduler` stores in `run.result_code`. For `issue_unreachable` `forge` writes nothing, answers `rejected`, and the claim lapses. `forge` checks the whole result before its first write, so a rejected result creates no request issue and no question. For `contract_invalid` (422) and `undeliverable` (retries used up), `scheduler` stores the code and sends one fallback `failed` push that `forge` always applies.
- **AC-15**: `forge` reads a marker (key, claim, question, result, request) only from a comment or issue body written by the GitHub App's own bot, whose last editor is the bot or `admin_login`. A marker anyone else wrote or edited changes nothing and is logged.
- **AC-16**: Every run of an issue, and every task of one feature, uses one branch `adp/<key>`. The key comes from the issue's oldest trusted key marker or the nearest parent's. A feature gets an `own` key from the import (`<scope feature number>-<short name>`); an issue a person opened, with no keyed parent, gets an `own` key from triage that starts with its issue number; a request issue gets the asking issue's key as `shared`, which never clashes. Code checks the key format, so a run can never work on `main` or a branch outside `adp/`.
- **AC-17**: No run outlives its claim. The start request carries a deadline of `claim_until` minus 10 minutes; `runner` refuses a start with less than 5 minutes left and kills a run at its deadline. A `dispatched` run with no outcome by `claim_until` is finished as `failed` with `lost`, so a lost `runner` database or a `runner` that never returns cannot stop the platform.

## Decision

**Chosen option**: Option 1: GitHub is the truth for everything it can hold. `forge` keeps a live in memory work list built from GitHub and webhooks and owns the ready rules, `scheduler` claims work from it and pushes results back, and the databases keep only the run ledger, queues and dedupe keys.

Build the three databases as specified in the child specs. Keys are UUIDv7 made by the app, statuses are `text` with a `CHECK`, and shared ids (run id, GitHub repo id, issue number) travel as plain values. The call direction is `scheduler` uses `forge` and `runner` (spec 0001 is updated to match).

**Implementation skills**: `golang-database` · `golang-structs-interfaces` · `golang-testing` · `golang-error-handling` (all `samber/cc-skills-golang`, `.claude/skills/<name>/`) · `go-goose` (`metalagman/agent-skills`, `.claude/skills/go-goose/`) · `supabase-postgres-best-practices` (`supabase/agent-skills`, `.claude/skills/supabase-postgres-best-practices/`) · `github-webhooks` (`hookdeck/webhook-skills`, `.claude/skills/github-webhooks/`, for the sender and editor checks)

## Feature design

**Where each thing lives** (the rule: GitHub if it can hold it, else a local table, else nowhere):

| Thing | Lives in | Notes |
|---|---|---|
| Slice | GitHub Milestone | |
| Feature | GitHub issue in a Milestone | its spec is a file in the repo, linked from the issue body (`Spec: <path>`) |
| Child spec | child issue of the feature | |
| Build task | sub issue of the feature or child spec issue | |
| Order and readiness | `blocked by` relations between issues | an issue is blocked while any blocker is open or unreadable |
| Task type (scope, architect, develop, check, test, review, document) | GitHub issue Type | an issue with no type or an unknown type is ignored by the loop |
| Branch | a key marker on the feature issue (or a triage comment) | `adp/<key>`, shared by every run and task of the feature |
| Who acts | issue assignee | the platform account (`platform_login`) means "the platform may work on this"; the admin account (`admin_login`) means "waiting for you", which also covers review; nobody means backlog; if both are assigned the admin wins, anyone else is ignored |
| Done | issue closed | the agent says whether a result needs review: yes assigns the admin, no closes the issue |
| What a thing is | labels | for example `spec`; no code decision depends on a label |
| Question and answer | a comment on the task issue | options as a checklist; the answer is a tick or a reply by `admin_login` |
| What a run did | a short result comment with a hidden marker | one per applied result; a `done` one also ends the answer that run used |
| Claim | a hidden marker comment on the task issue | which server instance works on it, for which run, until when |
| Request to another task type | a new issue of that type, assigned to the platform account, that the asking issue is blocked by | named in the outcome payload (`requests`) |
| Which repositories | the GitHub App installation | repos chosen at install time are the allowlist |
| Run, attempt, outcome, commit, PR number, result code | `scheduler.run` | local, lost with the server |
| Tokens and cost | `runner.usage` | local, lost with the server |
| Running right now | `scheduler.run` and `runner.execution` | exists only here |
| Logs | the `run-logs` volume | local |
| Queues, cursors, dedupe keys | River and small tables | local |
| Secrets | `secrets/` files | never in GitHub, never in a table; the App private key and webhook secret can be made again in the GitHub App settings |

**The work list** (in memory in `forge`, never stored): per repository, built from GitHub at start, updated by webhooks (issues, assignees, comments, edits, relations) and re read in full every `reread_interval` (default 10 minutes, the safety net for a missed event). Ready rule, order, branch key and marker trust: see AC-3, AC-15, AC-16 and `0002-forge-data.md`.

**Work item** (the claim answer from `forge` to `scheduler`, JSON, version `1`; `scheduler` stores none of it except plain ids and the branch): `run_id` (echoed), `claim_until`, `github_repo_id`, `full_name`, `default_branch`, `issue_number`, `issue_node_id`, `task_type`, `branch`, the issue `title` and `body` (transit only, #7 turns them into the agent's task), and, when the newest state comment on the issue is an answered question, `answer` with `question_ref` (the question comment's node id), `chosen_option`, `text` and `sha` (the commit the question was asked at, for the agent's context; the run starts from the branch head).

**Result** (the push from `scheduler` to `forge`, JSON, version `1`, through the outbox): `run_id`, `github_repo_id`, `issue_number`, `outcome` (`done`, `question`, `failed`), `needs_review` (for `done`), `failure_reason` (the run's, or `result_rejected` in a fallback push), `code` (fallback push only), `branch`, `base_sha`, `result_sha`, `question` (`title`, `body`, `options` with `key`, `label`, `description`, and `recommended_option`) and `requests` (at most 5, each with `type`, `title`, `body` and an optional `issue_number` of an existing open issue of that type to comment on instead of creating one). The answer is `200` with `{"status":"applied","retried":…}` or `{"status":"rejected","code":"…","detail":"…"}`, or `422` with `contract_invalid`. **Release** (also a push): `run_id`, `github_repo_id`, `issue_number`, sent when `scheduler` drops a claimed item.

**State transitions**:

- `run.status`: `dispatched` (created after the claim answer, and the start job queued in the same transaction) → `finished`. There is no `running` in `scheduler`: `runner` reports only the end. `run.outcome`, set only at `finished`: `done`, `question` or `failed`. `failure_reason`, set only when `failed`: `agent_failed`, `timeout`, `crashed`, `swept`, `dispatch_rejected`, `lost` (no outcome by `claim_until`). `result_code` is set later if the result was rejected or could not be delivered.
- `execution.status`: `accepted` → `starting` → `running` → `finished`. `exit_reason`: `exited`, `timeout`, `crashed`, `killed`, `swept`.
- An issue has no stored state. After a run: `done` assigns the admin (needs review) or closes the issue; `question` posts the question and assigns the admin; `failed` and a rejected result assign the admin with a coded comment, except a first `swept`, which leaves the issue ready with a `retried` comment (a reboot is not the agent's fault). `forge` decides that from the issue's comments: a second failure for the same issue in a row always goes to the admin, so nothing loops, even across a lost server. `done` with requests keeps the issue open and assigned to the platform account.
- A question is unanswered until the admin ticks exactly one option or replies. `forge` then assigns the platform account, and every work item for that issue carries the answer until a newer question or a `done` result ends it.

**Cross service data flows** (data only; routes and payload shapes belong to #4, #7, #8, #9 and follow the spec 0001 patterns):

1. **Claim.** When `scheduler` has no active run, it makes a run id and long polls `forge` with it. `forge` picks the first ready item, writes the claim marker on GitHub (`server_id`, run id, `until` = now plus `claim_ttl`), then answers. A poll repeated with the same run id answers the same item. In one transaction `scheduler` inserts the `run` (`attempt` is the count of runs for that issue plus one, `branch` and `claim_until` from the item) and queues the start job. The unique index on one active run in total makes a second claim fail harmlessly, and `scheduler` then queues a `release` push for the dropped item. When nothing is ready the poll answers 204 and `scheduler` polls again, so it waits until a webhook or the timer read makes an issue ready.
2. **Start.** The start job goes to `runner` (with `branch`, `default_branch`, `deadline` and the transit text), which stores `execution` (same id) in one transaction. A watchdog in `scheduler` finishes a run as `lost` when `claim_until` passes with no feed item. If the job fails permanently (capped `MaxAttempts`, or a permanent 4xx), the worker finishes the run as `failed` with `dispatch_rejected` in its own transaction and queues its result.
3. **Outcome.** `runner` writes `execution` as `finished`, its `usage` rows and one `outcome_feed` item in one transaction. The startup sweep does the same for every `accepted`, `starting` or `running` execution with no live container, with `failure_reason = swept`. `scheduler` applies the item and advances `runner_cursor` in one transaction: it sets the `run` fields and queues the result push. An item for an unknown run or a run already `finished` is logged, skipped, and the cursor still advances.
4. **Result.** `forge` first checks the whole result, then applies it on GitHub in this order: decide a retry for a swept run, create the requested issues and their links (looking for the request marker first), assign or close the issue, post the question or the result comment (looking for one with this run id first), release the claim, update its work list. Every step is safe to repeat. A result that fails the check is rejected: `forge` assigns the admin, posts a result comment with the code, releases the claim and answers `rejected`. `scheduler` stores the code. A `422` or a push that runs out of retries makes `scheduler` send one fallback `failed` push, which `forge` always applies. Codes and rules: `0002-forge-data.md`, *Applying a result*, and `0002-scheduler-data.md`, *Result failure*.
5. **Answer.** A tick or reply by the admin arrives as a webhook (the edit or the comment event; the sender must be `admin_login`). `forge` assigns the platform account and updates its list. The next claim carries the answer. If `forge` was down, the start read finds the answered question as the newest state comment (its last editor must be `admin_login` for a tick) and does the same, unless you assigned yourself after answering.

**Outcome feed payload** (the contract between `runner` and `scheduler`; JSON, version `1`): `execution_id`, `outcome`, `needs_review`, `failure_reason`, `exit_reason`, `base_sha`, `result_sha`, `finished_at`, `log_path`, `usage` (list of model and token counts), `requests`, and for `outcome = question`: `question`. `scheduler` copies `question` and `requests` unchanged into the result push. The feed response carries the feed `epoch`. Adding fields keeps version `1`.

**API surface**: none in this feature. It adds no HTTP routes. The tables and the contracts above (work item, result and its answer, outcome feed) are what #4, #7, #8 and #9 build their routes on.

**Value sourcing**:

| Action | Value | Source |
|---|---|---|
| Create run | `id`, idempotency keys | UUIDv7 made by the app; the run id is made before the claim poll and sent with it |
| Create run | `attempt` | count of `run` rows for the issue plus one, read in the transaction that inserts, protected by `UNIQUE (github_repo_id, issue_number, attempt)`. A new server starts again at 1 |
| Create run | `github_repo_id`, `issue_number`, `issue_node_id`, `task_type`, `branch`, `claim_until` | the work item |
| Start request | `deadline` | `claim_until` minus 10 minutes |
| Finish run as `lost` | `finished_at`, `failure_detail` | `scheduler`'s clock and a fixed text, by the watchdog |
| Create run | `command` | `/<task_type> #<issue_number>` (for example `/develop #12`); #7 may replace it |
| Create run | `trigger`, `trigger_answer_ref`, `start_sha` | `work` or `answer` by whether the item has an answer; `trigger_answer_ref` from `answer.question_ref`; `start_sha` NULL in Release 1 |
| Work item | `branch` | `adp/<key>`; `key` from the issue's oldest trusted key marker, else the nearest parent's |
| Key marker | `key`, `kind` | the import: `own`, `<scope feature number>-<short name>`; a request issue: the asking issue's key as `shared`; an issue a person opened with no keyed parent: triage (a small model) picks `own` `<issue_number>-<short text>`. Code checks the format either way |
| Request marker | `depth` | the asking issue's depth plus one (0 when it has no request marker) |
| Claim | `server_id` | `forge` config, made once by `task setup` as `<ADP_PUBLIC_HOST>-<8 random hex>` and kept on reruns |
| Claim | `until`, `claim_until` | `forge`'s clock plus `claim_ttl` at claim time |
| Finish run | `base_sha`, `result_sha`, `finished_at`, `exit_reason`, `needs_review` | the feed payload (`runner` resolves the branch head at clone time) |
| Apply result | retry | `forge`: `failure_reason = swept` and no `failed`, `rejected` or `retried` result comment newer than the newest state comment |
| Result response | `result_code`, `result_detail` | the `rejected` answer from `forge`, or `scheduler` itself for `contract_invalid` and `undeliverable` |
| Question post | `title`, `body`, `options`, `recommended_option` | the outcome feed payload (from the agent) |
| Question post | marker fields | `run_id`, `branch`, `result_sha` from the result push |
| Result comment | marker fields, text | `run_id`, outcome and code from the result push; text is a fixed template per outcome, never agent output |
| Answer | `chosen_option`, `text`, who | the edit or reply event, or the start read; `chosen_option` is the one ticked key (null for a reply); `text` is the first `admin_login` reply after the question, cut at 4,000 characters; the sender, author or last editor (null editor means the author) must equal `admin_login` |
| Marker trust | bot login | `forge` reads its App at start (`GET /app`) and keeps the slug; every login is compared without a trailing `[bot]` and ignoring case |
| Request | `type`, `title`, `body`, `issue_number` | the feed payload `requests` |
| Work list | role | `forge` compares assignee logins with `admin_login` and `platform_login` (admin wins) |
| Execution | `repo_ref`, `branch`, `default_branch`, `start_sha`, `command` | the start request from `scheduler`; `repo_ref` is `owner/name`, never a URL with a credential (#5 decides credentials) |
| Execution | `container_id`, `started_at`, `finished_at`, `log_path` | `runner`, from the engine and its own clock; path relative to `run-logs` |
| Usage | token counts | the agent's `stream-json` result; `cost_micro_usd` stays `NULL` until #14 adds pricing |
| Outcome feed | `seq`, `epoch` | `feed_counter` (spec 0001, Pull feed); `epoch` is a UUID the migration makes |

**Key invariants**:

- One active run in total (partial unique index). `UNIQUE (github_repo_id, issue_number, attempt)`. `trigger_answer_ref` is not unique: one answer may start a run and its retry, never two at once.
- A `run` that is `finished` has an `outcome`; `failed` has a `failure_reason`; every run has a `branch`; `done` and `question` runs have a `base_sha`; a `question` run has a `result_sha`. Singleton tables (`runner_cursor`, `feed_counter`) are seeded with their one row by the migration.
- Every applied result leaves exactly one question or result comment with its run id, posted after the assignee change.
- No run runs past `claim_until` minus 10 minutes, and no run stays `dispatched` past `claim_until`.
- An idempotency key stored with a `request_hash` answers 422 when reused for a different request, and is pruned no sooner than 30 days (longer than River's retry window).
- No copy of GitHub data in any table (AC-2). A lost database loses only run history, usage, queues and dedupe keys.
- Timestamps are `timestamptz`, set by the database (`now()`) unless the table says a source. Log files are pruned by a later task; the `execution` row stays with `log_deleted = true`.
- One installation, one active server. A second server on the same repository is kept off an issue only by the claim, which lapses `claim_ttl` after a server dies.

**Security model**: Each login owns only its database (spec 0001). `forge` holds the only GitHub credentials and never copies them into a table. No table holds a secret, token, key, request body or log text. The only people are the admin and the platform account, both public GitHub logins, so there are no per user or per tenant columns yet; #10 and "Team users and roles" add them. `forge` checks the answer sender (or, at the start read, the last editor) against `admin_login` before an answer reaches `scheduler`. Markers are trusted only from the App's own bot (AC-15), because anyone who can comment could otherwise post a question marker with their own commit and steer an answer run. A branch key is checked by code, so an agent or a person cannot point a run at `main`. Issue and comment text is untrusted input to an agent (#5 and #8 decide how it is passed).

**Configuration required**: five values on `forge`, new entries in `catalog/modules/forge/module.yaml` (then `task generate`), none of them secret: `admin_login`, `platform_login`, `server_id` (`ADP_SERVER_ID`, which `task setup` makes once as `<ADP_PUBLIC_HOST>-<8 random hex>` and writes to `deploy/compose/.env`), `claim_ttl` (default `2h`, at least `15m`; it is the longest a run may take plus 10 minutes, because the run deadline comes from it), `reread_interval` (default `10m`, at least `1m`). `scheduler` needs no claim or heartbeat setting; it gets `ADP_FORGE_URL` and its token file from spec 0001's binding. No change to `runner`'s config.

**Critical test scenarios** (real Postgres, behind the build tag; GitHub is a fake that serves issues and comments):
- Happy path: apply `00002` on an empty database, up, down, up again, verifies **AC-1**.
- No copies: list every column of the three databases against the allowlist, verifies **AC-2**, **AC-12**.
- Work list: a fake GitHub with ready, blocked, closed, waiting, admin assigned, unreadable blocker, keyless and foreign claim issues; only the ready ones are offered, in order; a handed out issue is not offered again until released or expired, verifies **AC-3**.
- Concurrency: two claims race, one run exists; a claim repeated with the same run id answers the same issue, verifies **AC-4**.
- Recovery: start with empty databases against a fake GitHub that holds a ready issue, an unanswered question, an answered question that is newest, an answered question followed by an answer run's claim from the lost server, and an old claim; after `claim_ttl` one run at a time, an answer run for both answered questions on their branch, no run for the admin's issues, verifies **AC-5**, **AC-9**, **AC-11**.
- Retry: a swept answer run is retried with the same answer, branch and `trigger_answer_ref`; a second swept goes to the admin, also after a lost server; a failed answer run keeps the answer for the next run, verifies **AC-9**, **AC-10**.
- Watchdog: a `runner` database lost during a run, and a `runner` that never returns, each end the run as `lost` at `claim_until`; a start past its deadline is refused, verifies **AC-17**.
- Requests: a `done` with requests keeps the asker open and platform assigned, it runs again after the new issues close, depth 3 is refused, verifies **AC-10**, **AC-14**.
- Feed: two concurrent writers take `seq`; the reader sees every item once, in order; replay does nothing; a new epoch resets the cursor, verifies **AC-7**.
- Redelivery: the same `delivery_id`, the same start request, the same answer tick and the same result push each change nothing the second time, verifies **AC-6**, **AC-8**, **AC-9**, **AC-10**.
- Result: each outcome (`done` with and without review, `question`, `failed`, first `swept`, requests) leaves the issue in the right state and exactly one comment for the run on the fake GitHub, verifies **AC-10**.
- Rejection: each `forge` code leaves the issue with the admin, no request issue and no question, and `run.result_code` set; a `422` and a run out of retries each send one fallback push that assigns the admin, verifies **AC-14**.
- Trust: a question, key or claim marker written by another login, a bot comment edited by another login, and a tick by another login (webhook and start read) each change nothing, verifies **AC-9**, **AC-15**.
- Branch: tasks of one feature and its request issues get the feature's branch; a bad key, an `own` key clash and a triage key without the issue number make the issue not ready, verifies **AC-16**.
- Claim: a claim by another `server_id` blocks until expiry; this server's own claim blocks until the result or a release push frees it; a repeated claim for an expired claim or a no longer ready issue does not answer the old item, verifies **AC-11**.
- Constraints: a bad status, a second active run, a bad result code and a `0` cost are each refused or stored as `NULL`, verifies **AC-4**, **AC-12**.
- Isolation: a login reading another database fails, verifies **AC-13**.

## Build plan

Approach: Skateboard until Release 1 is done. One thin whole first, then each feature grows it, so there is one migration per service for the full model and sqlc queries only for what the first feature needs.

1. `forge`: write `00002_data_model.sql` (`webhook_delivery`, `idempotency_key`) with its down step; add `sqlc.yaml` reading `migrations/` as the schema and the generated package under `internal/forge`; add a Postgres test behind the build tag, satisfies **AC-1**, **AC-8**, **AC-12**.
2. `scheduler`: write `00002_data_model.sql` (`run` with `result_code`, `runner_cursor`, `idempotency_key`) with the partial unique index and CHECKs; add `sqlc.yaml` and the `runloop` query package; test the constraints, satisfies **AC-1**, **AC-4**, **AC-12**.
3. `runner`: write `00002_data_model.sql` (with `default_branch`, `deadline` and the feed epoch); add `sqlc.yaml`, the `sandbox` and `logstore` queries and the `feed_counter` pattern; test, satisfies **AC-1**, **AC-6**, **AC-7**, **AC-12**, **AC-17**.
4. Entities as plain Go structs in each context (`Run`, `WorkItem`, `Issue`, `Question`, `Result`, `Claim`, `BranchKey`, `Marker`) that validate themselves when built (status values, result codes, `attempt >= 1`, the `done`, `failed` and `question` rules, the key format, the ready rule); no pgx or go-github types cross a boundary, satisfies **AC-3**, **AC-4**, **AC-12**, **AC-16**.
5. The work list in `forge`: read at start, the bot login, marker trust, apply webhook updates, timer re read, branch key, ready rule, order, claim marker written at claim time, answer detection by newest comment, satisfies **AC-3**, **AC-9**, **AC-11**, **AC-15**, **AC-16**.
6. The claim and finish use cases in `scheduler`: claim only when idle with a run id made first, create the run and the start job in one transaction, feed application with the result push, the release push, the run deadline, the watchdog, the result response worker with the fallback push, satisfies **AC-4**, **AC-5**, **AC-10**, **AC-14**, **AC-17**.
7. The result check and application in `forge` (check, retry decision, requests, assign or close, question or result comment, release, rejection), safe to repeat, satisfies **AC-9**, **AC-10**, **AC-14**.
8. A feed repository in `runner` including the sweep item and the epoch, and the cursor reset in `scheduler`, satisfies **AC-7**.
8a. Add `admin_login`, `platform_login`, `server_id`, `claim_ttl` and `reread_interval` to `forge`'s catalog module and run `task generate`; `task setup` makes `ADP_SERVER_ID` once from `ADP_PUBLIC_HOST`, satisfies **AC-9**, **AC-11**.
9. The column allowlist test and a real Postgres isolation test across the three databases, plus a check that no migration holds a cross database reference, satisfies **AC-2**, **AC-13**.
10. The recovery test with a fake GitHub (the AC-5 scenario), satisfies **AC-5**.
11. `task test` passes with `-race`; `task generate` leaves no diff (sqlc output committed), satisfies **AC-1**.

## Consequences

**Positive**:
- A lost server costs only run history and usage. Tasks, order, branches, questions, answers, review state and claims are all on GitHub, so a new server starts and continues.
- No sync code and no second task list: `forge` is the one reader of GitHub and holds the list in memory only, so there is no stale copy to reconcile.
- You plan, release, answer and review from GitHub, including your phone, using native features (Milestones, sub issues, blocked by, Types, assignees, comments).
- `forge` owns both reading and writing the issue, so a result and the next offer cannot disagree, and the loop cannot restart an issue that just finished.
- Database rules (one active run) hold even if two claims race.
- No heartbeat and no accept step: one claim call, one GitHub write per claim, one per release.
- A result that cannot be applied always ends with the admin, so a rejected run cannot loop.
- Each run leaves one comment on the issue, so you can see on GitHub what each run did.

**Negative / tradeoffs**:
- The loop depends on GitHub being reachable. In an outage nothing new starts. A run already going finishes, and its result waits in the outbox.
- Run history, attempt numbers and token counts restart on a new server. Spend limits (#15) start from zero there, which you accepted.
- Without a heartbeat, an issue held by a dead server (or by a `scheduler` that stopped between the claim answer and the insert) waits up to `claim_ttl` (default 2 hours) before it is offered again.
- `claim_ttl` is also the run time limit (minus 10 minutes). A run that needs longer than the default 2 hours needs a larger `claim_ttl`, which also makes a dead server hold its issue longer.
- A run whose `runner` loses its database, or never comes back, is only noticed at `claim_until` (up to 2 hours).
- A run in flight when the server died runs again after `claim_ttl` on the same branch. A swept run on the old server already counts as the first failure if it left a `retried` comment. If the old server had applied half of a result (a question posted but the assignee not yet changed), `forge` sees the open question and keeps the issue waiting. If the agent had made new requests, a rerun can make a second set, which the agent's own check must avoid (#7).
- An issue a person opens cannot run until triage gives it a key, and triage is not built yet (see Follow-up).
- Question answers use a tick or a reply, and the admin can edit the bot's comment only with write access (you have it). A tick is ambiguous if several are ticked, so such a comment stays unanswered. If someone else edits the question comment after your tick, the tick no longer counts and you need to tick again or reply.
- Issue Types for personal accounts are new (changelog of 2026-11-11), and "Assign to Agent" is open only to named partner agents today, so the platform uses one machine account (`platform_login`).
- The one time import that creates the issues, milestones and sub issues (with their key markers) from the repo's scope files has to be built and made rerun safe before the loop has any task. This pulls the core of #16 (scope mirror) into Release 1.
- Reversing the call direction changes spec 0001 and its built scaffold (tokens, compose, catalog, check script); see Follow-up.

**Neutral**:
- Statuses and codes are small closed sets in code, so adding one is a code change plus a migration.
- `usage` rows exist, but `cost_micro_usd` stays `NULL` until #14.
- Secrets stay local files. After a loss, make a new App private key and webhook secret in the GitHub App settings, run `task setup`, then `task up`. A new server gets a new `server_id`.
- Release 1 runs one agent at a time. Parallel runs (Deferred) will need a limit and a second runner decision; tasks of one feature share a branch, so parallel runs within a feature would need their own rule.

## Follow-up

- [ ] Spec 0001 was edited in place for the new call direction (binding graph, flows, compose table, secrets table, catalog entries, AC-6, AC-8, start order). The built scaffold and `verify.md` still describe the old direction. `/develop` must swap `forge` and `scheduler`'s `uses` and `provides`, rename the capability file to `adp-forge.yaml`, move the token files and clients mounts (`compose.yaml`, `setup.sh`, `check-secrets.sh`), change the start order, point `check-bindings.sh` at `forge` and `runner`, and update `verify.md`. This is also noted in 0001's Follow-up.
- [ ] Spec 0001's claim pattern (lease, `complete`) does not apply to the work claim any more: the work claim is the GitHub claim marker, written at claim time, keyed by the run id. Add a line to 0001's *Pull commands* that the work claim is this exception, and that `setup.sh` writes `ADP_SERVER_ID` once.
- [ ] Scope #3 still says "task (a runnable box from the repo's scope or a spec's build plan)" and "the run result columns `adp_runner` may write and the grants `migrate` applies". Reword it: tasks are GitHub issues, the entities carry Release 1 end to end, the tables per service are named, and later slices add tables without a breaking migration. Its build milestones are updated with this spec.
- [ ] Scope #4, #7, #8, #16 and #25 conflict with this spec. #4: the platform reads issues, not scope files, and a one time import creates milestones, issues (with key markers) and sub issues. #7: `forge` owns the ready rules and order, `scheduler` decides when to start. #8: questions are issue comments with a checklist and a reply. #16: its core moves into Release 1. #25: a backup then holds `secrets/` and, optionally, run history and logs; the platform does not need a dump to continue. Run `/scope` for this.
- [ ] Scope #22 (User issue triage, Slice 6) must also write the branch key: for an issue a person opened with no keyed parent, it sets the issue Type and writes an `own` key marker `<issue_number>-<short text>` as a bot comment. Until #22 ships, such an issue is not ready, so in Release 1 only issues made by the import or by requests run. Run `/scope` to add this to #22.
- [ ] #4 decides the GitHub App permissions (issues, comments, pull requests, contents, metadata, and issue dependencies and Types where they need their own), which webhooks `forge` subscribes to, the reads behind the work list (including each comment's author and last editor) and their rate limit budget, how comment edits are told apart from ticks, the import (what creates each issue, milestone and sub issue, its key from the scope feature id, and how a rerun creates no duplicate, for example a hidden marker in the issue body), and the `Spec:` line convention. The platform account must be a repository collaborator, or GitHub will not let it be assigned; `task setup` or the import should check this. #4 should also confirm that issue Types work on this personal account, that the GraphQL `editor` field shows the last editor of a comment, and which events a relation change fires (the timer covers a gap).
- [ ] #5 decides how `runner` gets a short lived credential for `repo_ref`, and who pushes the run branch to GitHub (a `question` outcome needs its `result_sha` on GitHub, or the result is rejected with `sha_missing`).
- [ ] #7 decides how the agent task is built from the work item, how `runner` maps an agent exit to `agent_failed`, `timeout` or `crashed`, the retry rule beyond "once for `swept`", and parallel runs. The run time limit is the start request's `deadline`.
- [ ] #8 decides the question comment layout, the result comment text per outcome, how options render, how ticks and replies are parsed, and how answer text reaches the agent safely.
- [ ] #9 decides how and when a PR is opened (`needs_review` runs) from the feature branch, and how your review feedback reaches the next run (today a `done` result ends the answer, so only the issue text carries it). `execution` has no `pr_number` on purpose, because `forge` opens PRs; the result response can return it for `run.pr_number`.
- [ ] Swap `platform_login` for "Assign to Agent" if GitHub opens it to custom agent apps (only `forge`'s role rule changes).
- [ ] A log prune task (delete the file, set `log_deleted`) is not built here; schedule it with #25 or a later chore.
- [ ] No spec exists yet for #4, #5, #7, #8 or #9; this spec assumes the spec 0001 patterns (outbox, cursor feed) for all of them.
