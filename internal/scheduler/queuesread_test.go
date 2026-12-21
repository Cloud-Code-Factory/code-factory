package scheduler

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/jobs"
	"github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/tracker"
)

// readWorld is a Scheduler over two repos whose queue reads are faked: fails names the repos whose read fails.
func readWorld(t *testing.T, fails map[string]bool) *Scheduler {
	t.Helper()
	store, err := state.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{Repos: []config.Repo{{Name: "acme/widgets", SessionsAtOnce: 1}, {Name: "acme/gadgets", SessionsAtOnce: 1}}}
	return &Scheduler{Cfg: cfg, Store: store, Jobs: &jobs.Manager{Cfg: cfg, Store: store},
		readQueue: func(_ context.Context, repo config.Repo) (tracker.Queue, error) {
			if fails[repo.Name] {
				return tracker.Queue{}, errors.New("GitHub can't be reached")
			}
			return tracker.Queue{Started: time.Now()}, nil
		}}
}

// A pass that read every repo's queue stamps the read time.
func TestAPassThatReadsEveryQueueStampsTheReadTime(t *testing.T) {
	s := readWorld(t, nil)
	before := time.Now()
	s.Fill(context.Background())
	if at := s.QueuesReadAt(); at.Before(before) {
		t.Errorf("QueuesReadAt %v, want after %v", at, before)
	}
}

// A pass in which a repo's read failed leaves the read time as it was: whether every read failed, or one of two.
func TestAFailedQueueReadLeavesTheReadTime(t *testing.T) {
	for name, fails := range map[string]map[string]bool{
		"all fail":         {"acme/widgets": true, "acme/gadgets": true},
		"one of two fails": {"acme/gadgets": true},
	} {
		t.Run(name, func(t *testing.T) {
			s := readWorld(t, nil)
			s.Fill(context.Background())
			first := s.QueuesReadAt()
			if first.IsZero() {
				t.Fatal("no read time after a pass that read every queue")
			}
			s.readQueue = readWorld(t, fails).readQueue
			time.Sleep(5 * time.Millisecond)
			s.Fill(context.Background())
			if at := s.QueuesReadAt(); !at.Equal(first) {
				t.Errorf("QueuesReadAt %v after a failed read, want %v", at, first)
			}
		})
	}
}

// A pass reads and fills the repos in the config's order, not the console's alphabetical one: earlier repos
// get first pick of a shared account or machine memory.
func TestAPassFillsReposInTheConfigsOrder(t *testing.T) {
	store, err := state.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{Repos: []config.Repo{{Name: "zeta/b", SessionsAtOnce: 1}, {Name: "Beta/x", SessionsAtOnce: 1}, {Name: "alpha/y", SessionsAtOnce: 1}}}
	var read []string
	s := &Scheduler{Cfg: cfg, Store: store, Jobs: &jobs.Manager{Cfg: cfg, Store: store},
		readQueue: func(_ context.Context, repo config.Repo) (tracker.Queue, error) {
			read = append(read, repo.Name)
			return tracker.Queue{Started: time.Now()}, nil
		}}
	s.Fill(context.Background())
	if want := []string{"zeta/b", "Beta/x", "alpha/y"}; !slices.Equal(read, want) {
		t.Errorf("read %v, want the config's order %v", read, want)
	}
}
