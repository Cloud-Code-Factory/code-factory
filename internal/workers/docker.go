package workers

import (
	"slices"
	"strings"

	"github.com/Cloud-Code-Factory/code-factory/internal/sessions"
)

// Docker, for a repo that lists docker among its tools (ADR 0019). It is there only when its daemon answers the user that
// sessions run as. Code Factory installs it only when the operator chose that (Setup.DockerPlan), and only on a machine
// with nothing of a Docker there: on Linux Docker Engine in rootless mode, whose daemon is the user's own, and never one
// that runs as root or the docker group, which amounts to root; on macOS Colima. Everything else is the operator's, with
// the command where one is known.

// DockerState is why docker can't be used on a worker; "" when it can, or no repo needs it.
type DockerState string

const (
	DockerMissing DockerState = "missing" // there is no docker command
	DockerStopped DockerState = "stopped" // its daemon can't be reached
	DockerDenied  DockerState = "denied"  // its daemon refuses the user
	DockerSilent  DockerState = "silent"  // its daemon took the call and never answered

	dockerAnswers DockerState = "ok" // what the check prints when it can be used
)

// dockerWhy is each state in words, as the CLI and a refused start say it.
var dockerWhy = map[DockerState]string{
	DockerMissing: "it isn't installed",
	DockerStopped: "its daemon doesn't answer: it isn't running, or docker looks for it elsewhere",
	DockerDenied:  "its daemon refuses the user Code Factory connects as",
	DockerSilent:  "its daemon didn't answer within 10 seconds",
}

// dockerCheck prints "docker <state>": whether the daemon answers `docker version`, asked as a session would be, without
// the forbidden variables. After 10 seconds the worker gives up on it itself, so a daemon that hangs doesn't stall the rest
// of the check. macOS has no timeout command.
func dockerCheck() string {
	return `if ! command -v docker >/dev/null 2>&1; then echo "docker missing"
elif d=$(mktemp -d); then
	(` + sessions.UnsetForbidden() + `exec docker version) </dev/null >"$d/said" 2>&1 &
	p=$!
	n=0
	while [ "$n" -lt 100 ] && kill -0 "$p" 2>/dev/null; do sleep 0.1; n=$((n + 1)); done
	if [ "$n" -ge 100 ] && kill -KILL "$p" 2>/dev/null; then s=silent
	elif wait "$p"; then s=ok
	else case "$(cat "$d/said")" in *"ermission denied"*) s=denied ;; *) s=stopped ;; esac
	fi
	rm -rf "$d" # before it prints: with the connection gone, printing ends the shell
	echo "docker $s"
else echo "docker stopped"
fi
`
}

// dockerFound is what the check found of Docker on a worker where it can't be used.
type dockerFound struct {
	state DockerState
	// has are the facts dockerProbe printed, of the names it knows.
	has map[string]bool
}

// rootUnits are what Docker's packages on Linux run as root.
const rootUnits = "docker.service docker.socket containerd.service"

// dockerProbe prints what there is of a Docker, and what installing one takes, a fact a line. It is run only when docker
// can't be used. "docker-there" is anything of a Docker or a containerd that an install might replace: with it none is
// offered. Units that are only masked (installDocker) are nothing of one: an install cut off before its packages were in
// left them, and the next one carries on.
const dockerProbe = `if [ "$(uname -s)" = Darwin ]; then
	command -v brew >/dev/null 2>&1 && echo docker-brew
	command -v colima >/dev/null 2>&1 && echo docker-colima && echo docker-there
	[ -d /Applications/Docker.app ] && echo docker-desktop && echo docker-there
	[ -d /Applications/OrbStack.app ] && echo docker-there
else
	for f in docker dockerd dockerd-rootless.sh containerd runc; do
		if command -v "$f" >/dev/null 2>&1 || [ -e "/usr/bin/$f" ] || [ -e "/usr/sbin/$f" ] || [ -e "/snap/bin/$f" ]; then echo docker-there; break; fi
	done
	[ -e /var/run/docker.sock ] || [ -e /var/lib/docker ] && echo docker-there
	for u in ` + rootUnits + `; do [ -f "/etc/systemd/system/$u" ] && echo docker-there && break; done
	[ "$(readlink /etc/systemd/system/docker.service 2>/dev/null)" = /dev/null ] && echo docker-masked
	[ -e "${XDG_CONFIG_HOME:-$HOME/.config}/systemd/user/docker.service" ] && echo docker-own && echo docker-there
	command -v dockerd-rootless-setuptool.sh >/dev/null 2>&1 && echo docker-setuptool
	case " $(id -nG 2>/dev/null) " in *" docker "*) echo docker-group ;; esac
	[ "$(id -u 2>/dev/null)" = 0 ] && echo docker-root
	[ -d /run/systemd/system ] && echo docker-systemd
	[ -r /etc/os-release ] && echo "docker-on-$(. /etc/os-release && echo "$ID")"
fi
`

// dockerDistros are the distros Docker has packages of its own for, by their ID in /etc/os-release, each as its download
// site's folder names it.
var dockerDistros = []string{"debian", "ubuntu", "fedora", "centos", "rhel"}

func (d *dockerFound) read(out []byte) {
	if d.state == "" {
		return
	}
	d.has = map[string]bool{}
	for line := range strings.Lines(string(out)) {
		if fact, ok := strings.CutPrefix(strings.TrimSpace(line), "docker-"); ok {
			d.has[fact] = true
		}
	}
}

// distro is the worker's, "" for one Docker has no packages for that manager installs.
func (d dockerFound) distro(manager string) string {
	for _, id := range dockerDistros {
		if d.has["on-"+id] && (manager == "apt") == (id == "debian" || id == "ubuntu") {
			return id
		}
	}
	return ""
}

// readDocker notes why docker can't be used on the worker, and warns that no job runs there of the repos that need it.
func (r *Readiness) readDocker(alias string, state DockerState, needs []RepoTools) {
	var repos []string
	for _, n := range needs {
		if slices.Contains(n.Tools, "docker") {
			repos = append(repos, n.Repo)
		}
	}
	if len(repos) == 0 || state == dockerAnswers {
		return
	}
	if _, known := dockerWhy[state]; !known {
		state = DockerStopped
	}
	r.docker.state = state
	need, their := " needs", "its"
	if len(repos) > 1 {
		need, their = " need", "their"
	}
	r.add(Problem{Kind: ProblemRepoDocker, Repos: repos, Tools: []string{"docker"}, Docker: state,
		Text: strings.Join(repos, ", ") + need + " docker on " + alias + ", and " + dockerWhy[state] + ": none of " + their +
			" jobs run there until it can be used (or is taken off the repo's \"Commands its jobs need on a worker\" list)"})
}

const (
	rootlessGuide = "https://docs.docker.com/engine/security/rootless/"
	colimaGuide   = "https://github.com/abiosoft/colima"
	desktopGuide  = "https://docs.docker.com/desktop/"
)

// dockerPackages are Docker's own on Linux: the engine, its command line, buildx and what rootless mode takes, by package
// manager. newuidmap, which gives the daemon the user's other user IDs, is in uidmap or shadow-utils.
var dockerPackages = map[string][]string{
	"apt": {"docker-ce", "docker-ce-cli", "containerd.io", "docker-buildx-plugin", "docker-ce-rootless-extras", "uidmap", "dbus-user-session"},
	"dnf": {"docker-ce", "docker-ce-cli", "containerd.io", "docker-buildx-plugin", "docker-ce-rootless-extras", "shadow-utils"},
}

// dockerRepository is Docker's own package repository for a distro (dockerDistros), as its install guide adds it. The
// distro's codename is read by the command itself, on the worker.
func dockerRepository(distro string) repository {
	site := "https://download.docker.com/linux/" + distro
	return repository{name: "docker", aptKey: site + "/gpg", keyring: "docker.asc",
		apt: site + ` $(. /etc/os-release && echo "$VERSION_CODENAME") stable`, dnf: site + "/docker-ce.repo", guide: rootlessGuide}
}

// dockerCommandsKnown says whether the commands that install Docker on a machine like this are known, whoever runs them: it
// has nothing of one yet, and what they take is there. Rootless mode isn't for root, and runs as a service of the user's
// own systemd.
func (s system) dockerCommandsKnown(goos string, d dockerFound) bool {
	if d.state != DockerMissing || d.has["there"] || s.root {
		return false
	}
	if goos == "darwin" {
		return s.manager == "brew"
	}
	return dockerPackages[s.manager] != nil && d.distro(s.manager) != "" && d.has["systemd"]
}

// installsDocker says whether Code Factory can install Docker there itself, should the operator choose it.
func (s system) installsDocker(goos string, d dockerFound) bool {
	return s.runs && s.dockerCommandsKnown(goos, d)
}

// colimaCommands install Colima, a Linux machine for Docker on macOS, and start it as a service that starts again at
// login. Homebrew puts buildx where docker doesn't look for it, hence the link.
func colimaCommands(packages string) []string {
	return []string{
		"brew install --formula " + packages,
		`mkdir -p ~/.docker/cli-plugins && ln -sfn "$(brew --prefix)/opt/docker-buildx/bin/docker-buildx" ~/.docker/cli-plugins/docker-buildx`,
		"brew services start colima",
	}
}

// installDocker are the commands that install Docker where dockerCommandsKnown. refreshed is as for installPackages;
// noCurl says that curl, which downloads the repository's key or file, has to come first.
//
// On Linux the packages also bring a daemon that runs as root, which Debian's start at once and with the machine. Its units
// are masked before the packages go in, and stay so: wherever the install is cut off, nothing of Docker's runs as root.
// They aren't unmasked and disabled afterwards, as Debian's deb-systemd-helper couldn't note a masked unit as installed: at
// the packages' next update it would take it for a new one, enable it and start it. The user's own daemon is a unit of
// their systemd, which the system's masks don't touch. dockerd-rootless-setuptool.sh, from Docker's package, makes the user's own daemon a service of their systemd,
// and makes it docker's current context, in ~/.docker/config.json: any session finds it there, with no DOCKER_HOST.
// Lingering starts that systemd, and so the daemon, with the machine and keeps it with nobody signed in.
func (s system) installDocker(goos string, d dockerFound, refreshed, noCurl bool) []InstallCommand {
	var out []InstallCommand
	if goos == "darwin" {
		cmds := colimaCommands("colima docker docker-buildx")
		if s.runs {
			// Its first start downloads its machine, long after the service has started.
			cmds = append(cmds, `n=0; until docker version >/dev/null 2>&1; do n=$((n + 1)); [ "$n" -lt 120 ] || { tail -n 20 "$(brew --prefix)/var/log/colima.log"; exit 1; }; sleep 5; done`)
		}
		for _, c := range cmds {
			out = append(out, InstallCommand{Command: c})
		}
		return out
	}
	m, r, as := packageManagers[s.manager], dockerRepository(d.distro(s.manager)), s.as()
	if s.manager == "apt" {
		// Docker's packages can't be beside a distro's own of the same things: apt would take those out.
		m.install, m.byHand = m.install+" --no-remove", m.byHand+" --no-remove"
	}
	refresh := m.refresh != "" && !refreshed
	if noCurl {
		out, refresh = s.packageCommands(m, []string{"curl"}, nil, refresh), false
	}
	packages := s.packageCommands(m, dockerPackages[s.manager], &r, refresh)
	install := len(packages) - 1 // masked no sooner: a repository that can't be added leaves nothing behind
	out = append(out, packages[:install]...)
	out = append(out, InstallCommand{Command: as + "systemctl mask " + rootUnits, Sudo: true}, packages[install])
	for _, c := range []string{
		// 65,536 user and group IDs of the user's own, after those others have: useradd gives most users some already.
		`u=$(id -un); grep -Eqs "^($u|$(id -u)):" /etc/subuid && grep -Eqs "^($u|$(id -u)):" /etc/subgid || { ` +
			`s=$(cat /etc/subuid /etc/subgid 2>/dev/null | awk -F: 'BEGIN { s = 100000 } $2 + $3 > s { s = $2 + $3 } END { printf "%d", s }') && ` +
			as + `usermod --add-subuids "$s-$((s + 65535))" --add-subgids "$s-$((s + 65535))" "$u"; }`,
		as + "modprobe -a nf_tables ip_tables || true", // the setup tool wants the one iptables uses loaded
		as + `loginctl enable-linger "$(id -un)"`,
	} {
		out = append(out, InstallCommand{Command: c, Sudo: true})
	}
	// The user's systemd may still be starting, or have started before the packages brought its D-Bus.
	const own = `export XDG_RUNTIME_DIR="/run/user/$(id -u)"; `
	for _, c := range []string{
		own + "for i in 1 2 3 4 5 6 7 8 9 10; do systemctl --user daemon-reload && break; sleep 1; done; systemctl --user start dbus.socket",
		own + "dockerd-rootless-setuptool.sh install",
	} {
		out = append(out, InstallCommand{Command: c})
	}
	return out
}

// dockerByHand is the operator's step for a Docker that can't be used: what installs it where there is none, and what
// gets the one there to answer. It has no command where none is sure to fit. Nothing here adds the user to the docker
// group.
func (s system) dockerByHand(goos string, d dockerFound, noCurl, cloud bool) InstallCommand {
	step := func(command, guide string, sudo bool) InstallCommand {
		return InstallCommand{Command: command, Sudo: sudo, ByOperator: true, Guide: guide}
	}
	s.runs = false // the operator's sudo may ask
	if goos == "darwin" {
		switch {
		case s.dockerCommandsKnown(goos, d), d.state == DockerMissing && s.manager == "" && !d.has["there"]:
			c := oneCommand(s.installDocker(goos, d, false, noCurl), false)
			c.Guide = colimaGuide
			return c
		case d.state == DockerMissing:
			return step("", colimaGuide, false)
		case d.has["colima"] && d.has["brew"]:
			return step("brew services restart colima", colimaGuide, false)
		case d.has["colima"]:
			return step("colima start", colimaGuide, false)
		case d.has["desktop"]:
			return step("open -a Docker", desktopGuide, false)
		case d.has["brew"] && !d.has["there"]: // docker's command line alone
			return step(strings.Join(colimaCommands("colima docker-buildx"), " && "), colimaGuide, false)
		}
		return step("", colimaGuide, false)
	}
	if !cloud && s.dockerCommandsKnown(goos, d) {
		c := oneCommand(s.installDocker(goos, d, false, noCurl), true)
		c.Guide = rootlessGuide
		return c
	}
	if d.state == DockerMissing || cloud || !d.has["systemd"] {
		return step("", rootlessGuide, false)
	}
	switch as := "sudo "; {
	case d.has["root"], d.has["group"] && !d.has["own"] && !d.has["masked"]: // the daemon that runs as root is the one it uses
		if d.has["root"] {
			as = ""
		}
		if d.state == DockerDenied {
			break
		}
		if d.state == DockerSilent {
			return step(as+"systemctl restart docker", "", as != "")
		}
		return step(as+"systemctl enable --now docker", "", as != "")
	case d.has["setuptool"]:
		// It leaves a service that is there as it is, and starts it.
		command := `dockerd-rootless-setuptool.sh install && sudo loginctl enable-linger "$(id -un)"`
		if d.has["own"] && d.state == DockerSilent {
			command = "systemctl --user restart docker && " + command
		}
		return step(command, rootlessGuide, true)
	}
	return step("", rootlessGuide, false)
}
