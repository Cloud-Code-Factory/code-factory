# Tools are installed on a worker when the operator clicks

> Amended by [ADR 0020](0020-a-wall-display-runs-as-the-workers-user.md): a wall display is set up on a worker by the same rules, and puts files of Code Factory's own there that stay.

> Amended by #295: a repo's settings may give the operator's own install commands. See [the amendment](#amendment-the-operators-own-install-commands). The rules below are as amended.

> Amended by #291: a repo may have no checkout on the Mac, so its `go.mod` may be read from GitHub.

[ADR 0007](0007-workers-over-plain-ssh.md) had Code Factory install nothing on a worker: it copied its own files there, and the operator installed the tools a job needs. That was the longest part of adding a machine. Now the setup checklist's **Tools** step has an **Install** button. It shows the exact commands, and a second click runs them on the worker over its SSH connection. Still nothing of Code Factory's is installed there and no daemon runs: only the tools a job needs.

The rules, each of which holds for whatever is added to the plan later:

- **The server makes the commands, and the page only names them.** An install plan is made from the last readiness check: ordered commands, each of which may be marked as using sudo or as left to the operator. The page sends a plan's ID and never a command. Nothing the worker said goes into a command either: they are built from the OS, CPU and package manager Code Factory knows, the versions it needs and the repos' own list of tools, or are the operator's own, given on the Mac.
- **A plan is run only on the machine it was made for.** The ID is a hash of the plan. Before anything runs, the worker is checked again and its plan made afresh: when the ID differs, the machine changed since the operator read the commands, so nothing runs and the page shows the new ones. Plans are therefore stored nowhere, and a restart loses none.
- **A repo's words never become a command; the operator's, given on the Mac, do.** A repo's `go.mod` and its **Commands its jobs need on a worker** are input. A Go version is used only when it matches a strict pattern (`1.25`, `1.25.3`, `1.26rc1`). A command's name is only looked up in a short built-in list, which has the package for each package manager, and the package's name comes from the list. A name that isn't on it, or has no package there, and that the operator gave no command for, is left to them, named with the repos that need it. Only repos that may run on workers count.
- **Go is the highest version those repos ask for.** That is the `go` line of the `go.mod` in the Mac's checkout, or its `toolchain` line when newer. For a repo's own clone (`~/code-factory/<owner>/<repo>`) it is the one on the default branch as last fetched there, since nobody pulls in that clone, and for a repo with no clone on the Mac the one on GitHub's default branch. When none can be read the plan still installs one, a version built into Code Factory, and it always says which it chose and why. A Go that is new enough is left alone. An older one is a warning with a plan, and holds back no job: since 1.21 Go usually fetches the version it needs itself, and jobs ran with it before.
- **The repos' packages come last.** A distro may lack one of them, and a failed command ends an install: what every worker needs is in place by then.
- **Without root where it can be.** Node, Claude Code and Go go under `~/.local`. tmux, git, gh, curl and the library Node's arm64 Linux build needs come from the machine's own package manager: apt or dnf on Linux, as root, and Homebrew on macOS, never as root. Only the commands that need root use sudo, each marked before anything runs; a user who is root already gets the same commands without it.
- **sudo can't prompt.** It is only ever run as `sudo -n`, which fails rather than ask. The check tries `sudo -n true`, and only on a machine that lacks a package, since a refused sudo is logged there and may be mailed to its owner. When it would ask for a password, the same commands are left to the operator, to copy, and the others still run. So are they on a Mac whose Homebrew is another user's. With any other package manager the packages are only named.
- **A package's own repository is added only where the distro has no such package.** That is known only once the package lists are read, which is a step of the install itself. So the plan has both ways: the publisher's key or `.repo` file is downloaded unless the distro has the package, without root, and the command that adds the repository does nothing without that file. gh is such a package, and so is Docker (below).
- **Downloads are checked where their publisher gives checksums.** They come over HTTPS only. Node, at the version the plugin's `engines.node` asks for, is checked against nodejs.org's `SHASUMS256.txt` before it is unpacked, and `~/.local/bin` links to it last, so a wrong or a broken download installs nothing. Go is checked the same way, against the `.sha256` file beside its build on dl.google.com. Claude Code comes through its own installer, which checks what it downloads.
- **A tool that is good enough isn't touched.** Only what the check found missing or too old is in the plan, so trying again after a failure plans only what is still missing.
- **One install runs per worker at a time, and it ends with its connection.** Each command runs in a process group of its own on the worker. Cancel, a dropped connection and Code Factory quitting all end the script's input, on which the worker's side kills the whole group, through `sudo -n` where the command used it, since only root can end what runs as root. The commands run in `~/.code-factory/install`, emptied first and removed afterwards. The worker is checked again however the install ends.
- **Docker only when the operator chose it**, for that worker and that install. Any use of the usual Docker daemon amounts to root on the machine, and jobs run there unattended. So for a repo that lists `docker` there are two plans. The one without the choice leaves Docker to the operator, and the one with it has Docker's commands last. The page shows the second once a box is ticked, off by default, that says what Docker lets jobs do. It sends the choice beside the plan's ID, and the server makes the plan the choice asks for: the ID of one doesn't run the other. The choice is saved nowhere.
- **A Docker of the user's own, never root's.** On Linux it is Docker Engine in rootless mode, from Docker's own apt or dnf repository, for the distros Docker has packages for. The packages bring a daemon that runs as root, and on Debian and Ubuntu start it at once and with the machine. So the plan masks its units (`docker.service`, `docker.socket` and `containerd.service`) before the packages go in, which systemd allows for units that aren't there yet, and leaves them masked: at no point, wherever the install is cut off, does it run. The user's own daemon is a unit of their own systemd, which those masks don't touch. The user gets a range of user IDs if they have none, lingering, which starts their systemd with the machine, and Docker's own setup tool, which makes the daemon a service there. The tool also makes that daemon docker's current context, in `~/.docker/config.json`, so a session finds it with no `DOCKER_HOST`. The user is never added to the `docker` group. On macOS it is Colima, as a Homebrew service.
- **docker is there only when its daemon answers** the user sessions run as, in their environment. The worker itself gives up on `docker version` after 10 seconds. Why it can't be used is part of the problem: missing, stopped, refused or silent.
- **A Docker that is there is the operator's.** It is offered only on a machine with nothing of one: no `docker`, `dockerd`, `containerd`, `runc`, socket, data folder or, on macOS, Colima, Docker Desktop or OrbStack. apt is told to remove nothing, as Docker's packages conflict with a distro's own. One whose daemon can't be used gets a step for the operator, with the command where one is known to fit.
- **Only the Mac's console** plans, runs, sees or cancels an install, as with everything else that changes a worker.

## Amendment: the operator's own install commands

A tool Code Factory doesn't know was the operator's to install by hand, on each worker and again on each new one. Now the repo's settings can give an install command for each command its jobs need on a worker. It is shell that `/bin/sh` runs, the same for every worker. The rules above hold for it, and these:

- **It comes from the Mac alone.** It is saved in the Mac's config, never read from the repo: whoever can push there must not be able to choose what runs on a worker. A remote device sees it, and its edit is refused whole when it carries one ([ADR 0009](0009-remote-devices-name-no-folders.md)).
- **It wins over the built-in one**, for the common packages and for Go. `docker` and what every worker needs or has with Node keep their own rules, and are refused one.
- **Different commands for one tool run nothing**, the built-in one included. Nobody can say which of the repos is right, so the tool is left to the operator with the repos named. Where only one repo gives a command, or all give the same, it runs once for all of them, and so does one command for several tools.
- **Own commands come after everything known to work**, and before Docker, which has a choice of its own: one that fails holds back as little as possible. Go's comes first among them, as another's may use it. One for curl is the exception where Code Factory's own downloads need curl: it comes before everything then, in place of the package. Where it is left to the operator, what is downloaded waits until curl is there.
- **It runs as it was written.** One with `sudo` as a word is marked, and left to the operator where sudo would ask for a password. Nothing is rewritten to `sudo -n`: with no terminal and no input, a sudo that wants a password fails anyway. One hidden in a script it downloads isn't looked for.
- **A repo's settings ask for one only where the plan would have none.** They go by each worker's last check and the plan's own rules, worked out on the server, so the two can't disagree. For that every check also looks for Go and the common commands, listed or not. One that is missing and that no repo lists is no problem, is in no plan and holds no job back.
- **Success is what the check finds.** When a command succeeded and the check afterwards doesn't find its tool, the step says that, as the tool may be somewhere not on the `PATH` Code Factory uses.

Turned down:

- **A file in the repo with the install steps:** they would be kept with the code that needs them, but anyone who can push, or get a pull request merged, could then run commands on the workers.
- **Installing before a job**, or when a worker is added: no click, but commands would run with nobody having read them for that machine, and a slow or failing install would look like a slow or failing job.
- **One script per repo**, for all its tools: the plan couldn't tell which tool a script is for, so it couldn't run only what is missing, or see that two repos disagree about one tool.
- **Asking for a version:** each tool says its version in its own way, and two repos on one worker may want different ones, which one `PATH` can't give. A command can pin a version, or install a version manager.

## Considered options

- **Copy the tools from the Mac:** the worker would need no way out to the download sites, but the Mac would download builds for other machines and Code Factory would become their distributor.
- **Checksums built into Code Factory:** stronger than the publisher's own list, which comes from the same site as the build. But they would have to be updated with each version, and can't exist for a version a repo asks for, such as Go's.
- **Store each plan under a random ID:** it then has to be kept, aged and compared with the machine anyway. The hash does the comparing.
- **One script for the whole plan:** one round trip, but telling which command failed would mean reading marks out of the output. A command at a time gives each its own output and exit code.
- **Look for gh in the distro during the check**, and show only the commands for the answer: a machine whose package lists were never read, or are old, would answer wrongly, and dnf may have to download its lists to answer at all.

- **Docker Engine as usual, with the user in the `docker` group:** simpler, and what most guides say, but it gives every unattended job root on the machine.
- **The distro's own Docker packages:** no other repository, but their rootless setup tool isn't on the `PATH`, and buildx is missing from some.
- **Disable root's daemon once the packages are in:** an install cut off in between leaves it running, and starting with the machine.
- **Unmask the units again at the end, and disable them:** nothing would be left masked. But Debian's `deb-systemd-helper` can't enable a masked unit when it is installed, and so doesn't record it. At the packages' next update it takes the unit for a new one and enables it, and root's daemon starts.
- **Set `DOCKER_HOST` for sessions:** Code Factory would have to know which daemon a worker uses. The context is Docker's own way, and works for the operator's terminal too.

## Consequences

- An install of Docker that fails or is canceled before its packages are in leaves at most the masks, and is offered again. After, it leaves a Docker there, so it isn't offered again: the step shows the setup tool's command for the operator to run. Root's daemon is masked either way.
- An operator who wants the usual Docker on that machine after all has to run `sudo systemctl unmask docker.service docker.socket containerd.service` first.
- Rootless mode needs systemd and a user who isn't root, so Docker is the operator's to set up elsewhere, and on a cloud worker.

- A worker with no curl can't download anything: curl comes first, with the other packages, and when those are the operator's the downloads wait until it is there.
- Canceling while dpkg unpacks a package may leave it half installed. apt then says so and names the command that repairs it, `dpkg --configure -a`, which is the operator's to run.
- Node and Go each live in a folder of their own, `~/.local/node-v<version>-<os>-<cpu>` and `~/.local/go<version>.<os>-<cpu>`, that a later version is put beside. Nothing removes the old one.
- A command stopped halfway may leave part of a tool under `~/.local`; it isn't linked, and the next install writes over it.
- The Go for repos with no readable version has to be moved forward by hand: a test only keeps it from falling behind this repo's own.
- The checkout on the Mac may be behind GitHub, and so ask for an older Go than a job's clone does. The next check after a pull says so.
- The CLI installs nothing.
