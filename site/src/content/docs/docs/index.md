---
title: Overview
searchTitle: "Code Factory docs: the main ideas and where to start"
description: What Code Factory does, its main ideas (the queue, jobs, sessions, the merge gate and workers) in a sentence each, and where to find each task in these docs.
---

Code Factory is a Mac app for developers who use Claude Code on GitHub repos. It finds the issues you've labelled
ready, builds them in Claude Code sessions, each on a branch of its own, and opens the pull requests. You watch it all in
the **console**, a page in your browser: answer a session when it needs you, and merge what it finishes, or let Code
Factory merge it.

![The Code Factory console: a chip in the header that says one job needs you, a repo's queue with Start and Skip on each item, and three jobs' sessions running in windows](../../../assets/shots/console-busy.png)

## The main ideas

- A repo's **queue** is its ready work, the specs and issue groups waiting to be started, by you or by **Auto**
  ([The queue](/docs/concepts/queue/)).
- A **job** is one item from the queue, from the moment it starts until its pull request is merged or you stop it
  ([Jobs and sessions](/docs/concepts/jobs/)).
- A **session** is the one Claude Code session that runs a job, from its first prompt through its merge
  ([Sessions](/docs/concepts/jobs/#sessions)).
- The **merge gate** is what a pull request must pass before Code Factory merges it: green checks, every review
  finding fixed or answered, and no Claude review still on its way ([The merge gate](/docs/concepts/merging/#the-merge-gate)).
- A **worker** is another machine, a Mac or a Linux one, that runs sessions for your Mac; you don't need one to start
  ([Workers](/docs/workers/)).

## Find what you need

### Start

- [Decide whether it is for you](/docs/faq/#about-code-factory): where it runs, where your code goes and what it needs.
- [Install Code Factory](/docs/install/) and add your first repo.
- [Prepare your work](/docs/prepare-your-work/), from an idea to an issue that is ready to build.
- [See what gets an issue into the queue](/docs/concepts/queue/#queue-items), and
  [what keeps one out](/docs/concepts/queue/#what-keeps-an-issue-out).

### Run jobs

- [Find your way around the console](/docs/using-the-console/), its side panel and windows.
- [Choose what runs next](/docs/concepts/queue/#steering-the-queue), or hold something back.
- [Run more jobs at once](/docs/concepts/jobs/#slots-how-many-run-at-once).
- [Find out why nothing is starting](/docs/concepts/jobs/#why-isnt-anything-starting).
- [Choose whether merges wait for your click](/docs/concepts/merging/#ask-or-auto).
- [Use more than one Claude account](/docs/concepts/accounts-and-usage/), and have Auto pause before one runs out.

### Terminals, triage and review

- [Open a shell or a Claude session](/docs/concepts/terminals/) in a repo yourself.
- [Triage new issues](/docs/concepts/queue/#the-triage-queue).
- [Have an issue that only you can do, or that waits, explained](/docs/concepts/terminals/#explain-terminals).
- [Review an open pull request](/docs/concepts/terminals/#review-terminals), a teammate's too.

### Use other devices and machines

- [Open the console from a phone or another computer](/docs/remote-access/).
- [Open it from anywhere without forwarding a port](/docs/cloudflare-tunnel/), through a Cloudflare Tunnel.
- [Set the console up on a phone](/docs/using-the-console/#on-a-phone).
- [Get push notifications on a phone](/docs/using-the-console/#push-notifications).
- [Show what's running on a wall display](/docs/wall-display/).
- [Decide whether you want a worker](/docs/workers/), and [run jobs on another machine](/docs/add-a-worker/).
- [Choose which jobs run where](/docs/where-jobs-run/).
- [Decide what a worker's sign-ins can reach](/docs/worker-sign-ins/).
- [Fix a worker that takes no jobs](/docs/worker-troubleshooting/), or can't be reached.
- [Use a Fly Sprite as a worker](/docs/fly-sprites/).
- [See what Code Factory Cloud adds](/docs/code-factory-cloud/), which is paid: a relay for remote access, and workers it
  runs for you, with [a guide to setting one up](/docs/set-up-a-cloud-worker/).

### Keep it running

- [Update or uninstall Code Factory](/docs/updating/).
- [Look up a command, a flag or a setting](/docs/reference/), with its default.
- [See what changed in each version](/docs/release-notes/).
- [Fix a common problem](/docs/faq/#troubleshooting).
