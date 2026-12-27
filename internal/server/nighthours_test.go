package server_test

import (
	"net/http"
	"reflect"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/refusals"
	"github.com/Cloud-Code-Factory/code-factory/internal/server"
	cfstate "github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// tonight is the next time after now that this machine's clock says hour o'clock, always more than five minutes away.
func tonight(now time.Time, hour int) time.Time {
	now = now.Local()
	at := time.Date(now.Year(), now.Month(), now.Day(), hour, 0, 0, 0, time.Local)
	for at.Sub(now) < 10*time.Minute {
		at = at.AddDate(0, 0, 1)
	}
	return at
}

// around is night hours that hold now and most of an hour on each side of it.
func around(now time.Time) *config.NightHours {
	now = now.Local()
	return &config.NightHours{From: now.Add(-time.Hour).Format("15:04"), To: now.Add(time.Hour).Format("15:04")}
}

// The displays are dimmed in night hours alone, by the Mac's clock, over midnight too, and never with them off.
func TestDisplaysAreDimmedOnlyInNightHours(t *testing.T) {
	testharness.Parallel(t)
	now := time.Now()
	w := startWallWith(t, &config.Config{NightHours: &config.NightHours{From: "22:00", To: "07:00"}})
	off := startWall(t)
	for hour, want := range map[int]bool{21: false, 22: true, 0: true, 6: true, 7: false, 12: false} {
		if got := server.DimmedAt(w.s, tonight(now, hour)); got != want {
			t.Errorf("at %d o'clock: dimmed %t", hour, got)
		}
		if server.DimmedAt(off.s, tonight(now, hour)) {
			t.Errorf("at %d o'clock, with night hours off: dimmed", hour)
		}
	}
	// A display in another zone asks the same Mac: its clock decides, whatever zone the time is given in.
	if !server.DimmedAt(w.s, tonight(now, 23).In(time.FixedZone("far", 11*3600))) {
		t.Error("not by the Mac's clock")
	}
}

// Activity keeps the displays bright for five minutes. A wait that goes on doesn't: it is dimmed, still in Needs you.
func TestActivityBrightensTheDisplaysForFiveMinutes(t *testing.T) {
	testharness.Parallel(t)
	now := time.Now()
	w := startWallWith(t, &config.Config{NightHours: around(now)})
	if d, _ := w.summary(t); !d.Dimmed {
		t.Fatal("nothing has happened, and it isn't dimmed")
	}
	w.add(t, cfstate.Job{ID: "a", Repo: "acme/widgets", Title: "Gift cards", Status: cfstate.NeedsYou, Since: now})
	if d, _ := w.summary(t); d.Dimmed || d.NeedsYouCount != 1 {
		t.Fatalf("as the wait starts: %+v", d)
	}
	active := w.store.LastActivity()
	if server.DimmedAt(w.s, active.Add(5*time.Minute-time.Second)) || server.DimmedAt(w.s, active.Add(-time.Second)) {
		t.Error("dimmed within five minutes of the wait's start")
	}
	if !server.DimmedAt(w.s, active.Add(5*time.Minute)) || !server.DimmedAt(w.s, active.Add(50*time.Minute)) {
		t.Error("a long wait keeps it bright")
	}
	if d, _ := w.summary(t); d.NeedsYouCount != 1 {
		t.Error("the wait has gone from Needs you")
	}
}

// The Mac's console turns night hours on, with the default hours filled in, changes them and turns them off, all at once
// and with nothing to confirm; the config file keeps them.
func TestNightHoursAreSetFromTheConsole(t *testing.T) {
	testharness.Parallel(t)
	rig := startSettings(t, `{"lan": {"enabled": true, "port": LANPORT}}`)
	equal := `{"on": true, "from": "23:30", "to": "23:30"}`
	set := func(body string, code int, want *config.NightHours) {
		t.Helper()
		w := serve(rig.h, rig.post("/api/night-hours", body))
		if w.Code != code {
			t.Fatalf("%s: %d %s", body, w.Code, w.Body)
		}
		if body == equal {
			refusals.Check(t, "nightHoursEqual", w.Code, w.Body.Bytes())
		}
		var view any
		if want != nil {
			view = map[string]any{"from": want.From, "to": want.To}
		}
		if got := rig.get()["nightHours"]; !reflect.DeepEqual(got, view) {
			t.Errorf("%s: the console has %v", body, got)
		}
		saved, err := config.Load(rig.path)
		if err != nil {
			t.Fatal(err)
		}
		if got := saved.WallDisplayNightHours(); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: the file has %+v", body, got)
		}
		if _, ok := rig.sw.PendingChange(); ok {
			t.Errorf("%s: waits for a confirmation", body)
		}
	}
	set(`{"on": true}`, http.StatusOK, &config.NightHours{From: "22:00", To: "07:00"})
	changed := &config.NightHours{From: "23:30", To: "06:15"}
	set(`{"on": true, "from": "23:30", "to": "06:15"}`, http.StatusOK, changed)
	set(equal, http.StatusBadRequest, changed)
	set(`{"on": true, "from": "23:30"}`, http.StatusBadRequest, changed)
	set(`{"on": false}`, http.StatusOK, nil)
}

// A remote device can't change night hours.
func TestNightHoursAreTheMacsAlone(t *testing.T) {
	testharness.Parallel(t)
	rm := startRemote(t, true)
	if w := serve(rm.lan, jsonBody(rm.request("POST", "/api/night-hours"), `{"on": true}`)); w.Code != http.StatusForbidden {
		t.Errorf("from a remote device: %d %s", w.Code, w.Body)
	}
}
