# Plan: code-factory, a dispatcher with a local web console

The name is `code-factory`, taking over from your old project of that name on GitHub.

## What it is
- A Go server on your Mac that finds ready work in your repos, starts a Claude Code session for each job, and shows every session in a web page where you can type, answer and stop.
- Sessions are interactive Claude Code in tmux: one window, one worktree and a new session id per job, with the skill line (`/code-factory:implement-issues 12 15 17`) as the first prompt. A job is one queue item from Start to merged or stopped, and it has exactly one session, which also runs its pull request and merge.
- Specs come first (`/code-factory:implement-spec <n>`), else issue groups: the 5 oldest available issues plus their blockers, at most 10 in all. Then `/code-factory:pull-request` (when there is no PR) and `/code-factory:merge`.
- **The skills are code-factory's own** ([ADR 0001](adr/0001-code-factory-owns-its-skills.md)), a plugin in this repo loaded with `--plugin-dir`, so every repo works the same way. Repo-specific rules come from each repo's `CLAUDE.md` and `docs/agents`. The repos' own skills stay for use by hand.
- The page is React and xterm.js in TypeScript, embedded in the Go binary.

## Why interactive sessions
- **Permission prompts:** you answer them in the page, so sessions run in the normal permission mode.
- **Questions, and `/merge` handing back:** the session stays open and waits; you answer in place.
- **`disable-model-invocation`:** a `/name` typed into an interactive session is the supported way to run such a skill.
- **No 10-minute limit on background subagents:** that is a `-p` limit.
- **Your allowance:** interactive sessions get `rate_limits` (5-hour and weekly) in the status line, which is documented. New jobs stop at the account's usage cap, 70% unless set.

## What it costs
- **Not fully unattended.** A session waiting on a prompt keeps one of the repo's slots until you answer. A job waiting only for your Merge click frees its slot. Allow rules for routine commands keep the asks few, and a macOS notification says when one waits.
- **No "finished" event.** `Stop` and `Notification` hooks, passed with `--settings`, tell the server when a turn ends or a prompt shows; a screen check is the fallback. What GitHub says of the pull request decides merged.
- **Safety:** the page controls sessions that can push and merge, so it listens on `127.0.0.1` only, with a token and Host and Origin checks. Remote access, off by default, is the one exception: see [ADR 0003](adr/0003-remote-access-on-its-own-listener.md).
- **Your phone:** it can't reach `127.0.0.1`, so every session starts with `--remote-control <job name>`. That is `/rc` as a start flag: the session shows in the Claude app with nothing typed.
- **Two limits on that:** it needs your normal `/login` (Remote Control refuses a `setup-token` token), and a session shows under the account that started it.
- **Load:** one session already runs up to 5 implementers, so two sessions can mean 10 agents.
- **The dispatcher claims, the skills never do.** Just before a session starts, it adds `in-progress` and a claim comment naming the job to the spec or each issue in the group. It takes them off on Stop and after the merge.

## Language and copying
- **Go for the server and dispatcher.** tmux owns the sessions, so a server crash loses none of them. The terminal per browser window needs a pty, which is plain Go (`creack/pty`); the WebSocket is `coder/websocket`. One binary.
- **Copying from the console in an internal workspace repo is fine, with one rule:** a file comes over only with its tests, and they must pass in the new repo before anything is built on it.
- **Measured today:** the console's Go tests cover 77% of statements, and 53 of 54 pass on this Mac. tmux handling is at 90%, the browser terminal at 79%, typing into a session at 66%.
- **Untested code isn't copied as it is.** It gets a test first, or is written fresh.
- **One test fails here every time:** `TestScreenView`, the read-only screen preview. That code stays out until the failure is understood.
- **Left behind, with their tests:** Authentik sign-in, busd calls, laptop pairing and its TLS, reviews, bus asks, combining windows.
- **The page:** its 16 test files (about 3,500 lines) drive the whole page. I haven't measured their coverage, because the page's packages aren't installed in that checkout. I'll measure it in the new repo before building on copied components.
- **From another internal repo** (commit `ef6e7ce`), with their tests: `request-claude-review.ts` and `claude-review.ts` (and `wiz-findings.ts`, since removed: it was specific to one setup). `wait-for-checks.sh` has no tests, so it is written fresh.
- **A `SOURCE` note** records the commit each copied file came from.

## Accounts and login
- **No API key, ever.** Each session starts without `ANTHROPIC_API_KEY`, `ANTHROPIC_AUTH_TOKEN`, `ANTHROPIC_BASE_URL` or the Bedrock and Vertex switches. It also starts without `CLAUDECODE` and the `CLAUDE_CODE_*` variables, so a session started from inside another Claude Code session doesn't take itself for a nested one. Before a job, `claude auth status` must report a `claude.ai` login, or the job doesn't start.
- **One account needs no setup.** With nothing configured, sessions use whatever login `claude` has. The dispatcher itself never signs in.
- **More accounts are a named list.** Each is a config folder signed in once (`CLAUDE_CONFIG_DIR=<folder> claude`, then `/login`). Yours: personal (the default, variable unset) and work (`~/.claude-work`). Unset is not the same as `CLAUDE_CONFIG_DIR=~/.claude`: with that set, Claude Code looks for its config file inside the folder, doesn't find it, and writes a new one.
- **Switching:** each repo has a default account, and the page has a switch per repo, and per job when you start one by hand. It shows each account's plan, when its login ends, and its usage.
- **A switch applies to jobs started after it.** A running session stays on its account: its transcript lives in that account's folder.
- **What the account changes:** whose allowance is spent, the user-level plugins, skills and settings, and which login shows the session in the Claude app.
- **No automatic fallback** to the other account when one reaches its limit. It is a click, since it changes whose plan pays.

## Starting work
- **The tool always finds the work and lists it.** Each repo has a panel with its queue: specs first, then issue groups of up to 5, with numbers and titles.
- **A per-repo Auto switch decides who starts it.** On: it fills the repo's slots and keeps going while there is work. Off: nothing starts until you press Start on a queue item.
- **Auto is off for a newly added repo,** so the first thing you see is what it would start.
- **Choosing work stays in GitHub.** `ready-for-agent` and not `in-progress` is the selection (for a spec, `ready-for-agent` on a ticket that can start, not on the spec); the panel adds Skip to hold one item back. A Skip lives in the state file until you press Unskip, and GitHub never sees it.
- **Issue groups:** the oldest available issues first, 5 at a time, plus their blockers, up to 10 in all. A chain longer than that is cut in dependency order, and the rest waits for a later group. An issue whose blocker isn't ready stays out, and the panel says why.
- **"Only assigned to me" is a per-repo switch,** for specs and issues alike. The skills need no change: `/implement-issues` takes issues named in its arguments whoever they are assigned to.
- **Label names are per-repo settings,** with `ready-for-agent` and `in-progress` as the defaults (a spec is found by its sub-issues, not a label). A repo can also name labels to skip, such as trip-eagle's `waiting`.
- **When the queue is empty,** Auto checks GitHub every few minutes and starts what gets labelled.
- **Auto pauses itself** when the account reaches its usage cap, when its login ends, or after two failed jobs in a row in that repo. One global Pause stops all starting.
- **The usage cap** is a percentage of either window, 5-hour or weekly, set per account on the page and 70% by default. Auto starts again by itself once the window drops back under it, or once the cap is raised over it. Without `rate_limits` in the status line there is no cap, and the page says so.
- **A failed job** is one whose work turn ended with no PR, whose session exited or crashed, whose sign-in check refused it, or whose merge got stuck. A prompt waiting for you is not a failure, and neither is Stop.
- **Stop** kills the job's tmux window, takes its claims off, and keeps its worktree and branch.
- **Resume** has a failed or stopped job go on in its own session, worktree and branch. One whose work turn then ends with no PR is stalled, not failed, and keeps its window.
- **After a restart,** the server matches its state file against the live tmux windows. A job whose window is gone is a failed job, and its claims come off. A window it doesn't know about is left alone and shown in the page.
- **The only dialog is Add repo:** folder, sessions at once, account, only assigned to me. All four stay editable in the panel.
- **Merge is a switch of the same kind:** Ask (the default: a Merge button per job) or Auto, per repo.

## Pull request and merge
- **The pull request** opens as a draft. `/code-review --fix` runs on it in every repo, then it is marked ready.
- **The Claude review:** where the repo's `docs/agents/claude-review.md` describes one (the work repo does, the personal one doesn't), the skill posts `@claude review` once, as the internal repo's skill does, because the CI doesn't always run it by itself. It then fixes or answers each finding. A review made stale by later fixes doesn't block, and the report says it was stale.
- **The merge gate,** the same under Ask and Auto: every check that ran is green, every review finding from Claude or a person is fixed or answered, and the Claude review has posted where the repo has one. The work repo has no branch protection, so the skill holds the gate itself. A repo can add its own **repo gate check** (ADR 0014), which can block a merge but never allow one.
- **`/code-factory:merge` fixes what fails and pushes again,** up to three rounds. After that the merge is stuck: the job waits under Needs you with the reason, frees its slot, and counts as a failed job.
- **The merge is a squash,** and the branch is deleted.

## The old repo, `Cloud-Code-Factory/code-factory`
- **Done:** it is now `Cloud-Code-Factory/code-factory-legacy`, archived (read-only) and still private. Nothing was deleted: its 316 commits, 6 branches and 3 open issues are all there, and you can delete it yourself whenever you like.
- **The new repo** is `Cloud-Code-Factory/code-factory`, private, cloned at `~/personal/code-factory`. This plan is its first commit.
- **Its Fly Deploy workflow** runs only when someone starts it by hand, and an archived repo can't run it.
- **The second person** with access keeps read access to the legacy repo. On the new repo you are the only one with access.
- **Not covered here:** if a Fly app from the old project is still running, taking it down is separate.

## Steps
1. Smoke test by hand: one interactive session in tmux in trip-eagle, with `--plugin-dir`, a stub `/code-factory:implement-issues` and the hooks. Confirm the skill ran from the first prompt and the hooks fired. Done; see Verified by the smoke test.
2. The plugin: `implement-spec`, `implement-issues`, `pull-request` and `merge`, with the copied review scripts and their tests.
3. In this repo: Go module, config, `tracker.go` (the `gh` queries, the spec sub-issue filter, issue groups with their blockers), claims, a state file.
4. `sessions.go`: worktree, tmux window, the `claude` command with its account's environment and sign-in check, hook and status line settings, stop.
5. `tmux.go`, `term.go`, `server.go`: copied with their tests and cut down. State, the terminal WebSocket, send, stop, start, queue and config edits, and the restart check against tmux.
6. `scheduler.go`: the queue per repo, slots, the Auto switch and its pauses; when the work turn ends, type `/code-factory:pull-request` (when there is no PR), then `/code-factory:merge` once Merge is clicked or set to Auto. After the merge it removes the job's worktree when nothing in it is unsaved.
7. The page: repo panels (queue, Auto, sessions, account, Merge), session windows, Needs you, accounts with their usage.
8. Tests: Go tests with a fake `gh` and a private tmux (`tmux -L`); the page's Vitest.

## Check
- A dry run on the work repo today: spec #1792 with "only assigned to me" off, and nothing with it on, because #1792 has no assignee.
- A dry run on trip-eagle today: nothing. Its 8 ready issues are all sub-issues of spec #3612, which another session has in progress. This tests that a spec's sub-issues never go into an issue group.
- One real job with one session at a time, answered from the page, before raising it.

## Decided
- No busd. This is its own tool, for your personal and work repos alike.
- Go for the server, TypeScript for the page. Copying from the console is fine under the rule above.
- Only `ready-for-agent` work for now, specs and issues alike.
- It is called `code-factory` and lives at `~/personal/code-factory`.
- Merge is a per-repo switch. A merge to the work repo's `main` deploys dev; one in the personal repo deploys nothing.
- code-factory runs its own skills, not each repo's ([ADR 0001](adr/0001-code-factory-owns-its-skills.md)).
- Merge starts as Ask (a Merge button per job) for a new repo.
- No automatic fallback to the other account when one reaches its limit.
- First repos: the work repo on the work account with "only assigned to me" on, and a personal repo on the personal account with it off.

## Verified by the smoke test
Step 1, on 2026-12-17, on Claude Code 2.1.352, with both accounts. The setup: one interactive session in a tmux window in trip-eagle, with `--plugin-dir` (a stub `code-factory` plugin), `--settings` (the hooks and a status line that logs its input), `--permission-mode default` and `--remote-control <name>`.
- A plugin skill line given as the first prompt runs the skill, even with `disable-model-invocation: true`: `/code-factory:manual` replied on its own on both accounts. A skill line typed into the pane later runs too, so no fallback is needed.
- `Stop` fires once per finished turn, and its input carries `last_assistant_message` and `transcript_path`. `Notification` fires with `notification_type: "permission_prompt"` when a permission prompt shows.
- The status line gets `rate_limits` on the Team (work) account, with `five_hour` and `seven_day` (`used_percentage`, `resets_at`). On the personal account it had only `seven_day`, so the page must handle a window that is not there. The first status line input of a session has no `rate_limits` at all.
- Remote Control lists the session in the Claude app on both the personal and the work account.
- Setting `CLAUDE_CONFIG_DIR=~/.claude-work` puts the session on the work account (its transcripts go under `~/.claude-work`).

## Not yet verified
- Why `TestScreenView` fails on this Mac.
- The page's test coverage.

## Where things come from
- **The console to copy from:** the internal workspace repo's `console` (the Go server) and `console/ui` (the page), at commit `5058690`. The files that matter: `tmux.go`, `term.go`, `send.go`, `modes.go`, `server.go`, and `local.go` for the loopback token and the Host and Origin checks.
- **How that project starts a session:** the `spawn` function in `vendor/claude-driver/busd.py` (`--session-id`, `--worktree <label>`, `--remote-control <label>`, `--permission-mode`, `--settings`), and `statusline.py` beside it for reading `rate_limits`.
- **How another internal tool keeps a session on the subscription login:** its `pi/extensions/subagent/cli-runners.ts` (the environment it removes, and its usage guard).
- **The skills:** code-factory's own. `implement-spec` starts from the `mattpocock-skills` plugin's. `implement-issues`, `pull-request` and `merge` start from the repos' own and the internal repo's, in their `.claude/skills`.
- **Versions this was planned against:** Claude Code 2.1.352, tmux 3.8a, Go 1.27.5.

## Still open
- Nothing blocks a start. The build begins at step 1 when you say so.
