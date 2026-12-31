package server_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/server"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
	"github.com/Cloud-Code-Factory/code-factory/internal/tmux"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// Spend cap and availability of cloud workers, against the fake Code Factory Cloud: usage per worker on its
// card, the total and the cap in Settings › Cloud, and the card saying why a cloud worker takes no job.

var cloudWithCap = testharness.CloudAccount{Login: "alice", ID: 1234, Workers: true, WorkerLimit: 2, SpendCapCents: 5000}

// cloudReady is a signed-in rig with the cloud worker forge made and checked, and mini, a self-run worker.
func cloudReady(t *testing.T, account testharness.CloudAccount) *cloudWorkersRig {
	t.Helper()
	rig := startCloudWorkers(t, account)
	rig.checker.results["mini"] = workers.Readiness{Status: workers.Ready, OS: "linux", Arch: "amd64", CPUs: 4}
	rig.signIn(t)
	if code, body := rig.addCloud("forge"); code != http.StatusOK {
		t.Fatalf("add: %d %s", code, body)
	}
	rig.waitWorker(t, "forge", func(w server.WorkerView) bool { return w.State == "" })
	if resp := rig.do("POST", "/api/workers", `{"alias": "mini", "sessionsAtOnce": 1}`); resp.StatusCode != http.StatusOK {
		t.Fatalf("add mini: %d", resp.StatusCode)
	}
	return rig
}

func (rig *cloudWorkersRig) card(t *testing.T, alias string, remote bool) server.WorkerView {
	t.Helper()
	for _, w := range rig.cloudView(t, remote).Workers {
		if w.Alias == alias {
			return w
		}
	}
	t.Fatalf("no card for %s", alias)
	return server.WorkerView{}
}

func (rig *cloudWorkersRig) cloudStatus(t *testing.T) server.CloudStatus {
	t.Helper()
	var st server.CloudStatus
	if err := json.NewDecoder(rig.do("GET", "/api/cloud", "").Body).Decode(&st); err != nil {
		t.Fatal(err)
	}
	return st
}

// Each cloud worker's card shows its usage this month, on every device, and Settings › Cloud the total and the cap, as
// the fake reports them, on the Mac alone.
func TestCloudWorkerUsageAndTheSpendCap(t *testing.T) {
	rig := cloudReady(t, cloudWithCap)
	rig.fake.SetWorkerUsage("forge", 1234)
	if w := rig.card(t, "forge", false); w.UsageCents == nil || *w.UsageCents != 1234 || w.Unavailable != "" {
		t.Errorf("forge's card: %+v", w)
	}
	if w := rig.card(t, "mini", false); w.UsageCents != nil || w.Unavailable != "" {
		t.Errorf("mini, a self-run worker: %+v", w)
	}
	st := rig.cloudStatus(t)
	if st.Account == nil || st.Account.UsageCents != 1234 || st.Account.SpendCapCents != 5000 || st.Account.SpendCapReached {
		t.Errorf("the Code Factory Cloud section: %+v", st.Account)
	}
	if st.AccountPage == "" {
		t.Error("no account page link")
	}
	if w := rig.card(t, "forge", true); w.UsageCents == nil || *w.UsageCents != 1234 {
		t.Errorf("forge's card on a remote device: %+v", w)
	}
	if v := rig.cloudView(t, true); v.Cloud != nil {
		t.Errorf("a remote device saw what the account allows: %+v", v.Cloud)
	}
	if resp := rig.remoteDo("GET", "/api/cloud", ""); resp.StatusCode != http.StatusForbidden {
		t.Errorf("a remote device's read of the account: %d", resp.StatusCode)
	}
	resp := rig.remoteDo("GET", "/api/state", "")
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"usageCents":1234`) {
		t.Errorf("the state on a remote device: %d %s", resp.StatusCode, body)
	}
	if strings.Contains(string(body), "spendCap") {
		t.Errorf("a remote device's state has the spend cap: %s", body)
	}
}

// usageSaid is what the state, on the Mac and on a remote device, and the wall display's summary say worker has used: -1
// for nothing said. All three say the same.
func (rig *cloudWorkersRig) usageSaid(t *testing.T, worker string) int64 {
	t.Helper()
	cents := func(c *int64) int64 {
		if c == nil {
			return -1
		}
		return *c
	}
	var said []int64
	for _, resp := range []*http.Response{rig.do("GET", "/api/state", ""), rig.remoteDo("GET", "/api/state", "")} {
		var st server.State
		if err := json.NewDecoder(resp.Body).Decode(&st); err != nil {
			t.Fatal(err)
		}
		for _, w := range st.WorkerHealth {
			if w.Worker == worker {
				said = append(said, cents(w.UsageCents))
			}
		}
	}
	var d server.Display
	if err := json.NewDecoder(rig.do("GET", "/api/display", "").Body).Decode(&d); err != nil {
		t.Fatal(err)
	}
	for _, w := range d.Workers {
		if w.Name == worker {
			said = append(said, cents(w.UsageCents))
		}
	}
	if len(said) != 3 || said[0] != said[1] || said[0] != said[2] {
		t.Fatalf("%s's usage in the state, on a remote device and in the summary: %v", worker, said)
	}
	return said[0]
}

// usageReads is how many times the usage was read from the fake.
func (rig *cloudWorkersRig) usageReads() int {
	n := 0
	for _, r := range rig.fake.Requests() {
		if r.Method == http.MethodGet && r.Path == "/api/v1/workers" {
			n++
		}
	}
	return n
}

// The state and the wall display's summary say each cloud worker's usage as last read in the background, whatever its
// health, and never the usage of the operator's own worker. Reading them, or a remote device's read of Settings ›
// Workers, reads no usage, and neither the state nor the summary calls Code Factory Cloud at all.
func TestTheStateAndTheSummarySayACloudWorkersUsage(t *testing.T) {
	rig := cloudReady(t, cloudWithCap)
	rig.h.Jobs.Tmux = &tmux.Tmux{Bin: "false"} // the state lists its windows
	rig.fake.SetWorkerUsage("forge", 1840)
	rig.card(t, "forge", false) // a read for Settings is kept
	if got := rig.usageSaid(t, "forge"); got != 1840 {
		t.Errorf("after a read for Settings: %d", got)
	}
	if got := rig.usageSaid(t, "mini"); got != -1 {
		t.Errorf("the operator's own worker: %d", got)
	}
	rig.checker.results["forge"] = workers.Readiness{Status: workers.NotReady}
	before, reads := len(rig.fake.Requests()), rig.usageReads()
	if got := rig.usageSaid(t, "forge"); got != 1840 {
		t.Errorf("with a problem: %d", got)
	}
	if n := len(rig.fake.Requests()) - before; n != 0 {
		t.Errorf("reading the state and the summary made %d calls to Code Factory Cloud", n)
	}
	if resp := rig.remoteDo("GET", "/api/workers", ""); resp.StatusCode != http.StatusOK || rig.usageReads() != reads {
		t.Errorf("a remote device's read of Settings (%d) read the usage", resp.StatusCode)
	}
	// Code Factory Cloud down: Settings has the last value too.
	rig.fake.GoDown()
	if w := rig.card(t, "forge", false); w.UsageCents == nil || *w.UsageCents != 1840 {
		t.Errorf("forge's card once a read failed: %+v", w)
	}
	if got := rig.usageSaid(t, "forge"); got != 1840 {
		t.Errorf("once a read failed: %d", got)
	}
}

// Signing out drops the usage at once.
func TestSigningOutDropsTheUsage(t *testing.T) {
	rig := cloudReady(t, cloudWithCap)
	rig.h.Jobs.Tmux = &tmux.Tmux{Bin: "false"}
	rig.card(t, "forge", false)
	if got := rig.usageSaid(t, "forge"); got != 0 {
		t.Errorf("a worker that has used nothing: %d", got)
	}
	if resp := rig.do("POST", "/api/cloud/sign-out", ""); resp.StatusCode != http.StatusOK {
		t.Fatalf("sign out: %d", resp.StatusCode)
	}
	if got := rig.usageSaid(t, "forge"); got != -1 {
		t.Errorf("signed out: %d", got)
	}
}

// A worker added under a removed one's name doesn't have its usage.
func TestAWorkersUsageIsntAnothersOfItsName(t *testing.T) {
	rig := cloudReady(t, cloudWithCap)
	rig.h.Jobs.Tmux = &tmux.Tmux{Bin: "false"}
	rig.fake.SetWorkerUsage("forge", 1840)
	rig.card(t, "forge", false)
	if resp := rig.do("POST", "/api/worker/remove", `{"alias": "forge"}`); resp.StatusCode != http.StatusOK {
		t.Fatalf("remove: %d", resp.StatusCode)
	}
	rig.fake.HoldWorkersCreating(true)
	if code, body := rig.addCloud("forge"); code != http.StatusOK {
		t.Fatalf("add: %d %s", code, body)
	}
	if got := rig.usageSaid(t, "forge"); got != -1 {
		t.Errorf("another worker named forge: %d", got)
	}
	rig.fake.HoldWorkersCreating(false)
}

// The background reads the usage while the config has a cloud worker and this Mac is signed in, not otherwise, and not
// again right after a read.
func TestTheUsageIsReadInTheBackground(t *testing.T) {
	rig := startCloudWorkers(t, cloudWithCap)
	rig.h.Jobs.Tmux = &tmux.Tmux{Bin: "false"}
	made := func() int { // but for those that ask after a worker being made
		return len(slices.DeleteFunc(rig.fake.Requests(), func(r testharness.CloudRequest) bool { return strings.HasPrefix(r.Path, "/api/v1/workers/") }))
	}
	calls := func(when string, want int) {
		t.Helper()
		before := made()
		rig.h.RefreshCloudUsage(t.Context())
		if n := made() - before; n != want {
			t.Errorf("%s: %d calls, want %d", when, n, want)
		}
	}
	calls("signed out", 0)
	rig.signIn(t)
	calls("without a cloud worker", 0)
	if code, body := rig.addCloud("forge"); code != http.StatusOK {
		t.Fatalf("add: %d %s", code, body)
	}
	rig.fake.SetWorkerUsage("forge", 1840)
	calls("with a cloud worker", 1)
	if got := rig.usageSaid(t, "forge"); got != 1840 {
		t.Errorf("after the background's read: %d", got)
	}
	calls("just read", 0)
	if resp := rig.do("POST", "/api/cloud/sign-out", ""); resp.StatusCode != http.StatusOK {
		t.Fatalf("sign out: %d", resp.StatusCode)
	}
	calls("signed out with a cloud worker", 0)
}

// After a restart, with nothing opened, the state soon has a cloud worker's usage.
func TestUsageIsKnownAfterARestart(t *testing.T) {
	testharness.Parallel(t)
	s, fake := cloudWorkerServer(t)
	fake.SetWorkerUsage("cf-test", 1840)
	s.Restart()
	s.WaitFor("the usage in the state", func() bool {
		var st server.State
		s.GetJSON("/api/state", &st)
		return len(st.WorkerHealth) == 1 && st.WorkerHealth[0].UsageCents != nil && *st.WorkerHealth[0].UsageCents == 1840
	})
}

// At the spend cap, the cloud worker's card says so, and the scheduler's question says no; a self-run worker is
// unaffected. Raising the cap brings it back.
func TestCloudWorkerAtTheSpendCap(t *testing.T) {
	rig := cloudReady(t, cloudWithCap)
	rig.fake.SetWorkerUsage("forge", 5000)
	w := rig.card(t, "forge", false)
	if !strings.Contains(w.Unavailable, "spend cap") {
		t.Errorf("forge at the cap: %+v", w)
	}
	if st := rig.cloudStatus(t); st.Account == nil || !st.Account.SpendCapReached {
		t.Errorf("the section at the cap: %+v", st.Account)
	}
	if why := rig.h.CloudWhy(context.Background(), true); !strings.Contains(why, "spend cap") {
		t.Errorf("the scheduler's question: %q", why)
	}
	if w := rig.card(t, "forge", true); !strings.Contains(w.Unavailable, "spend cap") {
		t.Errorf("a remote device doesn't see the status: %+v", w)
	}
	if w := rig.card(t, "mini", false); w.Unavailable != "" {
		t.Errorf("mini: %+v", w)
	}
	rig.fake.SetAccount(testharness.CloudAccount{Login: "alice", ID: 1234, Workers: true, WorkerLimit: 2, SpendCapCents: 10000})
	if why := rig.h.CloudWhy(context.Background(), true); why != "" {
		t.Errorf("after the cap was raised: %q", why)
	}
	if w := rig.card(t, "forge", false); w.Unavailable != "" {
		t.Errorf("forge after the cap was raised: %+v", w)
	}
	rig.fake.ReachSpendCap(true)
	if why := rig.h.CloudWhy(context.Background(), true); !strings.Contains(why, "spend cap") {
		t.Errorf("the switch: %q", why)
	}
}

// A Mac that can't reach cloud workers over SSH, its ssh being too old say, has them unavailable with that reason, however
// good the account is; the other workers are as they were.
func TestCloudWorkersThisMacCantReach(t *testing.T) {
	rig := cloudReady(t, cloudWithCap)
	rig.h.CloudSSHWhy = func(context.Context, bool) string { return workers.WhyOldSSH }
	if why := rig.h.CloudWhy(context.Background(), true); why != workers.WhyOldSSH {
		t.Errorf("the scheduler's question: %q", why)
	}
	if w := rig.card(t, "forge", false); w.Unavailable != workers.WhyOldSSH {
		t.Errorf("forge: %+v", w)
	}
	if w := rig.card(t, "mini", false); w.Unavailable != "" {
		t.Errorf("mini: %+v", w)
	}
	// Nor is another made there, to be paid for and never reached.
	before := len(rig.fake.Requests())
	if code, body := rig.addCloud("anvil"); code != http.StatusConflict || !strings.Contains(body, "too old") {
		t.Errorf("add: %d %s", code, body)
	}
	if n := len(rig.fake.Requests()); n != before {
		t.Errorf("the add made %d requests to Code Factory Cloud", n-before)
	}
}

// Signed out, cloud workers show unavailable and the scheduler's question says why; signing back in brings them
// back. Without cloud workers on the account they are unavailable too.
func TestCloudWorkersSignedOutAndBackIn(t *testing.T) {
	rig := cloudReady(t, cloudWithCap)
	if resp := rig.do("POST", "/api/cloud/sign-out", ""); resp.StatusCode != http.StatusOK {
		t.Fatalf("sign out: %d", resp.StatusCode)
	}
	if w := rig.card(t, "forge", false); !strings.Contains(w.Unavailable, "signed out") {
		t.Errorf("forge signed out: %+v", w)
	}
	if why := rig.h.CloudWhy(context.Background(), false); !strings.Contains(why, "signed out") {
		t.Errorf("signed out: %q", why)
	}
	if w := rig.card(t, "mini", false); w.Unavailable != "" {
		t.Errorf("mini signed out: %+v", w)
	}
	rig.signIn(t)
	if why := rig.h.CloudWhy(context.Background(), true); why != "" {
		t.Errorf("signed back in: %q", why)
	}
	if w := rig.card(t, "forge", false); w.Unavailable != "" {
		t.Errorf("forge signed back in: %+v", w)
	}
	rig.fake.SetAccount(testharness.CloudAccount{Login: "alice", ID: 1234, WorkerLimit: 2})
	if w := rig.card(t, "forge", false); !strings.Contains(w.Unavailable, "doesn't include cloud workers") {
		t.Errorf("forge without workers on the account: %+v", w)
	}
}
