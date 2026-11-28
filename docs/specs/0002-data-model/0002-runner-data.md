# 0002 runner data

## Summary

`runner` records each execution it starts (same id as the run in `scheduler`, which doubles as the idempotency key), the tokens it used, and an ordered feed of outcomes that `scheduler` reads by cursor. It stores no credential, no token, no log text (only a relative path) and no copy of GitHub data. Its data is local to the server: usage and logs are lost with it, so a project linked from another server keeps its own history and limits. This child is the build spec for `services/runner/migrations/00002_data_model.sql`.

## Tables

**`execution`** (id is the run id, made by `scheduler`)

| Column | Type | Rules |
|---|---|---|
| `id` | uuid | PK (the run's UUIDv7) |
| `repo_ref` | text | NOT NULL (`owner/name`, never a URL with a credential) |
| `branch` | text | NOT NULL (`adp/<key>`, the branch the run works on and pushes) |
| `default_branch` | text | NOT NULL (the repository's default branch; the clone starts from it when `branch` does not exist yet) |
| `start_sha` | text | NULL (a starting commit `scheduler` may ask for; NULL means the branch head, and Release 1 always sends NULL) |
| `base_sha` | text | NULL until the clone resolves the actual head commit, then set |
| `command` | text | NOT NULL |
| `deadline` | timestamptz | NOT NULL (from the start request: `claim_until` minus 10 minutes; the container is killed at it with `exit_reason = timeout`) |
| `status` | text | NOT NULL, CHECK in (`accepted`, `starting`, `running`, `finished`) |
| `exit_reason` | text | NULL, CHECK in (`exited`, `timeout`, `crashed`, `killed`, `swept`) |
| `container_id` | text | NULL (for the startup sweep) |
| `started_at`, `finished_at` | timestamptz | NULL |
| `log_path` | text | NULL (relative to `run-logs`) |
| `log_deleted` | boolean | NOT NULL, default `false` |
| `result_sha` | text | NULL |
| `outcome` | text | NULL, CHECK in (`done`, `question`, `failed`) |
| `failure_reason` | text | NULL, CHECK in (`agent_failed`, `timeout`, `crashed`, `swept`) |
| `created_at` | timestamptz | NOT NULL, default `now()` |

CHECK: `finished` requires `outcome`, `exit_reason` and `finished_at`; `failed` requires `failure_reason`; `failure_reason` is NULL unless `failed`. Index on (`status`) for the startup sweep. The primary key is the idempotency key for a start request: a repeated request, even with a different `Idempotency-Key` header, finds the row and answers the existing result, never a conflict.

**`usage`** (1 execution : N usage rows, one per model)

| Column | Type | Rules |
|---|---|---|
| `id` | uuid | PK (UUIDv7) |
| `execution_id` | uuid | NOT NULL, FK → `execution(id)` |
| `model` | text | NOT NULL |
| `input_tokens`, `output_tokens`, `cache_read_tokens`, `cache_write_tokens` | bigint | NOT NULL, default `0`, CHECK >= 0 |
| `cost_micro_usd` | bigint | NULL (unknown pricing is `NULL`, never `0`) |

UNIQUE (`execution_id`, `model`).

**`outcome_feed`**

| Column | Type | Rules |
|---|---|---|
| `seq` | bigint | PK, taken from `feed_counter` in the same transaction |
| `execution_id` | uuid | NOT NULL, UNIQUE, FK → `execution(id)` |
| `payload` | jsonb | NOT NULL (version `1`, see the contract in `index.md`; carries the question, `needs_review` and the `requests` to other task types; this is transit text, pruned after 30 days) |
| `created_at` | timestamptz | NOT NULL, default `now()` |

**`feed_counter`**: `id boolean PRIMARY KEY DEFAULT true CHECK (id)`, `seq` bigint NOT NULL default `0`, `epoch` uuid NOT NULL. The migration inserts the one row and makes the `epoch` (a new UUID each time this database is created). Every feed response carries the `epoch`, so a `scheduler` cursor that points into an older database resets instead of skipping new items. Each writer runs `UPDATE feed_counter SET seq = seq + 1 RETURNING seq` in the same transaction as its feed insert, so commit order is `seq` order (spec 0001, Pull feed).

There is no separate start request table: the execution id (the run id) is the key. A general `idempotency_key` table is added when a second mutating operation exists.

## Rules

- `execution` is written (`accepted`) in one transaction, then the container is started. A crash in between is cleaned by the startup sweep: every `accepted`, `starting` or `running` execution with no live container becomes `finished` with `exit_reason = swept`, `outcome = failed`, `failure_reason = swept`, and the sweep writes its `outcome_feed` item in the same transaction, so `scheduler` learns the run ended.
- A start request whose `deadline` is less than 5 minutes away is refused with a permanent 4xx and creates no row; a repeated request for an existing row answers that row as before.
- The issue title, body and answer arrive in the start request for the agent's task (#7) and are never stored in a table.
- Finishing writes `execution`, its `usage` rows and one `outcome_feed` item in one transaction.
- No `pr_number`: `forge` opens PRs.
- Log files are pruned later; the row stays with `log_deleted = true`.

## Build notes

- Down step drops the four tables in reverse order.
- sqlc queries live beside the `sandbox` and `logstore` contexts in `services/runner/internal/`.
- Tests (real Postgres, build tag): a repeated start request makes one execution, concurrent feed writers give an ordered `seq` with no gap visible to a reader, constraint failures.
