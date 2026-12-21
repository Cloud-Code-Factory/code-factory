package server

import (
	"net/http"
	"testing"
)

// A route registered without a rule, or twice, stops the server at start: a new route is closed until its author
// says who may call it.
func TestARouteWithoutARuleDoesNotRegister(t *testing.T) {
	for name, register := range map[string]func(s *Server){
		"no rule":         func(s *Server) { s.handle("GET /api/new", noRoute, func(http.ResponseWriter, *http.Request) {}) },
		"an unknown rule": func(s *Server) { s.handle("GET /api/new", rule(99), func(http.ResponseWriter, *http.Request) {}) },
		"twice":           func(s *Server) { s.handle("GET /api/state", anyDevice, s.state) },
	} {
		s := New(nil, nil, &Guard{})
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s: registered", name)
				}
			}()
			register(s)
		}()
	}
}
