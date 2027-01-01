package workers

import "strings"

// ProbeScript is the script s's readiness check runs on the worker for accounts.
func ProbeScript(s SSH, accounts []Account) string { return s.probe(accounts, nil, nil) }

// System is how packages can be installed on a worker, as a check reads it.
type System struct {
	Manager             string
	Runs, Root          bool
	NoCurl, NoLibatomic bool
	Musl, NoBash        bool
	Sudo                bool // sudo asks for no password, whatever the package manager
}

// ParseGoMod, GoRelease, GoModVersion and DefaultGo are how a repo's Go version is read, and the one without.
var ParseGoMod, GoRelease, GoModVersion = parseGoMod, goRelease, goModVersion

const DefaultGo, LinkGofmt = defaultGo, linkGofmt

// NeedsGo is r as found when its repos need this Go.
func (r Readiness) NeedsGo(needs ...RepoTools) Readiness {
	r.goNeed, r.installs = goOf(needs), installsOf(needs)
	return r
}

// On is r as found on a machine like this.
func (r Readiness) On(s System) Readiness {
	r.system, r.noCurl, r.noLibatomic = system{manager: s.Manager, runs: s.Runs, root: s.Root, sudo: s.Sudo}, s.NoCurl, s.NoLibatomic
	r.musl, r.noBash = s.Musl, s.NoBash
	return r
}

// WithDocker is r as found with Docker in this state, which repos need, and with these facts printed by dockerProbe.
func (r Readiness) WithDocker(state DockerState, facts ...string) Readiness {
	r.readDocker("box", state, []RepoTools{{Repo: "acme/api", Tools: []string{"docker"}}, {Repo: "acme/web", Tools: []string{"make"}}})
	r.docker.read([]byte("docker-" + strings.Join(facts, "\ndocker-")))
	return r
}

// DockerProbe and SystemProbe are the scripts run only when something is missing.
const DockerProbe, SystemProbe = dockerProbe, systemProbe

// DisplayProbeAt is DisplayProbe for a machine whose system files are under root.
var DisplayProbeAt = displayProbe
