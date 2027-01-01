---
title: Code Factory Cloud Privacy Policy
description: What Code Factory Cloud collects, why, and for how long.
inForce: "2027-01-01"
---

**BK Software Development LLC** ("we") runs Code Factory Cloud and codefactory.cloud. This says what we collect, why, and for how
long. **We don't sell personal information, show ads, or share it for advertising.**

If you use the Code Factory app without signing in to Code Factory Cloud, the app sends nothing to Code Factory Cloud.

## What we keep

| What | Why | How long |
| --- | --- | --- |
| Your GitHub user ID and login, and when your account began | To know whose account it is | Until you close the account |
| Each signed-in Mac: its name, when it signed in, when it was last seen | To let you see and revoke your Macs, and to sign out those that aren't used | Until it signs out or is revoked, goes unused for 90 days, or you close the account |
| A sign-in that is under way: the Mac's name, and for a moment GitHub's permission to read who you are, encrypted so that only the Mac signing in can open it | To finish the sign-in | Until it ends. One that is given up is deleted soon after it expires, when someone next signs in |
| Fingerprints (hashes) of sign-in tokens, never the tokens themselves | To check who is signed in | Until they expire, are revoked, or you close the account |
| Your Stripe customer and subscription IDs, the subscription's state and dates, whether we refused one for its billing address and when we refunded it, and whether it ends because your billing address is no longer in the US and we told you so. Not the address or its country | To give you what you pay for | Until you close the account |
| Which version of the terms you accepted, and when | To show what was agreed | With our payment records at Stripe, also after you close the account |
| Which notices we emailed you, when, and whether they arrived | To show that you were told | With our payment records at Stripe, also after you close the account |
| That we still have to email you about a Mac's sign-in: your GitHub user ID, an internal number for the Mac, and the time | To send you that email | Until it is sent, or for about a day |
| That we still have to email you that your subscription ends because of your billing address: your GitHub user ID and the time | To send you that email | Until it is sent, or for about a day |
| Your relay hostname and its certificates | To run the Relay | Until you close the account. We then keep only a hash of the hostname, so nobody else is ever given it |
| How much data the Relay carried for you each month | For the bandwidth cap | Until you close the account |
| How many connections the Relay passed on to your Macs each month, how often your Macs connected to it, and how many of each came without post-quantum encryption. Totals only, with nothing about any one connection | To warn you, and to decide when support for those connections can end | Until you close the account |
| Free access we gave you, with its last day and, for cloud workers, how many you may have and their spend cap | To give it to you | Until it is taken away or you close the account |
| Each cloud worker: its name, the name and internal number of the Mac that made it, the fingerprint of the SSH key that Mac sent, the name of its machine at Fly.io, its state, dates and spend limit. This copy of the Mac's name stays when the Mac signs out | To run your workers and show them to you | Until the worker is deleted or you close the account |
| Your spend cap, and a random code that begins the names of your workers' machines | To limit what your workers may cost, and to tell whose they are | Until you close the account |
| What each cloud worker used of processor, memory and storage, in steps of 5 minutes, also of workers you deleted | To work out what they cost, to bill it and to keep to the spend cap | Until you close the account |
| What we charged for each month's use of your cloud workers, at which prices, with the number of that line on your invoice, and from when to when you had them by a subscription or for free | To bill each month once, and only what isn't free | Until you close the account |
| When we switched your cloud workers off, and on again | To keep them off until then, and not to bill you for that time | Until you close the account |
| What we still have to charge for your cloud workers after your subscription ended or you closed your account: the amounts, for which days, and your Stripe customer and subscription IDs. Not your GitHub user ID or login | To make a last invoice | Until that invoice is made, usually within minutes, which can be after you close the account |
| Internal numbers of the access tokens that let your Macs and jobs reach your workers, never the tokens themselves | To end those tokens when they should no longer work | Until they expire, after 24 hours for a Mac's and up to a year for one that keeps a worker awake, or are ended |
| When each of your Macs and workers was last given such tokens, and when each job on a cloud worker last asked for its GitHub token | To stop too many requests | Normally about an hour |
| **If you connect GitHub** for cloud workers: tokens that let us act on GitHub as you, on the repositories where our GitHub App is installed, encrypted with a key that isn't in the database; and the names of those repositories | To get each job a GitHub token for its own repository, and to tell the app which repositories it can use | Until you disconnect GitHub, close the account or no longer have access to cloud workers. We then end them at GitHub, and delete them once GitHub has answered. If GitHub no longer takes them, we keep only that the connection ended, and why |
| Each job on a cloud worker that may use GitHub: an ID the app gave it, the repository's name, the worker, the internal number of the Mac that asked for it, and a fingerprint (hash) of its permission | To give GitHub tokens to that job alone, and to end its access when you revoke that Mac | Until the job or your access ends, the worker is deleted or that Mac is revoked, and no longer than about a day |
| The GitHub tokens those jobs got, encrypted | To end them when the job ends | Until they are ended, or for 8 hours |
| The names of machines that are to be deleted | To go on until Fly.io has deleted them | Until they are gone, which can be after you close the account |
| Your account's history: when your Macs and browsers signed in or out, a Mac was revoked or signed out for not being used, your account began or was closed, your relay hostname was given or switched off or on, a certificate was issued, your subscription's state changed or it was set to end, for example because of your billing address, we gave you free access or took it away, you connected or disconnected GitHub, and a cloud worker was added, couldn't be made, was stopped because your access ended, your workers reached twice your spend cap or we stopped them, was let work again by us, or was deleted, and you changed that cap, with the new one. By your GitHub user ID and internal numbers for the Mac and the worker, without names or network addresses | To find out afterwards what happened, and to show you | A year from each event, also after you close the account |
| The network address of whoever starts a sign-in | To stop repeated attempts | Normally about an hour |

**Service logs.** Our logs record what happens to accounts, and errors: sign-ins, also those we refuse; visits to Stripe's pages and
what Stripe tells us about your subscription, whether we refused and refunded one for its billing address, and whether it ends because that is no longer in the US;
which notices we emailed you, and whether they arrived; whether we emailed you about a Mac's sign-in or about your billing address; your relay hostname and its certificates; and when a Mac's tunnel opens, is refused or ends, with how long it was open, how much data it carried and how
many connections it had in all. They also record when a cloud worker is added, stopped, deleted or fails, when access to one is given or ended, when its spend limit is set and to how much, when you change your spend cap and to how much,
when a job on it is given GitHub access or loses it, and when GitHub is connected or disconnected. They name you by your GitHub user ID, your Macs and workers by an internal number, a worker's machine by its name at Fly.io, and your relay hostname. They
also record network addresses that hit a limit of the Relay. They hold no sign-in token, and nothing your devices send. They are
kept at Fly.io for about 7 days, and we send a copy of them to Better Stack, which keeps it for 3 days.

**Errors.** When something goes wrong in our service, Sentry also gets a report of it: what failed, the error's text, where in our program it
happened, your GitHub user ID, and the internal number of your Mac, if it was about them. We take network addresses, relay hostnames, email
addresses, tokens and the content of requests out of it first. Sentry keeps it for 30 days.

**Payments.** You give your name, email address, billing address and card to Stripe, not to us. We give Stripe your GitHub user ID, so that we can
tell whose payments they are, and Stripe works out the sales tax from your billing address. If you subscribe to cloud
workers, we also give Stripe the amount to charge for each month's usage, which is then on your invoice. We don't tell Stripe what your workers did. We can see your contact and billing
details at Stripe, and part of your card number, never all of it. Our service checks the country of your billing address there when it changes, and whenever it
looks at your subscription, because we sell only in the US. We use your email address for receipts, notices, and telling you that a Mac
signed in to your account or that your subscription ends because of your billing address.

## What the Relay sees

The connection between your device and your Mac is encrypted from end to end, and the Relay is built to pass it on without
decrypting it. It handles the hostname, the device's network address, which it passes on to your Mac, and the amount of data and
its timing. We don't record what your devices send, or keep a history of which devices connected.

**Your relay hostname is public.** It is made from your GitHub login, and it appears in public logs of issued certificates, as every
trusted website's does. Anyone may see that it exists.

## Cookies and analytics

The account page uses only the cookies it needs to sign you in: one for up to 30 minutes while you sign in or connect GitHub, and one for up to 30 days
to keep you signed in. codefactory.cloud uses Cloudflare Web Analytics, which counts page views without cookies. We don't track you
across other sites, so we don't respond to Do Not Track signals, and we don't let others do so through our pages.

## Who else handles it

| Company | For |
| --- | --- |
| Fly.io | Runs our servers and database, and the cloud workers, with everything on their disks |
| Better Stack | Keeping our service logs where we can search them, for 3 days: everything described under "Service logs" above, with your GitHub user ID, your relay hostname, and the network addresses that hit a limit of the Relay |
| Stripe | Payments, invoices and sales tax, with your GitHub user ID, what we charge for your cloud workers' usage each month, and the record of the terms you accepted and of notices we sent you |
| Resend | Sending you email, such as notices and the emails that tell you a Mac signed in or that your subscription ends because of your billing address: your email address and what the email says. When a notice doesn't reach you, it also emails us your GitHub user ID and login, and what went wrong |
| GitHub | Signing you in. If you connect it for cloud workers, also telling us where our App is installed and giving your jobs their tokens |
| Cloudflare | Our website, its analytics, and DNS. It also passes the email you send to our codefactory.cloud addresses on to our inbox |
| Sentry (Functional Software, Inc.) | Telling us about errors in our service: the error reports described above, which can name you by your GitHub user ID |
| Microsoft | Our inbox, which holds the email you send us |
| Let's Encrypt | Certificates, which name your relay hostname |
| Instatus | Our status page. It is on their site, so they see your visit to it, as any website does. We send them nothing about you |

They handle it under their own terms. We also disclose information when the law requires it, to protect people or the Service from
harm, or to a company that takes over the Service, which must then keep to this policy. We store information in the United States.

## Your choices

You can see your Macs, revoke them, see and delete your cloud workers, connect and disconnect GitHub, and close your account on the account page. Closing it ends the
connection to GitHub, deletes your cloud workers with their disks, and deletes what we keep, except what the table says stays, such as your account's history,
what is in logs until they expire and in backups for about 10 days, and what Stripe keeps: your GitHub user ID, payment and tax records, with the usage amounts on your invoices, and the records of
the terms you accepted and of notices we sent you. To ask for a copy, a correction or a deletion, write to legal@codefactory.cloud.

## Security

We take measures meant to protect this information, but no service is completely secure. If a breach affects your personal
information, we tell you as the law requires.

## Cloud workers

A cloud worker is a virtual machine that Fly.io runs for us, for you alone. This applies only if you have one.

**What is on it.** Its disk holds what you and your jobs put there: your code, your sign-in to Claude, and any other credentials or data. It also holds your
GitHub name and GitHub's no-reply address for you, so that commits are yours, and the GitHub permission of each job that runs on it. The disk is at Fly.io, in the
United States (Virginia).

**What we do with it.** Our service sets up your name for commits when it makes the worker, reads how much the machine uses, and stops and deletes it. It isn't built to read
your files. **But we and Fly.io run the machine, so either could read its disk.** What a worker holds isn't encrypted against us, unlike what goes through the Relay.

**How long.** Until you delete the worker or close your account. If your access to cloud workers ends, we stop your workers and keep their disks for 14 days, in case it
comes back, and then delete them. A worker is deleted for good: we make no backups of its disk. If Fly.io can't be reached, we go on trying until it is deleted.

**What we see at GitHub.** Only if you press Connect GitHub. If you use only the Relay, we keep no GitHub token of yours.

**Claude.** You use Claude on a worker with your own account, under your agreement with Anthropic. What your sessions send goes to Anthropic, not to us.

## Children and other countries

Code Factory Cloud is for adults in the United States. We don't knowingly collect information from children.

## Changes

We post changes here with a new date, and tell subscribers by email about material ones at least 30 days before.

**Contact:** BK Software Development LLC, legal@codefactory.cloud
