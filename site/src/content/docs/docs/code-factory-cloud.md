---
title: Code Factory Cloud
description: What Code Factory Cloud will offer once it opens, the Relay level and cloud workers, with signing in, billing and the GitHub App. It isn't available yet.
---

:::note[Not available yet]
Code Factory Cloud isn't open yet, so there is no account to sign in to, the Relay level can't be turned on and there is
no cloud worker to add. Until it opens, the console and the menu bar app show none of it, and `code-factory cloud` and
`code-factory remote relay on` say that it isn't available yet. This page describes how it works once it is.
:::

**Code Factory Cloud** is Code Factory's hosted service. Code Factory itself is free and needs no account; an account
with Code Factory Cloud adds what is paid:

- **[The Relay level](#the-relay-level)**, by subscription: the console from anywhere, with no port opened on your
  router.
- **[Cloud workers](#cloud-workers)**, billed by use: machines that run jobs, with none of your own to set up.

Until this Mac signs in, Code Factory never contacts Code Factory Cloud, and your own workers and the other
[remote access levels](/docs/remote-access/#the-levels) work without it.

## Signing in to Code Factory Cloud

In the console on this Mac, open **Settings › Cloud**, which lists what is paid, and choose **Sign in**: it shows a code
and opens GitHub's page, where you enter it. Once signed in, the tab shows instead:

- your GitHub login, with **Your account**, the account page where you subscribe, change your plan or cancel, and
  **Sign out**
- **Relay**: your relay hostname, or **Not included**
- **Cloud workers**: how many you may have at once, or **Not included**. With them, their usage this month against your
  [spend cap](#billing-usage-and-the-spend-cap), and the repos the [Code Factory GitHub
  App](#the-code-factory-github-app) is installed on, with **Select repos**

![The console's Cloud settings: an account without the relay that includes up to 3 cloud workers, their usage this month against a $50 spend cap, and the repos they run jobs for, with Select repos](../../../assets/shots/cloud-settings.png)

On a remote device, the tab shows only while this Mac is signed in, and only links to **Your account** and **Service
status**: a remote device can't sign this Mac in or out.

If the relay or signing in doesn't work, the tab's last line, **Service status**, links to
[status.codefactory.cloud](https://status.codefactory.cloud), which says whether the service is down.

Signing in sends this Mac's name, the one in **System Settings › General › About** (or its hostname, when that can't be
read), and your account keeps it, so you can tell your Macs apart. The tab says which name, above **Sign in** and
while the code is shown. If you rename this Mac later, sign out and in again to update it.

Or from the CLI:

```sh
code-factory cloud sign-in    # prints an address, a code to enter there and the name it sent, and waits
code-factory cloud status     # the account, and whether it includes the relay
code-factory cloud sign-out   # turns the Relay level off, and revokes and removes this Mac's token
```

### Before you uninstall

[Uninstalling](/docs/updating/#uninstalling) with `--zap` removes this Mac's Code Factory Cloud token and the relay key, but
doesn't revoke the token or cancel your account. Run `code-factory cloud sign-out` first to revoke it, and cancel on your
account page.

## The Relay level

The Relay level reaches the console from anywhere through **Code Factory's relay**, with no port opened on this Mac or
your router. Use it when you can't or won't forward a port: behind carrier-grade NAT, or on a network you don't control.

This Mac dials a connection out to the relay, the **relay tunnel**, and keeps it open; a device opens
the console at your **relay hostname**, `https://<relay hostname>`, and the relay passes its connection down the
tunnel to this Mac.

You can run the [LAN level](/docs/remote-access/#the-levels) beside it: that's the menu bar's **LAN + Relay**. The
Internet level and the Relay level are alternatives: only one of them is on at a time.

![The console's Remote access settings with On this network on and Relay chosen: connected, with the relay link and its QR code shown](../../../assets/shots/remote-relay.png)

### What it needs

A Code Factory Cloud account that includes the relay, and nothing on your router. The account gets a relay hostname from
your GitHub login when it first includes the relay, and keeps it if you rename yourself on GitHub.

### Turning it on

The Relay level is turned on only from this Mac, as every level is:

- **The menu bar app**: **Remote access**, then **Relay** or **LAN + Relay**. Those two show once this Mac is signed
  in to Code Factory Cloud. If the account is refused (signed out, or it doesn't include the relay), a dialog, **The
  Relay level didn't turn on**, says why, with **Open Settings…** to fix it: it opens
  the **Cloud** tab when the account is why.
- **The CLI**:

  ```sh
  code-factory remote relay on    # or off
  code-factory remote status      # the level on, and the Relay level's status
  ```

  `remote relay on` checks the account first and refuses with Code Factory Cloud's reason when this Mac is signed out
  or the account lacks the relay. It also refuses while the Internet level is on: turn that off first.
- **The console's Settings**: in **Settings › Remote access**, choose **Relay** under **From anywhere** and **Save**. Like
  any change that lets more in, it [waits for you to confirm it on this Mac](/docs/remote-access/#in-the-consoles-settings),
  in the menu bar's dialog or with `code-factory remote confirm`. While it can't be chosen, a link beside it says why:
  **Sign in on the Cloud tab**, or **Subscribe on your account page**. What you saved for **Your own hostname** is kept.

In the config file it is `relay.enabled`, in `remote` (see [Reference](/docs/reference/#remote-access)). Turning it on
there doesn't check the account, so use one of the ways above. A file with both `internet.enabled` and `relay.enabled` on
is refused.

A running Code Factory dials the relay within seconds; turning it off closes the relay tunnel within seconds, and the
console on this Mac and running jobs carry on.

Then add a passkey for each device: `code-factory remote enroll` and the console's **Passkeys** make the enrollment link
for your relay hostname. [Passkeys](/docs/remote-access/#passkeys-at-the-internet-level) and [push
notifications](/docs/using-the-console/#push-notifications) work as at the Internet level, but belong to the relay hostname:
passkeys made at the Internet level don't sign in there, nor the other way round. A [wall display](/docs/wall-display/)
works at the LAN level only, never through the relay.

### Its status and its link

The menu bar's **Remote access** shows a status line while the Relay level is on, the same one `code-factory remote
status` prints:

- **The Relay level: connected, at https://…**: devices reach the console at the relay link.
- **The Relay level: reconnecting. The last error: …**: the tunnel dropped or didn't open, and this Mac tries again
  by itself. With two Macs signed in to one account, the first to turn the Relay level on keeps the relay hostname: the
  other shows this, naming that Mac, until you turn the Relay level off there.
- **The Relay level: down. …**: Code Factory Cloud refuses it, with the reason (signed out, the account lacks the
  relay or its subscription lapsed, say), until you put the account right.

The console's **Settings › Remote access** shows the same status under **Relay**, with the relay link,
`https://<relay hostname>`, **Copy**, and **Show QR code**. In the menu bar app, **Copy remote link** copies it at **Relay**; at
**LAN + Relay**, choose **Copy LAN link** or **Copy Relay link**.

### The relay can't read your traffic

The relay never decrypts. TLS ends on this Mac: the relay routes each connection by the hostname the device asks for
and passes the encrypted bytes through. The relay hostname's key is made on this Mac and never leaves it (it's kept in
`~/.config/code-factory`, readable by your user only); only a certificate request goes to Code Factory Cloud, which
gets the certificate, and this Mac refuses one that names anything but your relay hostname. So neither the relay nor
Code Factory Cloud can see the console or the live terminal. That's the difference from a
[Cloudflare Tunnel](/docs/cloudflare-tunnel/), whose servers decrypt the traffic.

Each device's own address reaches this Mac from the relay, inside the tunnel, so the failed-sign-in block and the
sign-in notification work per device, as with port forwarding. A device can't set it with a header of its own.

The console tells browsers to use only HTTPS at your relay hostname (HSTS): once a browser has opened it, typing the
hostname without `https://` never tries plain HTTP, which someone on the same network could answer with a page of
their own.

### Compared with forwarding a port

| | Internet level (a forwarded port) | Relay level |
| --- | --- | --- |
| Who can reach it | Any address | Any address |
| Your router | A port forwarded to this Mac, and a public address (no CGNAT) | Nothing: this Mac dials out |
| Hostname | Yours, pointed at your router (a dynamic DNS name works) | Your relay hostname only, from your Code Factory Cloud account |
| Default port | 443 | 443, on the relay |
| Signs in with | A passkey, added from this Mac | A passkey, added from this Mac |
| Certificate | Let's Encrypt over the forwarded port 443, or your own files | Made for you, its key kept on this Mac |
| Who sees the traffic | Only this Mac | Only this Mac: the relay passes it through encrypted |
| Costs | Nothing | A Code Factory Cloud account that includes the relay |
| Depends on | Your router and DNS | Code Factory's relay being up |

## Cloud workers

A **cloud worker** is a [worker](/docs/workers/) that Code Factory Cloud runs for you: a Fly Sprite in Code Factory
Cloud's own Fly organization, ready for jobs. There is no machine to set up, no Fly account, no SSH key to approve, no
`~/.ssh/config` entry and no gh sign-in on it. Once it is added, it is a worker like any other: it takes jobs of the
repos that [may use workers](/docs/where-jobs-run/#never-use-workers), has its own sessions at once and implementers at once, shows as `@ <name>`
in job titles, and opens terminals. What the [Workers](/docs/workers/) page says applies to it, except where this section
says otherwise.

### Add a cloud worker

[Sign this Mac in to Code Factory Cloud](#signing-in-to-code-factory-cloud) first, with an account that includes cloud
workers. Then, in **Settings › Workers** on this Mac:

1. Click **Add a machine** and, under the form for your own machines, type a **Name**: lowercase letters, digits and
   hyphens, such as `forge`. The name is its alias in the console, the taskbar and job titles.
2. Click **Add cloud worker**. It opens in the list as **Setting up**, with **Creating** in its details while Code
   Factory Cloud makes it, then **Checking** while the usual [readiness check](/docs/worker-troubleshooting/#readiness) runs, then its
   readiness. Until it is made, nothing connects to it: **Check again** is refused. If Code Factory restarts meanwhile,
   it carries on waiting for it. Its [setup checklist](/docs/add-a-worker/#the-setup-checklist) is the same as any worker's,
   without **GitHub**, as it needs no gh sign-in.
3. Sign the account of each repo that may run on workers in on it, with the **Sign in** button in its details, as on any
   worker (see [Accounts on a worker](/docs/worker-sign-ins/#accounts-on-a-worker)). Jobs on a cloud worker run on your own Claude
   subscriptions, so sign each one in as the same login as on this Mac. Then finish each account's first-run setup, as
   the readiness check asks, with its **First run** button. The command behind its **Show command** does the same in a
   terminal on this Mac (it names Code Factory's own SSH config with `-F`, since the cloud worker isn't in your
   `~/.ssh/config`).
4. Install the [Code Factory GitHub App](#the-code-factory-github-app) on the repos that may run there.
5. Click **Finish**. Until then it takes no jobs.

![Cloud workers in the console's Workers settings: forge ready and running a job, with its usage this month, anvil being set up, and Add a machine open with Add cloud worker in it](../../../assets/shots/workers-cloud.png)

Adding one is refused, with the reason, when the account doesn't include cloud workers or already has as many as it
may. One that couldn't be made shows **Needs you**.

A cloud worker comes with Node and the tools every job needs. A repo's own tools are checked on it as on any worker (see
[Tools a repo needs](/docs/where-jobs-run/#tools-a-repo-needs)), and [Docker](/docs/where-jobs-run/#docker-on-a-worker) is yours to
install there by hand. [Test capacity](/docs/add-a-worker/#test-capacity) isn't offered on one, as it is billed by use, and
its jobs lead to no [suggested change](/docs/add-a-worker/#a-suggestion-after-real-jobs) to its numbers.

**Remove**, in its details, deletes the cloud worker and its disk at Code Factory Cloud. It asks you to confirm first, as this
can't be undone, and is refused while the worker has live jobs or open terminals, as for [any worker](/docs/worker-troubleshooting/#the-list-of-machines). `code-factory workers remove` refuses a cloud worker. Only the console on this Mac can
add or remove one: a remote device sees cloud workers and whether they take jobs, but can't add, remove or change them,
and doesn't see their usage.

### In a repo's order

**Cloud workers** is one of the kinds of machine in a repo's
[**Where jobs run**](/docs/where-jobs-run/#which-jobs-run-on-a-worker), and is off in a repo until you turn it on there, so
adding a cloud worker spends nothing by itself. Leave it off and Auto never starts the repo's jobs on one. A repo that used
workers before there was an order has it on, after **My workers**, if you had a cloud worker at the update.

In the **free first** order, a cloud worker takes only the jobs your own workers can't. In the **fast first** one, jobs go to
the cloud first, and your own machines take the rest, or all of them once your [spend
cap](#billing-usage-and-the-spend-cap) is reached.

### Billing, usage and the spend cap

A cloud worker is billed by use to your Code Factory Cloud account: what it uses while it runs, not a fixed price per
worker. It sleeps when it has no jobs, so an idle cloud worker costs little, and [stays awake while it has
jobs](/docs/fly-sprites/#a-sprite-stays-awake-while-it-has-jobs), even with this Mac asleep, so jobs run overnight. Its
keep-awake token comes from Code Factory Cloud, limited to that one worker, so you need no `fly` login on this Mac.

This is separate from Claude usage: a job on a cloud worker runs on your own Claude account, which counts its usage
toward that account's limits and its [usage cap](/docs/concepts/accounts-and-usage/#usage-and-the-usage-cap) as it does on
this Mac.

Each cloud worker's usage this month, such as **$18.40 this month**, is on its line in **Settings › Workers**, in a
phone's [Overview](/docs/using-the-console/#the-overview-tab) and at the foot of a [wall display](/docs/wall-display/),
where anyone who can see the screen can read it. Every device you let in sees it, at every level of remote access. This
Mac reads it about every 5 minutes, and while Settings is open on it. When a read fails, the last amount stays for up to an
hour. An amount that isn't known, as while you are signed out, is left out.

**Settings › Cloud**, on this Mac only, shows the total against your **spend cap**, the monthly limit on cloud worker
charges (**$23.15 of $50.00 spend cap this month**), with a link to **Your account**, where you change the cap. Both are
read from your account while Settings is open, and again before each job starts on a cloud worker.

### A cloud worker takes no jobs

A cloud worker that shows **Needs you**, with **Takes no jobs** in its details, has one of these reasons, which the
details name:

- **The spend cap is reached.** Raise it on **Your account**, in **Settings › Cloud**.
- **This Mac is signed out of Code Factory Cloud.** Sign in again in **Settings › Cloud**. Signing out leaves the cloud
  workers in your account, and signing back in brings them back; they are deleted only by **Remove** or by closing the
  account.
- **The account doesn't include cloud workers.** Change your plan on **Your account**.
- **This Mac's ssh is too old.** Cloud workers need OpenSSH 9.9 or later. Update macOS, then start Code Factory again. Until
  then no cloud worker can be added either.

No new job starts there meanwhile, by Auto or by **Start**. Jobs already running there carry on, though for any reason
but the spend cap this Mac can't reach them until you put it right. New ones go to the next kind that is on in their
repo's [**Where jobs run**](/docs/where-jobs-run/#which-jobs-run-on-a-worker), your own workers or this Mac, which none of this
affects, and wait in the queue when there is none.

A cloud worker can also be [stopped at its spend limit](/docs/worker-troubleshooting/#stopped-at-its-spend-limit). It then
shows **Unreachable**, saying so, and can be used again next month, or once you raise your spend cap on **Your account**.

If only one repo's jobs never go to cloud workers, the [Code Factory GitHub App](#the-code-factory-github-app) isn't
installed on it.

### The Code Factory GitHub App

Jobs and terminals on a cloud worker reach GitHub only through the **Code Factory GitHub App**, acting as you; a
cloud worker holds no gh sign-in of its own. So a repo's jobs run, and its **Shell**, **Claude**, **Start triage** and
**Review** terminals open, on cloud workers only once the App is installed on that repo: without it, a terminal there is
refused, saying so. Once your account includes cloud workers, **Settings › Cloud** names the repos it is installed on,
with **Select repos** to install it or change its repos on GitHub.

A job's access reaches only that job's own repo, not the others the App is installed on. Still, **install it only on
the repos whose jobs should run on cloud workers**.

Each job there gets GitHub access of its own when it starts, for as long as it runs, even with this Mac asleep: gh and
git in the job use short-lived tokens the worker gets for it, so its pushes, pull requests, comments, review requests
and merges are yours, marked as made through Code Factory, and the Claude review and your repos' rules treat them as
yours. The access ends when the job ends, and nothing that can reach GitHub is left on the worker. If it can't be
renewed (the App uninstalled, or its access lapsed), gh in the job fails and says why. To cut cloud workers off from
GitHub without Code Factory, uninstall the App, or remove a repo from it, in your GitHub settings.

A terminal on a cloud worker gets GitHub access of its own the same way, when it opens: its clone or worktree, and gh
and git in it, use it, and it ends when the terminal is closed.

A repo that may use workers, but without the App, keeps its jobs off cloud workers: they still run on
your own workers and this Mac, where those are on in **Where jobs run**. Its settings say so under **Where jobs run**,
with an **Install the Code Factory GitHub App on it** link. Your own workers keep using their own gh sign-in and need no App.
The [check that a worker can push to a repo](/docs/worker-sign-ins/#repos-it-cant-push-to) isn't made on a cloud worker.

### Cloud workers and your own machines

| | A cloud worker | A worker of your own |
| --- | --- | --- |
| **Setting up** | A name and a click, then each account's sign-in | A machine, its address and your SSH key, and its tools ([Add a worker](/docs/add-a-worker/)) |
| **Cost** | Billed by use to Code Factory Cloud, up to your spend cap | Your own machine, or what your host charges; nothing in Code Factory |
| **GitHub** | The Code Factory GitHub App, per job or terminal, ending with it | gh's own sign-in on the worker, for as long as it lasts |
| **Repos it can reach** | Each job, only its own repo | Whatever its gh sign-in reaches |
| **Claude accounts** | Your own, signed in on it | Your own, signed in on it |
| **Asleep when idle** | Yes, and awake while it has jobs | A Fly Sprite of your own, with `fly` signed in on this Mac; other machines are always on |
| **Needs** | A Code Factory Cloud account that includes cloud workers | Nothing beyond the machine |

Choose a cloud worker for more parallel jobs, or jobs that run while this Mac is closed, without a machine to keep.
Choose your own when you already have spare compute, need tools or access a cloud worker doesn't have, or would rather
not pay for compute by use. Both kinds sit side by side, and each repo says which of them Auto uses, and in what order (see
[Where Auto puts a job](/docs/where-jobs-run/#where-auto-puts-a-job)).

### How Code Factory reaches a cloud worker

Over SSH, like any other worker, with a key of its own (`cloud_worker_key` in Code Factory's folder, made once,
owner-only; only its public half is sent to Code Factory Cloud), a certificate for that key and a `Host` entry in its
own ssh config file (`ssh_config` in its folder), which includes your `~/.ssh/config`. Your `~/.ssh/config` is never
written, and your own aliases keep working.

The certificate (`cloud_worker_key-cert.pub`, readable by your user only) carries a token from Code Factory Cloud that lasts
24 hours and lets this Mac in to all of your cloud workers. Code Factory renews it by itself halfway through, and as soon
as this Mac wakes if it's due. Jobs carry on through a renewal, and an open terminal stays open or connects again by itself.
If your account's access to cloud workers ends and is given back, Code Factory gets a new certificate at the next
connection, with nothing for you to do: the worker's **Check again** and a job's start both connect.
If Code Factory Cloud can't be reached, Code Factory keeps using the certificate it has and tries again.

The connection uses only a post-quantum key exchange (`mlkem768x25519-sha256`), which ssh has from OpenSSH 9.9.

When Code Factory Cloud names a new cloud worker's SSH host keys, Code Factory keeps them in a file of that worker's
own and connects only to a host that has one of them, from the first connection on; any other is refused. When it
names none, the first connection takes the key the host shows, and later ones refuse a different one.

Signed out of Code Factory Cloud, a cloud worker gets no keep-awake token and shows the
[keep-awake note](/docs/fly-sprites/#a-sprite-stays-awake-while-it-has-jobs); after a refused hold, the next job's start gets
a new token from Code Factory Cloud.
