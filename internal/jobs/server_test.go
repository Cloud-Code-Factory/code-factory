package jobs

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/sessions"
	"github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/testenv"
	"github.com/Cloud-Code-Factory/code-factory/internal/tmux"
)

var serverSockets atomic.Int64

// serverJobs is a Manager on a tmux server of the test's own, with a working job in each of n windows of
// code-factory's session, each window running a long sleep; remain-on-exit keeps a window whose command ends.
func serverJobs(t *testing.T, n int) (*Manager, []state.Job) {
	t.Helper()
	testenv.RequireTmux(t)
	sock := fmt.Sprintf("cf-jobs-server-%d-%d", os.Getpid(), serverSockets.Add(1))
	t.Cleanup(func() { _ = exec.Command("tmux", "-L", sock, "kill-server").Run() })
	store, err := state.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	m := &Manager{Store: store, Cfg: &config.Config{}, Tmux: &tmux.Tmux{Bin: "tmux", Socket: sock}}
	var js []state.Job
	for i := range n {
		args := []string{"-L", sock, "new-window", "-d", "-t", sessions.TmuxSession + ":", "-P", "-F", "#{window_id} #{pane_id}", "sleep 300"}
		if i == 0 {
			args = []string{"-L", sock, "-f", "/dev/null", "new-session", "-d", "-s", sessions.TmuxSession, "-P", "-F", "#{window_id} #{pane_id}", "sleep 300"}
		}
		out, err := exec.Command("tmux", args...).Output()
		if err != nil {
			t.Fatalf("tmux window %d: %v", i, err)
		}
		f := strings.Fields(string(out))
		if err := exec.Command("tmux", "-L", sock, "set-option", "-w", "-t", f[0], "remain-on-exit", "on").Run(); err != nil {
			t.Fatal(err)
		}
		j := state.Job{ID: fmt.Sprintf("j%d", i), Name: fmt.Sprintf("widgets-%d", i), Status: state.Working,
			Window: f[0], Pane: f[1], Started: time.Now().Add(-time.Minute), Since: time.Now().Add(-time.Hour)}
		if err := store.Put(j); err != nil {
			t.Fatal(err)
		}
		js = append(js, j)
	}
	return m, js
}

// When the tmux server goes, every job on it fails naming the server, and none counts towards the failed-jobs
// pause.
func TestServerGoneFailsItsJobsAsServerLost(t *testing.T) {
	m, js := serverJobs(t, 2)
	ctx := context.Background()
	m.CheckScreens(ctx, time.Millisecond)
	pid := m.server.pid
	if pid == 0 {
		t.Fatal("the screen check didn't read the server's pid")
	}
	if err := exec.Command("tmux", "-L", m.Tmux.Socket, "kill-server").Run(); err != nil {
		t.Fatal(err)
	}
	m.CheckScreens(ctx, time.Millisecond)
	for _, j := range js {
		got, _ := m.Store.Job(j.ID)
		if got.Status != state.Failed || !got.ServerLost || got.Error != serverLostWhy(pid) {
			t.Errorf("%s: status %q, serverLost %v, error %q; want failed, true, %q", j.Name, got.Status, got.ServerLost, got.Error, serverLostWhy(pid))
		}
	}
}

// A session that ends by itself while the server runs on is the job's own failure: it counts.
func TestSessionEndedOnARunningServerIsntServerLost(t *testing.T) {
	m, js := serverJobs(t, 2)
	ctx := context.Background()
	m.CheckScreens(ctx, time.Millisecond)
	if err := exec.Command("tmux", "-L", m.Tmux.Socket, "respawn-pane", "-k", "-t", js[0].Pane, "true").Run(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond) // the pane's command exits; remain-on-exit keeps it dead
	m.CheckScreens(ctx, time.Millisecond)
	got, _ := m.Store.Job(js[0].ID)
	if got.Status != state.Failed || got.ServerLost || got.Error != "its session ended" {
		t.Errorf("status %q, serverLost %v, error %q; want failed, false, its session ended", got.Status, got.ServerLost, got.Error)
	}
	if other, _ := m.Store.Job(js[1].ID); other.Status == state.Failed {
		t.Errorf("the other job failed too (%q)", other.Error)
	}
	// The other job's idle screen ended its turn (lostStop): its flow, on its own, finishes before the folder goes.
	for end := time.Now().Add(2 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if other, _ := m.Store.Job(js[1].ID); other.Status != state.TurnEnded {
			break
		}
	}
	m.mu.Lock()
	m.mu.Unlock() //nolint:staticcheck // waits for the flow's turnEnded to return
}

// A job started on a new server, after the old one went, isn't taken for one of the old server's.
func TestJobOnTheNewServerIsntServerLost(t *testing.T) {
	m, _ := serverJobs(t, 1)
	m.server = serverWatch{pid: 0, lost: 4242, lostAt: time.Now().Add(-time.Hour)}
	j := state.Job{Started: time.Now()}
	if _, lost := m.lostWith(j); lost {
		t.Error("a job started after the old server was last seen counts as lost with it")
	}
	j.Started = time.Now().Add(-2 * time.Hour)
	if pid, lost := m.lostWith(j); !lost || pid != 4242 {
		t.Errorf("a job started before: lost %v, pid %d; want true, 4242", lost, pid)
	}
}

// The restart check, finding code-factory's tmux session gone altogether, fails its running jobs as ServerLost.
func TestRecoverWithTheSessionGoneIsServerLost(t *testing.T) {
	m, js := serverJobs(t, 1)
	if err := exec.Command("tmux", "-L", m.Tmux.Socket, "kill-server").Run(); err != nil {
		t.Fatal(err)
	}
	if err := m.Recover(context.Background()); err != nil {
		t.Fatal(err)
	}
	got, _ := m.Store.Job(js[0].ID)
	if got.Status != state.Failed || !got.ServerLost {
		t.Errorf("status %q, serverLost %v (%q); want failed, true", got.Status, got.ServerLost, got.Error)
	}
}
