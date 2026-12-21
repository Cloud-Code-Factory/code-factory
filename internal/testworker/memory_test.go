package testworker

import (
	"context"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/resources"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// A Linux worker's memory pressure is its container's own: with a memory limit, filling the memory makes it
// critical, which memory-pauses the worker, though the VM around it has plenty.
func TestAWorkerWithItsMemoryFilledIsCritical(t *testing.T) {
	w := Start(t, "--memory=256m", "--memory-swap=256m", "--tmpfs", "/fill:size=1g,mode=1777")
	ssh := workers.SSH{Config: w.Config, ControlDir: t.TempDir()}
	run := func(ctx context.Context, script string) ([]byte, error) { return ssh.Run(ctx, w.Alias, script) }
	ctx := context.Background()
	if p, err := resources.RemotePressure(ctx, run); err != nil || p == resources.PressureCritical {
		t.Fatalf("pressure before filling: %q, %v", p, err)
	}
	out, _ := run(ctx, "echo ps\nps -A -o pid=,ppid=,time=,rss=")
	if len(resources.ParseListing(string(out))) == 0 {
		t.Errorf("no process listing on the worker: %q", out)
	}
	// Fill it to 3% under its limit with a file on a tmpfs, which counts as the container's memory.
	fill := `max=$(cat /sys/fs/cgroup/memory.max); cur=$(cat /sys/fs/cgroup/memory.current)
dd if=/dev/zero of=/fill/f bs=1M count=$(( (max * 97 / 100 - cur) / 1048576 )) 2>&1`
	if out, err := run(ctx, fill); err != nil {
		t.Fatalf("filling the memory: %v\n%s", err, out)
	}
	if p, err := resources.RemotePressure(ctx, run); err != nil || p != resources.PressureCritical {
		t.Errorf("pressure once filled: %q, %v; want critical", p, err)
	}
	r := &resources.Remotes{Run: func(ctx context.Context, _, script string) ([]byte, error) { return run(ctx, script) }}
	if m, _ := r.Sample(ctx, w.Alias, nil); m == nil || m.MemoryTotal != 256<<20 || m.Level != resources.LevelCritical {
		t.Errorf("the worker's figures: %+v; want its 256 MiB limit, red", m)
	}
}
