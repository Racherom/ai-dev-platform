# Scope: AI Dev Platform

A self hosted control plane, in the spirit of Paperclip, that runs the Agent Skills workflow (`/scope`, `/architect`, `/develop`, `/check`, `/test`, `/sync`) headless against your repos. When an agent needs a decision, it asks on GitHub and keeps working on everything else. Built for you as the single admin first. It starts as a `docker compose` stack that follows your modular platform's conventions, and moves onto the modular platform once both are ready.

**Build approach:** Skateboard (ship the thinnest usable whole, then grow it) until Release 1 has the platform building itself; Tracer Bullet (each slice end to end through every layer, one thin strand at a time) from Slice 2 on.
**Workflow:** Beta (after `/develop`: `/check verify`, then `/test`). The project default level of rigor. `/architect` is the recommended first stop for a feature with a real decision, but skippable when you already know the build. Features that hold credentials or run agent code carry `· GA`.
**Principle: code decides, agents do.** No agent ever starts just to look for work. Plain code finds what work exists, what is unblocked and what goes first, and starts an agent only for a real task. Where judgment is truly needed to place work (user issues), a small cheap agent classifies it once, and plain code takes over again.
**Principle: work like a human.** The agent uses the same mechanics a person would, so you and the agent can work on the same repo side by side: git over SSH, branches, commits, pull requests, issues, assignees and comments. Everything needed to understand or continue the work lives in the repo or in the issues, never behind an id that only a server knows. For the MVP (one repo, Release 1) there is no database: the repo URL, an SSH key, an API token and the platform account's login (the identity you assign work to) are all it needs. Later slices may bring a database back where their spec shows the need.
**Goals.** Why this platform exists. Use them to judge every feature:
1. **Runs on a server.** Agents work on a server, so your own computer stays free.
2. **Questions never stall the work.** When an agent needs your decision, it asks on GitHub, and the platform keeps working on everything that does not wait on the answer.
3. **No lock in to one provider.** You choose the model for each kind of task, so you are not tied to one company's pricing. This comes after Release 1 (#12, #13): Release 1 ships as fast as possible, with one model, so the platform can build the rest of itself.
4. **As few AI calls and tokens as possible.** Plain code does everything code can do. An agent starts only for a real task.
5. **One source of truth.** The repo and GitHub hold all state. The agent commits, pushes and uses GitHub's own features (issues, assignees, comments, pull requests), so no second copy can drift out of sync.

GitHub's hosted coding agents (the Copilot cloud agent, partner agents on Agent HQ, custom environments) cover goals 1 and 5. They bill every session through one GitHub plan and leave you little control over model or token use, so they miss goals 3 and 4. At most they could become one model source among others later, never the platform itself.

_These are recommendations to keep your build orderly, not requirements. Skip anything that does not fit: if you already know how to build a feature, use `/develop` and skip `/architect`. You decide when a feature is `done`._

## At a glance

| # | Feature | Phase | Status |
|---|---------|-------|--------|
| 1 | Stack & architecture | Foundation | done |
| 2 | Coding standards & tooling | Foundation | done |
| 23 | Hardening | Foundation | done |
| 27 | Stack without a database | Foundation | in-progress |
| 28 | Work like a human on GitHub | Foundation | in-progress |
| 4 | GitHub connection & repo onboarding | Release 1 | planned |
| 5 | Run sandbox | Release 1 | planned |
| 6 | Claude agent adapter | Release 1 | planned |
| 7 | Run loop | Release 1 | planned |
| 8 | Board questions on GitHub | Release 1 | planned |
| 9 | Feature PRs | Release 1 | planned |
| 3 | Data model | Slice 2 | planned |
| 10 | Admin sign in | Slice 2 | planned |
| 11 | Admin console foundation | Slice 2 | planned |
| 12 | Model connections: Claude and OpenRouter | Slice 2 | planned |
| 13 | Manual task routing | Slice 2 | planned |
| 14 | Usage tracking | Slice 3 | planned |
| 15 | Quotas and limits | Slice 3 | planned |
| 16 | Scope and spec mirror | Slice 4 | planned |
| 17 | New project from the board | Slice 5 | planned |
| 18 | Automatic routing recommendation | Slice 6 | planned |
| 19 | CI failures become fix tasks | Slice 6 | planned |
| 20 | Skill profiles per task type | Slice 6 | planned |
| 22 | User issue triage | Slice 6 | planned |
| 21 | Modular platform modules | Slice 7 | planned |
| 24 | Internal Postgres TLS | Deferred | planned |
| 25 | Backup and restore | Deferred | planned |
| 26 | Internal service TLS | Deferred | planned |

## Foundations

### 1. Stack & architecture · done
Decide the services and how they fit together (`control` alone holds the GitHub credentials and picks the next run, `runner` alone starts sandboxed containers), leaning on your modular platform's sdk so shared libraries are reused. Scaffold a `docker compose` stack that already follows the platform's conventions (secrets delivered as files, config checked at start, a capability binding from `control` to `runner`), so the later move is mostly writing module entries. #27 reworked the first scaffold for an MVP with no database and no ingress. Admin sign in and the admin web move to #10 and #11.
**Done when:** the architecture is recorded in a spec, and `task up` boots the services with a passing build, on a host where gVisor (`runsc`) is really registered.
spec [0003](../specs/0003-stack-without-database/index.md) (supersedes [0001](../specs/0001-stack-architecture/index.md)) · code in `services/`, `libs/`, `deploy/compose/`, `catalog/`
- [x] Decide the stack (spec): `/architect stack & architecture`
- [x] Scaffold from the decision: `/develop stack & architecture`
- [x] Verify it: carried into #27 (spec 0003's `verify.md`, AC-1 still owed on a host with `runsc`)
- [x] Test it: carried into #27

### 2. Coding standards & tooling · done
Capture conventions and tooling from the real scaffold, reusing what already works in your modular platform (task runner, conventional commit PR titles, branch rules), then install lint, format, pre commit hooks and CI.
**Done when:** root `AGENTS.md` reflects the real stack, and lint, format, pre commit and CI run clean.
code in `.golangci.yml`, `lefthook.yml`, `Taskfile.yml`, `.github/workflows/`, `scripts/branch-rules.sh`, `libs/branchrules/`
- [x] Capture conventions + tooling choices: `/audit`
- [x] Install the tooling: `/develop tooling`
- [x] Check it runs clean: `/test`

### 23. Hardening · done
Small fixes the scaffold left behind: align pgx in `runner` with `control` (`v5.13.0`), and have both services check River's schema version at start.
**Done when:** both modules build with the same pgx version, and a service started before `migrate` caught up stops with one clear line instead of failing later.
spec [0001](../specs/0001-stack-architecture/index.md) (Follow-up) · code in `libs/dbmigrate/check.go`, `services/*/cmd/*/main.go`
- [x] Build it: `/develop hardening`

### 27. Stack without a database · in-progress
Rework the scaffold for an MVP with one repo and no database: decide which services stay, and what leaves the stack for now (Postgres, the job queue, migrations, `provision`). Revises spec 0001.
**Done when:** `task up` boots the stack with no database container, the only settings it needs are the repo URL, an SSH key, an API token and the platform account's login (plus the Claude credential from #6), and a fresh host with those values picks up where the last one stopped.
spec [0003](../specs/0003-stack-without-database/index.md) (supersedes 0001) · code in `services/control/`, `services/runner/`, `deploy/compose/`, `catalog/modules/`
- [x] Design it (spec): `/architect stack without a database`
- [x] Build it: `/develop stack without a database`
  - [x] Remove the database layer and merge `forge` and `scheduler` into `control`; two catalog entries, `govulncheck` (AC-6, AC-8)
  - [x] Compose and images: three services, no ports, the two workspace volumes and `run-logs` owned by 65532, health and start order (AC-1, AC-7)
  - [x] `setup.sh` for the four values and four secret files, plus the check scripts (AC-2, AC-5, AC-6)
  - [x] `control` start sequence: live runs first, GitHub and SSH checks, the outage and rate limit retry, open or clone the workspace (AC-3, AC-4)
- [ ] Verify it: `/check verify stack without a database`
- [x] Test it: `/test stack without a database`

### 28. Work like a human on GitHub · in-progress
The contract for how the agent shows its work, so you can do every step it does by hand: how it picks a task, claims it (assignee), asks and reads answers (comments), names branches, commits, and reports a result. Takes over the GitHub half of spec 0002.
**Done when:** every step the agent takes is one a person can take with the same git and GitHub actions, you can take over or hand back any task midway without telling the platform, and nothing it needs depends on an id that lives only on a server.
spec [0004](../specs/0004-work-like-human-github/index.md)
- [x] Design it (spec): `/architect work like a human on GitHub`
- [ ] Build it: `/develop work like a human on GitHub`
  - [ ] `work` context: scope parser, step states, holds, order and next action (AC-1, AC-3, AC-4, AC-9, AC-14)
  - [ ] `forge` reads and happy path writes: clone reads, snapshot, trust, feature issues, steps, take (AC-1, AC-2, AC-3, AC-11, AC-12, AC-13)
  - [ ] After a run and hand backs: progress rules, commit footer, close, take over, skip commit, failures, retries, notices (AC-5, AC-7, AC-8, AC-9, AC-12, AC-15)
  - [ ] Questions, the feature PR, crash and fresh host tests (AC-6, AC-10, AC-11, AC-12, AC-14)
- [ ] Verify it: `/check verify work like a human on GitHub`
- [ ] Test it: `/test work like a human on GitHub`

## Release 1: The platform builds itself

The thinnest usable whole. You point the platform at this repo and start a run from GitHub. The agent works in a fresh container, asks on GitHub when it needs a decision, keeps going where it can, commits each run atomically, and opens one PR per feature. All its state lives in this repo and its issues, with no database. Release 1 is done when the platform builds a real feature of this scope and you merge its PR.

### 4. GitHub connection & repo onboarding · GA · needs a decision
Connect one GitHub repo through a platform account that works like a teammate: it clones and pushes over SSH, uses an API token for issues and pull requests, and is the login you assign work to. Keep it behind a thin forge interface so GitLab can follow later, and pick up the repo's existing scope, specs and `AGENTS.md`.
**Done when:** the repo URL, the SSH key, the API token and the account login are all the platform needs to start, it reads the repo's scope features and spec build plans, its credentials can touch only this repo, and seeing the same state twice (on a repeated poll or after a restart) does nothing twice, because the platform checks the state on GitHub before it acts.
- [ ] Design it (spec): `/architect GitHub connection & repo onboarding`

### 5. Run sandbox · GA · needs a decision
Every run starts in a throwaway container with only its repo checkout at the exact branch and commit, the pinned skill set, and short lived scoped credentials. Nothing survives the run except its commit, log and outcome.
**Done when:** two runs share no files or credentials, a run cannot reach the host or other repos (including through a privileged container create, or that risk is accepted in writing), each run gets its own network with controlled egress under `runsc`, and the container is gone after the run (a startup sweep clears leftovers) while its log stays.
- [ ] Design it (spec): `/architect run sandbox`

### 6. Claude agent adapter · needs a decision
Run a coding agent CLI headless with the workflow skills on your Claude connection, and turn its result into a structured outcome (done, question asked, failed) with its log and token usage.
**Done when:** the platform starts a skill command (for example `/develop <feature>`) headless in the sandbox with a short lived, file mounted Claude credential, and always gets back an outcome, a log and token usage, also on a crash or timeout.
- [ ] Design it (spec): `/architect Claude agent adapter`

### 7. Run loop · needs a decision
Deterministic code around every agent run, with no AI heartbeat. Spec 0004 (#28) already fixes the work list, the order and the progress rules; this feature adds the run itself: the command each step runs, the run deadline, the dependency rules, checking out the target, injecting only the relevant spec and files, running the agent, and committing a run that ends `done` atomically with a conventional commit message (spec 0003 R-2 to R-6).
**Done when:** you start the loop from GitHub, it picks the right next task, each run that ends `done` lands exactly one well named commit (other outcomes commit nothing), a blocked task is skipped while independent ones go ahead, the same state always yields the same next task, an idle repo costs zero agent runs and zero tokens, the same state seen on two polls never starts a second run, and a restarted platform continues from the repo and the issues alone.
- [ ] Design it (spec): `/architect run loop`

### 8. Board questions on GitHub · needs a decision
When a skill would stop for a decision (an `/architect` question, a `/develop` gate), the run posts the decision panel as a GitHub question with its options and recommendation instead of waiting. Your answer triggers a fresh run with a clean context that includes it.
**Done when:** a question appears on GitHub with its options, you answer it from your phone, a new clean run picks up the answer, and tasks not waiting on it kept running meanwhile.
- [ ] Design it (spec): `/architect board questions on GitHub`

### 9. Feature PRs · needs a decision
Each scope feature gets its own branch. Once its build milestones are done, the platform opens a PR, and merging it is how you accept the feature.
**Done when:** a finished feature arrives as one PR with its atomic commits and a summary drawn from the real diff, the repo's own CI runs on it, and merging records the acceptance on the feature in the scope.
- [ ] Design it (spec): `/architect feature PRs`

## Slice 2: Models and routing

From here on, Tracer Bullet: each slice runs end to end, and the platform builds these slices on itself.

### 3. Data model · needs a decision
Parked from Foundation: Release 1 runs with no database (see the work like a human principle). Spec 0002 stays as the design to start from if a later slice needs a local store; its GitHub half moves into #28. Revisit with `/architect data model` before building it.
If a slice brings a store back, it holds only what neither the repo nor GitHub can hold (for example usage history or model connections). Tasks, questions, answers and claims stay on GitHub (issues, milestones, assignees, comments), and `control` reads them when it polls. Spec 0002's run ledger, outboxes and webhook dedupe keys belonged to the three service stack that #27 removed, so the revisit decides what, if anything, survives.
**Done when:** a later slice shows the need in its spec, the store it adds holds no copy of repo or GitHub data, a new server with an empty store still continues from the repo and GitHub, and later slices add to it without a breaking migration.
starting design: spec [0002](../specs/0002-data-model/index.md) (`Proposed`, built for the three service stack that 0003 replaced)
- [ ] Revisit the design (spec): `/architect data model`

### 10. Admin sign in · needs a decision
For now, sign in to the admin console with GitHub as the identity provider (you already live there, and the platform already connects to it). Keep the console speaking OpenID Connect, so moving to your modular platform's own identity provider later is a configuration change, not new auth code. Heads up for the spec: GitHub's user sign in is plain OAuth, not full OpenID Connect (no ID token, no discovery), so the spec decides how to bridge that gap.
**Done when:** only your allowlisted GitHub account can sign in, every admin action is recorded with who made it, and pointing sign in at a different OpenID Connect provider needs no code change.
- [ ] Design it (spec): `/architect admin sign in`

### 11. Admin console foundation · needs a decision
A small web console for admin work only (models, routing, runs, limits); day to day work stays on GitHub. Reuse your modular platform's design system where it fits.
**Done when:** `design.md` covers the console, base components handle focus and keyboard, and a run list shows each run with its outcome, log and links.
- [ ] Design it (spec): `/architect admin console foundation`

### 12. Model connections: Claude and OpenRouter · GA · needs a decision
Connect Claude and an OpenRouter key as model sources, stored encrypted and handed to runs only as short lived scoped values, plus an agent path that can run on OpenRouter models.
**Done when:** you add, test and remove both connections in the console, a run can use either one, and no key ever shows in a log, an environment dump or a commit.
- [ ] Design it (spec): `/architect model connections`

### 13. Manual task routing
Assign a model per task type (scope, architect, develop, check, test, review, document), with your override per project or feature.
**Done when:** each run uses the model its task type maps to, your override wins, and the run report names the model that ran.
- [ ] Build it: `/develop manual task routing`

## Slice 3: Usage and limits

### 14. Usage tracking · needs a decision
Record tokens and cost of every run by model, project and task type, so you see where spend goes.
**Done when:** every run shows its tokens and cost, the console totals them by model and project per day, and a run with unknown pricing is flagged, never counted as zero.
- [ ] Design it (spec): `/architect usage tracking`

### 15. Quotas and limits · needs a decision
Read remaining quota and rate limits from providers that expose them, and enforce your hard and soft limits per model and project (per user once there are more users).
**Done when:** crossing a soft limit warns you on GitHub, a hard limit stops new runs and queues them, and the platform never starts a run it already knows would break a limit.
- [ ] Design it (spec): `/architect quotas and limits`

## Slice 4: Scope board on GitHub

### 16. Scope and spec mirror · needs a decision
Mirror the rest of the scope and specs to GitHub so you follow progress natively. Spec 0004 (#28) already gives each feature the platform takes an issue with step sub issues in its slice's Milestone; this feature adds every other feature, dependencies as blocked by links, and phase and status on a Projects board. The repo files stay the source of truth.
**Done when:** a scope change in the repo shows on the board within minutes, dependencies show as blocked by links, and the board never silently drifts from the files.
- [ ] Design it (spec): `/architect scope and spec mirror`

## Slice 5: Scope a new project on the go

### 17. New project from the board · needs a decision
Start a new project from a short idea on GitHub: the platform creates the repo, runs `/scope` headless, and every decision panel arrives as a board question you answer on the go until the scope is committed.
**Done when:** from your phone you start a project from an idea, answer its scoping questions, and find a committed scope ready for its first `/architect` run.
- [ ] Design it (spec): `/architect new project from the board`

## Slice 6: Smarter runs

### 18. Automatic routing recommendation · needs a decision
A setup run weighs your connected models by capability, context window, cost and remaining limits, then recommends (or applies, if you allow it) the model per task type. Your manual override always wins.
**Done when:** after you add a model, you get a routing recommendation with a short reason per task type, and applying it changes routing only where you have no override.
- [ ] Design it (spec): `/architect automatic routing recommendation`

### 19. CI failures become fix tasks · needs a decision
Read the repo's CI results on a run's commit or PR. A failing build, lint or test becomes a follow up fix task carrying the structured error log, so no model judges correctness on its own.
**Done when:** a red check creates exactly one fix task with the failing output, its run fixes it on the same branch, and the PR turns green without you stepping in.
- [ ] Design it (spec): `/architect CI failures become fix tasks`

### 20. Skill profiles per task type · needs a decision
Each task type gets a pinned skill set: the workflow skills plus a small curated list of extras (ECC candidates: `verification-loop`, `conventional-commit-review`, `git-workflow`), locked per project.
**Done when:** a run loads only its task type's skills at the locked versions, and changing a profile is one reviewed change in the repo.
- [ ] Design it (spec): `/architect skill profiles per task type`

### 22. User issue triage · needs a decision
When a user files a GitHub issue, code picks it up without any agent polling. A small cheap model reads it once and places it: task type, which model it goes to, and which scope feature it belongs to (or a new one). From there it is an ordinary task the run loop orders by its fixed rules.
**Done when:** a new user issue gets exactly one triage run, its answer is limited to the fixed set of task types, models and features, an unclear or unsafe issue is sent to you as a board question instead of being guessed, and no triage run happens without a new or edited issue.
- [ ] Design it (spec): `/architect user issue triage`

## Slice 7: Move onto the modular platform

Starts when both sides are ready: this platform is good enough to depend on, and it has pushed your modular platform far enough to host it.

### 21. Modular platform modules · needs a decision
Describe each service as a module entry that uses the platform's `oidc`, `postgresql` and `http-ingress` capabilities, and run through managed mode instead of the stack's own compose file. Admin sign in switches from GitHub to the platform's own identity provider here.
**Done when:** images reach the managed platform by a decided path (a registry pipeline or local tags), the managed platform deploys this platform from its graph, sign in moves to the platform's identity provider by configuration alone, data carries over, and the run sandbox works within the platform's host access rules (or the platform gained a safe way to allow it).
- [ ] Design it (spec): `/architect modular platform modules`

## Deferred
Out of scope for the current build pass, kept so the plan stays honest.
- **24. Internal Postgres TLS**: encrypt traffic between the services and Postgres once a database comes back · needs a decision · GA
- **25. Backup and restore**: a copy of the four setup values, the secret files and the run logs off the box. The repo and GitHub already hold all lasting state, so a fresh host with those values carries on (#27); a database joins the backup only once a later slice brings one back
- **26. Internal service TLS**: encrypt the one hop from `control` to `runner` (it carries the binding token) from the stack's own CA. Small risk for now: an internal network, no open port, no ingress · needs a decision · GA · from spec 0001, 0003
- **Signed commits**: sign the platform account's commits; decide with #4 if you want it · needs a decision · from spec 0003
- **Existing repo audit**: onboard a repo that does not use the workflow yet by running an automated audit first · needs a decision
- **GitLab support**: a second forge behind the same interface · needs a decision
- **Parallel runs**: several independent runs at once, each in its own isolated workspace (ECC candidate: `team-agent-orchestration`) · needs a decision
- **More model sources**: direct OpenAI and other APIs, local engines like Ollama or vLLM · needs a decision
- **Own agent loop**: call model APIs directly for cheap or local tasks · needs a decision
- **Team users and roles**: more users, roles and per user limits · needs a decision · GA
- **Least privilege skills and MCP gateway**: agents request extra skills or tools, one central MCP gateway enforces per request limits · needs a decision · GA
- **Shadow learning**: models learn your decision style from your answers, reviews and ticket calls (ECC candidate: `continuous-learning-v2` instincts) · needs a decision
- **Consensus council**: three models propose, vote, merge overlapping findings and escalate splits to you (ECC candidate: `council`) · needs a decision · GA
- **Dreaming mode**: idle or scheduled ideation runs that post proposals to the board and stay within budget · needs a decision
- **Own web board**: only if GitHub cannot carry a day to day workflow · needs a decision

## Legend

**The decision box.** Every feature carries exactly one, the sub task whose label ends with `(spec)`. Its wording varies (`Design it (spec)` normally, `Decide the stack (spec)` on Stack & architecture), so skills locate it by that `(spec)` suffix, never by an exact label. Every other box is an execution box, and `/architect` never ticks one.

**Feature lifecycle**: the scope updates as a feature moves; each row is what it shows and who sets it:

| State | Set by | The feature shows |
|---|---|---|
| `planned` · needs a decision | `/scope` | one box: `Design it (spec): /architect <feature>` |
| `in-progress` (designed) | **`/architect` at spec capture** | `Design it` ticked; spec linked; `Build it: /develop <feature>` + **2 to 5 milestones**; the tier's closing boxes (`Verify it` Alpha+, `Test it` Beta+, `Review it` + `Document it` GA); any surfaced follow up enrolled |
| `in-progress` (building) | `/develop` | milestone boxes tick one by one; code pointer filled |
| `in-progress` (verified) | `/check verify` | `Build it` + milestones ticked; `Verify it` ticked |
| `done` | **you, when you decide it is** (any skill sets it when you say so); `/sync` reconciles | boxes you ran ticked, skipped ones marked skipped; the tier's last stage (`Prototype` after `/develop`; `Alpha` after `/check verify`; `Beta`/`GA` after `/test`) is the suggested point to call it done; `/sync` captures conventions |

- **Next step** = the first unticked box (always a command or a tracked milestone).
- **needs a decision** = run `/architect` first; otherwise straight to `/develop` (or `/audit` for standards & tooling). The tag drops once the spec is captured.
- **Atomic build tasks live in the spec's `## Build plan`, not here**: the scope carries only the milestone rollup.
- **Status** `planned`, then `in-progress`, then `done`, plus `existing` (predates the workflow) and `dropped` (taken out of scope, kept for history).
- **Approach tag** beside a heading (e.g. `· Facade`) overrides the project default for that feature; no tag means it inherits it.
- **Workflow tier tag** beside a heading (e.g. `· GA`, `· Prototype`) sets that one feature's rigor above or below the project default; no tag inherits the default. It decides the feature's check boxes and each skill's next suggestion.
- **Workflow** (header line) is the project default, what runs after `/develop`: **Prototype** = nothing (trust develop's own build time self check); **Alpha** = `/check verify`; **Beta** = `/check verify` then `/test`; **GA** = adds a fresh model `/check review` then `/document`. A feature built on an unratified decision (an `Assumed` spec) stays flagged, but that never blocks `done`.
- **Pointer line** (`spec <n> · code in <path>`): the spec link added by `/architect`, the code path by `/develop`.
