package config

// MachineKind is who runs a machine (GLOSSARY.md, Kind of machine). It is worked out from the config, never set.
type MachineKind string

const (
	TheMac       MachineKind = "mac"
	MyWorkers    MachineKind = "my-workers"    // every worker the operator set up, a Fly Sprite of their own included
	CloudWorkers MachineKind = "cloud-workers" // those Code Factory Cloud runs
)

// Kind is the worker's kind: CloudWorkers for one the config marks as a cloud worker, MyWorkers for any other.
func (w Worker) Kind() MachineKind {
	if w.Cloud != nil {
		return CloudWorkers
	}
	return MyWorkers
}
