---
title: Workers
searchTitle: Run Claude Code jobs on another machine with Code Factory
description: What a worker is, whether you want one, and the pages on adding a Mac or Linux machine, where jobs run, its sign-ins and its problems.
---

A **worker** is another machine that runs jobs' sessions for the Mac: a spare Mac mini, a Linux server, a box behind
Tailscale, or a hosted sandbox such as a Fly Sprite. Code Factory reaches it over plain SSH, with your own keys, and runs no
daemon there (a Fly Sprite's [keep-awake loop](/docs/fly-sprites/#a-sprite-stays-awake-while-it-has-jobs) runs only while it has jobs). This Mac
keeps the queue, Auto and the console; the worker only runs sessions.

You don't need one: with no workers, every job runs on this Mac. Add one when you want:

- **More jobs at once** than this Mac has the memory and CPUs for, or to keep their builds and tests off it.
- **Running jobs to carry on while this Mac sleeps.** Their sessions are on the worker, and Code Factory
  [catches up](/docs/worker-troubleshooting/#when-a-worker-cant-be-reached) once the Mac wakes. New jobs start only while it is awake.
- **Jobs on Linux**, for a repo that builds there.

It takes a Mac or Linux machine you can sign in to over SSH, with a few tools the console can install for you. The worker is
signed in to GitHub and to Claude on its own, and jobs run there with those sign-ins, so read
[what a worker holds](/docs/worker-sign-ins/#what-a-worker-holds) before you choose one. Code Factory copies its own files there when it opens a job
or a terminal, and installs a tool only when you click **Install**.

- **[Add a worker](/docs/add-a-worker/)**: from the machine's address to its first job, with its capacity, setting it up by
  hand and the CLI.
- **[Where jobs run](/docs/where-jobs-run/)**: which repos use workers, the tools they need there, slots, Auto's choice, the
  **By hand on** menu, and what a job does on a worker.
- **[Worker sign-ins and security](/docs/worker-sign-ins/)**: its [GitHub](/docs/worker-sign-ins/#github-on-a-worker) and [Claude](/docs/worker-sign-ins/#accounts-on-a-worker)
  sign-ins, how to give it less, and what someone who gets into it could reach.
- **[Worker troubleshooting](/docs/worker-troubleshooting/)**: what each state in the [list of machines](/docs/worker-troubleshooting/#the-list-of-machines) means, and how to
  fix a worker that needs you, has a warning or [can't be reached](/docs/worker-troubleshooting/#unreachable).
- **[Fly Sprites](/docs/fly-sprites/)**: setting up a hosted sandbox that sleeps when it has no jobs.
- **[Cloud workers](/docs/code-factory-cloud/#cloud-workers)**, which Code Factory Cloud runs for you.
