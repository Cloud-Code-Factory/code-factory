package server

import (
	"encoding/base64"
	"encoding/json"
	"io/fs"
	"log/slog"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/passkey"
	"github.com/Cloud-Code-Factory/code-factory/internal/push"
)

// The installable console and push notifications (ADR 0008). The page's web app manifest and icons let a device add
// the console to its Home Screen; its service worker shows the push notifications code-factory sends (internal/push),
// opens the console at a tap, and says so when the console can't be loaded as code-factory doesn't answer: that last
// on the Mac's own console too. Push is the Internet level's only: a device signed in with a passkey turns it on
// for itself, and its subscription is kept with that passkey: one per device, as a synced passkey signs in on
// several.

// serveFile answers with the built page's file name, as ct.
func (s *Server) serveFile(w http.ResponseWriter, r *http.Request, name, ct string) {
	b, err := fs.ReadFile(s.page, name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", ct)
	_, _ = w.Write(b)
}

// manifest is GET /manifest.webmanifest: the web app manifest that makes the console installable.
func (s *Server) manifest(w http.ResponseWriter, r *http.Request) {
	s.serveFile(w, r, "manifest.webmanifest", "application/manifest+json")
}

// icon is GET /icons/{file}: the manifest's icons, and the Home Screen icon and launch images iOS takes.
func (s *Server) icon(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("file")
	if !assetName.MatchString(name) || path.Ext(name) != ".png" {
		http.NotFound(w, r)
		return
	}
	s.serveFile(w, r, path.Join("icons", name), "image/png")
}

// serviceWorker is GET /sw.js: the service worker, on the Mac's own console, behind the passkey session at the Internet
// level, and never at the LAN level, where a browser can't run one (no secure context).
func (s *Server) serviceWorker(w http.ResponseWriter, r *http.Request) {
	s.serveFile(w, r, "sw.js", "text/javascript; charset=utf-8")
}

// pushDevice is the passkey of the device a push API call comes from: only at the Internet level, with a passkey
// session. Anywhere else it answers 403 (401 with no session) and is "".
func (s *Server) pushDevice(w http.ResponseWriter, r *http.Request) string {
	g := remoteRequest(r)
	if g == nil || g.Hostname == "" {
		httpError(w, http.StatusForbidden, "push notifications are only at the Internet level, on a device signed in with a passkey")
		return ""
	}
	id, ok := g.passkeys().SessionPasskey(g.Hostname, sessionToken(r))
	if !ok {
		httpError(w, http.StatusUnauthorized, "no passkey session, or it ended: sign in with your passkey at /login")
		return ""
	}
	if s.PushKeys == nil {
		httpError(w, http.StatusServiceUnavailable, "push notifications aren't set up on the Mac")
		return ""
	}
	return id
}

// pushStatus is GET /api/push?endpoint=: the public key a device subscribes with, and whether this browser's
// notifications are on: endpoint, its current subscription's (none: off), is one its passkey keeps. A synced passkey
// signs in on several devices, so its others' being on says nothing about this one. Never the private key.
func (s *Server) pushStatus(w http.ResponseWriter, r *http.Request) {
	id := s.pushDevice(w, r)
	if id == "" {
		return
	}
	on := remoteRequest(r).passkeys().HasPush(id, r.URL.Query().Get("endpoint"))
	writeJSON(w, http.StatusOK, PushStatus{PublicKey: s.PushKeys.Public(), On: on})
}

// pushSubscribe is POST /api/push/subscribe {endpoint, keys: {p256dh, auth}}, the browser's PushSubscription: this
// device's notifications on, kept with its passkey, with the device's short name and when. The endpoint must be a browser push service's
// (push.AllowedEndpoint): any other would have this machine post wherever a session says.
func (s *Server) pushSubscribe(w http.ResponseWriter, r *http.Request) {
	id := s.pushDevice(w, r)
	if id == "" {
		return
	}
	var req PushSubscription
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&req); err != nil {
		httpError(w, http.StatusBadRequest, "not a push subscription")
		return
	}
	if !push.AllowedEndpoint(req.Endpoint) || !base64URL(req.Keys.P256dh) || !base64URL(req.Keys.Auth) {
		httpError(w, http.StatusBadRequest, "not a push subscription: a browser push service's https endpoint with its p256dh and auth keys")
		return
	}
	sub := passkey.PushSubscription{Endpoint: req.Endpoint, P256dh: req.Keys.P256dh, Auth: req.Keys.Auth,
		Device: passkey.DeviceName(r.UserAgent()), Added: time.Now().UTC()}
	if err := remoteRequest(r).passkeys().SetPush(id, sub); err != nil {
		httpError(w, http.StatusInternalServerError, err.Error())
		return
	}
	slog.Info("push notifications: a device turned them on", "passkey", id)
	writeJSON(w, http.StatusOK, map[string]bool{"on": true})
}

// pushUnsubscribe is POST /api/push/unsubscribe {endpoint}: this device's notifications off, its subscription's
// endpoint dropped from its passkey. The passkey's other devices keep theirs.
func (s *Server) pushUnsubscribe(w http.ResponseWriter, r *http.Request) {
	id := s.pushDevice(w, r)
	if id == "" {
		return
	}
	var req struct {
		Endpoint string `json:"endpoint"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&req); err != nil || req.Endpoint == "" {
		httpError(w, http.StatusBadRequest, "say which subscription: {endpoint}")
		return
	}
	if err := remoteRequest(r).passkeys().DropPush(id, req.Endpoint); err != nil {
		httpError(w, http.StatusInternalServerError, err.Error())
		return
	}
	slog.Info("push notifications: a device turned them off", "passkey", id)
	writeJSON(w, http.StatusOK, map[string]bool{"on": false})
}

// base64URL is whether k is a key as a browser gives it: base64url, padded or not, and not empty.
func base64URL(k string) bool {
	b, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(k, "="))
	return err == nil && len(b) > 0
}
