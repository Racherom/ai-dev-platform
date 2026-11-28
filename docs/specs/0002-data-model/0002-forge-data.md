# 0002 forge data

## Summary

`forge` keeps almost nothing in its database. Which repositories it may act on, every issue, milestone, relation, assignee, question, claim and branch key all live on GitHub. `forge` reads them when it starts, keeps a work list in memory from webhooks, hands ready issues to `scheduler` (writing the claim on GitHub as it does), and applies each run's result back on GitHub, including the decision whether a swept run is retried. Its tables hold only the webhook deliveries it has seen and the requests it has already applied. It stores no credential, no request body and no copy of GitHub data. This child is the build spec for `services/forge/migrations/00002_data_model.sql`.

## Tables

`id` is a UUIDv7 made by the app. All timestamps are `timestamptz`.

**`webhook_delivery`**

| Column | Type | Rules |
|---|---|---|
| `id` | uuid | PK |
| `delivery_id` | text | NOT NULL, UNIQUE (`X-GitHub-Delivery`) |
| `event` | text | NOT NULL |
| `action` | text | NULL |
| `repo_github_id` | bigint | NULL |
| `received_at` | timestamptz | NOT NULL, default `now()` |
| `outcome` | text | NOT NULL, CHECK in (`applied`, `ignored`) |

No body is stored. The row is inserted after the work list update has succeeded, so a failed update leaves no row and GitHub's redelivery tries again. A redelivery of an applied event hits the unique key and does nothing twice. A delivery for a repository the installation cannot reach is stored `ignored`. Index on `received_at` for pruning. Losing this table is harmless: old deliveries are not replayed, and the start read and the timer read GitHub's current state.

**`idempotency_key`**: `key` uuid PK · `binding` text NOT NULL · `request_hash` bytea NOT NULL · `response` jsonb NOT NULL · `created_at` timestamptz NOT NULL default `now()`. Written in the same transaction as the effect (spec 0001, Push pattern) for the pushes from `scheduler` (result, fallback, release). The same key with a different hash answers 422 with `contract_invalid`. Prune only rows older than 30 days. The claim needs no row here: the run id in the claim marker on GitHub makes it safe to repeat.

River's own tables stay as spec 0001 made them. The work list and the set of issues handed out live in memory only.

## The work list (memory, rebuilt from GitHub)

- **Build**: at start, for every repository the installation can reach, read the open issues (type, assignees, the time of the last assignment to `admin_login`, milestone, parent, `blocked by`, comments with markers and their author and last editor) and each closed blocker they name. Re read in full every `reread_interval`. A webhook (issue, assignee, comment or edit, relation) updates the one issue.
- **Logins**: at start `forge` reads its own App (`GET /app`) and keeps the slug as the bot login. Every login comparison (bot, `admin_login`, `platform_login`, authors, editors, senders) drops a trailing `[bot]` and ignores case, because REST and webhooks add the suffix and GraphQL does not.
- **Role**: from the assignee logins. `admin_login` present means `admin`, else `platform_login` present means `platform`, else `other` or `none`. Every assign by `forge` sets the assignee set to exactly that one login.
- **Answer state**: decided by the newest *state comment* on the issue. State comments are question comments and `done` result comments. `failed`, `rejected` and `retried` result comments are for you to read and do not count.
- **Branch key**: the oldest trusted key marker on the issue, else the nearest parent's (walking up the sub issue parents). The branch is `adp/<key>`. An issue with no key anywhere in its parent chain is not ready and is logged once per read.
- **Ready** (offered as work): `open`, `type` is one of the seven, role `platform`, a branch key, every blocker `closed` (an unreadable blocker counts as open), the newest state comment is not an unanswered question, and no live claim marker (from any `server_id`, this one included).
- **Order**: milestone due date (empty last), milestone number (empty last), position inside the parent (empty last), issue number.
- **Answer**: the item carries an answer when the newest state comment is an answered question. Nothing marks an answer as used: a newer question or a `done` result ends it. A failed, rejected or retried run, or a server that died, leaves it in place, so the next run gets the same answer.
- **Repair on read**: if the newest state comment is an unanswered question and the role is `platform`, `forge` assigns the admin. If it is an answered question, the role is `admin`, and the answer (tick edit or reply) is newer than the last assignment to the admin, `forge` assigns the platform account. An admin who takes an answered issue back after answering keeps it.

## Claim (written when the item is handed out)

- `scheduler` calls the claim with its new `run_id` (and `wait`, spec 0001). `forge` takes the first ready item, writes the claim marker on GitHub, and only then answers with the item and `claim_until`. If the write fails, the item stays ready and the poll goes on with the next one or answers 204.
- A claim repeated with the same `run_id` (a retried poll, or one after a `forge` restart) answers the same item only while the claim marker still names that run with a future `until` and the issue is still ready apart from that claim. Otherwise it releases that claim if it still names the run, and goes on as a new claim.
- The claim is released by the result, by a `release` push from `scheduler` (`run_id`, `github_repo_id`, `issue_number`; sent when it drops an item), or lapses at `until`. Release edits the marker to a past `until`, only when it still names that run. There is no heartbeat and no lease.

## Markers (hidden HTML comments, on GitHub)

- **Trust**: `forge` reads a marker only from a comment, or an issue body, whose author is the bot login and whose last editor is the bot login or `admin_login`. A comment never edited has a null `editor`, which counts as its author. Any other marker is ignored and logged at `warn` with the repository, issue and comment id (never the text).
- **Key**: `<!-- adp:key {"v":1,"key":"<key>","kind":"own|shared"} -->`. `own` keys are made by the import (`<scope feature number>-<short name>`, for example `3-data-model`) in the body of the issue it creates, or by triage (`<issue_number>-<short text>`) in a bot comment on an issue a person opened. Triage does not run when a parent already has a key. A request issue gets the asking issue's key as `shared`. A key is 3 to 60 characters of `a` to `z`, `0` to `9` and `-`, starting with a letter or digit. Both `own` forms are unique by how they are made. As a safety net, two open issues with the same `own` key are both not ready, and the clash is logged. `shared` keys never clash.
- **Claim**: `<!-- adp:claim {"v":1,"server":"<server_id>","run":"<id>","until":"<ts>"} -->` in one comment per issue, created at the first claim and edited by each later claim and release.
- **Question**: `<!-- adp:question {"v":1,"run":"<id>","branch":"…","sha":"…"} -->` in the question comment, which also holds the title, body and the checklist of options. It is the run's comment for a `question` outcome.
- **Result**: `<!-- adp:result {"v":1,"run":"<id>","outcome":"done|failed|rejected|retried","code":"…"} -->` in a short comment from a fixed template per outcome (#8 writes the text; never agent output). `code` is the `failure_reason` for `failed` and `retried`, the rejection code for `rejected`. Every result `forge` applies leaves exactly one question or result comment with its run id.
- **Request**: `<!-- adp:request {"v":1,"run":"<id>","n":<n>,"depth":<d>} -->` in the body of a created issue. `depth` is the asking issue's depth plus one (an issue with no request marker has depth 0). Before a repeat `forge` looks it up through the asking issue's `blocked by` links, which include closed issues.
- **Answer**: a tick is valid when exactly one `- [x]` item is ticked and the comment's last editor is `admin_login` (webhook: the `sender` of the edit; start read: the GraphQL `editor`). Zero ticks or several ticks is unanswered; an untick takes the answer back. An admin edit that changes no tick changes nothing. A reply is the first comment by `admin_login` after the question comment; its text wins over ticks, `chosen_option` is then null, and its text is cut at 4,000 characters. Anyone else's edit or comment is ignored. Layout and parsing beyond this: #8.
- Lookups read the issue's comments, its links or the work list. They never use the GitHub search API, which can lag.

## Applying a result (one idempotent pass)

0. Check the whole result before the first write. The issue is reachable. A `question` has 1 to 10 options with unique keys and a `recommended_option` among them, its `sha` exists on GitHub, and the newest state comment is not another unanswered question. `requests` appear only with `done`, number at most 5, each has a known type and a title, a named `issue_number` is an open issue of that type that is not already blocked by the asking issue, and the asking issue's depth is below 3. If a check fails, skip steps 1 to 3 and do the rejection below.
1. Retry decision (for `failed` with `failure_reason = swept`): retry when the issue has no `failed`, `rejected` or `retried` result comment newer than its newest state comment. A retry posts a `retried` result comment, changes no assignee and releases the claim, and the issue is ready again.
2. Requests: create each issue (type, platform assignee, request marker, `shared` key marker) or comment on the named existing one, and add the `blocked by` link from the asking issue.
3. Outcome on the issue: `done` with requests leaves the asking issue open and assigned to the platform account, so it runs again when its new blockers close (`needs_review` is ignored). `done` with `needs_review` assigns the admin, `done` without it closes the issue; `question` and `failed` assign the admin. This comes before the comment, so a crash after it cannot leave a finished issue ready, and you cannot tick a question before it is yours.
4. Comment: post the question comment (for `question`) or the result comment (for the rest), unless one with this run id exists.
5. Release the claim (only if it still names this run), and update the work list. The answer is `200` with `{"status":"applied","retried":true|false}`.

**Rejection** (a result `forge` cannot apply as sent): for every code except `issue_unreachable`, `forge` assigns the admin, posts the result comment with outcome `rejected` and the code, releases the claim, and answers `200` with `{"status":"rejected","code":"<code>","detail":"…"}`. The rejection comment is not a state comment, so an open question stays the newest one. The codes `forge` sends:

| Code | When |
|---|---|
| `sha_missing` | the question's `sha` is not on GitHub |
| `question_invalid` | options missing, too many, duplicate keys, or `recommended_option` not among them |
| `question_open` | another unanswered question is already the newest state comment on the issue |
| `request_invalid` | requests with an outcome other than `done`, more than 5, an unknown type, a named issue that is not an open issue of that type or is already blocked by the asking issue, or depth 3 reached |
| `issue_unreachable` | the issue was deleted or moved, or its repository left the installation; `forge` writes nothing, logs it, and the claim lapses |

`detail` is a fixed text per code plus ids (an option key, a request index), never agent text. A body `forge` cannot parse, an unknown contract version, or a reused idempotency key with a different hash answers `422` with `contract_invalid`; that is a bug on the sending side, handled by `scheduler` (see `0002-scheduler-data.md`, Result failure). A fallback push (`outcome = failed`, `failure_reason = result_rejected`, a code, no question or requests) always applies: it assigns the admin, posts the result comment with that code and releases the claim.

A repeated push repeats each step safely, because every step looks for its marker, state or link first.

## Rules

- A repository is allowed when the GitHub App installation can reach it. `forge` mints installation tokens only for those repositories.
- `forge` never writes into `scheduler` or `runner` data. It answers `scheduler`'s calls and nothing else uses it.
- A new server needs no restore step for `forge`: empty tables are a normal state, and the start read builds the list.

## Build notes

- Down step drops the two tables in reverse order.
- sqlc queries live beside the `forge` context in `services/forge/internal/forge/`.
- Tests (real Postgres, build tag, fake GitHub): delivery redelivery, a failed update then redelivery, the `ignored` outcome, ready rule and order, branch key inheritance, a request issue with a `shared` key, an `own` key clash, login forms with and without `[bot]`, a repeated claim with the same run id (live, expired, issue no longer ready), release, claim expiry, a fake marker from another author ignored, a tick by someone else ignored (webhook and start read), answer by tick, untick and reply, the answer kept after a failed run and a retry, repair that respects a later admin assignment, a first and a second swept, requests with `done` keeping the asker open, depth 3 refused, every rejection code, a repeated result, constraint failures.
