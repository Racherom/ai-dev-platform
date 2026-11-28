# 0002. Data model for Release 1: rationale

## Context

> ⚠️ Premise note: you chose GitHub as the truth for tasks, questions and state from day one. Scope #4 says the platform reads the repo's scope features and spec build plans, scope #16 (Slice 4) mirrors them to issues with the repo files as the truth, and scope #8 posts questions as issue comments. This spec follows your choice, so the core of #16 moves into Release 1 and the scope needs an update (see Follow-up in `index.md`). It rests on newer GitHub features: issue Types for personal accounts (changelog of 2026-11-11, not yet confirmed on this account) and a platform machine account, because "Assign to Agent" is open only to named partner agents today. It also reverses the call direction fixed by spec 0001, so 0001 and its built scaffold change. And it assumes #4, #5, #7, #8 and #9 follow the spec 0001 patterns; none of them has a spec yet.

Spec 0001 gives `forge`, `scheduler` and `runner` each their own database and says what each service's tables look like is feature #3's decision. The first draft of this spec kept a synced copy of every issue (a `task` table), plus project, repository, question and answer tables. Two goals make that a bad fit. Nothing that GitHub can hold should be stored twice. And if the server is lost, a new one must reconnect to GitHub and continue with no manual rebuild.

Four forces shape the model. Nothing may cross a database as a foreign key, so shared ids must be plain values. Every cross service call is retried, so each write must be safe to repeat. The loop must be deterministic code, so "what runs next" has to be a plain decision over facts, with no agent and no token cost. And the one service that reads GitHub must also be the one that changes the issue, or a finished run and the next offer can disagree.

The admin is one person, so there are no tenant or user columns, and the volume is small: tens of issues, a few runs a day. Run history and spend belong to the server that did the work, so another person can link their own server with their own limits.

## Options considered

### Option 1: GitHub is the truth, `forge` keeps a live work list, `scheduler` claims from it (chosen)

`forge` reads open issues, relations, assignees, milestones, comments and claims from GitHub at start and on a timer, keeps the list current from webhooks, and offers ready issues. `scheduler` claims one when idle, runs it, and pushes the result back. `forge` applies the result on GitHub. Questions are checklist comments, claims are marker comments.

**Pros**:
- Nothing duplicated: no issue, question or repository copy, so nothing to drift or reconcile.
- A new server starts empty and the start read is the recovery, the same code path as every day.
- One service reads and writes the issue, so a finished run cannot be offered again by a stale view.
- You plan, release, answer and review from GitHub, from a phone.

**Cons**:
- No new work starts while GitHub is unreachable.
- Reverses spec 0001's call direction and needs the built scaffold changed.
- The work list in memory has to be rebuilt after each `forge` restart (one GraphQL read per repository).
- Leans on newer GitHub features (Types, comment edit events) that can change.

### Option 2: `forge` pushes a board snapshot, `scheduler` decides (the previous draft of this rework)

Keeps spec 0001's direction. `forge` pushes a full snapshot of the board on every trigger and `scheduler` applies it.

**Pros**:
- No change to spec 0001.
- `scheduler` stays the single place that decides what runs.

**Cons**:
- A snapshot can reach `scheduler` before the effects of the last run have landed, so an issue looks ready again. It needed extra local rules (a pending command check, time comparisons) and a command queue in `scheduler`.
- More moving parts: snapshot contract, `board_cursor`, `forge_command`, `refresh`.
- You chose to reorder the modules instead.

### Option 3: A synced task cache in `scheduler` (the first draft)

`scheduler` keeps a `task` row per issue, updated by events, plus `task_dependency`, `question` and `answer`.

**Pros**:
- The next task query is plain SQL.
- Keeps working through a short GitHub outage.

**Cons**:
- A second copy of GitHub data, which can lag, so it needs an event order rule, stub rows, a cycle check and a reconcile pass.
- After a lost server the cache is empty and needs a rebuild path anyway.
- Against what you asked for.

### Option 4: Repo files as the truth for tasks

`scheduler` parses `scope.md` and spec build plans into tasks, and GitHub issues are a later mirror.

**Pros**:
- No dependency on GitHub's relations or Types for the loop.

**Cons**:
- Tasks change only by a commit, so releasing, answering or reordering from a phone is not possible.
- Needs a parser in Release 1 and a second mirror later.

## Rationale

Option 1 follows from the forces above, and from your own steer: one owner for GitHub state, and the scheduler asking for work instead of being told. Because `forge` both reads the issues and applies results, "what is ready" can never lag behind "what just finished", which is what made Option 2 need extra guards. Recovery becomes the normal path: empty databases plus the same GitHub App credentials means the start read finds every open assigned issue ready, every unanswered question waiting, and old claims lapsing after `claim_ttl`, and an answer whose run died still carried, because nothing marks it used. Option 3 buys speed in an outage by copying data you asked not to copy. Option 4 would block phone control.

The branch lives on GitHub as the feature's key, so an answer run, a retry and a run on a new server all land on the same branch even when the asking run's row is gone. The claim marker protects two servers from running the same issue. You first chose a heartbeat that kept extending it, then dropped it: `scheduler` runs one run after another and waits on the long poll when nothing is ready, so a fixed expiry longer than any run is enough. A dead server's claim lapses after `claim_ttl`.

Where each piece lives (each with the runner up):
- **Assignee as the control** (runner up: labels for state). It shows who must act, works from a phone, fires a webhook, and has no status drift. The platform account is a plain machine account until "Assign to Agent" is open to custom agents. Labels stay for what a thing is.
- **Task type as the issue Type** (runner up: one machine account per type). Seven extra accounts for the same signal.
- **Questions as a checklist comment** (runner up: a Discussion poll). Polls cannot be created through the API and send no vote event (the GraphQL `createDiscussion` input has only title, body, repository and category). A comment checklist plus a reply gives the same choice and "other", from things the API supports. The cost is that a tick is an edit event and several ticks are ambiguous.
- **`done` closes or assigns by `needs_review`** (runner up: always assign). The agent knows whether its result needs eyes, and a no review result should not wait on you.
- **One active run in total** (runner up: one per repository). One sandbox at a time on one box, and #7 can raise it.
- **No `project` table** (runner up: a GitHub Project). Projects fields send no events on a personal account, and one repository needs no grouping.
- **`attempt` is a count of local runs** (runner up: reading branches from GitHub). Run history is server local by your choice, so a new server starts at 1. Branch names do not use it, so no clash.
- **One branch per feature, from a key on GitHub** (runner up: `adp/<issue>-<part of the run id>`). Your choice. The first 8 characters of a UUIDv7 are its clock and change only about every 65 seconds, so two quick runs could share a name, and a per run name loses the branch on a retry. A feature key set when the issue is made, or by triage for an issue a person opened, is stable across runs and servers. Code checks the format so nothing can name `main`.
- **No heartbeat, claim written at hand out** (runner up: lease plus accept plus heartbeat). Your choice. It drops two messages and the gap where `forge` could not find the issue an accept was about after a restart or a lapsed lease. The cost is that a dead server, or a `scheduler` that stops in the second between claim and insert, holds an issue for `claim_ttl`.
- **`server_id` from the public host plus a random suffix** (runner up: a plain random id). Your choice. It tells you in the claim comment which box holds an issue, and the suffix keeps two `localhost` setups apart.
- **An answer ends when a newer result comment exists** (runner up: a `consumed` field in the question marker, set at accept). Your point: the answer is in the ticket, and the run's result moves the ticket on. A used flag set at accept lost the answer on a swept retry and on a lost server, and needed `UNIQUE (trigger_answer_ref)`, which also blocked the retry.
- **`forge` hands a rejected result to the admin itself** (runner up: `scheduler` sends a second `failed` push after each 422). One round trip, and `forge` already has the issue open. Before this, a refused question only set `result_error`, the claim lapsed and the issue ran again, in a loop. The fallback push stays only for contract bugs and retries running out.
- **Markers only from the App's bot** (runner up: also from `admin_login`). Anyone who can comment could otherwise post a question marker with their own commit and steer an answer run, or a claim marker that blocks an issue.
- **A swept run retries once, decided by `forge` from the issue's comments** (runner up: always assign the admin, which the cross check suggested as simpler; second: `scheduler` deciding from its own ledger). A reboot is not the agent's fault. Deciding it from the `retried` comment on GitHub means a lost server cannot reset the count, and `scheduler` needs no retry rule.
- **A watchdog at `claim_until` and a run deadline from it** (runner up: a `claim_ttl` check across services). One timestamp both caps the run and ends a run that never reports, so a lost `runner` database cannot stop the platform.
- **Requests only with `done`, the asker stays open, depth 3** (runner up: let the agent pick any outcome). A `done` that closed the asker while it was blocked would never resume.
- **Assign before comment** (runner up: repair half applied results on read). A crash after the assign leaves the issue with you, never ready to run again, and you cannot tick a question before it is yours.
- **A feed epoch** (runner up: never lose one database alone). It costs one column and stops `scheduler` skipping every item after `runner`'s database is recreated.
- **UUIDv7 keys** (runner up: `bigint` identity). The run id must exist before insert and be the same in two databases.
- **`text` plus `CHECK`** (runner up: Postgres enum). Adding a value is a small migration, and removing an enum value is awkward.
- **`NULL` cost, never `0`**. Scope #14 requires unknown pricing to show as unknown.
- **One migration per service** (runner up: one per context). Release 1 builds these together on Skateboard, so one reviewed step per service is the smallest honest slice.

## Cross check

An independent model reviewed the earlier snapshot draft on 2026-11-23. Its blockers (a `done` run looping, a stale snapshot starting a second run, no concurrency limit, an answer run that could never start, no source for `run.command`, request links pointing the wrong way) are each closed by this version: `needs_review` ends every `done`, `forge` owns reading and writing so no stale view exists, one active run in total, an answered question hands the issue back to the platform, the command rule is `/<task_type> #<issue_number>`, and the asking issue is blocked by the new one. Its smaller items are applied: stable markers, a feed epoch, unknown blockers count as open, an admin wins over the platform on assignee, a swept run retries once, the transit text exemption in AC-2, a capped start job. Open for the features that own them: the answer parsing details (#8), who pushes the branch (#5), the run timeout (#7).

A review on 2026-11-28 found four gaps and three smaller ones, all closed in this version: `scheduler` had no source for `claim_ttl` (the heartbeat is gone), a refused question result had no owner and could loop (`forge` now hands it to the admin, with named codes), accept carried too little after a `forge` restart (accept is gone, the claim is written at hand out), a swept answer run lost its answer and branch (answers end by a newer comment, branches come from the feature key, `trigger_answer_ref` is no longer unique), branch names could collide (per feature key), markers had no trusted author (the App's bot only), and a tick seen at the start read had no known author (the comment's last editor must be `admin_login`).

A second, independent cross check (another model, 2026-11-28) of that version found 15 more items. All were applied with your approval: request issues no longer clash on a copied key (`shared` keys, keys unique by how they are made), a run that never reports ends as `lost` at `claim_until`, only a question or a `done` result ends an answer, assign comes before the comment, requests only with `done` keep the asker open (with a cycle check and depth 3), assign sets the assignee set exactly and repair respects a later admin assignment, the answer rules (first reply, 4,000 characters, null editor, untick), a repeated claim only while live, a `release` push, the run deadline from `claim_until`, login forms with and without `[bot]`, triage edge cases, all five rejection codes in AC-14, the detail sources, the webhook row after the effect, and the swept retry decided by `forge`.
