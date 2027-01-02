---
title: Prepare your work
searchTitle: Write GitHub issues and specs that Code Factory can build
description: "Get issues ready for Code Factory to build: set up a repo and its labels, write specs and tickets, and triage, with or without the recommended plugin."
---

Code Factory builds issues that are already written and labelled ready on GitHub. Writing them is your part, and the
workflow recommended for it uses [Matt Pocock's skills](https://github.com/mattpocock/skills), a Claude Code plugin
named `mattpocock-skills`. The plugin isn't a requirement: jobs build with Code Factory's own skills, and you can
[prepare issues your own way](#without-the-plugin).

The console's **getting-started guide** (the **?** icon at the top) has the same steps, with a checklist of what each
account and repo still needs.

## Install the plugin

Install it once in each Claude account you use. For the default account, start Claude Code in a terminal:

```sh
claude
```

Then type these two commands in it:

```
/plugin marketplace add mattpocock/skills
/plugin install mattpocock-skills@mattpocock
```

For a [named account](/docs/concepts/accounts-and-usage/#accounts), start Claude Code with that account's config folder,
then type the same two commands:

```sh
CLAUDE_CONFIG_DIR=~/.claude-work claude
```

You don't install it on a [worker](/docs/workers/): Code Factory
[brings this Mac's copy along](/docs/where-jobs-run/#jobs-on-a-worker).

## Add a repo

Click **Add repo** in the console, under the repo cards in the side panel's [**Repos**
view](/docs/using-the-console/#the-side-panel) or in **Settings › Repos**, and pick the repo under **GitHub name**. The
list has the repos `gh`'s sign-in on the Mac can push to: your own, your organizations' and those you collaborate on,
the last pushed to first. Type to search it. Archived repos are left out, and those you've added are marked.

You can also type any repo's `owner/name`, or paste a link to it or its HTTPS or SSH clone address. That works while the
list loads too, or when it can't be read; the console then shows what `gh` said.

You don't need a checkout of the repo. Code Factory makes [a clone of its own](/docs/reference/#a-repo-with-no-folder)
when a job or terminal on the Mac first needs one.

The repo is checked on GitHub with `gh`'s sign-in on the Mac. It isn't added if the sign-in can't see it or push to it, if
it is archived, or if GitHub can't be reached; the console says which.

You can add a repo this way from another device too, if [the live terminal is allowed
there](/docs/remote-access/#what-a-remote-device-can-and-cant-do).

To have jobs work from a checkout you already have, tick **Use a folder I already have**, which only the console on the Mac
has, and give its folder instead. The repo is then the one its GitHub remote names. You can [switch later](/docs/reference/#switch-between-a-folder-and-a-clone).

## Set up a repo

In each repo, start Claude Code and run the command below: in the repo's folder, or, for a repo that uses
[a clone Code Factory makes](/docs/reference/#a-repo-with-no-folder), in a [Claude
terminal](/docs/concepts/terminals/#blank-terminals) you open with **Claude** in the repo's card.

```
/setup-matt-pocock-skills
```

It asks where the repo's issues live and what its labels are called. Choose the **GitHub** issue tracker and the
**default triage labels**. It writes the answers to `docs/agents/` in the repo, and points to them from its `CLAUDE.md` or
`AGENTS.md`. Commit those files on the repo's default branch and push them: a job reads them too, and
[its branch starts from there](/docs/concepts/jobs/#where-a-branch-starts).

The guide looks for the files in the repo's folder on this Mac: after you merge them on GitHub, pull there to see the repo
ticked. In a clone Code Factory made, it looks at the default branch as last pushed or fetched there: files merged on GitHub
show once the next job or terminal starts in the repo on this Mac. While there is no clone on this Mac, it looks at the
default branch on GitHub.

If the repo's full test suite is slow, say in its `CLAUDE.md` how to run only the tests a change affects. A job then runs
those while it builds, and the full suite once before it opens the pull request. Without that, it runs the repo's check
and test commands in full each time.

## The labels

Code Factory reads five labels in each repo:

| Label | What it does | Setting |
| --- | --- | --- |
| `ready-for-agent` | Marks an issue or a ticket ready to build. | **Ready label** |
| `in-progress` | Marks what a job has claimed. Code Factory puts it on and takes it off. Nothing starts in the repo until this label exists. | **In-progress label** |
| `needs-triage` | Lists an issue under **Triage**, and keeps a spec out of the queue. A plain issue that also has the ready label can still be built. | **Triage label** |
| `ready-for-human` | Marks what a person has to do, and lists it under **Human**. No job starts on it, even with the ready label. | **Human label** |
| `waiting` | Marks what waits for something outside the repo's issues, such as a launch, and lists it under **Waiting**. No job starts on it, even with the ready label. | **Waiting label** |

When one of the first three isn't on GitHub yet, the guide and the repo's card each offer a **Create** button for it. The
other two are yours to create if you want them. To use other names, change them in the repo's settings (the gear by its name), and in `docs/agents/triage-labels.md` for the
skills.

The human and waiting labels hold back a plain issue, a whole spec or one ticket of a spec, and
[whatever it blocks](/docs/concepts/queue/#human-and-waiting-issues). When an issue waits for another issue in the repo,
link that one as its blocker instead.

The skills have two more: `needs-info` (waiting for the reporter) and `wontfix`. Code Factory doesn't read these. A plain
issue or a ticket with one of them isn't built, because it doesn't have the ready label. On a spec they hold nothing back:
it is picked by its tickets' labels.

To hold ready issues or a spec back with another label of your own, such as `blocked`, add it to **Skip labels** in the
repo's settings.
[Steering the queue](/docs/concepts/queue/#steering-the-queue) has the other ways to choose what runs.

## From an idea to a spec and its tickets

For a feature, or anything too big for one issue, write a **spec** and split it into **tickets**. Start Claude Code in
the repo, as for its setup above, and run these three in the same session, since each builds on the conversation so far:

1. **Shape the idea.** Run `/grill-with-docs` and describe what you want. It interviews you about the plan, and records
   what you decide in the repo's `GLOSSARY.md` and ADRs (short notes on decisions).
2. **Write the spec.** `/to-spec` turns the conversation into a spec and publishes it as an issue labelled
   `ready-for-agent`. Code Factory holds it out of the queue while it has
   [no tickets yet](/docs/concepts/queue/#a-spec-with-no-tickets-yet).
3. **Split it into tickets.** Run `/to-tickets` with the spec's number, such as `/to-tickets 42`. It proposes the tickets
   and which ones block which, and once you agree, publishes them as sub-issues of the spec labelled `ready-for-agent`.

The spec is then in the repo's queue. One job builds its tickets, in the order their blockers set, and ends in one pull
request. Auto waits [a few minutes](/docs/concepts/queue/#waiting-for-its-tickets-to-settle) after the newest ticket
before it starts the spec.

## Small issues and bugs

A bug or a small change doesn't need a spec. Give the issue the `needs-triage` label, and it shows under **Triage** in the
repo's card. Click **Start triage** there, or run `/triage` with its number in Claude Code in the repo:

```
/triage 57
```

It checks the claim against the code, asks you what isn't clear, and recommends what to do. When the issue is ready to
build, it writes a brief as a comment and moves the issue to `ready-for-agent`. Code Factory then builds it in an
[issue group](/docs/concepts/queue/#issue-groups), with other ready issues.

Tickets from `/to-tickets` are ready as they are, so don't triage them. See
[The triage queue](/docs/concepts/queue/#the-triage-queue) for more on that list.

## Without the plugin

Code Factory looks only at what is on GitHub, not at how it was written.

**An issue** is picked when it:

- is open and has the ready label;
- has no open blocker that couldn't be picked itself. A blocker is one you link on GitHub, or name on a `Blocked by #12` line in the
  issue's text;
- isn't [kept out](/docs/concepts/queue/#what-keeps-an-issue-out) another way, such as by the human or waiting label or a skip label.

**A spec** is an open issue with its tickets as GitHub sub-issues. No label makes it a spec, and it doesn't need the ready
label itself:

- Put the ready label on each ticket to build. The spec is picked once
  [one of them can start](/docs/concepts/queue/#specs).
- Link the tickets that wait on others as blocked by them.
- Take the triage, human and waiting labels off the spec, if it has them.
- Until it has tickets, leave the ready label off, or it may be built as a plain issue.

**The text** is what the job builds from, so say what should change and how to tell that it's done. It has to come from
someone trusted: the repo's owner, a member of its organization or a collaborator. When someone else opened the issue,
write the brief yourself in a comment; without one, the session
[leaves the issue out](/docs/concepts/jobs/#what-a-session-reads-from-an-issue).

## Next

With something in the repo's queue, on its card in **Repos**, click **Start** on it, or turn on **Auto**. [The
queue](/docs/concepts/queue/) says what runs first, and [Jobs and sessions](/docs/concepts/jobs/) what happens then.
