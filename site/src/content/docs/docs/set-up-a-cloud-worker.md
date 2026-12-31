---
title: Set up a cloud worker
description: From an account that includes cloud workers to a first job on one, step by step, with a picture of each step. Code Factory Cloud isn't available yet.
---

:::note[Not available yet]
Code Factory Cloud isn't open yet, so there is no account to sign in to and no cloud worker to add. Until it opens, the
console shows none of what is on this page, which describes how it works once it is.
:::

Follow this page from top to bottom to go from an account that includes cloud workers to a first job on one. What a cloud
worker is, and how it is billed, is on the [Code Factory Cloud](/docs/code-factory-cloud/#cloud-workers) page.

You need:

- a Code Factory Cloud account that includes cloud workers
- a repo in Code Factory with something in its **Queue**, for the first job
- OpenSSH 9.9 or later on this Mac: `ssh -V` in a terminal says which it has, and updating macOS updates it

Do all of it in the console on this Mac: a remote device can't sign in, or add a worker.

## 1. Sign this Mac in

1. Open **Settings** (the gear at the top right), then the **Cloud** tab, and click **Sign in**.
2. The tab shows a code, and GitHub's page opens in your browser. Enter the code there and approve the sign-in.

![The Cloud tab during a sign-in: the code WDJB-MJHT to enter at github.com/login/device, Waiting for GitHub, and the name the account will list this Mac as](../../../assets/shots/cloud-worker-sign-in.png)

**It worked when** the tab shows your GitHub login and, beside **Cloud workers**, how many you may have, such as **Up to 3 at
once**. If it says **Not included**, your account doesn't have them: change your plan on **Your account**.

![The Cloud tab once signed in as sam: Your account and Sign out, the relay hostname, Cloud workers up to 3 at once, and No repos yet with Select repos beside it](../../../assets/shots/cloud-worker-signed-in.png)

## 2. Connect GitHub

Jobs on a cloud worker push and open pull requests as you, so your account needs your leave to do that on GitHub.

1. In the **Cloud** tab, click **Your account**. Your account page opens in your browser.
2. Under **GitHub** there, click **Connect GitHub**.
3. GitHub asks you to authorize the Code Factory GitHub App. Approve it, and GitHub brings you back.

![The account page's GitHub section before connecting: what connecting allows, what is kept while connected, and the Connect GitHub button](../../../assets/shots/account-connect-github.png)

**It worked when** the section says **Connected**. The number of repos beside it is of those you choose in the next step.

![The account page's GitHub section once connected: Connected, 2 repos, Add or remove repos on GitHub, and Disconnect GitHub](../../../assets/shots/account-github-connected.png)

## 3. Choose the repos

A cloud worker runs jobs only for repos the Code Factory GitHub App is installed on.

1. Back in the console's **Cloud** tab, click **Select repos**. It opens GitHub's page for installing the App. If it
   opens your account page instead, GitHub isn't connected yet: go back to step 2.
2. On GitHub, pick the account or organization that owns the repo, choose the repos whose jobs should run on cloud
   workers, and install the App. In an organization, an owner may have to approve it.

**It worked when** the **Cloud** tab names the repos: **Runs jobs for acme/storefront**, say. It reads your account again
every half minute.

![The Cloud tab with the App installed: Runs jobs for acme/storefront and acme/billing-api, with Select repos beside it](../../../assets/shots/cloud-worker-app.png)

## 4. Add the worker

1. Open the **Workers** tab and click **Add a machine**.
2. Leave the first form alone: it is for machines of your own. In the one under it, about cloud workers, type a **Name** of lowercase
   letters, digits and hyphens, such as `forge`. If there is no second form, close Settings and open it again: a Workers tab
   opened before you signed in doesn't show it.
3. Click **Add cloud worker**.

![Add a machine open in the Workers tab: under the form for your own machines, the cloud worker's form with the name forge typed in and Add cloud worker](../../../assets/shots/cloud-worker-add.png)

**It worked when** the worker opens in the list as **Setting up**, which it stays until you finish step 6. **Creating** in its details
means that Code Factory Cloud is still making the machine. **Checking** follows, while Code Factory looks at what
is on it. You can go on with **Repos** in the next step meanwhile.

![The new worker forge in the Workers tab, Setting up: Creating, Code Factory Cloud is making it, over its setup checklist, whose steps wait for Connect except Repos, which needs you](../../../assets/shots/cloud-worker-creating.png)

## 5. Go through the setup checklist

The worker's details are now a checklist. The first step that **Needs you** is open, and you can click any step to open or
close it. A step that is **Done** needs nothing, except **Repos**, which you go through either way. A cloud worker has no
GitHub step: steps 2 and 3 were that.

### Connect

Nothing to do. It is **Done** once the machine is made and Code Factory has reached it.

### Repos

Each repo has a list of the kinds of machine Auto may start its jobs on, in the order it tries them. **Cloud workers** is off until
you turn it on. The step can say **Done** before you do, as when a repo already uses workers of your own: click it to open it.

1. Under each repo you chose in step 3, tick **Cloud workers**.
2. Move it above **The Mac** with its **↑** button, so that Auto tries it first. Below a Mac with no limit of its own, it
   would seldom get a job.

Each change is saved at once.

**It worked when** the step says **Done** and **Cloud workers** is ticked, first in the list, under each of those repos.

![The setup checklist with Repos open: acme/storefront with Cloud workers ticked above The Mac, and acme/billing-api with only The Mac ticked; Connect and Tools are Done](../../../assets/shots/cloud-worker-repos.png)

### Tools

Usually nothing to do, as in the picture above: a cloud worker comes with what every job needs. If a repo needs more, the step
names what is missing: click **Install**, then **Run these commands**. What it lists under **Install by hand** instead, such as
Docker or a tool Code Factory doesn't know, is yours to install (see [Tools a repo
needs](/docs/where-jobs-run/#tools-a-repo-needs)). The console opens no terminal on the worker until step 6, so connect from a
terminal on this Mac with `ssh -F ~/.config/code-factory/ssh_config forge`, with your worker's name for `forge`. Once the tool is
installed, click **Check again**.

**It worked when** the step says **Done**.

### Claude accounts

Jobs there run on your own Claude subscription, so the worker is signed in to it on its own. For each account listed:

1. Click **Sign in**. The claude.ai sign-in page opens in a new tab after a few seconds; if it doesn't, click **open the
   claude.ai sign-in page**. Sign in there as the **same login as on this Mac**.
2. claude.ai shows a code. Copy all of it, including the `#` in the middle, paste it in the **Code** box and click **Send code**.

   ![The Claude accounts step during a sign-in: the link to the claude.ai sign-in page, the Code box with Send code, and Cancel sign-in](../../../assets/shots/cloud-worker-claude.png)

3. The account's button is now **First run**. Click it: Claude Code starts on the worker, in a terminal in the row. Answer its
   questions, such as the theme, until the terminal closes by itself.

   ![The Claude accounts step during the first run: a terminal in the default account's row showing Claude Code's theme picker, with Close terminal under it](../../../assets/shots/cloud-worker-first-run.png)

**It worked when** the account says **Ready**.

### Capacity

Nothing to do. **Sessions at once** and **Implementers at once** are filled in with numbers that suit the machine. The next
picture shows them.

## 6. Finish

Click **Finish**, under the checklist. It shows once the worker is ready, and until you click it the worker takes no jobs.

![The setup checklist with every step Done and Capacity open: 2 sessions and 3 implementers at once, and under it, It is ready, and takes jobs once its setup is finished, with Finish](../../../assets/shots/cloud-worker-finish.png)

**It worked when** the worker's line says **Ready**.

## 7. See a first job run there

Close Settings and find the repo's card. Then either:

- **Let Auto start it**: tick **Auto**. The card says **runs on Cloud → The Mac** and names the machine the next job goes to,
  such as **next job: forge**. Auto starts the first item in the queue there.
- **Start it by hand**: in **By hand on**, pick the worker, then click **Start** beside an item in the queue.

**It worked when** the job's window opens with a cloud icon and the worker's name in its title, such as **on forge**. From
here it is a job like any other, and it carries on while this Mac sleeps.

![The card of acme/storefront: Auto on, runs on Cloud then The Mac, next job forge, and By hand on set to forge; beside it a job's window, on forge, at work](../../../assets/shots/cloud-worker-job.png)

## If no job starts there

- **The App isn't on the repo.** The repo's settings then say so under **Where jobs run**: see [The Code Factory GitHub
  App](/docs/code-factory-cloud/#the-code-factory-github-app).
- **Cloud workers is off for the repo**, or below a machine that takes the jobs first: see [In a repo's
  order](/docs/code-factory-cloud/#in-a-repos-order).
- **Finish wasn't clicked.** The worker's line still says **Setting up**: see [Finish](#6-finish).
- **The worker lacks a tool the repo needs.** It can be finished, and say **Ready**, without one, but takes none of that repo's
  jobs: open its setup checklist and see [Tools](#tools).
- **The worker's details say Takes no jobs**, with why: the spend cap is reached, this Mac's `ssh` is too old, this Mac is signed
  out, or the account no longer includes cloud workers. See [A cloud worker takes no
  jobs](/docs/code-factory-cloud/#a-cloud-worker-takes-no-jobs).
