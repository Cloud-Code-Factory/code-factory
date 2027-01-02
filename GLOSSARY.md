# code-factory

A dispatcher that finds ready work in your repos, runs each piece of it in a Claude Code session, and shows those sessions in a local web console.

## Language

**Queue item**:
One spec, or one issue group, waiting in a repo's queue to be started.
_Avoid_: task, work item

**Spec**:
The lowest level of a sub-issue tree that has sub-issues: an open issue with at least one open sub-issue, none of which has open sub-issues of its own. No label makes an issue a spec. Its open sub-issues are its tickets, and stay out of issue groups; its job builds only the ones that can start (the ready label, neither the human nor the waiting label, no open blocker outside the spec, and each open blocker inside it able to start), so it is picked only when it has one, whether or not it has the ready label itself. While it has the triage, human or waiting label it isn't picked. A container is never picked itself, and neither is an issue below it that isn't under a spec; an issue whose sub-issues are all closed is a plain issue. A ready issue that never had a sub-issue, but whose body has both a `User Stories` and an `Implementation Decisions` heading, is a spec with no tickets yet: it is held out of the queue, and only Start anyway, by hand, starts it, whole, as an issue job of its own. Auto starts a spec only once its tickets have settled: 5 minutes after its newest open ticket was created.
_Avoid_: epic, PRD

**Container**:
An open issue with a spec (or another container) among its open sub-issues, such as a PRD over several specs. It is never picked, as a spec or in a group; its specs are picked one by one.
_Avoid_: parent spec, epic

**Issue group**:
Up to the repo's issues per group (5 by default) of its oldest available issues plus their blockers, at most twice that in all, done together in one job on one branch.
_Avoid_: batch, set

**Job**:
One queue item taken from Start until it is merged or stopped. A failed or stopped job goes on as the same job when it is resumed.
_Avoid_: run, task

**Session**:
The one Claude Code session that runs a job, from its first prompt through its merge. A job has exactly one, on the Mac or on a worker, and goes on in it when it is resumed.
_Avoid_: agent

**Window**:
A job's session or a blank terminal as the console shows it: a window on the desktop, or a row in a phone's Windows list, opened full screen from there or from Overview. On the server it has one record, held by the job or the blank terminal: the machine it is on, its tmux window and pane, and what is still to end there. That last is set when the job ends, or the terminal is closed, while the worker can't be reached: the window is ended once the worker is back, and forgotten when the worker is removed. It doesn't count as using the worker.
_Avoid_: session (for the list; a blank terminal can be a shell), tab, pane

**Spotlight**:
A way the desktop arranges its windows, on until turned off: the window in front is big, and the others are small in a column beside it. A click on a small one makes them trade places. When there are more than the column holds, those used longest ago are minimized, and they come back when there is room or when Spotlight is turned off; one minimized by hand stays minimized. Only one of Spotlight and Auto tile is on at a time. A phone has none.

**Overview**:
The first tab of the console on a phone, and where it opens there, and the first view of the desktop's side panel, which a browser new to the console opens on: the state of the work, by title (what needs you, what is running, what failed, what is up next, the human issues of every repo, and the accounts and machines). A tap or click opens a window or a repo's card, and Merge, Resume and Dismiss are on the rows. It says much of what a wall display says, but it is part of the console: signed in to as the console is, at every remote access level. A phone's Windows tab and the desktop's Terminals view list every job and terminal by its window's name instead.
_Avoid_: dashboard, home, summary; wall display (a read-only page for a screen that is always on)

**Needs you**:
Every job and Claude terminal waiting on you, the longest waiting first, each with why. The console shows it at the top of Overview, and the desktop also as a chip in the header that opens the list; a wall display, over all of its screen but the foot (the accounts, the workers and any graph).
_Avoid_: banner, alerts

**Not responding**:
A session whose screen couldn't be read in time, as on a busy Mac: tmux gave no answer, or couldn't be asked. It says nothing of the session, so a job keeps its status, its turn isn't ended, nobody is notified, and nothing is typed into it until its screen can be read again. The console marks the job or terminal, with when its screen was last read, until then. It isn't a job status and isn't saved. Not **gone**, which is only what tmux itself answers when the window or its server isn't there: that fails a job.
_Avoid_: gone, dead, stuck; unreachable (a worker's), stalled (a job status)

**Slow Mac**:
The Mac while its tmux keeps answering late, as when jobs' builds keep it busy: from 2 calls in a row that took over 5 seconds, answered or not, until a minute has passed in which every call was in time. The console says so in one banner; running jobs carry on, and Auto starts nothing new there, as in a memory pause. While its calls are late, code-factory checks its jobs and terminals less often, up to 30 seconds apart instead of 2, until the first one in time; those on workers are checked as usual. Only tmux calls on the Mac count, not GitHub or a worker, and it isn't saved: after a restart the Mac isn't slow until it is seen to be.
_Avoid_: overloaded, stalled (a job status), unreachable (a worker's), not responding (one session's)

**GitHub's rate limit**:
GitHub refusing reads because the operator's sign-in made too many requests. code-factory then reads no queue or pull request, for any repo, until the time GitHub gives, or one it picks itself. Each repo's card says until when, over the last queue read; no job starts, and a job's next step waits. It pauses no repo's Auto and fails or stalls no job. It isn't saved: after a restart GitHub is asked again.
_Avoid_: pause (Auto's), stalled (a job status), usage cap (an account's)

**Machine**:
Somewhere a session or a blank terminal runs: the Mac or a worker. Each machine has its own sessions at once, implementers at once, memory pause and resource use.
_Avoid_: host, node, target

**Kind of machine**:
Who runs a machine: the Mac; **My workers**, every worker the operator set up, a Fly Sprite of their own included, whatever it costs them; or **Cloud workers**, those Code Factory Cloud runs. Where jobs run orders kinds, never single machines, so a worker added later has its place already.
_Avoid_: local worker (the Mac is the local machine), free or paid worker, tier

**Use** (of a machine):
Something Code Factory runs on a machine, from the moment it is given the machine until it gives it back: a job or a blank terminal, open or only starting, a capacity test, an install, a change to a wall display, a first-run terminal, or a sign-in. Whatever wants to run there asks for the machine first, and gets it or is told which use is in the way. A capacity test runs beside no other use but a sign-in; any other two may run together. Once a worker is removed nothing is given it, and what it was given ends, all at once; one added again under its alias is another worker. A Fly Sprite with no use is asleep. Reading or checking a machine isn't a use, and neither is what its CPU and memory are at (resource use).
_Avoid_: claim (an issue's), hold, lock, reservation

**Step**:
One part of a window's life on a machine (making its worktree, opening it, reading its transcript and usage, ending it), written once and run on the Mac or a worker alike (ADR 0010). On a worker, a step is one round trip.
_Avoid_: action, operation

**Gate**:
The check a machine makes before a start (Begin): on the Mac the account's sign-in check, once the repo's own clone is there, on a worker its readiness check, for the job's own account. Refused on the Mac, the job fails; refused on a worker, nothing starts and the item stays in the queue. A resume passes it too; refused on either, the job stays as it was. Not the merge gate.
_Avoid_: preflight

**The Mac**:
The macOS machine where code-factory is installed and runs its queue, dispatcher and console. Every job runs there unless it runs on a worker. Read on a phone or another device, it is still that Mac.
_Avoid_: this machine, local, host, local machine

**Own clone** (of a repo):
The clone of a repo that code-factory makes and looks after on the Mac, at `~/code-factory/<owner>/<repo>`, as on a worker. A repo has one when its folder is left out of the config, as it is when the repo is added by its GitHub name; otherwise it uses the **folder** the operator gave. The repo's settings on the Mac switch between the two, for the next start. The first job or terminal on the Mac makes it, and its start is **cloning** until it is there; starts at once share one clone. Removing the repo leaves it.
_Avoid_: managed clone, checkout (that is either one)

**Worker**:
Another machine that runs sessions for the Mac's code-factory, reached over SSH by an alias from the operator's `~/.ssh/config` or by the address and user the operator gave and the host key they confirmed. It has no queue, dispatcher or console of its own; gh is signed in there, and so is the account of each repo that may run on workers. An account that isn't ready there holds back only its own repos' jobs, and a repo gh there can't push to only its own (ADR 0018).
_Avoid_: host, node, remote machine

**Worker setup**:
The steps that get a worker added in the console ready for jobs, shown as a checklist in its details: Connect, Repos, Tools, GitHub, Claude accounts and Capacity (a cloud worker has no GitHub step). Each step is done, needs the operator, or waits for an earlier one, decided from the worker's last readiness check and never saved. The worker is marked as being set up until the operator presses Finish, offered once it is ready; until then it takes no job, by Auto or by hand, and no terminal. The same checklist repairs a worker that stops being ready. A worker the CLI adds isn't marked.
_Avoid_: wizard, onboarding, provisioning

**Install plan**:
The ordered commands that install what a worker's last readiness check found missing, made by code-factory for its OS, CPU and package manager and shown in the Tools step. **Install** shows them, and a second click runs them on the worker, by the plan's ID: it is refused when the machine changed since. Node, Claude Code and Go, at the highest version the `go.mod` files of repos that may run on workers ask for, go under `~/.local`, without root; tmux, git, gh, curl, the library Node needs and the common commands those repos list come from apt or dnf with sudo, or from Homebrew without it. A command that uses sudo is marked, and one is left to the operator, who then runs it on the worker, when sudo would ask for a password or the package manager is another; so is a repo's command code-factory doesn't know, named with the repo. An **own install command**, which the operator gives on the Mac in a repo's settings for a command its jobs need (`workerToolInstalls`), is in the plan as it was written, marked as theirs with its repo, in place of code-factory's own (Go's and the common ones' too) and after all but Docker's, or before all of it for a curl that its downloads need; where repos give different ones for a tool, none runs and it is left to the operator with the repos named. The repo's settings list the commands that need one: those a worker it may use lacks, where code-factory can't install it and no other repo's command does. Docker, for a repo that lists `docker`, is in the plan only when the operator ticks **Install Docker too** for that install; otherwise it is left to them. Only the Mac's console sees or runs one (ADR 0019).
_Avoid_: install script, provisioning, bootstrap

**Placement**:
Whether a machine, the Mac or a worker, can take a repo's work now, and why not. Auto passes over the machines it says no to, the jobs module asks it before every job and blank terminal, and the console shows its answer against each machine. One list says which reasons stop a job Auto starts, which a job started by hand and which a blank terminal: a repo that never uses workers stops all three there, and Where jobs run only Auto's. What it shows comes from the last answers; only a start on a cloud worker asks Code Factory Cloud afresh. Choosing the machine for Auto's next job is the scheduler's. The gate still makes its own fresh check after it.
_Avoid_: eligibility, availability check

**Where jobs run**:
A repo's setting for the kinds of machine Auto starts its jobs on, and in what order: the Mac, My workers and Cloud workers, each on or off, with at least one on. Auto takes the first kind that has a machine able to take the job, and in it the machine with the most free slots; when no kind that is on has one, the job waits in the queue. The Mac alone for a new repo. Cloud workers is off until the operator turns it on for the repo. It is on the repo's card, beside Auto, in the repo's settings and in a worker's setup, and decides Auto's jobs alone. By hand on, on the card, is apart: it picks the machine for Start by hand and terminals, for the visit only, and Auto doesn't follow it.
_Avoid_: May run on workers (a box it replaced), Workers first, Workers only (choices it replaced), placement setting

**Never use workers**:
A repo's setting that keeps everything of its own off workers: Auto's jobs, those started by hand and terminals. On for a new repo; while it is on, Where jobs run is the Mac alone. A repo that "may run on workers" has it off, even when the Mac is the only kind on for Auto: a worker is checked for its account and tools.

**Cloud worker**:
A worker that Code Factory Cloud runs for the operator: a Sprite in a Fly organization Code Factory Cloud runs, added from Settings › Workers on the Mac's console and removed there, which deletes it. It is reached over SSH like any worker, by its name, through a Host entry in code-factory's own ssh config file, a key of code-factory's own and a certificate for it that carries a short-lived token from Code Factory Cloud; the operator sets up no machine, SSH key or `~/.ssh/config` entry. Billed by subscription plus usage, the usage against the spend cap (ADR 0013).
_Avoid_: managed worker, hosted worker

**Code Factory GitHub App**:
The GitHub App that gives jobs on cloud workers GitHub access: each job gets short-lived user access tokens that act as the operator, for its own repo alone, on which the App must be installed, through a grant that ends with the job. No gh sign-in is stored on a cloud worker (ADR 0013).
_Avoid_: bot, the GitHub integration

**Spend cap**:
The monthly limit on cloud workers' usage charges, set on the Code Factory Cloud account page. Once it is reached, no new job starts on a cloud worker; jobs already running finish.
_Avoid_: budget, quota, limit

**Keep-awake hold**:
A Fly Sprite worker's own hold on itself while it has jobs (`fly sprites keep-awake`), renewed by a loop on the Sprite and released once its last job window is gone, so its jobs keep running while the Mac sleeps. Without one, the worker's details have a note and its jobs pause once the Sprite's idle timeout runs out.
_Avoid_: keepalive, wake lock

**Blank terminal**:
A shell or a Claude Code session opened by hand in a repo, in a tmux window of its own, with no prompt but a triage, explain or review terminal's. It opens on the machine the repo panel's By hand on menu picks (the Mac without workers). A shell works in the repo's checkout (on a worker, the repo's clone there, fetched first); a Claude session works in a worktree and branch of its own (`.claude/worktrees/term-<id>` on the branch `code-factory/term-<id>` on every machine, from origin's default branch, fetched first; on the Mac from the checkout's HEAD instead when that is the default branch with all of origin's commits), removed when it ends with nothing unsaved and no commits of its own (a review terminal's, unless for a fork's pull request, is on its pull request's branch instead, and goes when nothing is unsaved or unpushed). Not a job: no claim, no slot, on any machine. A Claude session's screen is still checked, never a shell's: while a permission prompt, a question in a dialog, the folder-trust check or the first-run setup waits there, or its finished turn's last message ends in a question mark, it is in Needs you, with one notification a wait.
_Avoid_: scratch session, ad-hoc job

**Live terminal**:
Typing into the Mac's sessions from the console: a window's terminal, sending keys to a job's session, and opening a blank terminal. A remote device gets it only with `remote.allowTerminal` on, and only then signs an account in, lists the repos it can add, and adds one, by its GitHub name; its open terminals close when the access that opened them ends. A remote device never names a folder on the Mac, whatever the switch says (ADR 0009).
_Avoid_: shell access, remote terminal

**Screen in use**:
Of the screens showing one terminal (consoles, and terminals attached to tmux by hand), the one that sets its size, since a tmux window has one size: where it was last opened by hand, tapped, focused or typed into. The others show it in the background: one that opens it by itself, connects again or changes size there leaves the size alone. When the screen in use closes, another takes over.
_Avoid_: active client, latest client (tmux's own idea of it, which counts attaching and resizing as use)

**First-run terminal**:
Claude Code run on a worker in a terminal inside Settings, so the operator finishes an account's first-run setup there. It belongs to no repo, isn't a window and isn't a blank terminal: it is open only while its row shows it, and ends by itself once claude has marked the setup finished, which code-factory only reads. Only the Mac's console opens one.
_Avoid_: setup terminal, onboarding session

**Triage queue**:
A repo's open issues that carry its triage label (`needs-triage` by default), whatever other labels they have, oldest first. Nothing in it is started by Auto, and none of it is work left.
_Avoid_: inbox, backlog

**Triage terminal**:
A blank terminal opened by hand for one issue in the triage queue, whose Claude Code session starts with `/triage <n>`, a skill of the `mattpocock-skills` plugin of its account on the Mac, which code-factory copies to a worker. It is named `<repo>-triage-<n>`, such as `code-factory-triage-9`, in tmux, the console and Remote Control. An issue has at most one triage or explain terminal open, on any machine: the two share one place, and asking for either brings forward the one that is open. It stays open after the issue leaves the triage queue, until you close it. In a repo set to "only assigned to me", opening one assigns the issue to you when it has no assignee, you being the GitHub login gh is signed in as on the Mac. While it waits on you it is in Needs you, as any blank Claude terminal is, and its issue's row in the triage queue says so.
_Avoid_: triage session, triage job

**Explain terminal**:
A blank terminal opened by hand for one human or waiting issue, whose Claude Code session starts with `/code-factory:explain-issue <n>`, a skill of Code Factory's own plugin, and whether the issue is a human or a waiting one. It says what the person has to do, or what the issue waits for and whether that has happened, then stops, and changes nothing until asked. It is named `<repo>-explain-<n>`, such as `code-factory-explain-9`. It never assigns the issue. It shares the issue's one place with a triage terminal, and stays open after the issue loses its label, until you close it. While the queue can't be read, its issue is still listed in the section it was opened from. While it waits on you it is in Needs you, and its issue's rows say so.
_Avoid_: explain session, explain job

**Human issue**:
An open issue that carries its repo's human label (`ready-for-human` by default): specified, but for a person to do. No job is started on one, whatever other labels it has, and what it blocks is held out. A repo's are listed in its card's Human section, oldest first, and every repo's together on Overview; none is work left, and none counts as needing you.
_Avoid_: for you, needs you (those are jobs and terminals waiting on an answer)

**Waiting issue**:
An open issue that carries its repo's waiting label (`waiting` by default): specified, but something outside the repo's issues has to happen first. No job is started on one, as on a human issue; one with both labels is a waiting issue. A repo's are listed in its card's Waiting section, oldest first; none is work left.
_Avoid_: blocked issue (it waits on another issue), waiting for a change (a queue item whose last job ended with no pull request)

**Open pull requests**:
A repo's pull requests that are open on GitHub, whoever opened them: drafts, forks', bots' and jobs' own among them. None of it is work left, and Auto never starts any of it.
_Avoid_: pending PRs, PR queue

**Mine** (of a triage, human or waiting issue, or an open pull request):
One you opened or are assigned to, you being the GitHub login gh is signed in as on the Mac, which Code Factory remembers for an hour or until Refresh; a pull request is also yours when you are asked to review it (by name or through a team). A mention doesn't make it yours. A job's own pull request is yours, as jobs act as you. The triage queue, the human issues, the waiting issues and the open pull requests each have their own All / Mine switch. Wider than a repo's "only assigned to me", which is about which issues jobs pick and means their assignee alone.
_Avoid_: assigned to me

**Review terminal**:
A blank terminal opened by hand for one open pull request, whose Claude Code session starts by reviewing it. Review reports what it finds in the terminal and changes nothing; Review & fix also pushes fixes to the pull request's branch. It works on the pull request's own branch (Review on a branch of its own at the same commit, with no Merge, while another worktree on that machine has that branch checked out), except for a fork's, which it reads only as a diff from the default branch, with no Review & fix and no Merge. While the pull request is open and its session is idle, its window has Merge, which takes it through the merge gate as a job's does. A pull request has at most one open, on any machine, and none while a running job has it. It stays open after the merge, until you close it.
_Avoid_: review session, review job; Claude review (that is the one in CI)

**Trusted author**:
The repo's owner, a member of its organization, or a collaborator: GitHub's `author_association` `OWNER`, `MEMBER` or `COLLABORATOR`. Only their text on an issue or pull request is read as instructions; anyone else's is data, and their `@claude` comments start no Claude review (`docs/agents/trust.md`). The Claude review isn't one, but the review threads it opens are work for a session too.
_Avoid_: maintainer, insider

**Claim**:
The `in-progress` label and claim comment that mark a queue item as taken by a job. The dispatcher puts it on just before the session starts, and takes it off when the job is stopped, merged or failed, or ended with nothing to build.
_Avoid_: lock, reservation

**Skip**:
Your hold on a queue item so that it isn't started. It lasts until you take it off, and GitHub never sees it.

**Slot**:
One of a repo's "sessions at once", which caps its jobs across every machine; a worker, and the Mac if you set it, also has a "sessions at once" of its own across all repos. A job holds a slot only while its session is working or waiting for your answer (to a prompt, or to what it stopped to ask), not while it waits only for a Merge click or with nothing to build.
_Avoid_: concurrency, capacity

**Default model**:
The model, Opus or Sonnet, that the sessions of every repo with no model of its own start on: jobs, blank, triage and explain Claude terminals, on any machine. Opus unless set, always the latest version. A repo's own model, Opus or Sonnet, pins it: a change of the default model doesn't move it.
_Avoid_: global model, preferred model

**Implementers at once**:
Per machine (this one and each worker), how many implementer subagents a job on that machine runs together, 1 to 10. 5 unless set; a worker added with neither number given gets both this and its sessions at once suggested from its memory and CPUs, once. The Mac's own are suggested the same way, with half of its memory kept free instead of a quarter: filled in in the setup wizard, and shown in its details, where a click saves them. After 3 jobs at its current numbers, a worker's details may suggest one more or one fewer, from the most memory in use while they ran; only the operator changes it.
_Avoid_: batch size, parallelism

**Capacity test**:
What **Test capacity**, in a worker's Capacity step and its details and in the Mac's details, runs with one click: copies of a workload built into code-factory, each as busy as one implementer (about one CPU, 1 GB of memory, and git commits and clones), one at first and then more each round, until the machine can't keep up. It tries up to 1.5 copies for each CPU, at least 10. It stops at too little available memory beside what is set aside for sessions, which it looks at before it starts a round too, at memory pressure, at a copy that fails, or at copies that take over 1.5 times as long as one alone, and suggests sessions and implementers at once from the last number that passed. It measures the machine, not a repo's own builds. It needs only Node and git there, no repo or GitHub sign-in, uses no Claude usage, saves nothing without a click, and takes 10 minutes at most. A machine with jobs or open terminals isn't tested, and one being tested is held from both; the other machines carry on. On the Mac it runs with no SSH, and stops while 25% of its memory is still available, not 15%, as the operator's own apps are open there. Not for a cloud worker or a Fly Sprite.
_Avoid_: benchmark, load test, stress test, calibration

**Usage cap**:
The used percentage of either usage window (5-hour or weekly) at which Auto pauses a repo on that account. Set per account, 70% by default; the pause lifts by itself when usage drops back under it.
_Avoid_: limit, quota

**Memory pause**:
Auto starting nothing new on a machine (this one or a worker), in every repo, while that machine's memory pressure is critical. Jobs go to the machines that aren't held back; running jobs carry on, and Start by hand still works. It lifts by itself once pressure drops below critical. A **slow Mac** is held back in the same way, but isn't memory-paused. When every machine is held back, for either reason, Auto as a whole is.
_Avoid_: memory hold, throttle

**Failed job**:
A job whose work turn ended with no pull request, whose session exited or crashed, whose sign-in check refused to start it, or whose merge got stuck. A session waiting for your answer, to a prompt or to what it stopped to ask, is not a failure, and neither is a stopped job or one with nothing to build. A resumed job whose work turn ends with no pull request, and not to wait for you, is stalled instead, its window and claims kept.

**Resume**:
A click on a failed or stopped job that has it go on where it left off: the same job, session, worktree, branch, account and machine, its issues claimed again. Offered when its session had started, and refused, leaving the job as it was, when that can't be done (an issue closed or claimed since, the worktree or transcript gone, its account or worker not ready). Its earlier failure no longer counts towards the failed-jobs pause. Never done by code-factory itself. Not **Resume Auto**, which lifts a repo's pause for failed jobs, nor **Resume starting**, which lifts the global Pause.
_Avoid_: restart, retry, reopen

**Nothing to build**:
What a job's session reports when its issues are already built, or none of them can be built now. Taken only when the job's branch and worktree hold no work of their own. The job then waits for you, with no slot, until you click **Close**, which closes the issues reported as already built, or **End job**, which closes none. It is not a failed job.
_Avoid_: no-op job, empty job

**Merge gate**:
What a pull request must pass before code-factory merges it, under Ask or Auto alike: every check that ran is green, every review finding is fixed or answered, and the Claude review, where the repo has one, has posted or can't come. It judges only the checked-out branch's own pull request in the repo itself, and refuses any other. A Claude review still on its way is waited for; one that can't come (its run finished with no summary, the repo's workflow skipped the pull request, or the request started no run) doesn't block, and the merge report says it is missing. Only review threads a trusted author or the Claude review opened count; anyone else's are only counted in the merge report. Only a trusted author's comment answers a Claude review that asks for changes. A repo can add to it with a repo gate check.
_Avoid_: merge criteria, approval

**Repo gate check**:
A repo's own addition to the merge gate: an executable committed at `.code-factory/merge-gate`, run from the default branch's version. It can say what is left to fix or wait for, so it can block a merge but never allow one; when it fails, nothing merges.
_Avoid_: hook, plugin, extension

**Claude review**:
The review a repo's CI runs when a pull request comment says `@claude review <commit>`. It covers that commit, not one pushed later; without a commit it covers the head. A repo has one when its docs describe it. code-factory asks for it once per pull request, naming the head it pushed, unless a trusted author already has; a review made stale by later commits doesn't block the merge, and neither does one that can't come.

**Stuck merge**:
A job whose pull request still fails the merge gate after three rounds of fixes. It waits for you, and counts as a failed job.

**Config folder**:
The folder holding one account's Claude Code sign-in (its `CLAUDE_CONFIG_DIR`); `~/.claude` for the default account, `~/.claude-<name>` for one added in the console. One account per folder.
_Avoid_: config dir, profile

**Sign in**:
Signing an account in from the console: Claude Code's own sign-in (`claude auth login`) run in the background for the account's config folder, with its claude.ai link, and a box for the code claude.ai shows when it is finished on another device, in the page. One runs per config folder at a time. A remote device signs in only with the live terminal allowed, and only a configured account's folder (ADR 0009). A worker's accounts sign in there the same way, and a worker signs in to GitHub with a one-time code or a token (`gh auth login`), which a remote device can't start (ADR 0007).
_Avoid_: login flow, auth

**Auto rate**:
A repo's issues merged since Auto was last turned on, per hour of busy time: the part of that time when at least one of the repo's jobs was running, from a job's start until it ended (merged, failed, stopped or dismissed) or until now while it runs; between a job's end and its resume it wasn't running. Jobs running at once count once. Time with no job running doesn't count, whatever the reason: an empty queue, nothing ready, or a pause. Only merged jobs add issues: a spec counts as 1, an issue group as its number of issues. Failed and stopped jobs add none, but their running time still counts. The rate over all repos adds up those of the repos with Auto on and work left, paused ones included.
_Avoid_: throughput, velocity

**Work left**:
The issues in a repo's queue that aren't skipped (a spec counts as 1), plus the issues of its jobs that haven't merged yet. Held issues are not work left.
_Avoid_: backlog, remaining

**Typical job length**:
The median time from start to merge, less any time between an end and a resume, of a repo's most recently merged jobs: up to the last 10, of any age, on any machine, however they were started, dismissed or not. It, or the same median for one machine's jobs (see **Finish estimate**), stands in for the Auto rate while the repo's Auto is off, or paused with jobs running, or while its running jobs have all its work left; a job's number of issues doesn't change it. A repo that has never merged a job has none.
_Avoid_: merge rate, average job time

**Finish estimate**:
When a repo should finish its work. With Auto on and work left that no running job has: its work left at its Auto rate, now plus work left divided by the rate; there is none before its first merge since Auto was turned on. With Auto on and all its work left in running jobs, or with Auto off or paused (nothing starts from the queue): when its running jobs should end, the latest of their ends, which needs no Auto rate; there is none before the repo's first merged job, or with no jobs running. With Auto on there is none either with no work left, or while its queue hasn't been read or can't be, unless it is paused with jobs running. A running job is compared with the repo's merged jobs on its own machine (the Mac or a worker) when at least 5 ran there, else with those on all machines. It ends once it has run the median length of the last 10 of them (over all machines, the typical job length), not counting any time between an end and a resume. One that has already run that long is expected to run the median length of those of the last 20 of them that ran longer than it has so far or, if none did, that median of the last 10 again from now: never to finish now. The finish over all repos is the latest of theirs; a paused repo with work left and no finish is left out of it, and counted apart from the paused ones whose running jobs are in it. The global Pause, a memory pause and a slow Mac don't hold back a repo with Auto off: its running jobs carry on.
_Avoid_: ETA, forecast

**Config status**:
Whether code-factory has a config: *loaded*, *missing* (no config file) or *invalid* (a file that failed to load, with its path and the error). Until it is loaded, nothing runs: no Auto, no job starts, no queue reads, no account checks.

**Setup wizard**:
The console's first-run flow, shown while the config status is *missing* (or after the setup screen's Start fresh), that writes a new config file: the accounts, the first repo, and the Mac's sessions and implementers at once, filled in with those suggested for it. It runs no capacity test. Its Finish setup creates `config.json` (or replaces the one that failed to load) and opens the getting-started guide, then the usual console.
_Avoid_: onboarding, installer

**Getting-started guide**:
The console screen that shows, once, after Finish setup, and from the header's `?` icon, beside the Settings gear, at any time: a live checklist (the `mattpocock-skills` plugin in each account, each repo set up for those skills (in its checkout on the Mac, or on GitHub's default branch when it has none here), each repo's labels on GitHub, its triage label among them, and, on the Mac's own console, an optional **Test this Mac**, which opens the Mac's details), then the workflow from `/grill-with-docs` to Auto. That it has been seen is kept in the state file.
_Avoid_: onboarding, tutorial

**Open at login**:
Code Factory.app registered as a macOS login item, so it opens when you log in and Auto picks up where it left off. You are asked about it once: by the setup wizard's "Open Code Factory at login" box (checked to start with), or, on an install that already had a config, by one menu bar question. After that it changes only from the menu bar's Open at login item or in System Settings › General › Login Items, never from the console. Only the app offers it: `code-factory` run in a terminal never registers anything.
_Avoid_: autostart, launch at login, LaunchAgent

**Update check**:
code-factory reading the latest release of the tap repo (`Cloud-Code-Factory/homebrew-tap`) with `gh`, on startup and once a day, and comparing its tag with the running version as semver. A newer one shows the console's update banner, whose Release notes link goes to that version on the site's Release notes page (a pre-release's, to its GitHub release), and the menu bar's Update to vX.Y.Z; the menu bar's Check for updates… runs it on demand. A `dev` build never checks. On a **cask install** (the app's binary in `/Applications`, with brew's Caskroom entry for code-factory) the banner's Update button runs `brew upgrade --cask cloud-code-factory/tap/code-factory` and restarts code-factory on the same address; code-factory never replaces its own files.
_Avoid_: auto-update, self-update

**Setup screen**:
What the console shows while the config status is *invalid*: the config file's path, the error loading it gave, and two ways on, Reload and Start fresh. Reload reads the file again after you fix it by hand; the screen never writes it.

**Start fresh**:
The setup screen's way past a config file that won't load: once confirmed, the setup wizard runs and its Finish setup replaces the file. A file that loads by the time you finish is never replaced: Reload loads it instead.
_Avoid_: reset, overwrite

**Remote access**:
Opening the console from a device other than the Mac, without an SSH tunnel. It is off until you turn it on. The Mac's console can propose turning it on, but that waits as a pending remote change until the Mac confirms it.
_Avoid_: public mode, exposure, sharing

**LAN level**:
Remote access for devices on your own network: only private and link-local addresses get in, and only by the machine's LAN addresses and `.local` name.
_Avoid_: local mode, home mode

**Internet level**:
Remote access through a port you open on your router: any address can reach it, always over TLS and only by the hostname you set. A device signs in with a passkey, never the remote token.
_Avoid_: public mode, WAN mode

**Tunnel CA**:
The local certificate authority Code Factory makes for the Internet level behind a tunnel on the Mac: it signs that level's certificate and nothing else. The tunnel trusts it by its file (cloudflared's `caPool`), which a renewal never changes; it is never added to the Mac's keychain (ADR 0015).
_Avoid_: root certificate, self-signed certificate

**Relay level**:
Remote access through Code Factory's relay, with no port opened on the Mac: the Mac dials the relay tunnel out, and a device reaches the console at the relay hostname. The relay never decrypts: TLS ends on the Mac, whose key never leaves it. It needs a Code Factory Cloud account with the relay, and it and the Internet level are alternatives; the LAN level works beside it (ADR 0012).
_Avoid_: cloud mode, proxy, hosted mode

**Relay hostname**:
The hostname a device opens the console at, at the Relay level: assigned to the Code Factory Cloud account from its GitHub login when the account first gets the relay, and kept after a rename on GitHub. The Mac's certificate names it alone.
_Avoid_: public link, cloud URL, subdomain

**Relay tunnel**:
The connection the Mac dials out to the relay and keeps open at the Relay level. The relay opens one stream over it per device connection, naming the device's address in a PROXY header; that header is the only place the Mac takes a relay device's address from.
_Avoid_: proxy, VPN, reverse tunnel

**Code Factory Cloud**:
Code Factory's hosted service, and the account with it the Mac signs in to with GitHub: it holds the relay, cloud workers and what the account includes. Without signing in, the app never calls it.
_Avoid_: the cloud, SaaS, backend

**Remote token**:
The token a device signs in with at the LAN level, apart from the one the Mac's link carries. Rotating it signs out every device that used it; passkey sessions and wall displays stay.
_Avoid_: remote password, device key

**Wall display**:
A page that only shows what Code Factory is doing (what needs you, what is running and when it should finish, what failed, what is up next), for a screen that is always on, and the screen showing it. It has nothing to press, and works at the LAN level alone. The finish is the **finish estimate** over all repos, worked out by the Mac as the console's is, and shows only while jobs run that don't wait on you. The Mac's console can set one up on the screen of a worker that runs Raspberry Pi OS, as the worker's own user, and then repairs or removes it (ADR 0020). It shows every machine's resource use now, and on a worker's own screen a graph of that worker's last 30 minutes; the Mac knows which worker that is by the address the display asks from. It also shows what each cloud worker has used this month, in dollars, to anyone who can see the screen; never the account's total or spend cap. One choice covers every wall display: light, dark, or each as its device is. While the Mac is slow to answer, its last data stays up, with its age once that is over 15 seconds; after 75 seconds without an answer, a message that the Mac can't be reached takes over. That goes by the answers the display gets, not by whether the Mac counts as a **slow Mac**.
_Avoid_: dashboard, kiosk, status page, overview (a phone's tab and the desktop side panel's view, in the console)

**Night hours**:
The daily hours, by the Mac's clock, in which every wall display may be dimmed: one setting for all of them, off until the operator turns it on. Outside them a wall display is never dimmed, but for one that was as the Mac stopped answering: it stays so until the Mac answers.
_Avoid_: quiet hours, sleep schedule, dark mode

**Dimmed** (of a wall display):
Showing the same page darker, in night hours, once five minutes have passed with no activity. Activity is something starting to need you, or a job starting, finishing or failing; a job that only goes on running, or a wait that only goes on, isn't. The page is what darkens, not the screen's backlight.
_Avoid_: asleep, off, blanked (what the screen's own system does)

**Display token**:
The read-only token a wall display uses at the LAN level: one for every display, apart from the remote token, and none until the Mac confirms making it. It opens the wall display and nothing else. Replacing or revoking it ends every display and no console; rotating the remote token ends no display.
_Avoid_: remote token, kiosk token, API key

**Display link**:
The link a wall display is opened with: the Mac's LAN address and `/display`, with the display token in its fragment. Only a page of the Mac's own shows it, with its QR code.
_Avoid_: remote link, share link

**Passkey**:
A device's sign-in at the Internet level, bound to its hostname: added only through an enrollment link the Mac approves, and revoked from the Mac. The Mac approves it by matching its ID (8 hex characters), which the device shows once it has made the passkey, with the ID the menu bar, the notification and the CLI show beside the device's short name; one whose ID doesn't match is someone else's, and is denied. It requires user verification (a fingerprint, a face or a PIN), both when it is made and at every sign-in, so a security key with no PIN can't be one. Changing the hostname means enrolling again.
_Avoid_: credential, device key; security key for the passkey itself (a security key is a hardware key that can hold one)

**Enrollment link**:
A one-time link, shown as a QR code, that lets one device add a passkey: single-use, it lapses after a few minutes, and nothing is added until the Mac approves it outside the console (the menu bar app or the CLI), by matching the passkey's ID with the one the device shows. Whoever opens it first gets the waiting passkey, so a device that finds it already used tells you to deny what waits.
_Avoid_: invite link, pairing code

**Passkey session**:
What a passkey sign-in gives a device at the Internet level, for a fixed seven days. Sign out on the device ends it, Sign out its devices on this Mac's console ends every session of its passkey, and revoking its passkey ends it.
_Avoid_: login, remote session

**Push notifications**:
The Mac's notifications (a job or a blank Claude terminal needs you, a job failed, a device signed in) sent by web push to a device that turned them on: only a device signed in with a passkey at the Internet level, and only while its passkey stands. code-factory sends them itself, with no third-party service; the Mac's own notifications don't change.
_Avoid_: mobile notifications, alerts, phone push

**Remote listener**:
The second listener remote access opens, beside the loopback one: one port per level, its own guard, and only the page, its assets and the API behind it. Turning remote access off or changing its level never touches the loopback listener or running jobs.
_Avoid_: remote server, public port

**Pending remote change**:
A change to remote access proposed in the Mac's console that widens access. It waits for the Mac to confirm it outside the console, from the menu bar app or the CLI. One waits at a time, a newer one replaces it, and it lapses after a few minutes.
_Avoid_: draft, request, proposal

**Remote link**:
The link a remote device opens the console with: the Mac's LAN address with the remote token, or its Internet hostname alone (a passkey signs in there). Only the Mac's console shows it, with its QR code, and the menu bar app copies it.
_Avoid_: share link, invite link

**Resource use**:
Each machine's CPU and memory (this one's and each worker's), and each job's or blank terminal's share of them. The console shows it now (Overview, the machines' alone), and the wall display shows the machines' now, never a job's. Only the last 30 minutes of each worker's are kept, in memory, for the graph on a wall display on that worker.
_Avoid_: stats, metrics, load
