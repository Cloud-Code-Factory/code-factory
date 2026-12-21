package resources

// The types of this package the console's API sends and decodes, as JSON: web/src/generated/resources.ts is generated from
// this file (make gen; ADR 0011).

// Use is a process tree's share: CPU in core-percent (above 100 on several cores), nil until a second reading, and
// resident memory in bytes.
type Use struct {
	CPU    *float64 `json:"cpuPercent,omitempty"`
	Memory int64    `json:"memoryBytes"`
}

// Machine is this machine's resource use. CPUPercent is over all cores (0 to 100), nil until a second reading.
type Machine struct {
	CPUPercent  *float64 `json:"cpuPercent,omitempty"`
	MemoryUsed  int64    `json:"memoryUsedBytes"`
	MemoryTotal int64    `json:"memoryTotalBytes"`
	Pressure    string   `json:"pressure,omitempty" tstype:"'normal' | 'warn' | 'critical'"` // "" (left out): unknown
	Level       string   `json:"level,omitempty" tstype:"'warn' | 'critical'"`               // warn (amber), critical (red), or "" (none)
}
