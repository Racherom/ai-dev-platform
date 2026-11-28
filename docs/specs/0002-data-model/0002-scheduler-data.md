# 0002 scheduler data

## Summary

`scheduler` owns the platform's run ledger: every attempt at an issue, and the cursor that keeps the `runner` feed safe. It holds no copy of any issue, question or answer, and no outside credential. When it has no active run it asks `forge` for the next work item, starts a run, and later pushes the result back. It runs one run after another and sends no heartbeat; a run that never reports is ended at its claim's expiry. This child is the build spec for `services/scheduler/migrations/00002_data_model.sql`.

All keys are UUIDv7 made by the app unless noted. All statuses are `text` with a `CHECK`. All timestamps are `timestamptz`, default `now()` where a creation time is named.

## Tables

**`run`** (one attempt at one GitHub issue; the issue itself is never stored)

| Column | Type | Rules |
|---|---|---|
| `id` | uuid | PK; also `runner.execution.id` and the run id in the claim marker |
| `github_repo_id` | bigint | NOT NULL (plain id, no key into `forge`) |
| `issue_number` | integer | NOT NULL |
| `issue_node_id` | text | NOT NULL |
| `attempt` | integer | NOT NULL, CHECK >= 1; UNIQUE (`github_repo_id`, `issue_number`, `attempt`) |
| `task_type` | text | NOT NULL, CHECK in (`scope`, `architect`, `develop`, `check`, `test`, `review`, `document`) |
| `command` | text | NOT NULL; Release 1 rule `/<task_type> #<issue_number>`, #7 may replace it |
| `status` | text | NOT NULL, CHECK in (`dispatched`, `finished`) |
| `outcome` | text | NULL, CHECK in (`done`, `question`, `failed`) |
| `needs_review` | boolean | NULL; set only for `done` |
| `failure_reason` | text | NULL, CHECK in (`agent_failed`, `timeout`, `crashed`, `swept`, `dispatch_rejected`, `lost`) |
| `failure_detail` | text | NULL, at most 200 characters, never agent or log text |
| `exit_reason` | text | NULL, same set as `execution.exit_reason` |
| `branch` | text | NOT NULL (`adp/<key>`, from the work item) |
| `start_sha` | text | NULL; NULL in Release 1 (every run starts from the branch head, or from the default branch when the branch does not exist yet) |
| `base_sha`, `result_sha` | text | NULL |
| `claim_until` | timestamptz | NOT NULL (from the work item; drives the run deadline and the watchdog) |
| `pr_number` | integer | NULL; set from a result response when #9 opens a PR |
| `result_code` | text | NULL, CHECK in (`sha_missing`, `question_invalid`, `question_open`, `request_invalid`, `issue_unreachable`, `contract_invalid`, `undeliverable`); set when the result was not applied as sent |
| `result_detail` | text | NULL, at most 200 characters, never agent or log text |
| `trigger` | text | NOT NULL, CHECK in (`work`, `answer`) |
| `trigger_answer_ref` | text | NULL (the question comment's node id); not unique |
| `created_at` | timestamptz | NOT NULL |
| `finished_at` | timestamptz | NULL |

- Partial UNIQUE index on `((true))` where `status = 'dispatched'`: one active run in total. A unique violation on this index or on the attempt key means "already created" and is mapped to that result, not to an error.
- CHECK: `finished` requires `outcome` and `finished_at`; `failed` requires `failure_reason`; `failure_reason` is NULL unless `failed`; `needs_review` is NULL unless `done`; `done` and `question` require `base_sha`; `question` requires `result_sha`; `trigger = answer` requires `trigger_answer_ref`; `result_detail` is NULL unless `result_code` is set.
- `trigger_answer_ref` is not unique: a failed or swept answer run and the next run both carry the same answer, and so may a run after a lost server. One answer cannot start two runs at once, because only one run is active and the claim on GitHub blocks a second server.
- `branch` is the work item's `branch`, the same for every run of an issue and for every task of one feature.
- Index on (`github_repo_id`, `issue_number`) for the attempt count.

**`runner_cursor`**: `id boolean PRIMARY KEY DEFAULT true CHECK (id)`, `last_seq` bigint NOT NULL default `0`, `epoch` uuid NULL. The migration inserts the one row. When a feed response carries a different `epoch`, the cursor resets to `0` and takes the new epoch in the same transaction.

**`idempotency_key`**: `key` uuid PK · `binding` text NOT NULL · `request_hash` bytea NOT NULL · `response` jsonb NOT NULL · `created_at`. Written in the same transaction as the effect. The same key with a different hash answers 422. Prune only rows older than 30 days.

There is no `project`, `repository`, `task`, `task_dependency`, `question`, `answer`, `forge_command` or `board_cursor` table. They existed in earlier drafts of this spec and are gone on purpose.

## Where each run value comes from

| Value | Source |
|---|---|
| `base_sha`, `result_sha`, `exit_reason`, `finished_at`, `needs_review`, `outcome`, `failure_reason` | the feed item (`runner` maps the container exit to `agent_failed`, `timeout` or `crashed`; #7 refines the agent side) |
| `failure_detail` | the feed item's coded detail (exit code, signal); for `dispatch_rejected` the HTTP status and code from `runner`; for `lost` the fixed text `no outcome before claim expiry` |
| `finished_at` without a feed item (`dispatch_rejected`, `lost`) | `scheduler`'s clock |
| `result_code`, `result_detail` | the `rejected` answer from `forge`, or `scheduler` itself for `contract_invalid` and `undeliverable` (HTTP status plus code) |

## Rules

- **Claim**: `scheduler` claims only when no run is `dispatched`. It makes the run id (UUIDv7) first and long polls `forge` with it (`wait` up to 15 seconds, spec 0001); on 204 it polls again with the same run id, so an idle `scheduler` simply waits until a webhook or the timer read makes an issue ready. On an item, one transaction inserts the `run` (`attempt` = runs for that issue plus one, `branch` and `claim_until` from the item) and queues the start job for `runner`. A unique violation means another claim won: the item is dropped and a `release` push is queued for it. If `scheduler` stops between the answer and the insert, the claim holds the issue until `claim_until`, and the next poll uses a new run id.
- **Start job**: its River arguments carry the run id, `repo_ref`, `branch`, `default_branch`, `command`, `deadline` (`claim_until` minus 10 minutes) and the transit text (issue `title`, `body`, and the `answer`). No table holds that text. `runner` refuses a start whose `deadline` is less than 5 minutes away with a permanent 4xx, and kills a run at its `deadline` (`exit_reason = timeout`), so no run outlives its claim.
- **Watchdog**: a River periodic job (every minute) finishes a `dispatched` run whose `claim_until` has passed with no feed item as `failed` with `lost`, and queues its result push, in one transaction. This covers a lost `runner` database (the epoch reset finds no item for the old run) and a `runner` that never comes back. A feed item that arrives later for that run is skipped as "already finished".
- **Applying a feed item** and advancing `runner_cursor` are one transaction; a replayed item changes nothing. It sets the `run` fields and queues the result push (`run_id`, `github_repo_id`, `issue_number`, outcome, `needs_review`, `failure_reason`, `branch`, shas, `question`, `requests`; the question and request text is copied from the feed payload into the River job and not stored in a table). An item for an unknown run, or a run already `finished`, is logged and skipped, and the cursor still advances.
- **Retry**: `forge` decides it from the issue's comments (see `0002-forge-data.md`, *Applying a result*), so it holds after a lost server too. `scheduler` sends no retry flag and keeps no retry rule.
- **Dispatch failure**: the start job has a capped `MaxAttempts` (a number #7 sets, at most 5). On the last attempt, or on a permanent 4xx, the worker finishes the run as `failed` with `dispatch_rejected` in its own transaction and queues the result push. If the run is already `finished` (the watchdog won), it does nothing.
- **Result response**: the result push uses its own worker (not the plain `outbox.deliver`), because it reads the answer. `200 {"status":"applied"}` completes it. `200 {"status":"rejected","code":…}` writes `result_code` and `result_detail` (cut to 200 characters) in the same transaction that completes the job; `forge` has already handed the issue to the admin, so nothing else happens.
- **Result failure**: a `422` (`contract_invalid`), any other permanent 4xx, or the last retry (`undeliverable`) writes `result_code` and queues one fallback push in the same transaction: `run_id`, `github_repo_id`, `issue_number`, `outcome = failed`, `failure_reason = result_rejected`, the code, a new idempotency key, and no question or requests. `forge` always applies it (it assigns the admin), so the issue cannot run again in a loop. If the fallback also fails permanently, the worker logs at `error`; the claim lapses at `claim_until` and the admin sees the log.
- A closed issue keeps its active run to the end and is never offered again.
- Run history is kept for good on this server. It is not on GitHub, so a new server starts with none.

## Build notes

- Down step drops the three tables in reverse order.
- sqlc queries live beside the `runloop` context in `services/scheduler/internal/`.
- Tests (real Postgres, build tag): concurrent claims with the release push, a repeated claim with the same run id, the watchdog finishing a run as `lost` and a late feed item skipped, a start after its deadline refused, answer redelivery, a failed answer run and the next run with the same `trigger_answer_ref`, a rejected result, a `422` that queues the fallback, epoch reset, every CHECK.
