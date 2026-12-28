package webapp

import (
	"encoding/json"
	"os"
	"slices"
	"testing"
)

// The identifiers were read from real installs (CrAppModeShortcutID in the app's Info.plist): the console in Edge, and
// two sites whose manifest id is "/". The last is from Chromium's web_app_helpers_unittest.cc.
func TestIDIsChromiums(t *testing.T) {
	for url, want := range map[string]string{
		"http://127.0.0.1:7390/":                "naiafgbdleppaamcddkinlndncnkogbl",
		"https://github.com/":                   "mjoklplbddabcmpepnokjaffbmgbkkgg",
		"https://atlas.atlasagents.net/":        "aleacigomojhpdkncnpfkaanljkhfejl",
		"https://www.chromestatus.com/features": "fedbieoalmbobgfjapopkghdmhgncnaa",
	} {
		if got := hashID(url); got != want {
			t.Errorf("hashID(%q) = %q, want %q", url, got, want)
		}
	}
}

// The console's link gives its app's bundle identifiers: by its address, port included, whatever token or route the
// link carries, and by localhost and [::1] too, where the same console
// answers. Port 7400's identifier was computed apart from this code, with Python's hashlib, the way that gives the known
// ones above.
func TestBundleIDs(t *testing.T) {
	const def, other = "naiafgbdleppaamcddkinlndncnkogbl", "oejlmafhapiaghilnaekkgfdlkjpbjgf"
	for console, ids := range map[string][]string{
		"http://127.0.0.1:7390/#token=abc":           {def, hashID("http://localhost:7390/"), hashID("http://[::1]:7390/")},
		"http://127.0.0.1:7390/#token=abc&/settings": {def, hashID("http://localhost:7390/"), hashID("http://[::1]:7390/")},
		"http://127.0.0.1:7400/#token=abc":           {other, hashID("http://localhost:7400/"), hashID("http://[::1]:7400/")},
		"http://127.0.0.1:80/#token=abc":             {hashID("http://127.0.0.1/"), hashID("http://localhost/"), hashID("http://[::1]/")}, // a browser drops http's own port
		"https://console.example/#token=abc":         {hashID("https://console.example/")},
	} {
		var want []string
		for _, id := range ids {
			want = append(want, "com.google.Chrome.app."+id, "com.microsoft.edgemac.app."+id)
		}
		if got, err := bundleIDs(console); err != nil || !slices.Equal(got, want) {
			t.Errorf("bundleIDs(%q) = %q, %v; want %q", console, got, err, want)
		}
	}
	for _, bad := range []string{"", "127.0.0.1", "://"} {
		if got, err := bundleIDs(bad); err == nil {
			t.Errorf("bundleIDs(%q) = %q, want an error", bad, got)
		}
	}
}

// The identifier comes from the manifest's id: changing it there changes which app is the console.
func TestManifestID(t *testing.T) {
	b, err := os.ReadFile("../../web/public/manifest.webmanifest")
	if err != nil {
		t.Fatal(err)
	}
	var m struct{ ID string }
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	if m.ID != manifestID {
		t.Errorf("the web app manifest's id is %q, and manifestID %q: they must match, or Quit won't find the installed console", m.ID, manifestID)
	}
}

// With no installed console open at the address, there is nothing to quit and no error. Port 1: never a real console's.
func TestQuitWithNoneOpen(t *testing.T) {
	if err := Quit("http://127.0.0.1:1/#token=abc"); err != nil {
		t.Errorf("Quit = %v, want nil", err)
	}
}
