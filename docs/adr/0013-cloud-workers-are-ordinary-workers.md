# Cloud workers are ordinary SSH workers, with their entries in code-factory's own ssh config

A **cloud worker** is a worker that Code Factory Cloud runs for the operator: a Sprite in a Fly organization Code Factory Cloud runs, made when the operator presses **Add cloud worker** in Settings › Workers and deleted by **Remove**. The control plane creates and provisions it, approves the Mac's key on it, and answers its SSH host and user. From then on code-factory treats it like any other worker.

- **It is an ordinary worker reached over SSH, so [ADR 0007](0007-workers-over-plain-ssh.md) still holds.** Its jobs, blank terminals, readiness check, spool, sessions at once and implementers at once are a worker's. The config marks it as a cloud worker and keeps its control plane ID, and Remove deletes it at Code Factory Cloud before its alias goes, refused while it has jobs or terminals as for any worker.
- **Its SSH entry lives in code-factory's own ssh config file** (`ssh_config` in code-factory's folder), which every connection to a worker uses with `-F` and which `Include`s the operator's `~/.ssh/config`. A cloud worker's alias is its name; its `Host` entry comes before the includes, so the operator's `Host *` defaults don't change how it is reached, and it uses a dedicated key in code-factory's folder (`cloud_worker_key`, owner-only, made once, no passphrase, so BatchMode never waits on one) and a known-hosts file of code-factory's own. Only the public half of the key reaches Code Factory Cloud. code-factory never writes `~/.ssh/config`.
- **Its host key is pinned when the control plane names it.** A worker in the contract may carry `hostKeys`, its host's public SSH keys, by the time it is ready. They go in the config and in a known-hosts file of that worker's own, and its entry then checks strictly (`StrictHostKeyChecking yes`, no other source of keys, none learned from the host), so another key is refused on the first connection too. A named key that isn't one refuses the worker, rather than connecting unchecked. Without the field, the first connection takes the host's key (`accept-new`) and later ones hold to it. The control plane sending them is its own change.
- **Its keep-awake token is minted by the control plane**, narrowed to that one Sprite as the `fly`-minted one is: the keep-awake hold loop stays as it is, and the operator needs no `fly` login on the Mac.
- **Its jobs get GitHub user access tokens through a per-job grant, never a stored gh login.** The Mac asks the control plane for a grant when a job starts and revokes it when the job ends; the job's `gh` and git exchange it for short-lived tokens from the **Code Factory GitHub App**, which act as the operator, for the repos where the App is installed.
- **Only the Mac's console adds or removes one**, as with every worker (ADR 0006, ADR 0007): neither is offered to a remote device, and the API refuses both from one, so a remote device can't spend money or widen access.

## Considered options

- **Write cloud workers' `Host` entries in `~/.ssh/config`:** the simplest, but code-factory would edit a file that is the operator's own. Its own file, which includes theirs, keeps their aliases working and their file untouched.
- **A code-factory agent on the cloud worker instead of SSH:** rejected for the reasons ADR 0007 gives; a cloud worker is reached the same way as any other.
- **A gh sign-in on the cloud worker, as self-run workers have:** a stolen worker would then hand out the operator's whole GitHub account. A per-job grant lapses with the job, and only the control plane holds the refresh token.
- **Installation tokens from the App** in place of user access tokens: they can be narrowed to one repo, but they act as a bot, which the Claude review and many repos' rules ignore.

## Consequences

- Workers' SSH goes through code-factory's own config file always, cloud workers or not.
- The cloud-worker key, the known-hosts file and the config file are in code-factory's folder, so uninstalling with `--zap` removes them; the cloud workers themselves stay in the account until removed.
- The `workers` CLI refuses to remove a cloud worker: that is done in Settings, which deletes it at Code Factory Cloud.
