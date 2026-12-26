---
title: The queue
description: Where Code Factory's work comes from (specs and issue groups), how a queue item is claimed, how to steer it with labels and Skip, the triage queue, and the list of open pull requests.
---

Code Factory finds its work in your GitHub issues. Each repo you add has a **queue**: the work in it that's ready to
start, shown in the repo's card in the console's side panel (its **Repos** view). Code Factory reads every repo's queue from GitHub every few minutes
(every 3 by default), and again right after it changes something there. A repo you've just added shows in the console
at once, its card saying **Reading issues from GitHub…** until its queue has been read for the first time.

To read GitHub now, rather than wait for the next refresh, click the refresh icon at the top of the **Repos** view
(**Refresh from GitHub**). It runs a whole refresh: every repo's queue, triage queue and open pull requests are read again, pull requests
merged on GitHub are noticed, and Auto fills any free slots. The icon spins until that's done, and the cards then show
what it read. If a refresh is already under way, the click waits for it and the one after it rather than starting a
second. Hover over the icon to see when GitHub was last read, such as **Read from GitHub 2 min ago**, or
**Not read from GitHub yet** before the first read ends. A repo whose queue couldn't be read shows the error in its
card, as after any refresh.

![A repo's card: a filter box, then its queue's first 10 items, a spec and issue groups, each with Start and Skip, one marked waiting for a change, with Show all 12 under them; Held out opened, listing the issues held out and why; Skipped collapsed under its count; Triage opened under its All and Mine switch, each issue with Start triage; and Open pull requests opened under a switch of its own, each with its author, its marks for a draft or a fork, its checks and its review, one with Open its job, the others with Review and Review & fix, but the fork's with Review alone](../../../../assets/shots/queue.png)

## Queue items

Each entry in a queue is a **queue item**, and each queue item becomes one job when it starts. There are two kinds:
specs and issue groups. The specs come first, oldest first, then the issue groups.

What goes in the queue is decided by the repo's ready label (`ready-for-agent` unless you change it): an issue needs
it to go in a group, and a spec needs a sub-issue that has it. The spec itself doesn't need the label.
[Prepare your work](/docs/prepare-your-work/) goes from an idea to an issue that is ready.

### Specs

A **spec** is a larger piece of work written as one issue, with its steps (its **tickets**) as sub-issues. No label
makes an issue a spec: its sub-issues do. A spec is the lowest level of a tree of sub-issues that has sub-issues:

- An open issue is a spec when it has at least one open sub-issue, and none of those has open sub-issues of its own.
- An issue over specs (a PRD whose sub-issues are specs, say) is never picked itself, as a spec or in a group,
  whatever its labels. Its specs are picked one by one.
- A spec's open tickets belong to the spec: they never go in an issue group of their own. Neither does an issue
  that sits under an issue over specs.
- An issue whose sub-issues are all closed is a plain issue.

One job does the spec's tickets on one branch, and ends in one pull request. It builds only the tickets with the
ready label: one that still needs information (labelled `needs-info`, say) is left open for later, and so is the spec
until its last ticket is built. It also leaves out a ticket that waits on an open blocker outside the spec, and every
ticket that waits on one left out.

A spec is picked only when at least one of its tickets can start: the ticket has the ready label, none of its open
blockers is outside the spec, and each open blocker inside the spec can start itself. The spec's own ready label makes
no difference to that. Until a ticket can start, the spec is held, with why:

- "has no ticket labelled ready-for-agent" when the spec has the ready label but none of its open tickets does. A spec
  without the label and with no ready ticket isn't listed at all;
- "no ready ticket can start: …" when each ready ticket waits on a blocker, naming one, such as
  `no ready ticket can start: #110 is blocked by #106, outside the spec`. Tickets whose blockers form a cycle are
  held the same way.

Once the blocker closes, the spec is back in the queue.

A spec with the repo's triage label is neither queued nor held, even if it has the ready label too: it stays under
[Triage](#the-triage-queue) until you take the triage label off.

```
#7  PRD                         never picked
 ├─ #12 spec                    a spec item
 │    ├─ #89 ticket             held: a sub-issue of spec #12
 │    └─ #94 ticket             held: a sub-issue of spec #12
 └─ #18 spec                    a spec item
      └─ #129 ticket            held: a sub-issue of spec #18
```

Code Factory reads the sub-issues from GitHub with each refresh. When it can't (a token or GitHub version without
sub-issues), the card shows the error and nothing in that repo is picked, since nothing would say which issues are
specs.

#### A spec with no tickets yet

A spec you've written but not yet split into tickets has no sub-issues to tell it by, so Code Factory goes by its text.
A ready issue that never had a sub-issue, and whose body has both a **User Stories** and an **Implementation Decisions**
heading (as `/to-spec` writes them), goes in no issue group. It's listed under **Held out** as
`a spec with no tickets yet: split it with /to-tickets`, and an issue it blocks is held out too. The headings can be of
any level; ones inside a code block, a quote or an HTML comment don't count. A spec written without them is taken for a plain issue, so
leave the ready label off it until it has tickets.

Once it has a sub-issue, its tickets decide, as for any spec. If it's small enough to build whole, click
**Start anyway** on its row: one job builds it as an issue of its own. Auto never does that. While an open issue
blocks the spec, the row names that issue instead of offering the button.

#### Waiting for its tickets to settle

Tickets are usually created one at a time, so a spec's first ticket can be ready before the rest exist. Auto therefore
doesn't start a spec until 5 minutes after its newest open ticket was created on GitHub. Until then the spec stays in
the queue with a **waiting for its tickets to settle** badge, and Auto starts the items after it. **Start** by hand
doesn't wait. A collapsed repo's header counts such a spec apart from the ready ones.

### Issue groups

The repo's other ready issues are done in **issue groups**. A group starts from up to the repo's **issues per group** of
the oldest available issues (5 unless you change it) and adds what blocks them, up to twice that in all: 10 issues
with the default. One job does the whole group on one branch, and ends in
one pull request.

An issue's blockers are the issues GitHub lists as blocking it, and any issues of the same repo named on a
`Blocked by` line in its body (`Blocked by #12`). An issue goes in a group only with its open blockers, and only when
every one of them could be picked too. When one couldn't, the issue is **held out**: the card lists it under
**Held out** with why, such as `blocked by #31, which isn't labelled ready-for-agent`.

## A big queue

A repo's card splits into sections: **Queue**, **Held out**, **Skipped**, **Triage** (see
[The triage queue](#the-triage-queue)) and **Open pull requests** (see [Open pull requests](#open-pull-requests)). Each heading shows how many items it has, such as **Queue (240)**, and a click
on it opens or closes the section. The queue starts open, and the others start closed. The console keeps each section
open or closed until you reload the page.

- **The queue's head.** The queue shows its first 10 items: the ones Auto would start next. Past 10,
  **Show all 240** opens the whole queue, and **Show fewer** goes back to the first 10.
- **Scrolling.** A section taller than about half the window scrolls inside itself, so the sections under it stay in
  reach.
- **The filter.** With more than 10 items across the sections, the panel has a **Filter** box. Type an issue,
  spec or pull request number (`#123` or `123`) or part of a title, in any case. Every section then shows only what matches,
  and an issue group matches when any of its issues does. Each heading counts the matches out of its total, such as
  **Queue (3 of 240)**, and the queue shows every match, not only the first 10. Empty the box to go back.

Start, Skip and Unskip work the same on every row, however you reached it.

## What keeps an issue out

An open issue isn't picked, as a spec or in a group, when:

- it's a plain issue without the ready label, or a spec with no ticket that has it (the spec's own label doesn't
  matter);
- it's a spec with the triage label;
- it's claimed by a job already (it has the in-progress label);
- you skipped it;
- it has one of the repo's **Skip labels**, set in the repo's settings (`waiting`, say);
- the repo is set to **Only assigned to me**, and it isn't assigned to you (the account `gh` is signed in as);
- it's [a spec with no tickets yet](#a-spec-with-no-tickets-yet);
- one of its blockers is kept out for any of these reasons;
- for a spec, none of its ready tickets can start, since each waits on an open blocker outside the spec, or on a
  ticket that can't start ("no ready ticket can start: …", see [Specs](#specs)).

The labels' names are set per repo, in the repo's settings (the gear by its name): **Ready label**,
**In-progress label** and **Triage label**. When one of them isn't on GitHub yet, the card says so, with a **Create**
button. Nothing starts in a repo until its in-progress label exists.

## Starting: the claim

**Start** beside a queue item starts its job now. With **Auto** on, Code Factory starts queue items itself, from the
top of the queue, whenever the repo has a free slot and a machine can take the job (see
[Jobs and sessions](/docs/concepts/jobs/) and [Where jobs run](/docs/where-jobs-run/#which-jobs-run-on-a-worker)). While a machine's
memory pressure is critical, Auto starts nothing new on it (a
[memory pause](/docs/concepts/jobs/#why-isnt-anything-starting)); **Start** by hand still works.

Just before a job's session starts, Code Factory **claims** its queue item: it puts the in-progress label on each of
its issues and comments on each one with the job's name. The claim keeps any other job,
in any repo or on any Mac, from starting the same work, and tells anyone looking at the issue that a job has it. The
claim comes off, with a comment saying why, when the job is merged, stopped or fails, or when you end one with
[nothing to build](/docs/concepts/jobs/#nothing-to-build). A stuck merge keeps it, since its session waits for you.

### Waiting for a change

When a job's turn ends with no pull request, the job fails, and its session most likely couldn't build the item. Auto
then won't start that item again until something on it changes: a label (other than the in-progress label) or a
sub-issue on any of its issues, or a new comment there from a
[trusted author](/docs/concepts/jobs/#what-a-session-reads-from-an-issue). A comment from anyone else doesn't count, and
nor do the ones Code Factory posts when it claims, releases or closes an issue. Until then the item stays in the queue
with a **waiting for a change** badge. Hover over the badge (or tap it) to see why: it names that job, such as `storefront-issues-229`.

The same goes for an item whose job you ended with [nothing to build](/docs/concepts/jobs/#nothing-to-build), such as
with **End job**: it isn't a failed job, but another session would most likely find the same.

Two things lift the wait:

- **Start** by hand: the item runs now, and its new job takes the last one's place.
- **A change to the issue**: add a comment saying what to do differently (as a trusted author), or change a label, and
  Auto tries it again at its next pass.

A collapsed repo's header counts these items apart from the ready ones, such as **2 ready** and
**1 waiting for a change**, and the log says once, for each such job, that Auto waits on its item. After a restart,
Auto keeps waiting: it looks for a change from the first time it reads the item again.

## Steering the queue

- **Start** a queue item to have it done now, ahead of the rest. With more than one Claude account, **Start on**
  picks the account it runs on. With [workers](/docs/workers/), **Machine** picks the machine it runs on: Auto's pick
  until you pick another. Auto doesn't follow it (see [Start by hand](/docs/where-jobs-run/#start-by-hand)).
- **Skip** a queue item to hold it: it leaves the queue, and neither you nor Auto can start it, until you click
  **Unskip** under **Skipped** (open it from its heading). A skip is yours alone: it lives in Code Factory, not on
  GitHub, and lasts until you take it off. Skipping an issue group skips each of its issues, so the next read builds
  the groups from the issues left.
- **Labels** steer it from GitHub: take the ready label off an issue to keep it out (for a spec, off its tickets), add
  a skip label to hold it there for everyone, or link blockers to set the order work is done in.
- **Sessions at once**, in the repo's settings, sets how many of its jobs run together, across every machine; see
  [Jobs and sessions](/docs/concepts/jobs/).
- **Issues per group**, in the repo's settings, sets how many of the oldest ready issues an issue group starts from,
  1 to 10 (5 by default); a group holds at most twice that with their blockers. A change reads the queue again.
- **Where jobs run**, in the repo's settings once you have [workers](/docs/workers/), says where Auto starts its jobs.
  **The Mac only** is the default. **Workers first, then the Mac** puts each job on a ready worker with a free slot, and
  on this Mac only when no worker can take it. **Workers only** never uses this Mac: a job no worker can take waits in the
  queue, and the repo's card says why (see [Which jobs run on a worker](/docs/where-jobs-run/#which-jobs-run-on-a-worker)).

## The triage queue

The card's **Triage** section lists the issues that still wait for triage: every open issue with the repo's triage
label (`needs-triage` unless you change it in the repo's settings), oldest first, whatever other labels it has. An
issue also labelled ready or in progress, or a ticket under a spec, is listed too. A spec with the triage label stays
out of the queue; a plain issue with both the triage and ready labels can still go in a group. The section is read with
the queue, so an issue that loses the triage label leaves it at the next read.

At the top of the open section, **All** and **Mine** switch between every issue in the triage queue and yours. **Mine**
is each one that you opened or that is assigned to you; being mentioned on one doesn't count. You are the account `gh` is
signed in as on the Mac. While that account can't be read, no issue counts as yours. While **Mine** is on, the heading
counts yours out of them all, such as **Triage (2 of 14)**, and the panel's filter searches only yours. The switch starts
on **All**, and each browser remembers your choice for each repo. It is separate from the one on
[Open pull requests](#open-pull-requests), and has nothing to do with the repo's **Only assigned to me** setting, which
is about which issues jobs pick.

Each row links its issue on GitHub. **Start triage** opens a **triage terminal** for it: a Claude Code session in the
repo's folder, on the repo's account, whose first prompt is `/triage` and the issue's number. It is a
[terminal](/docs/concepts/terminals/#triage-terminals), not a job, so it holds no slot and claims nothing. While it is open the row
offers **Open its terminal** instead, so an issue has one at a time, and says **needs you** while a permission prompt or
a question there, in a dialog or at the end of Claude's last message, waits for your answer (see
[When a Claude terminal needs you](/docs/concepts/terminals/#when-a-claude-terminal-needs-you)). It stays open after the issue leaves the
triage queue, until you close it. While the queue can't be read from GitHub, the section still lists each issue whose
triage terminal is open, by number only, with **Open its terminal**, under **Mine** too.

`/triage` comes from the `mattpocock-skills` plugin, installed on this Mac in the repo's account (the Guide, under the
header's `?`, shows which accounts have it). On a [worker](/docs/workers/), Code Factory brings that plugin along. If the
account doesn't have it on this Mac, **Start triage** on a worker is refused and says to install it, unless the worker's
own account has it.

Auto never starts triage, and the triage queue isn't work left: it doesn't change a repo's finish estimate. On a
remote device, **Start triage** and **Open its terminal** show only where the live terminal is allowed (see
[Remote access](/docs/remote-access/)); the rows and links show either way.

## Open pull requests

The card's **Open pull requests** section lists every pull request open on GitHub in the repo, newest first, whoever
opened it: yours, your teammates', drafts, and those from forks, bots and Code Factory's own jobs. It starts closed, with
its count in the heading, and isn't there when the repo has none.

At the top of the open section, **All** and **Mine** switch between every open pull request and yours. **Mine** is each
one that you opened (your jobs' pull requests are among them, since jobs act as you), that is assigned to you, or whose
review is requested from you, by name or through a team you're in. You are the account `gh` is signed in as on the Mac.
When that sign-in can't read your teams, a review requested only from a team isn't counted, and the rest still are.
While **Mine** is on, the heading counts yours out of them all, such as **Open pull requests (2 of 14)**, and the
panel's filter searches only yours. The switch starts on **All**, and each browser remembers your choice for each repo.
It has nothing to do with the repo's **Only assigned to me** setting, which is about which issues jobs pick.

Each row has the pull request's number, which links to it on GitHub, its title and its author, then a mark for each of
these that applies:

- **draft**, or **fork** when its branch is in someone's fork rather than in the repo;
- **checks passing**, **checks failing** or **checks running**. With no checks, there is no mark;
- **approved** or **changes requested**. With no such review yet, there is no mark.

**Review** opens a [review terminal](/docs/concepts/terminals/#review-terminals): a Claude Code session on the pull request's
own branch that starts by reviewing it, and changes, pushes and posts nothing. **Review & fix** opens the same
terminal, but its session also fixes what it finds and pushes the fixes to the pull request's branch, whoever opened it. While it is open the row has **Open its
terminal** instead of both, and says **needs you** while it waits for your answer. A fork's row has only **Review**, which reads its diff with [nothing of it checked out](/docs/concepts/terminals/#a-pull-request-from-a-fork). While a running
job has the pull request, its row has **Open its job** instead, which opens the job's window.

The list is read with the queue, every few minutes and when you click **Refresh from GitHub**, so a merged or closed
pull request leaves it at the next read. The two don't depend on each other: when the pull requests can't be read, only
that section says so, and the queue, triage and Auto carry on; when the queue can't be read, the pull requests still
show. While the list can't be read, it still has each pull request whose review terminal is open, by number only,
under **Mine** too.

On a remote device, **Review**, **Review & fix** and **Open its terminal** show only where the live terminal is allowed (see
[Remote access](/docs/remote-access/)).

The list changes nothing on GitHub, and Auto never starts anything from it. Open pull requests aren't work left: they don't change a repo's
finish estimate.
