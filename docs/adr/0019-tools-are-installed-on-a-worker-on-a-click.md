# Tools are installed on a worker when the operator clicks

[ADR 0007](0007-workers-over-plain-ssh.md) had Code Factory install nothing on a worker: it copied its own files there, and the operator installed the tools a job needs. That was the longest part of adding a machine. Now the setup checklist's **Tools** step has an **Install** button. It shows the exact commands, and a second click runs them on the worker over its SSH connection. Still nothing of Code Factory's is installed there and no daemon runs: only the tools a job needs.

The rules, each of which holds for whatever is added to the plan later:

- **The server makes the commands, and the page only names them.** An install plan is made from the last readiness check: ordered commands, each of which may be marked as using sudo or as left to the operator. The page sends a plan's ID and never a command. Nothing the worker said goes into a command either: they are built from the OS and CPU Code Factory knows, the versions it needs and the repos' own list of tools.
- **A plan is run only on the machine it was made for.** The ID is a hash of the plan. Before anything runs, the worker is checked again and its plan made afresh: when the ID differs, the machine changed since the operator read the commands, so nothing runs and the page shows the new ones. Plans are therefore stored nowhere, and a restart loses none.
- **Without root where it can be.** Node and Claude Code go under `~/.local`. What needs the machine's package manager is listed for the operator to run.
- **Downloads are checked where their publisher gives checksums.** They come over HTTPS only. Node, at the version the plugin's `engines.node` asks for, is checked against nodejs.org's `SHASUMS256.txt` before it is unpacked, and `~/.local/bin` links to it last, so a wrong or a broken download installs nothing. Claude Code comes through its own installer, which checks what it downloads.
- **A tool that is good enough isn't touched.** Only what the check found missing or too old is in the plan, so trying again after a failure plans only what is still missing.
- **One install runs per worker at a time, and it ends with its connection.** Each command runs in a process group of its own on the worker. Cancel, a dropped connection and Code Factory quitting all end the script's input, on which the worker's side kills the whole group. The commands run in `~/.code-factory/install`, emptied first and removed afterwards. The worker is checked again however the install ends.
- **Only this machine's console** plans, runs, sees or cancels an install, as with everything else that changes a worker.

## Considered options

- **Copy the tools from the Mac:** the worker would need no way out to the download sites, but the Mac would download builds for other machines and Code Factory would become their distributor.
- **Checksums built into Code Factory:** stronger than the publisher's own list, which comes from the same site as the build. But they would have to be updated with each version, and can't exist for a version a repo asks for, such as Go's.
- **Store each plan under a random ID:** it then has to be kept, aged and compared with the machine anyway. The hash does the comparing.
- **One script for the whole plan:** one round trip, but telling which command failed would mean reading marks out of the output. A command at a time gives each its own output and exit code.

## Consequences

- A worker with no curl can't download anything: the plan leaves curl to the operator first.
- Node lives in a folder of its own, `~/.local/node-v<version>-<os>-<cpu>`, that a later version is put beside. Nothing removes the old one.
- A command stopped halfway may leave part of a tool under `~/.local`; it isn't linked, and the next install writes over it.
- The CLI installs nothing.
