package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/server"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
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

// Each cloud worker's card shows its usage this month, and Settings › Cloud the total and the cap, as
// the fake reports them. A remote device sees neither.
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
	if w := rig.card(t, "forge", true); w.UsageCents != nil {
		t.Errorf("a remote device saw forge's usage: %+v", w)
	}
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
