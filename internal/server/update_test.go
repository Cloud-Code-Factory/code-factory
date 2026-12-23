package server_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
	"github.com/Cloud-Code-Factory/code-factory/internal/update"
)

type versionAnswer struct {
	Current   string         `json:"current"`
	Latest    string         `json:"latest"`
	URL       string         `json:"url"`
	Newer     bool           `json:"newer"`
	Updatable bool           `json:"updatable"`
	Command   string         `json:"command"`
	Upgrade   update.Upgrade `json:"upgrade"`
}

func getVersion(t *testing.T, h http.Handler) versionAnswer {
	t.Helper()
	w := request(t, h, "GET", "/api/version", "")
	if w.Code != http.StatusOK {
		t.Fatalf("GET /api/version: %d %s", w.Code, w.Body)
	}
	var v versionAnswer
	if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func ghAnswering(tag string) update.Runner {
	return func(context.Context, string, ...string) ([]byte, error) {
		return []byte(`{"tagName":"` + tag + `","url":"https://example.test/` + tag + `"}`), nil
	}
}

// GET /api/version says what the last check found, whether this install can upgrade from the page, and the command
// to upgrade by hand; the state carries the same, for the page's banner.
func TestVersionReportsTheLastCheck(t *testing.T) {
	testharness.Parallel(t)
	h := wizardServer(t, nil)
	h.Version = "v0.1.0"
	h.Updates = &update.Checker{Current: "v0.1.0", GH: ghAnswering("v0.2.0")}
	if v := getVersion(t, h); v.Current != "v0.1.0" || v.Newer || v.Latest != "" {
		t.Fatalf("before a check: %+v", v)
	}
	if _, err := h.Updates.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	v := getVersion(t, h)
	if !v.Newer || v.Latest != "v0.2.0" || v.URL != "https://example.test/v0.2.0" || v.Updatable ||
		v.Command != update.UpgradeCommand || v.Upgrade.State != update.Idle {
		t.Fatalf("after a check: %+v", v)
	}
	var st struct {
		Update versionAnswer `json:"update"`
	}
	if err := json.Unmarshal(request(t, h, "GET", "/api/state", "").Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	if st.Update != v {
		t.Fatalf("the state's update %+v, want %+v", st.Update, v)
	}
}

// The API is behind the guard: no token, no version.
func TestVersionIsGuarded(t *testing.T) {
	testharness.Parallel(t)
	h := wizardServer(t, nil)
	r := request(t, h, "GET", "/api/version", "")
	if r.Code != http.StatusOK {
		t.Fatalf("with the token: %d", r.Code)
	}
	req := httptest.NewRequest("GET", "/api/version", nil)
	req.RemoteAddr, req.Host = "127.0.0.1:50000", "127.0.0.1:7390"
	if w := serve(h, req); w.Code == http.StatusOK {
		t.Fatalf("without the token: %d", w.Code)
	}
}

// POST /api/update upgrades a cask install; brew failing shows its output and the server keeps serving. Without a
// cask install, it's refused.
func TestUpdateEndpoint(t *testing.T) {
	testharness.Parallel(t)
	h := wizardServer(t, nil)
	h.Updates = &update.Checker{Current: "v0.1.0"}
	if w := request(t, h, "POST", "/api/update", "{}"); w.Code != http.StatusConflict {
		t.Fatalf("without a cask install: %d %s", w.Code, w.Body)
	}
	h.Updatable = true
	h.Upgrader = &update.Updater{
		Brew: func(_ context.Context, _ string, args ...string) ([]byte, error) {
			if args[0] == "update" {
				return nil, nil
			}
			return []byte("Error: It seems there is already an App"), errors.New("exit status 1")
		},
		Restart: func() { t.Error("restarted after a failure") },
	}
	if v := getVersion(t, h); !v.Updatable {
		t.Fatalf("a cask install isn't updatable: %+v", v)
	}
	if w := request(t, h, "POST", "/api/update", "{}"); w.Code != http.StatusAccepted {
		t.Fatalf("update: %d %s", w.Code, w.Body)
	}
	deadline := time.Now().Add(5 * time.Second)
	var v versionAnswer
	for time.Now().Before(deadline) {
		if v = getVersion(t, h); v.Upgrade.State == update.Failed {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if v.Upgrade.State != update.Failed || v.Upgrade.Output != "Error: It seems there is already an App" {
		t.Fatalf("after brew failed: %+v", v)
	}
}

// A remote device sees that an upgrade runs or failed, in the version answer and the page's state, never brew's output,
// which names folders on the Mac.
func TestARemoteDeviceSeesAnUpgradeWithoutItsOutput(t *testing.T) {
	testharness.Parallel(t)
	rm := startRemote(t, true)
	rm.server.Updates = &update.Checker{Current: "v0.1.0"}
	rm.server.Upgrader = &update.Updater{Brew: func(context.Context, string, ...string) ([]byte, error) {
		return []byte("Error: /Users/someone/Applications is not writable"), errors.New("exit status 1")
	}}
	if err := rm.server.Upgrader.Start(); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(5 * time.Second); rm.server.Upgrader.State().State != update.Failed; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("the upgrade never failed: %+v", rm.server.Upgrader.State())
		}
	}
	var v versionAnswer
	var st struct {
		Update versionAnswer `json:"update"`
	}
	for path, out := range map[string]any{"/api/version": &v, "/api/state": &st} {
		w := serve(rm.lan, rm.request("GET", path))
		if err := json.Unmarshal(w.Body.Bytes(), out); err != nil || w.Code != http.StatusOK {
			t.Fatalf("%s: %d %v", path, w.Code, err)
		}
	}
	for _, got := range []versionAnswer{v, st.Update} {
		if got.Upgrade.State != update.Failed || got.Upgrade.Output != "" {
			t.Errorf("a remote device gets %+v", got.Upgrade)
		}
	}
}

// POST /api/version/check checks now (the menu bar's Check for updates… on another code-factory): it answers what the
// check found, or, when it failed, why, and the last good check stands.
func TestVersionCheckChecksNow(t *testing.T) {
	testharness.Parallel(t)
	h := wizardServer(t, nil)
	h.Version = "v0.1.0"
	fail := false
	h.Updates = &update.Checker{Current: "v0.1.0", GH: func(ctx context.Context, name string, args ...string) ([]byte, error) {
		if fail {
			return []byte("gh: not signed in"), errors.New("exit status 1")
		}
		return ghAnswering("v0.2.0")(ctx, name, args...)
	}}
	w := request(t, h, "POST", "/api/version/check", "{}")
	var v versionAnswer
	if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil || w.Code != http.StatusOK || !v.Newer || v.Latest != "v0.2.0" {
		t.Fatalf("a check that worked: %d %s", w.Code, w.Body)
	}
	fail = true
	w = request(t, h, "POST", "/api/version/check", "{}")
	var e struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &e); err != nil || w.Code != http.StatusBadGateway || e.Error == "" {
		t.Fatalf("a check that failed: %d %s", w.Code, w.Body)
	}
	if v := getVersion(t, h); v.Latest != "v0.2.0" || !v.Newer {
		t.Fatalf("after a failed check, the last good one: %+v", v)
	}
}
