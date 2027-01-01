package machine

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/tmux"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

func writeIn(t *testing.T, p, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}

// On the Mac there is nothing to collect: hooks are posted, and the usage files are already the Mac's. On a worker,
// what each spool has gained past where it was read, and the worker's usage files, come in one round trip.
func TestContractCollect(t *testing.T) {
	contract(t, func(t *testing.T, r rig) {
		ctx := context.Background()
		a := filepath.Join(r.home, ".code-factory", "spool", "j1.jsonl")
		b := filepath.Join(r.home, ".code-factory", "spool", "j2.jsonl")
		writeIn(t, a, "one\ntwo\nthree\n")
		writeIn(t, b, "alpha\nbeta")
		writeIn(t, filepath.Join(r.home, ".code-factory", "usage", "default.json"), `{"at":1}`+"\n")
		writeIn(t, filepath.Join(r.home, ".code-factory", "usage", "work.json"), `{"at":2}`)
		before := 0
		if r.trips != nil {
			before = r.trips()
		}
		spools := []Spool{{Path: a, Read: 4}, {Path: b, Read: 3}, {Path: filepath.Join(r.home, "none.jsonl")}}
		c, err := r.machine.Collect(ctx, spools)
		if err != nil {
			t.Fatal(err)
		}
		if len(c.Spools) != len(spools) {
			t.Fatalf("%d spools collected, want one for each of %d", len(c.Spools), len(spools))
		}
		if r.down == nil { // the Mac
			for i, g := range c.Spools {
				if len(g.Data) != 0 {
					t.Errorf("spool %d on the Mac: %q", i, g.Data)
				}
			}
			if len(c.Usage) != 0 {
				t.Errorf("usage on the Mac: %v", c.Usage)
			}
			return
		}
		if g := c.Spools[0]; string(g.Data) != "two\nthree\n" || g.Mid || g.Part != SpoolPart {
			t.Errorf("a spool read past a whole line: %q mid %v part %d", g.Data, g.Mid, g.Part)
		}
		if g := c.Spools[1]; string(g.Data) != "ha\nbeta" || !g.Mid {
			t.Errorf("a spool read inside a line: %q mid %v", g.Data, g.Mid)
		}
		if g := c.Spools[2]; len(g.Data) != 0 {
			t.Errorf("a spool that isn't there: %q", g.Data)
		}
		if string(c.Usage["default.json"]) != `{"at":1}`+"\n" || string(c.Usage["work.json"]) != `{"at":2}` || len(c.Usage) != 2 {
			t.Errorf("usage: %q", c.Usage)
		}
		if n := r.trips() - before; n != 1 {
			t.Errorf("a collect took %d round trips", n)
		}
	})
}

// A Fly Sprite's keep-awake token marked refused, an empty file, comes on a collect's one round trip too.
func TestACollectTellsARefusedKeepAwakeToken(t *testing.T) {
	r := workerRig(t)
	mark := filepath.Join(r.home, workers.HoldRefusedFile)
	for _, refused := range []bool{false, true} {
		if refused {
			writeIn(t, mark, "")
		}
		before := r.trips()
		c, err := r.machine.Collect(context.Background(), nil)
		if err != nil {
			t.Fatal(err)
		}
		if c.HoldRefused != refused || len(c.Usage) != 0 {
			t.Errorf("refused %v, want %v; usage %v", c.HoldRefused, refused, c.Usage)
		}
		if n := r.trips() - before; n != 1 {
			t.Errorf("%d round trips", n)
		}
	}
}

// The panes asked for, and the root process of each pane, come on a collect's one round trip too. A pane that isn't there
// is gone, and what is no pane id is never asked for.
func TestACollectReadsPanes(t *testing.T) {
	r := workerRig(t)
	before := r.trips()
	c, err := r.machine.Collect(context.Background(), nil, "%999", "%1; touch pwned")
	if err != nil {
		t.Fatal(err)
	}
	if p, ok := c.Panes["%999"]; !ok || p.State != tmux.StateGone || len(c.Panes) != 1 {
		t.Errorf("panes: %+v", c.Panes)
	}
	if c.Tmux == nil || c.Tmux.PIDs == nil {
		t.Errorf("tmux: %+v", c.Tmux)
	}
	if n := r.trips() - before; n != 1 {
		t.Errorf("%d round trips", n)
	}
}

// However much the spools have gained, each spool's part is bounded so that the whole answer stays under the cap on
// a worker command's output, and no spool holds the others back.
func TestACollectStaysUnderTheCap(t *testing.T) {
	r := workerRig(t)
	big := strings.Repeat("x\n", 900<<10) // 1.8 MiB
	var spools []Spool
	for i := range 10 {
		p := filepath.Join(r.home, "spool", string(rune('a'+i))+".jsonl")
		writeIn(t, p, big)
		spools = append(spools, Spool{Path: p})
	}
	c, err := r.machine.Collect(context.Background(), spools)
	if err != nil {
		t.Fatal(err)
	}
	total := 0
	for i, g := range c.Spools {
		if g.Part <= 0 || g.Part > SpoolPart || int64(len(g.Data)) != g.Part {
			t.Errorf("spool %d: %d bytes of a part of %d", i, len(g.Data), g.Part)
		}
		total += len(g.Data)
	}
	if total >= workers.OutputCap {
		t.Errorf("collected %d bytes: past the cap of %d", total, workers.OutputCap)
	}
}

// A worker known to be down, and not yet due another try, fails at once with no round trip.
func TestACollectOnAWorkerDownAndNotDueCostsNoRoundTrip(t *testing.T) {
	r := workerRig(t)
	r.down(true)
	if _, err := r.machine.Collect(context.Background(), nil); !errors.Is(err, ErrUnreachable) {
		t.Fatalf("a worker that can't be reached: %v", err)
	}
	before := r.trips()
	r.down(false)
	if _, err := r.machine.Collect(context.Background(), nil); !errors.Is(err, ErrUnreachable) {
		t.Errorf("a worker not yet due another try: %v", err)
	}
	if n := r.trips() - before; n != 0 {
		t.Errorf("a worker not yet due another try took %d round trips", n)
	}
}

// A worker's collect reads its tmux server too, in the same round trip: the server's pid and the windows of
// code-factory's session there, and no server once it has gone. The Mac's isn't read: code-factory reads it itself.
func TestACollectReadsAWorkersTmuxServer(t *testing.T) {
	contract(t, func(t *testing.T, r rig) {
		ctx := context.Background()
		if r.down == nil {
			c, err := r.machine.Collect(ctx, nil)
			if err != nil || c.Tmux != nil {
				t.Errorf("a collect on the Mac read its tmux: %+v %v", c.Tmux, err)
			}
			return
		}
		c, err := r.machine.Collect(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		if c.Tmux == nil || c.Tmux.Server != 0 || len(c.Tmux.Windows) != 0 {
			t.Fatalf("no server running: %+v", c.Tmux)
		}
		if _, err := r.tmux.Run(ctx, "-f", "/dev/null", "new-session", "-d", "-s", "code-factory", "-n", "by-hand", "sleep", "600"); err != nil {
			t.Fatal(err)
		}
		pid, err := r.tmux.ServerPID(ctx)
		if err != nil {
			t.Fatal(err)
		}
		before := r.trips()
		c, err = r.machine.Collect(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		if n := r.trips() - before; n != 1 {
			t.Errorf("a collect took %d round trips", n)
		}
		if c.Tmux == nil || c.Tmux.Server != pid || len(c.Tmux.Windows) != 1 || c.Tmux.Windows[0].Name != "by-hand" {
			t.Errorf("the worker's server: %+v, want pid %d and the window by-hand", c.Tmux, pid)
		}
	})
}

// A spool asking for a whole part (Spool.Whole) gets a full SpoolPart however many spools share the collect, and the
// whole answer still stays under the cap on a worker command's output.
func TestASpoolAskingForAWholePartGetsOne(t *testing.T) {
	r := workerRig(t)
	big := strings.Repeat("x\n", 900<<10) // 1.8 MiB
	var spools []Spool
	for i := range 10 {
		p := filepath.Join(r.home, "spool", string(rune('a'+i))+".jsonl")
		writeIn(t, p, big)
		spools = append(spools, Spool{Path: p, Whole: i == 3 || i == 7})
	}
	c, err := r.machine.Collect(context.Background(), spools)
	if err != nil {
		t.Fatal(err)
	}
	total := 0
	for i, g := range c.Spools {
		if spools[i].Whole && g.Part != SpoolPart {
			t.Errorf("spool %d asked for a whole part and got %d", i, g.Part)
		}
		if !spools[i].Whole && (g.Part <= 0 || g.Part >= SpoolPart) {
			t.Errorf("spool %d: a part of %d", i, g.Part)
		}
		if int64(len(g.Data)) != g.Part {
			t.Errorf("spool %d: %d bytes of a part of %d", i, len(g.Data), g.Part)
		}
		total += len(g.Data)
	}
	if total >= workers.OutputCap {
		t.Errorf("collected %d bytes: past the cap of %d", total, workers.OutputCap)
	}
}

// Only tmux's own answer that its server or session isn't there says so: after any other failure the server can't be told,
// so the empty list of windows ends no terminal.
func TestACollectTellsAnUnreadableTmuxFromOneThatIsGone(t *testing.T) {
	r := workerRig(t)
	const list = `case "$*" in *display-message*) echo 42; exit 0;; esac; `
	for name, c := range map[string]struct {
		tmux string
		want int
	}{
		"no server":             {`echo 'no server running on /tmp/x' >&2; exit 1`, 0},
		"no socket":             {`echo 'error connecting to /tmp/x (No such file or directory)' >&2; exit 1`, 0},
		"a socket out of reach": {`echo 'error connecting to /tmp/x (Permission denied)' >&2; exit 1`, -1},
		"no session":            {list + `echo "can't find session: code-factory" >&2; exit 1`, 42},
		"windows not listed":    {list + `echo 'fork failed: Resource temporarily unavailable' >&2; exit 1`, -1},
	} {
		t.Run(name, func(t *testing.T) {
			bin := t.TempDir()
			if err := os.WriteFile(filepath.Join(bin, "tmux"), []byte("#!/bin/sh\n"+c.tmux+"\n"), 0o700); err != nil {
				t.Fatal(err)
			}
			script := "PATH=" + quote(bin) + ":$PATH\n" + r.machine.tmuxScript()
			out, err := exec.Command("/bin/sh", "-c", script).Output()
			if err != nil {
				t.Fatal(err)
			}
			if got := parseTmux(out); got.Server != c.want || len(got.Windows) != 0 {
				t.Errorf("read as %+v, want server %d and no windows", got, c.want)
			}
		})
	}
}
