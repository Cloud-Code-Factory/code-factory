---
title: Security at Code Factory Cloud
description: What we do to protect the Relay and cloud workers, and what could still go wrong.
---

**No system is completely secure, and we don't claim that ours is.** This page says what we do, and what could still go wrong, so
that you can decide whether the Relay and cloud workers are right for you.

## How the Relay protects you

- **It passes encrypted traffic on.** The connection ends on your Mac. The private key is made there, and is never sent to us.
- **No port is opened** on your Mac or your router.
- **Every device needs a passkey** that you added from your Mac.
- **We store only hashes of the tokens that sign in your Macs and browsers**, not those tokens. If you connect GitHub for cloud workers, we do keep GitHub tokens:
  [see below](https://codefactory.cloud/security/#how-cloud-workers-are-protected).
- **You can cut it off.** Revoke a Mac on your account page, or turn the Relay level off on the Mac.

## How cloud workers are protected

A cloud worker is a virtual machine for you alone, that we run at Fly.io.

- **Your Macs get in with a token** that works only on your own workers, only with that Mac's key, and for 24 hours. It is ended when the Mac signs out or is revoked.
- **A job gets GitHub access to its own repository alone.** It ends with the job, when you revoke the Mac that started it, or after 24 hours.
  A Mac that has signed out can't be revoked any more, and its jobs go on: to end their access, disconnect GitHub on your account page.
- **We keep GitHub tokens only if you connect GitHub,** encrypted with a key that isn't in our database. They let us act as you on the repositories where our GitHub App is
  installed, and nowhere else. Disconnect on your account page, and we end them at GitHub. If you use only the Relay, we keep none.
- **You can delete a worker** on your account page, and its disk goes with it. If we have switched your workers off for abuse, you can't delete one until they
  are on again, but closing your account still deletes them all.

## What could still go wrong

- **We control the domain that relay hostnames are on.** Someone who took over our systems, or our DNS, could try to get a
  certificate for your hostname and put themselves between your device and your Mac.
- A flaw in the app, the Relay or software they are built on could let someone in.
- **Someone who took over our systems could reach every cloud worker,** with the code and sign-ins on its disk. We, and Fly.io, can too: a worker isn't encrypted against us.
- Someone who got both our database and the key to its GitHub tokens could act on GitHub as those who connected it, on the repositories with our App.
- **Jobs on a cloud worker have full control of it,** and aren't kept apart from each other. A bad job, or a dependency it installs, can read whatever else is on that
  worker, the GitHub access of its other jobs included. We don't limit what a worker can connect to.
- A stolen device, passkey or GitHub account could be used as if it were you.

Someone who reaches your console could run programs on your Mac and act with the accounts signed in there. If that is more risk than
you want, leave the Relay off. You can also keep the live terminal off for remote devices. Put nothing on a cloud worker that you couldn't bear to have exposed.

## Our reviews

We do an **internal security review every month**. We do these reviews ourselves: they are not independent audits or a
certification, and they can miss things.

Last review: January 1, 2027.

## Report a vulnerability

Please report it privately, to security@codefactory.cloud. Don't open a public issue.
