//go:build darwin && cgo

package resources

/*
#include <mach/mach.h>
#include <mach/mach_host.h>
#include <sys/sysctl.h>

// cf_pressure reads the memory pressure level alone: -1 when it can't be read (an unknown pressure, not a normal
// one).
static int cf_pressure(void) {
	int level = 0;
	size_t len = sizeof(level);
	if (sysctlbyname("kern.memorystatus_vm_pressure_level", &level, &len, NULL, 0) != 0) return -1;
	return level;
}

// cf_read reads the CPU ticks, the VM statistics, the memory size and the memory pressure level; nonzero on failure.
static int cf_read(unsigned long long *busy, unsigned long long *total, unsigned long long *used,
		unsigned long long *memsize, int *pressure) {
	mach_port_t host = mach_host_self();
	host_cpu_load_info_data_t cpu;
	mach_msg_type_number_t n = HOST_CPU_LOAD_INFO_COUNT;
	kern_return_t kr = host_statistics(host, HOST_CPU_LOAD_INFO, (host_info_t)&cpu, &n);
	vm_statistics64_data_t vm;
	mach_msg_type_number_t vn = HOST_VM_INFO64_COUNT;
	kern_return_t kr2 = host_statistics64(host, HOST_VM_INFO64, (host_info64_t)&vm, &vn);
	vm_size_t page = 0;
	kern_return_t kr3 = host_page_size(host, &page);
	mach_port_deallocate(mach_task_self(), host);
	if (kr != KERN_SUCCESS || kr2 != KERN_SUCCESS || kr3 != KERN_SUCCESS) return 1;
	unsigned long long u = cpu.cpu_ticks[CPU_STATE_USER], s = cpu.cpu_ticks[CPU_STATE_SYSTEM],
		ni = cpu.cpu_ticks[CPU_STATE_NICE], id = cpu.cpu_ticks[CPU_STATE_IDLE];
	*busy = u + s + ni;
	*total = u + s + ni + id;
	// Memory used as Activity Monitor counts it: app memory (anonymous pages less purgeable ones), wired and
	// compressed.
	unsigned long long app = vm.internal_page_count > vm.purgeable_count ? vm.internal_page_count - vm.purgeable_count : 0;
	*used = (app + vm.wire_count + vm.compressor_page_count) * (unsigned long long)page;
	size_t len = sizeof(*memsize);
	if (sysctlbyname("hw.memsize", memsize, &len, NULL, 0) != 0) return 1;
	*pressure = cf_pressure();
	return 0;
}

*/
import "C"

import (
	"errors"
	"fmt"
)

// machine reads the figures from the Mach host statistics and sysctl.
func machine() (Reading, error) {
	var busy, total, used, memsize C.ulonglong
	var pressure C.int
	if C.cf_read(&busy, &total, &used, &memsize, &pressure) != 0 {
		return Reading{}, errors.New("reading the host statistics failed")
	}
	return Reading{Ticks: Ticks{Busy: uint64(busy), Total: uint64(total)}, MemoryUsed: int64(used), MemoryTotal: int64(memsize),
		Pressure: pressureName(int(pressure))}, nil
}

// pressure reads the memory pressure alone: one sysctl, no process listing or CPU ticks.
func pressure() (string, error) {
	level := int(C.cf_pressure())
	if p := pressureName(level); p != "" {
		return p, nil
	}
	return "", fmt.Errorf("kern.memorystatus_vm_pressure_level read as %d", level)
}
