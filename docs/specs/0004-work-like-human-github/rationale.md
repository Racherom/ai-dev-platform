# 0004. Work like a human on GitHub: rationale

## Context

> ⚠️ Premise note: two of your choices together make the platform eager. A feature with no issue is free whatever its status, and an unassigned step is free again. That is how a team with an open backlog works, and it keeps the rule simple, but it means the platform starts on #27 (which you build by hand today) the moment it first runs, and unassigning never stops it. The safe habit is: claim what you work on by assigning yourself, and close what you want skipped. The spec states this in Consequences and in a Follow-up step for the first start.

Spec 0003 removed the database and the GitHub App. What is left is one `control` service, a platform *user* account with an SSH key and a token, polling GitHub every 30 seconds while idle, and one run at a time. 0003 left one block open on purpose (its R-7 and Follow-up): what `control` reads on each poll, how it claims work, how the run id shows on GitHub, and what happens when you take a task over midway. Scope #28 owns that, and its done when sets the bar: every step the platform takes must be one a person can take with the same git and GitHub actions, you must be able to take over or hand back any task without telling the platform, and nothing may depend on an id that lives only on a server.

The forces: the repo is public and owned by a user, so GitHub issue types do not exist and anyone can comment, while only collaborators can assign, label and close. The scope file is already the place where work is planned and ticked off by the skills, and its legend defines the next step as the first unticked box. Your branch rules (`feat/<name>` from `dev`, PRs into `dev` with conventional titles) already exist and are enforced in CI. Spec 0002 designed a GitHub half for the old stack (webhooks, hidden claim markers with expiry, an `admin_login`, trust in the App's bot); most of it assumed parts that are gone.

Not deciding this blocks #7 (it cannot pick work), #8 (it does not know where a question lives or who answers) and #9 (it does not know which issue a PR closes), and each would invent its own GitHub rules.

## Options considered

### Option 1: Scope as the work list, feature issue plus step sub issues, assignee as claim, labels as state

The platform reads the scope, takes the first workable feature, and mirrors only that feature onto GitHub: a `Scope <n>:` issue in the slice Milestone and a sub issue per step box. The assignee of a step is the claim, four `adp:` labels show working, question, failed and retried.

**Pros**:
- No ticket writing; the work list is the file you and the skills already keep.
- Every state change is an ordinary GitHub action you can make by hand, and only collaborators can make it.
- GitHub shows progress natively (sub issues closing, the Milestone filling).

**Cons**:
- Box labels become keys, so rewording a box replaces its step.
- The platform takes work eagerly unless you claim it first.
- Labels carry no run id, so a lost run is found by asking `runner`.

### Option 2: Issues as the work list

Any issue assigned to the platform account is its work, just as an issue assigned to you is yours. No issue, no work.

**Pros**:
- Nothing happens that you did not ask for; very safe on a first start.
- Works for repos with no scope file at all.

**Cons**:
- You write a ticket for work the scope already names, and the scope driven order of #7 is lost.
- The scope and the issues drift apart without #16.

### Option 3: The 0002 GitHub half (hidden markers, claim with expiry)

Claims, questions and results as hidden HTML markers in comments, trusted only from the platform's own account, with a claim TTL and a server id.

**Pros**:
- Carries run ids and answers in a machine readable form; ready for several servers on one repo.

**Cons**:
- Built for webhooks, an App and a database that spec 0003 removed.
- A person cannot make or read a hidden marker easily, which works against "do every step by hand".
- Claim expiry and server ids solve a multi server problem Release 1 does not have.

### Option 4: Scope only, the branch as the claim

No issues: a pushed `feat/<n>-` branch means someone is on it, questions go into a file on the branch.

**Pros**:
- Fewest GitHub calls; everything is in git.

**Cons**:
- You cannot answer from your phone, and nothing shows who holds a feature.
- Taking over means talking to the platform through files, not GitHub.

## Rationale

Option 1 is the only one that meets all three parts of the done when with the stack 0003 left. The scope is already the plan that every skill reads and ticks, so making it the work list keeps "code decides, agents do": plain code reads the boxes and picks, and no agent ever starts to look for work. GitHub then carries only what a person needs to see and change: who holds a step (the assignee), what state it is in (a label), and the conversation (comments). All of those are collaborator only actions on a public repo, which is what makes them safe to read as state, and none of them hides behind an id on the server.

The finer calls, and where your choice differs from what I recommended:

- **The shape** (Milestone per slice, a feature issue, step sub issues) is yours, and it fits: a person can take one step (say, `Verify it`) while the platform waits, because the claim is per step. The platform never skips ahead within a feature, because the steps build on each other on one branch.
- **Labels as state** instead of hidden markers in comments (my pick). Labels are visible in every issue list and can be set only by collaborators, so they are trustworthy. The cost is that they carry no run id; with one run at a time and `runner` keeping its own run list (0003 R-6), the run id is not needed to recover, so the cost is small.
- **"No issue means free" and "unassigned is free again"** instead of my safer picks. These make the platform behave like an eager teammate. It works, provided you claim your own work; see the premise note.
- **Recheck before the push only** instead of also watching during the run. Simpler, and nothing reaches your branch after you took over. It spends the tokens of a run you took over to its end; once #15 (limits) exists, the minute by minute watch may pay for itself.
- **All text to the agent, marked untrusted** instead of write access only. On a public repo this lets a stranger's comment reach the model. Wrapping it as untrusted helps but does not stop prompt injection. I would still keep strangers out; the spec follows your choice, because spec 0003 bounds the damage (no credential in the sandbox, the tree scan, the push only to the feature branch, your PR review). Revisit if the repo gets outside traffic.
- **The PR at the end** instead of a draft at the first push. Fewer notifications; you follow the branch and the sub issues until then.
- **Milestone due date** for the order. It lets you steer from GitHub without editing the scope. Since there is one Milestone per slice, it orders slices; inside a slice, file order decides.
- **The branch prefix from `AGENTS.md`** (`feat/` here, `adp/` when missing) instead of 0003's fixed `adp/`, so a platform branch looks like yours and a branch you start by hand can be handed over. Safety comes from refusing the default branch and from never pushing with force, not from the prefix.
- **`dev` as the default branch** instead of a new setting or parsing prose: GitHub already offers `default_branch`, 0003 already reads it, and your own PRs then target `dev` by default too.

Decided by me without asking (small, with the runner up):
- *Feature issue lookup through the slice Milestones, open and closed* (your "check the parent milestone"), plus a scan of open issues to adopt one you made by hand. A closed feature issue holds the feature, so a merged PR does not make the platform open a new one before `/sync` sets the status. Runner up: a fifth `adp: feature` label to filter on.
- *The hand back fallback* (repo owner, then the newest write access commenter), because most steps are taken by the platform itself, so the `assigned` event names no person. Runner up: leaving the step unassigned with the label holding it.
- *Lost run counting with `adp: retried`*, because labels are the state. Runner up: counting "lost" comments, which would read comments back as state.
- *Mentions neutralized and a 60,000 character cap* on the question, so agent text can never ping people and always fits GitHub's limit. Runner up: posting the agent text as is.
- *Twin issues and twin branches hold the feature* with one comment, instead of guessing which is right.

Applied from the cross check (another model, 2026-11-28; you chose to apply all fixes):
- *Trust by author*: feature issues count only from the platform or a write access user, steps only from the platform, so a stranger cannot block or hijack a feature on the public repo.
- *Progress rules*: a `done` run with no change, or six runs that never tick the step's box, fail with `no_progress`; unticking another feature's box fails with `scope_rejected`. The cross check proposed failing any run that leaves the box open; that would fail every build milestone that needs more than one run, so the spec counts `Refs:` commits in git instead (state stays in the repo). Runner up: a fixed one run per box.
- *A fixed write order* (push, comment, add label, assign, remove label, delete the run) and label precedence, so a crash never makes a step look free while its outcome is unapplied.
- *Skips commit by themselves* when nothing else is left, so a skipped last box cannot block the PR; the skip only appends ` (skipped)`, keeping the command text.
- *Reads from the local clone*: one `ls-remote` per poll and a `fetch` only on change replace one contents request per branch. Cheaper, and no 1 MB file limit.
- *Branch found by pattern* (`<word>/<n>-`) instead of by the current prefix only, so a prefix change or a hand made branch does not create a second branch.
- *The hand back person* reads the last human on the step, because the platform assigns itself almost every time.
- *Notices* are deduplicated by a fixed lead line, read from the newest page of comments, so a hold comment is not posted every 30 seconds.
- *Untrusted text caps*, an escaped wrapper, mention neutralizing with a zero width space, and closing keywords disarmed in agent commit messages.
- *The PR condition* requires real commits ahead and treats any earlier PR for the branch as final, with the title `feat: <name> (scope <n>)` that your Branch rules check accepts.
