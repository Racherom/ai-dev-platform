# 0004. Work like a human on GitHub

**Date**: 2026-11-28 (cross check fixes applied the same day)
**Status**: In Progress

## Summary

The platform finds its work in the scope file, the same place you do, and shows its work on GitHub the way a teammate would. Each scope feature it takes gets one issue (`Scope 28: …`) inside its slice's GitHub Milestone, and each step box of that feature gets a sub issue. Whoever is assigned to a step owns it, you or the platform account, and four `adp:` labels show the state (working, question, failed, retried). Everything the platform needs lives in the repo, the issues, their assignees and labels, so you can take over or hand back any step by assigning it, and a new host with an empty disk carries on.

## Rationale

Reasoning and options: see [rationale.md](rationale.md).

## Requirements

**User stories**:
- As the admin, I want the platform to pick its work from the scope like I do, so that I never have to write a ticket for work the scope already names.
- As the admin, I want to take over or hand back any step by changing its assignee, so that the platform and I can work on the same repo side by side without telling the platform anything.
- As the admin, I want to answer a question from my phone with one tick or one reply, so that a decision never waits for me to be at a desk.
- As a later feature builder (#7, #8, #9), I want the GitHub side fixed in one place, so that the run loop, the questions and the PRs call one `forge` interface instead of each deciding GitHub details.

**Acceptance criteria** (feature #28 builds these, `/check verify` checks them; "you" below is any write access user, AC-11):

- **AC-1, the work list**: `control` reads the scope from the local clone (AC-12), never from a checkout of the tree. Files: `docs/scope/scope.md` first, then the other `docs/scope/*.md` sorted by name. Fenced code blocks are skipped. A feature is a heading `^### (\d+)\. (.+)$`; the text splits on ` · ` into the name (first part) and tags (each later part, matched exactly). Its status is the tag among `planned`, `in-progress`, `done`, `existing`, `dropped`, else `planned`; every other tag (`GA`, `needs a decision`, an approach) is ignored, and so is the *At a glance* table. A slice is a `## ` heading that holds at least one feature; the same slice heading in two files is one slice. Two features with the same number are both held, logged once. A feature is a candidate unless its status is `done`, `existing` or `dropped`. A box is a line `^(\s*)[-*] \[( |x|X)\] (.+)$`; a box with a more indented box under it is a parent, every other box is a leaf, and the leaves in file order are the feature's steps. Which boxes exist and which are ticked come from the feature branch's copy of the scope when the branch exists, else the default branch copy; features, status and slices always come from the default branch. The next step is the first open leaf box whose step is not skipped (AC-9). The platform takes the first workable feature (AC-3) in this order: the due date of the slice's Milestone (no Milestone or no due date last), then slice order in the files, then feature order. Equal due dates fall back to slice order. The same repo and GitHub state always gives the same pick.
- **AC-2, issues and trust**: a feature issue is an issue whose title starts with `Scope <n>: ` (only the number is matched) and whose author is the platform account or a write access user; any other is ignored and logged once per issue per process. `control` finds feature issues among all open issues and among the closed issues the platform created (`creator` filter), so a renamed slice or a merged feature still finds its issue. It moves a trusted open feature issue without a Milestone into its slice Milestone. When it takes a feature that has no feature issue, it creates one: title `Scope <n>: <name>`, its slice Milestone (created with the slice heading as title when missing), assigned to the platform account, body from a fixed template with the scope link and, when the pointer line has a `spec [..](..)` link, the first one as an absolute `https://github.com/{o}/{r}/blob/<default branch>/docs/specs/…` URL (the relative path resolved from the scope file). A step is a sub issue of the feature issue that the platform created; it matches a leaf box when its title equals the box label (*Value sourcing*). A second leaf with the same label in one feature gets the title `<label> (2)`, a third `(3)`. `control` creates one step per open leaf box with no matching step (open or closed), in the slice Milestone, with the body's first line `Step of Scope <n>: <title>`, then links it with `sub_issue_id` (the issue's id, not its number). On every poll an open platform issue in that Milestone whose first body line names this feature and that is not linked yet is linked, so a crash between the two calls leaves no orphan and makes no duplicate. A step closed by the platform whose box is open again is reopened. An open step whose label matches no box is closed as `not_planned` with a comment. Polling the same state twice creates, moves, links or closes nothing twice.
- **AC-3, claim and holds**: a step is *free* when it is open, has no assignee, and carries none of `adp: working`, `adp: question`, `adp: failed`. A feature is *held* while its feature issue is assigned to anyone but the platform account, is closed, or has a trusted twin (two open `Scope <n>:` issues). A feature is *workable* when it is not held, its feature issue is unassigned or assigned only to the platform, and its next step is free, or assigned only to the platform with no hold label and no live run. The platform never skips ahead: a next step held by someone makes it wait on that whole feature and look at the next one. To take a step, `control` sets the step's assignees to exactly the platform account (and the feature issue's too, when it is unassigned), adds `adp: working`, and posts the start comment (run id, branch, base commit), all before `POST /v1/runs` with `meta.issue` = the step issue number. A step that becomes unassigned with no hold label is free again.
- **AC-4, branches**: a feature's branch is any remote branch matching `^[a-z][a-z0-9-]*/<n>-`, so a branch you made by hand, one made under an older prefix, or one kept after a rename is used as is. When none exists, `control` creates `<prefix><n>-<slug>` at the default branch head. `<prefix>` is the value of the `- branch prefix: <value>` line in the `## Git` section of the root `AGENTS.md` on the default branch, when it matches `^[a-z][a-z0-9-]*/$`, else `adp/`. `<slug>` follows *Value sourcing*. Two matching branches hold the feature, with one comment (AC-12). Code refuses any branch that does not match that pattern or equals the default branch, and never pushes with force (spec 0003 R-3).
- **AC-5, commits, progress and closing**: only a run that ends `done` commits; a run that ends with a question, fails or is stopped commits nothing, and spec 0003 R-2 drops its tree. A `done` run with no change at all fails with `no_progress` (AC-8). A `done` run whose step box is still open lands its commit and the step stays the platform's for the next run, until the branch holds `6` commits with the footer `Refs: #<step issue>` and the box is still open, which fails the step with `no_progress`. A run that unticks or removes a box of another feature fails with `scope_rejected` and pushes nothing. The commit message is the agent's (spec 0003 R-3), with every closing keyword (`close`, `closes`, `closed`, `fix`, `fixes`, `fixed`, `resolve`, `resolves`, `resolved` before `#n` or `owner/repo#n`, any case) rewritten to `refs`, and ends with the footer `Refs: #<step issue>`. Right after the push, every step whose box this commit ticked is closed as `completed` with a comment linking the commit. On every poll, an open step whose box is ticked on the feature branch is closed the same way, so a box you tick and push yourself closes its step.
- **AC-6, questions and answers**: a run that ends with a question hands the step to *the hand back person* (AC-15): `control` posts the question comment (the question text, the options as a task list with every box unticked, the recommended option marked by the text `(recommended)`), adds `adp: question`, sets the assignees to exactly that person, then removes `adp: working` (AC-14). The current question is the newest platform comment on the step that starts with the question template's lead line. An answer is exactly one ticked option in that comment, or the first comment by a write access user after it (a reply wins over ticks). Zero or several ticks is no answer. On an answer, `control` assigns the platform account, then removes `adp: question`, and the next run of that step gets the answer. A step in question state with no hand back person stays labelled and unassigned, which still holds it, and `control` logs it once.
- **AC-7, take over**: after the run exits and before the commit, `control` reads the step and its feature issue again. If the step is closed, not assigned to exactly the platform account, or the feature is held, nothing is committed or pushed, the "stopped, you took over, nothing was pushed" comment is posted and `adp: working` is removed. You hand a step back by unassigning yourself or assigning the platform account; the next run starts from the branch head, your commits included (spec 0003 R-2).
- **AC-8, failures and retries**: a failed run (any `failure_reason` of spec 0003 or #7, `no_progress`, `scope_rejected`, `permission_denied`) posts a comment with the code and the run id, adds `adp: failed`, removes `adp: retried` if present, assigns the hand back person (AC-15) and removes `adp: working`. A step stays failed until someone removes `adp: failed`. Two cases retry once from the branch head instead: a `push_rejected`, and a lost run (a step with `adp: working`, assigned to the platform, that `runner` does not list after the start sequence of spec 0003 AC-3, and whose box is not ticked on the branch; a ticked box means done, AC-5). A retry posts a comment and adds `adp: retried`. Either retry case while `adp: retried` is on the step fails it with its code. `adp: retried` is removed when a run of that step ends done or with a question.
- **AC-9, skip by closing**: a step closed by anyone but the platform account while its box is still open counts as skipped; `control` reads who closed it from `GET /issues/{n}` (`closed_by`) once per closed step with an open box and keeps it in memory. The platform passes over a skipped step. The next commit on the feature rewrites that box line: `[ ]` becomes `[x]` and ` (skipped)` is added at the end of the line, the rest unchanged. When only skipped boxes are open, `control` makes that commit itself with no agent run (`chore(scope): mark skipped steps`, footer `Refs: #<feature issue>`) before AC-10. Reopening the step before that commit lands undoes the skip.
- **AC-10, the PR**: `control` opens one PR when the feature has at least one leaf box, every leaf box on the branch is ticked (skipped ones included), no step is held, the branch exists and has commits that the default branch does not, and no PR for that head exists in any state (`state=all`, `head=<owner>:<branch>`). The PR goes from the feature branch into the default branch with the title `feat: <name> (scope <n>)`, `Closes #<feature issue>` in its body, and a review requested from the feature's hand back person (AC-15, taken over the feature issue and all its steps). Once any PR for that head exists, open, merged or closed, the platform opens no other; reopening a closed one is yours. The platform never merges. The body beyond this: #9.
- **AC-11, who counts and what is trusted**: a write access user is a login whose `role_name` from `GET /repos/{o}/{r}/collaborators/{login}/permission` is `admin`, `maintain` or `write`, never the platform account itself. Only a write access user's reply can answer (AC-6); a tick can only come from a write access user or the platform, because only they can edit the platform's comment. State is read from assignees, labels, open or closed, `closed_by` and the author of feature issues and steps, all of which only write users or the platform can set. The agent gets the body and the newest 50 comments of the step and of its feature issue, each cut to 4,000 characters and 40,000 in total, newest kept. Text from anyone who is not a write access user or the platform is wrapped as `<untrusted author="<login>">…</untrusted>` with every `<` inside it written as `&lt;`. Agent text that `control` posts (the question) has a zero width space (U+200B) put after every `@`, is cut to 60,000 characters, and every other comment is a fixed template.
- **AC-12, nothing behind a server id, cheap when idle**: with every volume deleted and the same four values, `control` reaches the same next step from the repo and GitHub alone. The run id appears only in comments, for finding the log, and no rule reads it back. An idle repo costs no agent run; a poll costs one `ls-remote` plus GitHub API reads that are all conditional requests answered `304` while nothing changed (spec 0003 R-7). A notice comment (a twin issue or branch, stopped, a retry, a hold) is posted only when that state first appears; before posting, `control` reads the newest page of comments on that issue and skips the post when the newest platform comment already starts with that template's lead line.
- **AC-13, no new settings**: #28 adds no setting and no secret to the four values of spec 0003. At the end of the start sequence `control` creates any of the four `adp:` labels that is missing (fixed names and colors); a 403 there stops `control` with exit 1 and one line naming the Issues permission (spec 0003 AC-3). Any later write that GitHub refuses with 403 fails that step with `permission_denied` and a log line naming the call, and is never retried.
- **AC-14, crash safe writes**: every state change writes in this order: push (if any), comment, add the new label, set assignees, remove the old label, and last `DELETE /v1/runs/{id}` on `runner`. When a step carries more than one `adp:` hold label, the stronger wins: `failed`, then `question`, then `working`. An exited run on `runner` whose step no longer carries `adp: working` gets only the `DELETE`. A crash at any point leaves a state the next poll reads correctly and finishes, never a step that looks free while its outcome is unapplied.
- **AC-15, the hand back person**: for a step, `control` reads the step's events (the last page, through the `Link` header) and comments, and picks the newest write access user other than the platform who assigned the step, was assigned to it, or commented on it. Else the repo owner when the owner is a user. Else the feature issue's author when that is a write access user. Else nobody (the hold label keeps the step held). After setting the assignee, `control` checks the returned assignees; when GitHub dropped the person (not assignable), it tries the next candidate.

## Decision

**Chosen option**: Option 1: the scope is the work list, GitHub is the claim. One feature issue per scope feature in its slice Milestone, one sub issue per step box, the assignee is the claim, labels carry the state.

`control` gets a pure `work` context (scope parsing, step states, holds, order, the next action) and a `forge` adapter (every GitHub read and write #28 needs, idempotent), and #7, #8 and #9 call them.

**Implementation skills**: `golang-structs-interfaces` · `golang-error-handling` · `golang-context` · `golang-security` · `golang-testing` · `golang-observability` · `golang-naming` (all `samber/cc-skills-golang`, `.claude/skills/<name>/`) · `code-go-git` (`tstapler/dotfiles`, `.agents/skills/code-go-git/`)

## Feature design

**Data model sketch** (no database: these objects live on GitHub and in the repo):

| Object | Key code matches | Made by | Holds | Relations |
|---|---|---|---|---|
| Scope feature | `### <n>. <name>` heading, `<n>` unique | `/scope` | status tag, leaf boxes, pointer line | in one slice; N steps |
| Slice Milestone | title equals the slice heading text (without `## `) | `control` when missing, or you | due date (you set it; it orders the work) | 1 slice : 1 Milestone : N feature issues and steps |
| Feature issue | title prefix `Scope <n>: `, author trusted | `control` or you | assignee (someone else = feature held), open or closed | in 1 Milestone; parent of N steps; closed by the PR merge |
| Step sub issue | title equals the box label (`(2)` for a repeat), author is the platform | `control` | assignees (the claim), `adp:` labels, `closed_by` | 1 per leaf box; sub issue of 1 feature issue |
| Labels | exact names `adp: working` (`0e8a16`), `adp: question` (`d876e3`), `adp: failed` (`d73a4a`), `adp: retried` (`fbca04`) | `control` at start | step state | on steps only |
| Comments | lead line per template (only for the answer and the notice check) | `control` (fixed templates, plus the question) | run id, commit link, codes, the question | on steps and feature issues |
| Feature branch | `^[a-z][a-z0-9-]*/<n>-` | `control` or you | the work, and the feature's boxes and ticks in its copy of the scope | 1 per feature |
| Feature PR | head = the feature branch, any state | `control` | `Closes #<feature issue>`, review request | at most 1 ever made by `control` per branch |

Uniqueness: one trusted open `Scope <n>:` issue per feature (a twin holds the feature), one step per box title under a feature, one branch per feature (a second holds it).

**State transitions** (a step, read from GitHub on every poll; "platform" means assigned to exactly the platform account):

```
free ──take (AC-3)──▶ working ──done, box ticked (AC-5)──▶ closed completed
  ▲                     │  │  │  └─done, box open, under 6 commits──▶ platform (next run)
  │                     │  │  └─question (AC-6)──▶ question ──answer──▶ platform (next run)
  │                     │  └─failed (AC-8)──▶ failed ──you remove adp: failed──▶ free or platform
  │                     ├─lost or push_rejected, first time (AC-8)──▶ platform + adp: retried
  │                     └─taken over before push (AC-7)──▶ held by you, or free
held by you ──you unassign, or assign platform──▶ free / platform
any open state ──closed by you (AC-9)──▶ skipped ──reopened before the skip commit──▶ back
closed by the platform ──box open again (AC-2)──▶ reopened
```

A feature is *held* (AC-3) or *workable*; when every leaf box is ticked it moves to *PR open* (AC-10), and the merge closes its feature issue.

**API surface**: #28 adds no HTTP route. It defines the git and GitHub calls `control` makes (go-github with the ETag `RoundTripper` of spec 0003 R-7, which stores the headers too, so a replayed `304` still carries `Link` for paging; every list uses a fixed `sort=created&direction=asc`), and the `forge` interface #7, #8 and #9 call.

| Call | Method | When | Used for | Key errors |
|---|---|---|---|---|
| `ls-remote` on `ADP_REPO_URL` | git | every poll | every branch head in one call | as spec 0003 AC-3 |
| `fetch` (explicit refspecs) | git | a head changed since the last poll | the default branch and feature branch objects, read from `adp-gitdir` without a checkout | as spec 0003 |
| `/repos/{o}/{r}` | GET | every poll | `default_branch`, owner type and login | as spec 0003 AC-3 |
| `/repos/{o}/{r}/milestones?state=all` · `/repos/{o}/{r}/milestones` | GET · POST | every poll · a slice has no Milestone | slice Milestones, due dates · create one | 422 exists: read again |
| `/repos/{o}/{r}/issues?state=open` and `?state=closed&creator=<platform>` | GET | every poll, paged by 100 | feature issues and unlinked steps (pull requests left out) | none |
| `/repos/{o}/{r}/issues/{n}/sub_issues` | GET | every poll, per open trusted feature issue | steps, labels, assignees, state | none |
| `/repos/{o}/{r}/issues/{n}` | GET | a closed step with an open box, once | `closed_by` | 404: drop the step from this poll |
| `/repos/{o}/{r}/issues` · `.../issues/{n}/sub_issues` | POST | taking a feature, a new box, an unlinked step | create a feature issue or a step, then link it | 422: read again, then retry once |
| `/repos/{o}/{r}/issues/{n}` | PATCH | take, hand back, close, reopen, move | `assignees` (the full set, checked in the answer), `state`, `state_reason`, `milestone` | 404: the issue is gone, drop it this poll |
| `/repos/{o}/{r}/issues/{n}/labels` · `.../labels/{name}` | POST · DELETE | each state change | the `adp:` labels | 404 on DELETE: already gone |
| `/repos/{o}/{r}/issues/{n}/comments` | GET · POST | GET for a question, a hand back, a notice check, the agent input; POST per template | answer, candidates, lead line check; run comments | none |
| `/repos/{o}/{r}/issues/{n}/events` | GET | a hand back | assigners and assignees (last page via `Link`) | none |
| `/repos/{o}/{r}/collaborators/{login}/permission` | GET | a trust check | `role_name` (cached in memory 10 minutes per login) | 404: not a collaborator, not write access |
| `/repos/{o}/{r}/labels/{name}` · `/repos/{o}/{r}/labels` | GET · POST | end of the start sequence | create a missing `adp:` label | 403: exit 1 (AC-13) |
| `/repos/{o}/{r}/pulls?head=<owner>:<branch>&state=all` · `/repos/{o}/{r}/pulls` · `.../pulls/{n}/requested_reviewers` | GET · POST | AC-10 holds | the feature PR, the review request | 422: read again, done |

The `forge` interface (defined in `work`, where it is consumed; plain structs, no go-github or go-git types cross it): `Snapshot(ctx) (work.Snapshot, error)` reads everything above into one value; the pure `work.Next(snapshot) work.Action` decides what to do (take a step, create or link issues, reopen, close, skip commit, open the PR, hand back, nothing); and the writes `TakeStep`, `HandBack(step, code)`, `AskQuestion`, `Retry`, `CloseStep`, `EnsureFeatureIssue`, `EnsureSteps`, `CommitSkips`, `OpenFeaturePR`, `Stopped`, `Notice` each look at GitHub's current state first and do nothing when it already holds, and follow the write order of AC-14, so every write is safe to repeat after a crash.

**Value sourcing**:

| Action | Value | Source |
|---|---|---|
| Work list | features, slices, status | the scope files of the default branch, read from the local clone objects |
| Work list | which boxes exist, which are ticked | the feature branch's scope when the branch exists, else the default branch's |
| Work list | box label | the box text up to the first colon followed by a space and a backtick (`` : ` ``), else the whole text; a trailing ` (skipped)` removed; trimmed; cut to 256 characters |
| Order | due date, slice order, feature order | slice Milestone `due_on` (none last), then file order (AC-1) |
| Feature issue | title, Milestone | `Scope <n>: <name>` from the heading name; the slice Milestone |
| Feature issue | spec link | the first `spec [..](..)` link on the pointer line, resolved from the scope file's folder into `https://github.com/{o}/{r}/blob/<default branch>/<path>` |
| Trust | author of a feature issue or step | the issue's `user.login`, checked against the platform login or write access |
| Branch | prefix, slug | `- branch prefix:` in `## Git` of the root `AGENTS.md` on the default branch, else `adp/`; slug: the name lowercased, every run of characters outside `a` to `z` and `0` to `9` turned into one `-`, trimmed of `-`, `feature` when empty, cut to 40 characters at the last `-` before 40 (a hard cut when there is none), trimmed of `-` again |
| Branch | base for a new branch | the default branch head (`dev` here, once you set it as default) |
| Take | run id, base commit | UUIDv7 made by `control`; the branch head after spec 0003 R-2; both in the start comment only |
| Progress | commits for this step | the count of commits on the branch since the default branch whose message has `Refs: #<step issue>` (local git log) |
| Commit | message, footer | the agent's outcome with closing keywords rewritten (AC-5); `Refs: #<step issue>` from `meta.issue` |
| Close step | which steps | boxes open at the base commit and ticked in the pushed commit, plus any ticked box with an open step on a poll |
| Skip | who closed it | `closed_by.login` from `GET /issues/{n}`, not the platform login |
| Hand back | the person | AC-15 |
| Question | text, options, recommendation | the agent's outcome (#6 shape, #8 layout), with the AC-11 rules for posted agent text |
| Answer | chosen option or reply text | the current question's one ticked line, or the first write access reply after it (cut to 4,000 characters) |
| Agent input | issue text | AC-11: bodies and the newest 50 comments, the caps, the untrusted wrapper |
| Failure comment | code | the run's `failure_reason` (spec 0003, #7), or `push_rejected`, `lost`, `no_progress`, `scope_rejected`, `permission_denied` |
| Lost run | whether the run is live | `GET /v1/runs` on `runner` after the start sequence (spec 0003 R-6) |
| Notice | already posted or not | the newest page of comments on that issue, the template's lead line (AC-12) |
| PR | base, head, title, `Closes` | the default branch; the feature branch; `feat: <name> (scope <n>)`; the feature issue number |
| All templates | text and lead line | fixed per template in code; never agent or log output (except the question) |

**Key invariants**:
- Every state `control` acts on is visible on GitHub or in the repo: assignees, labels, open or closed, authors, the scope boxes, branches and commits. Nothing it needs is stored on the host (AC-12).
- At most one run at a time (spec 0003 R-5), so at most one step carries `adp: working` with a live run.
- Each assignee write sets the set to exactly one login. `control` changes only `adp:` labels, never yours.
- `control` acts on a step only while it is free or assigned to exactly the platform account, and checks that again right before every push (AC-7).
- The platform never skips ahead within a feature, never merges, never pushes with force, never pushes the default branch.
- Comments are read back only for the answer (AC-6), the hand back candidates (AC-15), the notice check (AC-12) and the agent input; the run id is never read back from GitHub.
- No step loops: each run either ticks its box, adds a commit that counts toward the cap of 6, or ends in a hold label (AC-5, AC-8).

**Security model**: The repo is public, so anyone can open issues and comment, but only triage or write users can assign, label, close or edit another person's comment, and only write access users count as "you" (AC-11). Feature issues and steps count only from the platform or a write access user (AC-2), so a stranger can neither fake state nor block a feature. Text from strangers still reaches the agent, wrapped as untrusted and capped (your choice; see rationale.md). The damage it can do is bounded by spec 0003: the sandbox holds no GitHub credential (R-1), the tree scan refuses workflow and `.git*` changes (R-4), the push goes only to the feature branch, closing keywords in agent commit messages are disarmed, and you review every change in the PR before it reaches `dev`. Agent text posted to GitHub cannot mention anyone.

**Configuration required**: no new setting or secret (AC-13). The fine grained token (#4 decides its kind) must allow, for this repo only: Contents read and write, Issues read and write (labels, Milestones and sub issues are part of it), Pull requests read and write, Metadata read. Manual steps for this repo: set `dev` as the GitHub default branch. To steer the order, create a slice Milestone yourself with the exact slice heading as title and a due date; the platform uses it.

**Critical test scenarios** (a fake GitHub on `httptest` and a local bare repo, as spec 0003):
- Happy path: a scope with a `planned` feature, no issues; one poll creates the Milestone, the `Scope <n>:` issue and its step, takes the step (assignee, `adp: working`, start comment), and a second identical poll writes nothing, verifies **AC-1**, **AC-2**, **AC-3**, **AC-12**.
- Parser and order: the real `docs/scope/scope.md` as a fixture (tier tags, `needs a decision`, nested boxes, boxes with and without commands, a fenced block), a split scope, duplicate feature numbers, three features in two slices with and without due dates; the pick is the same on every run, verifies **AC-1**.
- Trust: a stranger opens `Scope <n>: x` (ignored, no twin); a stranger's comment reaches the agent wrapped and capped, with a spoofed `</untrusted>` escaped; a question with `@someone` is posted neutralized, verifies **AC-2**, **AC-11**.
- Steps: a crash between creating and linking a step (linked on the next poll, no duplicate); two boxes with the same label; a box unticked after its step closed (reopened); a reworded box (old step closed `not_planned`), verifies **AC-2**.
- Holds: feature issue assigned to you; a step assigned to you before an open step; a trusted twin; a closed feature issue; two branches for one feature. The platform waits on that feature and takes the next, verifies **AC-3**, **AC-4**.
- Branch: `AGENTS.md` with `feat/`, with a bad value, with none; a non ASCII name; a renamed feature and a branch under an old prefix are found, verifies **AC-4**.
- Progress: a `done` run with no change fails `no_progress`; six runs that never tick the box fail `no_progress`; a run that unticks another feature's box fails `scope_rejected`; a commit message with `Fixes #3` is pushed with `refs #3`; a box ticked by your own push closes its step, verifies **AC-5**.
- Question: answer by one tick, by a reply, by two ticks (no answer), by a stranger's reply (no answer); hand back to the last human on the step, to the owner when none, to the next candidate when GitHub drops the assignee, verifies **AC-6**, **AC-15**.
- Take over: assign yourself while a run is live; after exit nothing is pushed and one "stopped" comment appears; unassign yourself and the next run starts at the head with your commit, verifies **AC-7**, **AC-12**.
- Failure: an agent error fails at once and clears `adp: retried`; a `push_rejected` and a lost run each retry once and fail the second time, also when the second case differs from the first, verifies **AC-8**.
- Crash: kill `control` after each write of a question, a failure and a done run; the next poll finishes the change and no step looks free in between, verifies **AC-14**.
- Skip: you close a step; the next run's commit carries the `(skipped)` line; with only skipped boxes left `control` commits it alone and opens the PR; reopening before that undoes it, verifies **AC-9**, **AC-10**.
- PR: the last box ticked opens one PR with the title and `Closes`; a closed PR is not reopened; a branch with no commits ahead opens none, verifies **AC-10**.
- Permissions: a missing Issues permission at start stops `control` with exit 1; a 403 on opening the PR fails the step with `permission_denied` once, verifies **AC-13**.
- Fresh host: delete every volume, `task up`; the next action equals the one before, verifies **AC-12**.

## Build plan

Approach: Skateboard. The thinnest whole first: `control` reads the scope and GitHub and takes a step end to end on a fake GitHub, before the hand back paths. No agent runs here; #7 calls these functions around each run, so each slice is tested through the `forge` interface and the fake.

1. `work` context, pure: the scope parser (AC-1 rules, the real `docs/scope/scope.md` as a fixture), the box label, slug and branch pattern rules, satisfies **AC-1**, **AC-4**.
2. `work` step states, holds, label precedence, the order and `Next(snapshot)`; table tests for every state and move in *State transitions*, satisfies **AC-1**, **AC-3**, **AC-9**, **AC-14**.
3. `forge` reads: one `ls-remote`, `fetch` on change and reading scope and `AGENTS.md` from the clone objects; `Snapshot` through go-github with the header keeping ETag `RoundTripper` (Milestones, issues open and closed by the platform, sub issues, `closed_by`), author trust and the permission cache, satisfies **AC-1**, **AC-2**, **AC-4**, **AC-11**, **AC-12**.
4. `forge` writes for the happy path: labels at start, `EnsureFeatureIssue` (Milestone, move, create), `EnsureSteps` (create, link, adopt unlinked, reopen, close vanished), `TakeStep`, all in the AC-14 order and safe to repeat, satisfies **AC-2**, **AC-3**, **AC-13**, **AC-14**.
5. After a run: the progress rules (`no_progress`, the 6 commit cap, `scope_rejected`), the commit message rewrite and footer, `CloseStep` after the push and on poll, the take over check (`Stopped`), the skip rewrite and `CommitSkips`, satisfies **AC-5**, **AC-7**, **AC-9**.
6. Hand back paths: the hand back person with the assignee check, `HandBack` for failures, `Retry` with `adp: retried`, lost run detection, `Notice` with the lead line check, satisfies **AC-8**, **AC-12**, **AC-13**, **AC-15**.
7. Questions: `AskQuestion` (unticked options, mention neutralizing, the size cap), reading the current question's answer, and the agent input with the caps and the untrusted wrapper, satisfies **AC-6**, **AC-11**.
8. `OpenFeaturePR` with the AC-10 conditions, the title and the review request, satisfies **AC-10**.
9. Crash tests between every write, the fresh host test, and a check that an idle poll sends one `ls-remote` and only conditional API reads, satisfies **AC-12**, **AC-14**.
10. Write `verify.md` in this spec folder with the AC-1 to AC-15 steps against the fake GitHub and one read only snapshot of this real repo, and run `/check verify`, satisfies **AC-1** to **AC-15**.

## Consequences

**Positive**:
- You and the platform use the same mechanics: assign to take, unassign to give back, close to skip, tick or reply to answer. Every step it takes, you can take by hand.
- No ticket writing: the scope you already keep is the work list, and GitHub shows each feature's progress as sub issues closing.
- All state is on GitHub or in the repo, so a lost host loses only its run logs.
- No step loops and no crash leaves a step half done: progress rules and the write order close both doors.
- #7, #8 and #9 build on one tested `forge` interface instead of each touching GitHub.

**Negative / tradeoffs**:
- "No issue means free" plus "unassigned means free": on its first start the platform takes #27, which you work on by hand today, and every other open feature in order. Before the first start, create `Scope 27: Stack without a database` and assign yourself. Unassigning alone never stops it; assign yourself, close the step, or close the feature issue.
- Stranger text reaches the agent (wrapped, capped). Prompt injection stays possible; spec 0003's sandbox and your PR review are what bound it.
- The take over check runs only before the push, so a run you took over still spends its tokens to the end.
- A step that needs more than 6 runs fails and comes to you; a large build milestone should be split in the scope.
- The branch copy of the scope defines a feature's boxes, so a box `/scope` adds on `dev` reaches a running feature only when the branch takes in `dev`.
- Box labels are the step keys: rewording a box closes its old step and opens a new one.
- Any reply from you after a question counts as the answer, a quick "thanks" included; ask follow ups before you tick or reply.
- A closed feature PR ends the platform's part; you reopen it, or delete the branch and reopen the feature issue to start over.
- Milestone due dates steer the order across slices only; inside a slice, file order decides.
- The PR appears only when every step is ticked, so you watch progress on the branch and the sub issues until then.

**Neutral**:
- #16 (scope mirror) shrinks: feature issues, Milestones and step sub issues already exist here, so #16 keeps the Projects board and the `blocked by` links.
- The GitHub half of spec 0002 (webhooks, claim markers, `admin_login`, App bot trust, request issues) is replaced; 0002 stays parked as the database design.
- `forge` stays the one GitHub adapter, so GitLab can follow later behind the same interface.

## Follow-up

- [x] Spec 0003: R-2 and its *Value sourcing* row say the run's branch is "checked by code against an `adp/` prefix", and R-3 says each run lands exactly one commit. AC-4 and AC-5 here refine both (the branch pattern, only `done` runs commit). Update 0003 to point at this spec.
- [ ] Set `dev` as the default branch of this repo on GitHub before the first start, and create `Scope 27: …` assigned to yourself (see Consequences).
- [ ] Scope: #16's description overlaps (features as issues, milestones as sub issues); #7 should cite this spec for the work list, order and progress rules and keep only the run command per step, the deadline and dependency rules; #8 owns the question layout beyond AC-6; #9 owns the PR body. Run `/scope` to reword them.
- [ ] #4: confirm a fine grained token can do all of *Configuration required* on a user owned repo, including sub issues and the `creator` filter, and that the platform account can be assigned (it must be a collaborator with write access).
- [ ] #6 and #7: the agent input carries the answer, the step label and the wrapped issue text; the outcome shape must carry the question (#6); skills must be told that the platform commits and that a step's box must be ticked when the step is done.
- [ ] Spec 0002's Follow-up and its forge child still describe the old GitHub half; mark that half replaced by 0004 when 0002 is revisited (#3).
