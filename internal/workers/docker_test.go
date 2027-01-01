package workers_test

import (
	"os/exec"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// dockerWorker is a worker box with this docker, and the machine's own commands that the check asks it with.
func dockerWorker(t *testing.T, body string) *fakeSSH {
	t.Helper()
	f := newFakeSSH(t)
	f.worker("box", "Linux", "x86_64", 4)
	f.tool("box", "make", "exit 0")
	f.tool("box", "docker", body)
	for _, name := range []string{"mktemp", "sleep", "cat", "rm", "touch"} {
		path, err := exec.LookPath(name)
		if err != nil {
			t.Fatal(err)
		}
		f.tool("box", name, "exec "+path+` "$@"`)
	}
	return f
}

// docker is there only when its daemon answers. Without, the check says why, and only the repos that need it are held back.
func TestADockerWhoseDaemonDoesntAnswerIsLacking(t *testing.T) {
	t.Parallel()
	needs := []workers.RepoTools{{Repo: "acme/api", Tools: []string{"docker"}}, {Repo: "acme/web", Tools: []string{"make"}}}
	for name, c := range map[string]struct {
		body  string
		state workers.DockerState
		says  string
	}{
		"it answers":                  {`[ "$1" = version ]`, "", ""},
		"it isn't running":            {"echo 'Cannot connect to the Docker daemon at unix:///var/run/docker.sock. Is the docker daemon running?' >&2; exit 1", workers.DockerStopped, "its daemon doesn't answer"},
		"refused":                     {"echo 'permission denied while trying to connect to the docker API at unix:///var/run/docker.sock' >&2; exit 1", workers.DockerDenied, "refuses the user"},
		"refused, in older words":     {"echo 'Got permission denied while trying to connect to the Docker daemon socket' >&2; exit 1", workers.DockerDenied, "refuses the user"},
		"its failure says it answers": {`[ -z "$ANTHROPIC_API_KEY$CLAUDE_CONFIG_DIR" ] || exit 0; echo "docker ok"; echo "tool docker"; echo "error" >&2; exit 1`, workers.DockerStopped, "its daemon doesn't answer"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := dockerWorker(t, c.body)
			r := f.ssh().Check(t.Context(), "box", accounts, needs...)
			if r.Status != workers.Ready {
				t.Errorf("%s: the whole worker is held back: %+v", c.body, r)
			}
			held := r.HoldsBack(config.Repo{Name: "acme/api", WorkerTools: []string{"docker"}}, workers.StartsJob)
			if other := r.HoldsBack(config.Repo{Name: "acme/web", WorkerTools: []string{"make"}}, workers.StartsJob); other != "" {
				t.Errorf("%s: another repo's jobs are held back: %s", c.body, other)
			}
			if c.state == "" {
				if len(r.Problems) != 0 || held != "" || !r.Tools["docker"] {
					t.Errorf("a docker that answers: %+v, %s", r, held)
				}
				return
			}
			if len(r.Problems) != 1 || r.Problems[0].Kind != workers.ProblemRepoDocker || r.Problems[0].Docker != c.state || r.Problems[0].Blocks ||
				!slices.Equal(r.Problems[0].Repos, []string{"acme/api"}) || !strings.Contains(r.Problems[0].Text, c.says) {
				t.Errorf("%s: %+v", c.body, r.Problems)
			}
			if !slices.Equal(r.Lacks([]string{"docker"}), []string{"docker"}) || !strings.Contains(held, c.says) {
				t.Errorf("%s: lacks %q, held back: %q", c.body, r.Lacks([]string{"docker"}), held)
			}
		})
	}
}

// The worker itself gives up on a daemon that never answers, and the rest of the check is as it would be.
func TestADockerDaemonThatHangsDoesntHangTheCheck(t *testing.T) {
	t.Parallel()
	f := dockerWorker(t, "exec sleep 60")
	start := time.Now()
	r := f.ssh().Check(t.Context(), "box", accounts, workers.RepoTools{Repo: "acme/api", Tools: []string{"docker"}})
	if took := time.Since(start); took > 40*time.Second {
		t.Errorf("the check took %s", took)
	}
	if r.Status != workers.Ready || len(r.Accounts) != 2 || len(r.Problems) != 1 || r.Problems[0].Docker != workers.DockerSilent {
		t.Errorf("readiness %+v", r)
	}
}

// With no repo that needs it, docker isn't even run.
func TestDockerIsLeftAloneWhenNoRepoNeedsIt(t *testing.T) {
	t.Parallel()
	f := dockerWorker(t, `touch "$HOME/ran"; exit 1`)
	r := f.ssh().Check(t.Context(), "box", accounts, workers.RepoTools{Repo: "acme/api", Tools: []string{"make"}})
	if len(r.Problems) != 0 || strings.Contains(workers.ProbeScript(f.ssh(), accounts), "docker") {
		t.Errorf("readiness %+v", r)
	}
	if exec.Command("test", "-e", f.dir+"/box/home/ran").Run() == nil {
		t.Error("docker was run")
	}
	if s := (workers.Setup{Last: &r}); s.Plan() != nil || s.DockerPlan() != nil {
		t.Errorf("planned: %+v, %+v", s.Plan(), s.DockerPlan())
	}
}

// The scripts of the check are ones a plain sh reads.
func TestTheProbesAreShell(t *testing.T) {
	t.Parallel()
	for _, s := range []string{workers.DockerProbe, workers.DockerProbe + workers.SystemProbe} {
		if out, err := exec.Command("sh", "-n", "-c", s).CombinedOutput(); err != nil {
			t.Errorf("%s\n%s", out, s)
		}
	}
}

const (
	aptDocker  = "docker-ce docker-ce-cli containerd.io docker-buildx-plugin docker-ce-rootless-extras uidmap dbus-user-session"
	dnfDocker  = "docker-ce docker-ce-cli containerd.io docker-buildx-plugin docker-ce-rootless-extras shadow-utils"
	brewDocker = "brew install --formula colima docker docker-buildx"
	brewLink   = `mkdir -p ~/.docker/cli-plugins && ln -sfn "$(brew --prefix)/opt/docker-buildx/bin/docker-buildx" ~/.docker/cli-plugins/docker-buildx`
	userBus    = `export XDG_RUNTIME_DIR="/run/user/$(id -u)"; `
	busCommand = userBus + "for i in 1 2 3 4 5 6 7 8 9 10; do systemctl --user daemon-reload && break; sleep 1; done; systemctl --user start dbus.socket"
	setUp      = userBus + "dockerd-rootless-setuptool.sh install"
)

func subIDs(as string) string {
	return `u=$(id -un); grep -Eqs "^($u|$(id -u)):" /etc/subuid && grep -Eqs "^($u|$(id -u)):" /etc/subgid || { ` +
		`s=$(cat /etc/subuid /etc/subgid 2>/dev/null | awk -F: 'BEGIN { s = 100000 } $2 + $3 > s { s = $2 + $3 } END { printf "%d", s }') && ` +
		as + `usermod --add-subuids "$s-$((s + 65535))" --add-subgids "$s-$((s + 65535))" "$u"; }`
}

// maskUnits keeps the packages' daemons, which run as root, from ever starting.
const maskUnits = "systemctl mask docker.service docker.socket containerd.service"

// rootless are the commands from the one that installs Docker's packages on.
func rootless(install string) []string {
	return []string{
		"sudo docker: sudo -n " + maskUnits,
		"sudo docker: sudo -n " + install,
		"sudo docker: " + subIDs("sudo -n "),
		"sudo docker: sudo -n modprobe -a nf_tables ip_tables || true",
		`sudo docker: sudo -n loginctl enable-linger "$(id -un)"`,
		"docker: " + busCommand,
		"docker: " + setUp,
	}
}

// aptRepository are the commands that add Docker's own repository for a distro, after "docker: ".
func aptRepository(distro string) (gets, adds string) {
	site := "https://download.docker.com/linux/" + distro
	return "apt-cache show docker-ce >/dev/null 2>&1 || curl --proto '=https' -f#LO " + site + "/gpg",
		"[ ! -f gpg ] || { sudo -n install -D -m 644 gpg /etc/apt/keyrings/docker.asc && " +
			`echo "deb [arch=$(dpkg --print-architecture) signed-by=/etc/apt/keyrings/docker.asc] ` + site + ` $(. /etc/os-release && echo "$VERSION_CODENAME") stable" | ` +
			"sudo -n tee /etc/apt/sources.list.d/docker.list && sudo -n apt-get update || { sudo -n rm -f /etc/apt/sources.list.d/docker.list; false; }; }"
}

// Docker is in no plan unless the operator chose it, and then in the one for the machine: Docker's own signed packages and
// a daemon of the user's own on Linux, Colima on macOS. It is only offered where none of it is there yet and Code Factory
// can do all of it.
func TestInstallPlanWithDocker(t *testing.T) {
	t.Parallel()
	apt, dnf, brew := workers.System{Manager: "apt", Runs: true}, workers.System{Manager: "dnf", Runs: true}, workers.System{Manager: "brew", Runs: true}
	aptPlan := func(distro string) []string {
		gets, adds := aptRepository(distro)
		return append([]string{"sudo docker: sudo -n apt-get update", "docker: " + gets, "sudo docker: " + adds},
			rootless("env DEBIAN_FRONTEND=noninteractive apt-get install -y --no-remove "+aptDocker)...)
	}
	noCurl := func(s workers.System) workers.System { s.NoCurl = true; return s }
	root := workers.System{Manager: "apt", Runs: true, Root: true}
	for name, c := range map[string]struct {
		on    workers.System
		os    string
		state workers.DockerState
		facts []string
		want  []string // nil: not offered
	}{
		"Debian": {apt, "linux", workers.DockerMissing, []string{"on-debian", "systemd"}, aptPlan("debian")},
		"Ubuntu": {apt, "linux", workers.DockerMissing, []string{"on-ubuntu", "systemd"}, aptPlan("ubuntu")},
		"Fedora": {dnf, "linux", workers.DockerMissing, []string{"on-fedora", "systemd"}, append([]string{
			"docker: dnf -yq repoquery docker-ce 2>/dev/null | grep -q . || curl --proto '=https' -f#LO https://download.docker.com/linux/fedora/docker-ce.repo",
			"sudo docker: [ ! -f docker-ce.repo ] || { sudo -n install -m 644 docker-ce.repo /etc/yum.repos.d/docker-ce.repo && sudo -n dnf -yq makecache || { sudo -n rm -f /etc/yum.repos.d/docker-ce.repo; false; }; }"},
			rootless("dnf install -y "+dnfDocker)...)},
		"no curl": {noCurl(apt), "linux", workers.DockerMissing, []string{"on-debian", "systemd"},
			append([]string{"sudo docker: sudo -n apt-get update", "sudo docker: sudo -n env DEBIAN_FRONTEND=noninteractive apt-get install -y --no-remove curl"}, aptPlan("debian")[1:]...)},
		"macOS": {brew, "darwin", workers.DockerMissing, []string{"brew"}, []string{"docker: " + brewDocker, "docker: " + brewLink, "docker: brew services start colima",
			`docker: n=0; until docker version >/dev/null 2>&1; do n=$((n + 1)); [ "$n" -lt 120 ] || { tail -n 20 "$(brew --prefix)/var/log/colima.log"; exit 1; }; sleep 5; done`}},

		"sudo with a password":    {workers.System{Manager: "apt"}, "linux", workers.DockerMissing, []string{"on-debian", "systemd"}, nil},
		"root":                    {root, "linux", workers.DockerMissing, []string{"on-debian", "systemd", "root"}, nil},
		"no systemd":              {apt, "linux", workers.DockerMissing, []string{"on-debian"}, nil},
		"another distro":          {apt, "linux", workers.DockerMissing, []string{"on-kali", "systemd"}, nil},
		"another package manager": {workers.System{}, "linux", workers.DockerMissing, []string{"on-debian", "systemd"}, nil},
		"a Docker is there":       {apt, "linux", workers.DockerMissing, []string{"on-debian", "systemd", "there"}, nil},
		"its daemon is stopped":   {apt, "linux", workers.DockerStopped, []string{"on-debian", "systemd"}, nil},
		"the user is refused":     {apt, "linux", workers.DockerDenied, []string{"on-debian", "systemd"}, nil},
		"Colima is there":         {brew, "darwin", workers.DockerMissing, []string{"brew", "colima", "there"}, nil},
		"macOS without Homebrew":  {workers.System{}, "darwin", workers.DockerMissing, nil, nil},
	} {
		r := workers.Readiness{OS: c.os, Arch: "arm64"}.On(c.on).WithDocker(c.state, c.facts...)
		setup := workers.Setup{Last: &r, Accounts: needed()}
		plan, with := setup.Plan(), setup.DockerPlan()
		if got := lines(with); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n got %q\nwant %q", name, got, c.want)
		}
		// Not chosen, nothing of it runs: it is a step for the operator, for the repo that needs it.
		if plan == nil || plan.ID != "" || len(plan.Runs()) != 0 || len(plan.Commands) != 1 || !slices.Equal(plan.Commands[0].Tools, []string{"docker"}) ||
			!slices.Equal(plan.Commands[0].Repos, []string{"acme/api"}) {
			t.Errorf("%s: without the choice: %+v", name, plan)
		}
		if with != nil && (with.ID == "" || with.Commands[0].Tools[0] != "docker" || !slices.Equal(with.Commands[0].Repos, []string{"acme/api"})) {
			t.Errorf("%s: %+v", name, with)
		}
		for _, p := range []*workers.InstallPlan{plan, with} {
			for _, l := range lines(p) {
				if strings.Contains(l, "-aG") || strings.Contains(l, "groupadd") || strings.Contains(l, "gpasswd") || strings.Contains(l, "| sh") || strings.Contains(l, "| bash") {
					t.Errorf("%s: %s", name, l)
				}
			}
			if p == nil {
				continue
			}
			for _, cmd := range p.Commands {
				if out, err := exec.Command("sh", "-n", "-c", cmd.Command).CombinedOutput(); err != nil {
					t.Errorf("%s: %s isn't a shell command: %s", name, cmd.Command, out)
				}
			}
		}
		for _, other := range []workers.Setup{{Last: &r, Remote: true}, {Last: &r, Cloud: true}} {
			if other.DockerPlan() != nil {
				t.Errorf("%s: offered on a cloud worker or to a remote device", name)
			}
		}
	}

	// Beside other tools, the plan for those stays as it is without the choice, and has another ID with it.
	r := workers.Readiness{OS: "linux", Arch: "amd64", Problems: []workers.Problem{{Kind: workers.ProblemTool, Tools: []string{"tmux"}}}}.On(apt).
		WithDocker(workers.DockerMissing, "on-debian", "systemd")
	setup := workers.Setup{Last: &r, Accounts: needed()}
	plan, with := setup.Plan(), setup.DockerPlan()
	if plan.ID == "" || plan.ID == with.ID || len(plan.Runs()) != 2 || !reflect.DeepEqual(with.Commands[:2], plan.Runs()) || strings.Contains(strings.Join(lines(with)[2:], "\n"), ": sudo -n apt-get update\n") {
		t.Errorf("without:\n%q\nwith:\n%q", lines(plan), lines(with))
	}
}

// The operator's step is the one for the system, and for a Docker that is there the one that gets it to answer.
func TestTheOperatorsStepForDocker(t *testing.T) {
	t.Parallel()
	const linger = ` && sudo loginctl enable-linger "$(id -un)"`
	gets, adds := aptRepository("debian")
	adds = strings.ReplaceAll(adds, "sudo -n ", "sudo ")
	apt := workers.System{Manager: "apt"}
	for name, c := range map[string]struct {
		on    workers.System
		os    string
		state workers.DockerState
		facts []string
		cloud bool
		want  string
		guide string
	}{
		"Linux": {apt, "linux", workers.DockerMissing, []string{"on-debian", "systemd"}, false,
			`(cd "$(mktemp -d)" && sudo apt-get update && { ` + gets + "; } && { " + adds + "; } && sudo " + maskUnits + " && sudo apt-get install -y --no-remove " + aptDocker +
				" && { " + subIDs("sudo ") + "; } && { sudo modprobe -a nf_tables ip_tables || true; }" +
				linger + " && { " + busCommand + "; } && { " + setUp + "; })", "rootless"},
		"macOS":                             {workers.System{}, "darwin", workers.DockerMissing, nil, false, brewDocker + " && " + brewLink + " && brew services start colima", "colima"},
		"part of one on Linux":              {apt, "linux", workers.DockerMissing, []string{"on-debian", "systemd", "there"}, false, "", "rootless"},
		"Colima with no docker":             {workers.System{Manager: "brew", Runs: true}, "darwin", workers.DockerMissing, []string{"brew", "colima", "there"}, false, "", "colima"},
		"a cloud worker":                    {apt, "linux", workers.DockerMissing, []string{"on-debian", "systemd"}, true, "", "rootless"},
		"refused, with the setup tool":      {apt, "linux", workers.DockerDenied, []string{"systemd", "setuptool", "there"}, false, "dockerd-rootless-setuptool.sh install" + linger, "rootless"},
		"refused":                           {apt, "linux", workers.DockerDenied, []string{"systemd", "there"}, false, "", "rootless"},
		"a stopped daemon of the user's":    {apt, "linux", workers.DockerStopped, []string{"systemd", "setuptool", "own", "there"}, false, "dockerd-rootless-setuptool.sh install" + linger, "rootless"},
		"a hung daemon of the user's":       {apt, "linux", workers.DockerSilent, []string{"systemd", "setuptool", "own", "there"}, false, "systemctl --user restart docker && dockerd-rootless-setuptool.sh install" + linger, "rootless"},
		"a stopped daemon the user may use": {apt, "linux", workers.DockerStopped, []string{"systemd", "group", "there"}, false, "sudo systemctl enable --now docker", ""},
		"cut off, by a user in the group":   {apt, "linux", workers.DockerStopped, []string{"systemd", "group", "masked", "setuptool", "there"}, false, "dockerd-rootless-setuptool.sh install" + linger, "rootless"},
		"a hung one, as root":               {apt, "linux", workers.DockerSilent, []string{"systemd", "root", "there"}, false, "systemctl restart docker", ""},
		"a stopped Colima":                  {workers.System{}, "darwin", workers.DockerStopped, []string{"brew", "colima", "there"}, false, "brew services restart colima", "colima"},
		"a stopped Docker Desktop":          {workers.System{}, "darwin", workers.DockerStopped, []string{"brew", "desktop", "there"}, false, "open -a Docker", "desktop"},
		"no daemon at all on macOS":         {workers.System{}, "darwin", workers.DockerStopped, []string{"brew"}, false, strings.Replace(brewDocker, " docker ", " ", 1) + " && " + brewLink + " && brew services start colima", "colima"},
	} {
		r := workers.Readiness{OS: c.os, Arch: "arm64"}.On(c.on).WithDocker(c.state, c.facts...)
		plan := workers.Setup{Last: &r, Cloud: c.cloud, Accounts: needed()}.Plan()
		if len(plan.Commands) != 1 {
			t.Fatalf("%s: %+v", name, plan)
		}
		got := plan.Commands[0]
		if got.Command != c.want || !got.ByOperator || got.Sudo != strings.Contains(c.want, "sudo ") || (c.guide == "") != (got.Guide == "") || !strings.Contains(got.Guide, c.guide) {
			t.Errorf("%s:\n got %+v\nwant %s", name, got, c.want)
		}
		if out, err := exec.Command("sh", "-n", "-c", got.Command).CombinedOutput(); err != nil {
			t.Errorf("%s: not a shell command: %s", name, out)
		}
		if c.os == "linux" && strings.Contains(strings.ToLower(got.Command+got.Guide), "colima") {
			t.Errorf("%s: Colima on Linux: %+v", name, got)
		}
	}
}
