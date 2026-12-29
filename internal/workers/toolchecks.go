package workers

import (
	"maps"
	"slices"
)

// What a repo's settings say of its tools: which its workers have, and for which the operator's own install command is
// needed. It is worked out from each worker's last check alone, by the rules that make the install plan (canInstall).

// commonTools are Go and the commands of commonPackages, in order: every check looks for them, listed by a repo or not.
var commonTools = slices.Sorted(maps.Keys(func() map[string]commonPackage {
	all := maps.Clone(commonPackages)
	all["go"] = commonPackage{}
	return all
}()))

// ToolsOn is what a worker's last check says of the commands it looked for (ToolsFound).
type ToolsOn struct {
	worker string
	found  map[string]toolFound
}

type toolFound struct {
	has     bool
	covered bool // it is there, or Code Factory has a way of its own to install it there
	own     ownInstall
}

// ToolsFound is what r, the last check of worker, says of its tools: nothing for a zero r, or one that read nothing.
func ToolsFound(worker string, r Readiness) ToolsOn {
	on := ToolsOn{worker, map[string]toolFound{}}
	for _, looked := range []map[string]bool{r.Common, r.Tools} {
		for t, has := range looked {
			on.found[t] = toolFound{has, has || r.canInstall(t), r.installs[t]}
		}
	}
	return on
}

// canInstall says whether Code Factory has a way of its own to install tool, not there, on the worker: whether the install
// plan, with tool among the repos' missing ones and no own command for it, has a command for it. One that is the operator's
// to run, as sudo asks for a password, counts. So does docker, which never takes an own command.
func (r Readiness) canInstall(tool string) bool {
	if tool == "docker" {
		return true
	}
	if r.OS == "" || r.Arch == "" {
		return false
	}
	missing := []string{tool}
	for t, has := range r.Tools {
		if !has && t != tool && t != "docker" {
			missing = append(missing, t)
		}
	}
	r.Problems = slices.DeleteFunc(slices.Clone(r.Problems), func(p Problem) bool { return p.Kind != ProblemRepoGo })
	r.Problems = append(r.Problems, Problem{Kind: ProblemRepoTools, Tools: missing})
	r.installs = maps.Clone(r.installs)
	delete(r.installs, tool)
	r.system.manager = r.PackageManager // system's is read only when a package is missing
	if r.goNeed == nil && tool == "go" {
		r.goNeed = goOf([]RepoTools{{Tools: []string{"go"}}})
	}
	plan := Setup{Last: &r}.Plan()
	return plan == nil || !slices.ContainsFunc(plan.Commands, func(c InstallCommand) bool {
		return c.Command == "" && slices.Contains(c.Tools, tool)
	})
}

// ToolChecksOf is what the workers repo may use have of listed, its tools, and of the others they were looked at for;
// nil with no worker. A tool that another repo's install command installs needs none here: a second one that differs would
// have neither run. Where others already give different ones, none runs whatever repo gives. repo's own doesn't count, as
// the form that shows these can clear it.
func ToolChecksOf(on []ToolsOn, repo string, listed []string) *ToolChecks {
	if len(on) == 0 {
		return nil
	}
	names := slices.Clone(listed)
	for _, w := range on {
		names = slices.AppendSeq(names, maps.Keys(w.found))
	}
	slices.Sort(names)
	out := &ToolChecks{Have: []string{}, Tools: map[string]ToolCheck{}}
	for _, t := range slices.Compact(names) {
		var c ToolCheck
		have := 0
		for _, w := range on {
			switch f, looked := w.found[t]; {
			case !looked:
				c.NotChecked = append(c.NotChecked, w.worker)
			case f.has:
				have++
			default:
				command, differ := f.own.without(repo)
				if differ != nil {
					c.Differ = union(c.Differ, differ)
				} else if command == "" && !f.covered {
					c.NeedsCommand = append(c.NeedsCommand, w.worker)
				}
			}
		}
		// Another repo's own tool is nothing this one's settings would name.
		if have == len(on) && (slices.Contains(listed, t) || slices.Contains(commonTools, t)) {
			out.Have = append(out.Have, t)
		}
		out.Tools[t] = c
	}
	return out
}
