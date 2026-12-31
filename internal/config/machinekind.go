package config

import "strings"

// MachineKind is who runs a machine (GLOSSARY.md, Kind of machine). It is worked out from the config, never set.
type MachineKind string

const (
	TheMac       MachineKind = "mac"
	MyWorkers    MachineKind = "my-workers"    // every worker the operator set up, a Fly Sprite of their own included
	CloudWorkers MachineKind = "cloud-workers" // those Code Factory Cloud runs
)

// machineKinds are all the kinds, in the order they are named in.
var machineKinds = []MachineKind{TheMac, MyWorkers, CloudWorkers}

// kindNames lists them for a message: "mac, my-workers and cloud-workers".
func kindNames() string {
	var names []string
	for _, k := range machineKinds {
		names = append(names, string(k))
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

// Kind is the worker's kind: CloudWorkers for one the config marks as a cloud worker, MyWorkers for any other.
func (w Worker) Kind() MachineKind {
	if w.Cloud != nil {
		return CloudWorkers
	}
	return MyWorkers
}
