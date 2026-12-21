package server

import (
	"net/http"
)

// loginCheck is GET /api/login/check?configDir=: {signedIn}, whether claude is signed in to that folder with
// claude.ai (claude auth status, run once now). Add account asks it before Sign in, in Settings and in the setup
// wizard: a folder already signed in is added signed in, with no claude auth login. Like the other login calls
// it takes a folder and needs no loaded config, and a remote device may only check the config's accounts' folders.
func (s *Server) loginCheck(w http.ResponseWriter, r *http.Request) {
	folder, ok := s.loginFolder(w, r, r.URL.Query().Get("configDir"))
	if !ok {
		return
	}
	signedIn := s.Accounts != nil && s.Accounts.SignedIn(r.Context(), folder)
	writeJSON(w, http.StatusOK, map[string]any{"signedIn": signedIn})
}
