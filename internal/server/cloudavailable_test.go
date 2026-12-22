package server_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/server"
)

// The page is told whether Code Factory Cloud has an address, and a Mac still holding a token is offered no Relay level
// while it has none.
func TestThePageIsToldWhetherCodeFactoryCloudIsAvailable(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		want       bool
	}{
		{"no address", `{"repos": []}`, config.Relay{}.CloudAvailable()},
		{"the config's", `{"repos": [], "remote": {"relay": {"cloudAddress": "https://cloud.example.net"}}}`, true},
	} {
		dir := t.TempDir()
		path := filepath.Join(dir, "config.json")
		for p, b := range map[string]string{path: tc.body, filepath.Join(dir, "cloud-token"): strings.Repeat("ab", 32)} {
			if err := os.WriteFile(p, []byte(b), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		cfg, err := config.Load(path)
		if err != nil {
			t.Fatal(err)
		}
		token := strings.Repeat("a", 64)
		s := server.New(cfg, os.DirFS(dir), &server.Guard{Port: 7390, Token: []byte(token)})
		req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:7390/api/state", nil)
		req.RemoteAddr = "127.0.0.1:50000"
		req.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		s.ServeHTTP(w, req)
		var st struct {
			Remote server.RemoteStatus `json:"remote"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &st); err != nil || w.Code != http.StatusOK {
			t.Fatalf("%s: %d %v %s", tc.name, w.Code, err, w.Body)
		}
		if st.Remote.CloudAvailable != tc.want {
			t.Errorf("%s: the page is told %v, want %v", tc.name, st.Remote.CloudAvailable, tc.want)
		}
		sw := server.RemoteSwitch{Cfg: cfg, Dir: dir}
		if got := slices.Contains(sw.Levels(), config.LevelRelay); got != tc.want {
			t.Errorf("%s: the Relay level offered %v, want %v", tc.name, got, tc.want)
		}
		if !tc.want {
			if _, _, err := sw.Propose(server.RemoteSettings{Level: config.LevelRelay}); err != error(config.ErrCloudUnavailable) {
				t.Errorf("%s: proposing the Relay level: %v", tc.name, err)
			}
		}
	}
}

// A Mac still holding a token while Code Factory Cloud has no address sees nothing of it in Settings › Workers.
func TestWorkersWithoutACodeFactoryCloudAddress(t *testing.T) {
	if (config.Relay{}).CloudAvailable() {
		t.Skip("config.DefaultCloudAddress is a real address")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	for p, b := range map[string]string{path: `{"repos": []}`, filepath.Join(dir, "cloud-token"): strings.Repeat("ab", 32)} {
		if err := os.WriteFile(p, []byte(b), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	token := strings.Repeat("a", 64)
	s := server.New(cfg, os.DirFS(dir), &server.Guard{Port: 7390, Token: []byte(token)})
	s.CloudDir = dir
	get := func(path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:7390"+path, nil)
		req.RemoteAddr = "127.0.0.1:50000"
		req.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		s.ServeHTTP(w, req)
		return w
	}
	if w := get("/api/cloud"); w.Code != http.StatusNotFound {
		t.Errorf("the account: %d %s", w.Code, w.Body)
	}
	w := get("/api/workers")
	if w.Code != http.StatusOK || strings.Contains(w.Body.String(), "Code Factory Cloud") || strings.Contains(w.Body.String(), `"cloud"`) {
		t.Errorf("the workers: %d %s", w.Code, w.Body)
	}
}
