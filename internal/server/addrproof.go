package server

import (
	"net"
	"net/http"

	"github.com/Cloud-Code-Factory/code-factory/internal/addrproof"
)

// proveAddress is GET /address-proof?challenge=… on the loopback listener: the proof that this code-factory has its folder's
// token (package addrproof), for a menu bar app that found the address in use. It needs no token, like the page itself,
// and the answer tells nothing about it.
func (s *Server) proveAddress(w http.ResponseWriter, r *http.Request) {
	// The address the connection came to, not the Host it names: that is what this code-factory holds.
	var addr string
	if a, ok := r.Context().Value(http.LocalAddrContextKey).(net.Addr); ok {
		addr = a.String()
	}
	proof, ok := addrproof.Proof(s.guard.Token, addr, r.URL.Query().Get("challenge"))
	if !ok {
		httpError(w, http.StatusBadRequest, "not a challenge")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"proof": proof})
}
