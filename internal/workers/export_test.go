package workers

// ProbeScript is the script s's readiness check runs on the worker for accounts.
func ProbeScript(s SSH, accounts []Account) string { return s.probe(accounts, nil, nil) }

// System is how packages can be installed on a worker, as a check reads it.
type System struct {
	Manager             string
	Runs, Root          bool
	NoCurl, NoLibatomic bool
}

// On is r as found on a machine like this.
func (r Readiness) On(s System) Readiness {
	r.system, r.noCurl, r.noLibatomic = system{manager: s.Manager, runs: s.Runs, root: s.Root}, s.NoCurl, s.NoLibatomic
	return r
}
