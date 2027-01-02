---
title: The queue
searchTitle: How Code Factory queues your GitHub issues and specs
description: How specs and groups of GitHub issues become Code Factory's work, what keeps an issue out, and how to steer the queue, triage issues, and see human and waiting issues and open pull requests.
---

Code Factory finds its work in your GitHub issues. Each repo you add has a **queue**: the work in it that's ready to
start, shown in the repo's card in the console's side panel (its **Repos** view).

Code Factory reads every repo from GitHub every few minutes (every 3 by default), and again right after it changes
something there. To read GitHub now, click the refresh icon at the top of the **Repos** view (**Refresh from GitHub**).
It reads every repo's queue, triage queue and open pull requests, checks which account `gh` is signed in as, notices
pull requests merged on GitHub, and has Auto fill any free slots. The icon spins until that's done. Hover over it to see
when GitHub was last read, such as **Read from GitHub 2 min ago**.

A repo you've just added says **Reading issues from GitHub…** until its queue has been read for the first time. A repo
whose queue couldn't be read shows the error in its card, except while
[GitHub is limiting requests](/docs/faq/#github-is-limiting-requests).

![A repo's card: a filter box, then its queue's first 10 items, a spec and issue groups, each with Start and Skip, one marked waiting for a change, with Show all 12 under them; Held out opened, listing the issues held out and why; Skipped collapsed under its count; Triage opened under its All and Mine switch, each issue with Start triage; Human and Waiting opened under switches of their own, each issue with Explain; and Open pull requests opened under a switch of its own, each with its author, its marks for a draft or a fork, its checks and its review, one with the window icon that opens its job, the others with Review and Review & fix, but the fork's with Review alone](../../../../assets/shots/queue.png)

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

```
#7  PRD                         never picked
 ├─ #12 spec                    a spec item
 │    ├─ #89 ticket             held: a sub-issue of spec #12
 │    └─ #94 ticket             held: a sub-issue of spec #12
 └─ #18 spec                    a spec item
      └─ #129 ticket            held: a sub-issue of spec #18
```

When Code Factory can't read the sub-issues from GitHub (a token or GitHub version without them), the card shows the
error and nothing in that repo is picked, since nothing would say which issues are specs.

**What a job builds.** One job does the spec's tickets on one branch, and ends in one pull request. It builds only the
tickets with the ready label: one that still needs information (labelled `needs-info`, say) is left open for later, and
so is the spec until its last ticket is built. It also leaves out a ticket with the repo's
[human or waiting label](#human-and-waiting-issues), one that waits on an open blocker outside the
spec, and every ticket that waits on one left out.

**When a spec is picked.** At least one of its tickets must be able to start: the ticket has the ready label and neither
the human nor the waiting label, none of its open blockers is outside the spec, and each open blocker inside the spec can start itself. Until then the spec is held,
with why:

- "has no ticket labelled ready-for-agent" when the spec has the ready label but none of its open tickets does. A spec
  without the label and with no ready ticket isn't listed at all;
- "no ready ticket can start: …" when each ready ticket waits on a blocker or has the human or waiting label, naming one, such as
  `no ready ticket can start: #110 is blocked by #106, outside the spec`. Tickets whose blockers form a cycle are
  held the same way.

Once the blocker closes, or the label is taken off, the spec is back in the queue.

**A spec with the repo's triage label** is neither queued nor held, even if it has the ready label too: it stays under
[Triage](#the-triage-queue) until you take the triage label off.

#### A spec with no tickets yet

A spec you've written but not yet split into tickets has no sub-issues to tell it by, so Code Factory goes by its text.
A ready issue that never had a sub-issue, and whose body has both a **User Stories** and an **Implementation Decisions**
heading (as `/to-spec` writes them), goes in no issue group. It's listed under **Held out** as
`a spec with no tickets yet: split it with /to-tickets`, and an issue it blocks is held out too.

The headings can be of any level; ones inside a code block, a quote or an HTML comment don't count. A spec written
without them is taken for a plain issue, so leave the ready label off it until it has tickets.

Once it has a sub-issue, its tickets decide, as for any spec. If it's small enough to build whole, click
**Start anyway** on its row: one job builds it as an issue of its own. Auto never does that. While an open issue
blocks the spec, the row names that issue instead of offering the button.

#### Waiting for its tickets to settle

Tickets are usually created one at a time, so a spec's first ticket can be ready before the rest exist. Auto therefore
doesn't start a spec until 5 minutes after its newest open ticket was created on GitHub. Until then the spec stays in
the queue with a **waiting for its tickets to settle** badge, and Auto starts the items after it. **Start** by hand
doesn't wait. A collapsed repo's header counts such a spec apart from the ready ones.

### Issue groups

The repo's other ready issues are done in **issue groups**. One job does the whole group on one branch, and ends in one
pull request.

A group starts from up to the repo's **issues per group** of the oldest available issues (5 unless you change it) and
adds what blocks them, up to twice that in all: 10 issues with the default.

An issue's blockers are the issues GitHub lists as blocking it, and any issues of the same repo named on a
`Blocked by` line in its body (`Blocked by #12`). An issue goes in a group only with its open blockers, and only when
every one of them could be picked too. When one couldn't, the issue is **held out**: the card lists it under
**Held out** with why, such as `blocked by #31, which isn't labelled ready-for-agent`.

## A big queue

A repo's card splits into sections: **Queue**, **Held out**, **Skipped**, [**Triage**](#the-triage-queue),
[**Human** and **Waiting**](#the-human-and-waiting-sections), and [**Open pull requests**](#open-pull-requests). Each heading shows how many items it has, such as **Queue (240)**, and a
click on it opens or closes the section. The queue starts open and the others closed, and the console keeps each as you
left it until you reload the page.

- **The queue's head.** The queue shows its first 10 items: the ones Auto would start next. Past 10,
  **Show all 240** opens the whole queue, and **Show fewer** goes back to the first 10.
- **Scrolling.** A long section scrolls inside itself, so the sections under it stay in reach.
- **The filter.** With more than 10 items across the sections, the panel has a **Filter** box. Type an issue,
  spec or pull request number (`#123` or `123`) or part of a title, in any case. Every section then shows only what
  matches, the whole queue included, and an issue group matches when any of its issues does. Each heading counts the
  matches out of its total, such as **Queue (3 of 240)**. Empty the box to go back.

### All and Mine

The **Triage**, **Human**, **Waiting** and **Open pull requests** sections each have a switch of their own at the top,
between **All** and **Mine**:

- In **Triage**, **Human** and **Waiting**, **Mine** is each issue that you opened or that is assigned to you. Being
  mentioned on one doesn't count.
- In **Open pull requests**, **Mine** is each one that you opened (your jobs' pull requests are among them, since jobs act
  as you), that is assigned to you, or whose review is requested from you, by name or through a team you're in. When your
  `gh` sign-in can't read your teams, a review requested only from a team isn't counted.

You are the account `gh` is signed in as on the Mac. Code Factory remembers it and checks it again every hour, so after
signing `gh` in as another account, click **Refresh from GitHub** to have **Mine** and **Only assigned to me** go by the new
one at once. When a check fails because GitHub doesn't answer, the last account known still counts. While none is known, no
issue counts as yours.

While **Mine** is on, the heading counts yours out of them all, such as **Triage (2 of 14)**, and the filter searches
only yours. Each switch starts on **All**, and each browser remembers your choice for each repo. None has anything to
do with the repo's **Only assigned to me** setting, which is about which issues jobs pick, and has **Start triage**
[assign you an issue that is nobody's](/docs/concepts/terminals/#triage-terminals).

## What keeps an issue out

An open issue isn't picked, as a spec or in a group, when:

- it's a plain issue without the ready label, or a spec with no ticket that has it (the spec's own label doesn't
  matter);
- it's a spec with the triage label;
- it has the repo's [human or waiting label](#human-and-waiting-issues), as a plain issue, a spec or a ticket;
- it's claimed by a job already (it has the in-progress label);
- you skipped it;
- it has one of the repo's **Skip labels**, set in the repo's settings (`blocked`, say);
- the repo is set to **Only assigned to me**, and it isn't assigned to you (the account `gh` is signed in as);
- it's [a spec with no tickets yet](#a-spec-with-no-tickets-yet);
- one of its blockers is kept out for any of these reasons;
- for a spec, none of its ready tickets can start, since each has the human or waiting label, or
  waits on an open blocker outside the spec or on a ticket that can't start ("no ready ticket can start: …", see [Specs](#specs)).

The labels' names are set per repo, in the repo's settings (the gear by its name): **Ready label**,
**In-progress label**, **Triage label**, **Human label** and **Waiting label**. When one of the first three isn't on
GitHub yet, the card says so, with a **Create** button. Nothing starts in a repo until its in-progress label exists.

### Human and waiting issues

Some issues aren't for a job. The **human label** (`ready-for-human`) marks what a person has to do, and the **waiting
label** (`waiting`) what waits for something outside the repo's issues, such as a launch. Nothing with either is picked,
even with the ready label on. The repo's card lists them in
[sections of their own](#the-human-and-waiting-sections), and not under **Held out**. A spec is held back whole. A ticket is left out of its spec's job, with the tickets that wait on
it, and the rest of the spec is still built.

An issue that one of them blocks is held out, and the reason names the label, such as
`blocked by #31, which has the human label ready-for-human`. A job that is already running carries on when its issue gets
one of the labels.

A repo with neither label needs no setup: Code Factory doesn't ask for them. Neither can have the same name as the repo's
ready or in-progress label, or as the other, and the settings refuse one that does.

## Starting: the claim

**Start** beside a queue item starts its job now. With **Auto** on, Code Factory starts queue items itself, from the
top of the queue, whenever the repo has a [free slot](/docs/concepts/jobs/#slots-how-many-run-at-once) and a machine
[can take the job](/docs/where-jobs-run/#where-auto-puts-a-job).
[Why isn't anything starting?](/docs/concepts/jobs/#why-isnt-anything-starting) lists what holds Auto back.

Just before a job's session starts, Code Factory **claims** its queue item: it puts the in-progress label on each of
its issues and comments on each one with the job's name. The claim keeps any other job, in any repo or on any Mac, from
starting the same work, and tells anyone looking at the issue that a job has it.

The claim comes off, with a comment saying why, when the job is merged, stopped or fails, or when you end one with
[nothing to build](/docs/concepts/jobs/#nothing-to-build). A stuck merge keeps it, since its session waits for you.

A claim also sets each issue's status on GitHub to **In progress**, so that the issue and your repository boards show
what is happening. When the claim comes off an issue that is still open, its status goes back to **Todo**, unless
someone has moved it to a status other than In progress or In review. Neither changes the
status of an issue whose pull request merged in the last 10 minutes, since GitHub is about to close it. If your repository doesn't close issues when their pull
request merges, close it or change its status yourself. **In review** is GitHub's own, set when a pull request is linked.
The status is only for show: Code Factory never reads it to choose work, which goes by the labels. If GitHub can't set
it, the job goes on as usual.

### Waiting for a change

When a job's work ends with no pull request, another session would most likely end the same way. So Auto doesn't start
that item again until something on it changes, and starts the items after it. The same goes for an item whose job you
ended with [nothing to build](/docs/concepts/jobs/#nothing-to-build), such as with **End job**.

Until then the item stays in the queue with a **waiting for a change** badge. Hover over the badge (or tap it) to see
why: it names that job, such as `storefront-issues-229`. A collapsed repo's header counts these items apart from the
ready ones, such as **2 ready** and **1 waiting for a change**.

These lift the wait:

- **Start** by hand: the item runs now, and its new job takes the last one's place.
- **A change to one of its issues**: a label (other than the in-progress label), a sub-issue, or a new comment from a
  [trusted author](/docs/concepts/jobs/#what-a-session-reads-from-an-issue), saying what to do differently, say. Auto
  tries the item again at its next pass. A comment from anyone else doesn't count, nor do the ones Code Factory posts.
- **A blocker that closes**, for a spec that was held out, right after its job failed, because one of its ready tickets
  waits on a blocker outside the spec: it is started again as soon as it is back in the queue. A spec out for any other
  reason (its tickets' blockers form a cycle, it is still claimed, or skipped) waits for a change.

After a restart, Auto keeps waiting: it looks for a change from the first time it reads the item again.

## Steering the queue

- **Start** a queue item to have it done now, ahead of the rest. With more than one Claude account, **Account**
  [picks the account](/docs/concepts/accounts-and-usage/#which-account-a-job-runs-on). With [workers](/docs/workers/),
  **By hand on** [picks the machine](/docs/where-jobs-run/#start-by-hand); Auto doesn't follow it.
- **Skip** a queue item to hold it: it leaves the queue, and neither you nor Auto can start it, until you click
  **Unskip** under **Skipped** (open it from its heading). A skip is yours alone: it lives in Code Factory, not on
  GitHub, and lasts until you take it off. Skipping an issue group skips each of its issues, so the next read builds
  the groups from the issues left.
- **Labels** steer it from GitHub: take the ready label off an issue to keep it out (for a spec, off its tickets), add
  the waiting label or a skip label to hold it there for everyone, or link blockers to set the order work is done in.

And in the repo's settings:

- **Sessions at once** sets how many of its jobs [run together](/docs/concepts/jobs/#slots-how-many-run-at-once), across
  every machine.
- **Issues per group** sets how many of the oldest ready issues an [issue group](#issue-groups) starts from, 1 to 10 (5 by
  default). A change reads the queue again.
- **Where jobs run**, once you have [workers](/docs/workers/), says which kinds of machine Auto starts its jobs on, and in
  what order (see [Which jobs run on a worker](/docs/where-jobs-run/#which-jobs-run-on-a-worker)). The repo's card shows the order.

## The triage queue

The card's **Triage** section lists the issues that still wait for triage: every open issue with the repo's triage
label (`needs-triage` unless you change it in the repo's settings), oldest first, whatever other labels it has. An
issue also labelled ready or in progress, or a ticket under a spec, is listed too. A spec with the triage label stays
out of the queue; a plain issue with both the triage and ready labels can still go in a group. An issue that loses the
triage label leaves the section at the next read. [**All** and **Mine**](#all-and-mine) switch between every issue and
yours.

Each row links its issue on GitHub. **Start triage** opens a
[triage terminal](/docs/concepts/terminals/#triage-terminals) for it: a Claude Code session, on the repo's account, that
starts with `/triage` and the issue's number. It isn't a job, so it holds no slot and claims nothing. While it is open the
row has a window icon, **Open its terminal**, instead (as it has while the issue's
[explain terminal](/docs/concepts/terminals/#explain-terminals) is open), and says **needs you** while it
[waits for your answer](/docs/concepts/terminals/#when-a-claude-terminal-needs-you). It stays open after the issue leaves
the triage queue, until you close it. While the card shows an error in place of the queue, the section still lists each
issue whose triage terminal is open, by number only, under **Mine** too.

`/triage` comes from the `mattpocock-skills` plugin, [installed](/docs/prepare-your-work/#install-the-plugin) on this Mac
in the repo's account (the Guide, under the header's `?`, shows which accounts have it). On a [worker](/docs/workers/), Code
Factory brings that plugin along. If the account doesn't have it on this Mac, **Start triage** on a worker is refused and
says to install it, unless the worker's own account has it.

Auto never starts triage, and the triage queue isn't work left: it doesn't change a repo's finish estimate. On a
remote device, **Start triage** and **Open its terminal** show only where the live terminal is
[allowed](/docs/remote-access/#what-a-remote-device-can-and-cant-do); the rows and links show either way.

## The Human and Waiting sections

The card's **Human** section lists the repo's [human issues](#human-and-waiting-issues), what only a person can do, and
its **Waiting** section the waiting ones. Each has every open issue with its label, oldest first, whatever other labels it
has, specs and their tickets too. An issue with both labels is under **Waiting** alone. One that also has the triage label is under
**Triage** as well. A section with no issues isn't there.

Each row links its issue on GitHub, and [**All** and **Mine**](#all-and-mine) switch between every issue and yours. An issue
leaves its section at the next read after its label comes off. Neither list is work left: they don't change a repo's
finish estimate. [**Overview**](/docs/using-the-console/#the-overview-tab) lists the human issues of every repo together.

**Explain** on a row opens an [explain terminal](/docs/concepts/terminals/#explain-terminals): a Claude Code session, on the
repo's account, that says what you have to do, or what the issue waits for and whether that has happened. It changes nothing
until you ask, holds no slot and claims nothing. While it is open the row has a window icon, **Open its terminal**, instead,
and says **needs you** while it [waits for your answer](/docs/concepts/terminals/#when-a-claude-terminal-needs-you). So does a
row whose issue has a [triage terminal](#the-triage-queue) open: an issue has one of the two at a time. While the card shows
an error in place of the queue, each section still lists the issues whose explain terminal was opened from it, by number
only, under **Mine** too.

On a remote device, the lists and links always show, **Explain** and **Open its terminal** only where the live terminal is
[allowed](/docs/remote-access/#what-a-remote-device-can-and-cant-do).

## Open pull requests

The card's **Open pull requests** section lists every pull request open on GitHub in the repo, newest first, whoever
opened it: yours, your teammates', drafts, and those from forks, bots and Code Factory's own jobs. It isn't there when the
repo has none. [**All** and **Mine**](#all-and-mine) switch between every one and yours.

Each row has the pull request's number, which links to it on GitHub, its title and its author, then a mark for each of
these that applies:

- **draft**, or **fork** when its branch is in someone's fork rather than in the repo;
- **checks passing**, **checks failing** or **checks running**. With no checks, there is no mark;
- **approved** or **changes requested**. With no such review yet, there is no mark.

Its buttons open the pull request in the console:

- **Review** opens a [review terminal](/docs/concepts/terminals/#review-terminals): a Claude Code session that reviews it,
  and changes, pushes and posts nothing.
- **Review & fix** opens the same terminal, but its session also fixes what it finds and pushes the fixes to the pull
  request's branch, whoever opened it. A [fork's](/docs/concepts/terminals/#a-pull-request-from-a-fork) row doesn't have
  it.
- **Open its terminal**, a window icon, replaces both while a review terminal is open. The row says **needs you** while it waits for your
  answer.
- **Open its job**, the same icon, replaces them while a running job has the pull request, and opens the job's window.

On a remote device, they show only where the live terminal is
[allowed](/docs/remote-access/#what-a-remote-device-can-and-cant-do), except **Open its job**.

A merged or closed pull request leaves the list at the next read. When the pull requests can't be read, only that section
says so, and the queue, triage and Auto carry on; when the queue can't be read, the pull requests still show. While the
list can't be read, it still has each pull request whose review terminal is open, by number only, under **Mine** too. When
the reason is that [GitHub is limiting requests](/docs/faq/#github-is-limiting-requests), that holds for the whole card.

The list changes nothing on GitHub, and Auto never starts anything from it. Open pull requests aren't work left: they
don't change a repo's finish estimate.
