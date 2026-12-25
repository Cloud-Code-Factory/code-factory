# Tools are installed on a worker when the operator clicks

[ADR 0007](0007-workers-over-plain-ssh.md) had Code Factory install nothing on a worker: it copied its own files there, and the operator installed the tools a job needs. That was the longest part of adding a machine. Now the setup checklist's **Tools** step has an **Install** button. It shows the exact commands, and a second click runs them on the worker over its SSH connection. Still nothing of Code Factory's is installed there and no daemon runs: only the tools a job needs.

The rules, each of which holds for whatever is added to the plan later:

- **The server makes the commands, and the page only names them.** An install plan is made from the last readiness check: ordered commands, each of which may be marked as using sudo or as left to the operator. The page sends a plan's ID and never a command. Nothing the worker said goes into a command either: they are built from the OS, CPU and package manager Code Factory knows, the versions it needs and the repos' own list of tools.
- **A plan is run only on the machine it was made for.** The ID is a hash of the plan. Before anything runs, the worker is checked again and its plan made afresh: when the ID differs, the machine changed since the operator read the commands, so nothing runs and the page shows the new ones. Plans are therefore stored nowhere, and a restart loses none.
- **A repo's words never become a command.** Its `go.mod` and its **Commands its jobs need on a worker** are input. A Go version is used only when it matches a strict pattern (`1.25`, `1.25.3`, `1.26rc1`). A command's name is only looked up in a short built-in list, which has the package for each package manager, and the package's name comes from the list. A name that isn't on it, or has no package there, is left to the operator, named with the repos that need it. Only repos that may run on workers count.
- **Go is the highest version those repos ask for.** That is the `go` line of the `go.mod` in the Mac's checkout, or its `toolchain` line when newer. When none can be read the plan still installs one, a version built into Code Factory, and it always says which it chose and why. A Go that is new enough is left alone. An older one is a warning with a plan, and holds back no job: since 1.21 Go usually fetches the version it needs itself, and jobs ran with it before.
- **The repos' packages come last.** A distro may lack one of them, and a failed command ends an install: what every worker needs is in place by then.
- **Without root where it can be.** Node, Claude Code and Go go under `~/.local`. tmux, git, gh, curl and the library Node's arm64 Linux build needs come from the machine's own package manager: apt or dnf on Linux, as root, and Homebrew on macOS, never as root. Only the commands that need root use sudo, each marked before anything runs; a user who is root already gets the same commands without it.
- **sudo can't prompt.** It is only ever run as `sudo -n`, which fails rather than ask. The check tries `sudo -n true`, and only on a machine that lacks a package, since a refused sudo is logged there and may be mailed to its owner. When it would ask for a password, the same commands are left to the operator, to copy, and the others still run. So are they on a Mac whose Homebrew is another user's. With any other package manager the packages are only named.
- **A package's own repository is added only where the distro has no such package.** That is known only once the package lists are read, which is a step of the install itself. So the plan has both ways: the publisher's key or `.repo` file is downloaded unless the distro has the package, without root, and the command that adds the repository does nothing without that file. gh is the one such package today.
- **Downloads are checked where their publisher gives checksums.** They come over HTTPS only. Node, at the version the plugin's `engines.node` asks for, is checked against nodejs.org's `SHASUMS256.txt` before it is unpacked, and `~/.local/bin` links to it last, so a wrong or a broken download installs nothing. Go is checked the same way, against the `.sha256` file beside its build on dl.google.com. Claude Code comes through its own installer, which checks what it downloads.
- **A tool that is good enough isn't touched.** Only what the check found missing or too old is in the plan, so trying again after a failure plans only what is still missing.
- **One install runs per worker at a time, and it ends with its connection.** Each command runs in a process group of its own on the worker. Cancel, a dropped connection and Code Factory quitting all end the script's input, on which the worker's side kills the whole group, through `sudo -n` where the command used it, since only root can end what runs as root. The commands run in `~/.code-factory/install`, emptied first and removed afterwards. The worker is checked again however the install ends.
- **Only this machine's console** plans, runs, sees or cancels an install, as with everything else that changes a worker.

## Considered options

- **Copy the tools from the Mac:** the worker would need no way out to the download sites, but the Mac would download builds for other machines and Code Factory would become their distributor.
- **Checksums built into Code Factory:** stronger than the publisher's own list, which comes from the same site as the build. But they would have to be updated with each version, and can't exist for a version a repo asks for, such as Go's.
- **Store each plan under a random ID:** it then has to be kept, aged and compared with the machine anyway. The hash does the comparing.
- **One script for the whole plan:** one round trip, but telling which command failed would mean reading marks out of the output. A command at a time gives each its own output and exit code.
- **Look for gh in the distro during the check**, and show only the commands for the answer: a machine whose package lists were never read, or are old, would answer wrongly, and dnf may have to download its lists to answer at all.

## Consequences

- A worker with no curl can't download anything: curl comes first, with the other packages, and when those are the operator's the downloads wait until it is there.
- Canceling while dpkg unpacks a package may leave it half installed. apt then says so and names the command that repairs it, `dpkg --configure -a`, which is the operator's to run.
- Node and Go each live in a folder of their own, `~/.local/node-v<version>-<os>-<cpu>` and `~/.local/go<version>.<os>-<cpu>`, that a later version is put beside. Nothing removes the old one.
- A command stopped halfway may leave part of a tool under `~/.local`; it isn't linked, and the next install writes over it.
- The Go for repos with no readable version has to be moved forward by hand: a test only keeps it from falling behind this repo's own.
- The checkout on the Mac may be behind GitHub, and so ask for an older Go than a job's clone does. The next check after a pull says so.
- The CLI installs nothing.
