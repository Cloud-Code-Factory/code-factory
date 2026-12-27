# On a worker, an account that isn't ready holds back only its own repos

A worker's readiness check used to ask for every account of every repo, so one signed-out account kept every job off the worker, even when none of its repos may run there. Now a worker needs only the accounts of the repos that may run on workers (**Where jobs run**, and later **Never use workers**: a repo with it off counts, even when Auto keeps its jobs on the Mac, as you may start them there by hand), and what is missing splits in two:

- **The machine's own:** a tool every job needs, the GitHub sign-in, the OS or CPU, a locked Keychain. The worker is Not ready and takes no jobs, as before.
- **An account's:** it is signed out, or its first-run setup isn't finished. It holds back only its own repos' jobs, and the problem names them. The worker is Ready and takes the others.

A worker with no usable account among those it needs is Not ready, as it can take no job. With no repo allowed on workers it needs no account, and says that no repo may run there.

Whether a worker takes a job or a terminal is therefore asked for the repo, in one place (`workers.Readiness.HoldsBack`): what the repo's account lacks there, then its tools. Auto's placement asks it of the last check. The gate before every start (Auto's, a start by hand, a Claude terminal) asks it of a fresh check of that account alone, and names the account when it refuses. A shell needs no account. A later reason to hold back one repo on one worker goes in the same place.

One such reason is the GitHub sign-in: a repo it can't push to is held back there, for jobs only. The check asks GitHub about every repo that may run on workers in one query (`internal/workers/push.go`), for the sign-in's permission in each. It holds a repo back only when GitHub says the sign-in may read or triage there, or can't see the repo; no answer, or any other, holds nothing back. GitHub answers with what the token's owner may do, not the token, so a fine-grained token with too few permissions, or one that leaves out a public repo, isn't noticed. Cloud workers push with a grant, so they aren't asked.

An account a live job there still runs on is read too, needed or not, as whose usage the job writes depends on its login. The last check keeps what it read of each account, and which accounts are needed is worked out from the config each time it is shown. So a repo moved to another account, or allowed on workers, changes what every worker needs at once, without a connection: an asleep Fly Sprite isn't woken. An account no check has looked at yet shows as not checked, and holds nothing back, since the start checks it. Before Auto starts such a job, it has the worker checked and places the job again, as only that check knows the Mac's login for the account and can tell that the worker has another. An awake worker is checked for it within seconds.

Amended: a reason to hold back a repo on a machine, of whatever sort, now goes in placement (`internal/placement`), the one list of reasons for Auto, a start by hand and a blank terminal, which says which of them each reason stops. What an account, a tool or the GitHub sign-in holds back is still decided where this ADR puts it (`workers.Readiness.HoldsBack`); placement asks there, by the last check, and the gate asks there too, by its fresh one.

It applies to cloud workers too ([ADR 0013](0013-cloud-workers-are-ordinary-workers.md)), and amends [ADR 0007](0007-workers-over-plain-ssh.md).

## Considered options

- **Keep the whole worker back:** simple, but an account that no job there uses then stops every job.
- **A list of repos or accounts per worker:** more exact, but one more thing to set for each machine, when **Where jobs run** already says which repos matter.
- **Never Not ready for an account:** a worker with no usable account would show Ready and take nothing.
- **Hold back an account no check has looked at:** an asleep Sprite would then never take its repos' jobs, as only a start wakes it.

## Consequences

- A Ready worker can still hold back some repos: its line counts them as warnings, and a repo's **By hand on** menu says why.
- The console signs in on a worker only the accounts of repos that may run on workers.
- A job that is running when its repo is taken off workers still has its account's usage read: what was last found of an account no longer needed is kept until the worker is removed or code-factory restarts.
