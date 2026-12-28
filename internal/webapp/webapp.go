// Package webapp finds the console installed as an app in Chrome or Edge on this Mac, and asks it to quit. On macOS
// each installed web app runs as an app of its own, with a bundle identifier made from its address.
package webapp

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"net/url"
)

// manifestID is the id in the console's web app manifest (web/public/manifest.webmanifest).
const manifestID = "/"

// browsers are the bundle identifiers of the browsers whose installed apps are looked for: Chrome and Edge.
var browsers = []string{"com.google.Chrome", "com.microsoft.edgemac"}

// bundleIDs are the bundle identifiers the console at the link console has when installed, one per browser and address:
// <browser>.app.<id> (GetBundleIdentifierForShim in Chromium's web_app_shortcut_mac.mm). The console's link is
// always at 127.0.0.1, but it answers at localhost and [::1] too (server.Guard's loopbackNames, and -listen), and one
// installed from there is an app of its own.
func bundleIDs(console string) ([]string, error) {
	u, err := url.Parse(console)
	if err != nil {
		return nil, errors.New("the console's link isn't a URL") // the parse error quotes the link, token included
	}
	if u.Scheme == "" || u.Host == "" {
		return nil, errors.New("the console's link has no address")
	}
	// As the browser writes the address: without the scheme's own port.
	if p := u.Port(); u.Scheme == "http" && p == "80" || u.Scheme == "https" && p == "443" {
		u.Host = u.Host[:len(u.Host)-len(p)-1]
	}
	hosts := []string{u.Host}
	if u.Hostname() == "127.0.0.1" {
		port := u.Host[len("127.0.0.1"):]
		hosts = append(hosts, "localhost"+port, "[::1]"+port)
	}
	var out []string
	for _, h := range hosts {
		u.Host = h
		id := hashID(u.ResolveReference(&url.URL{Path: manifestID}).String())
		for _, b := range browsers {
			out = append(out, b+".app."+id)
		}
	}
	return out, nil
}

// hashID is Chromium's app id for a manifest id resolved to a full URL: the first 16 bytes of the SHA-256 of its
// SHA-256, in hex with 0-f written as a-p. Hashed twice: GenerateAppIdFromManifestId hashes the URL, and
// crx_file::id_util::GenerateId hashes that.
func hashID(manifestURL string) string {
	once := sha256.Sum256([]byte(manifestURL))
	twice := sha256.Sum256(once[:])
	id := []byte(fmt.Sprintf("%x", twice[:16]))
	for i, c := range id {
		if c >= 'a' {
			id[i] = c - 'a' + 'k'
		} else {
			id[i] = c - '0' + 'a'
		}
	}
	return string(id)
}

// Quit asks the console installed from the link console to quit, in Chrome and in Edge, as its own Quit does: never
// forced, and without waiting for it. With none open it does nothing; an error is a request that couldn't be sent.
func Quit(console string) error {
	ids, err := bundleIDs(console)
	if err != nil {
		return err
	}
	var errs []error
	for _, id := range ids {
		if !terminate(id) {
			errs = append(errs, fmt.Errorf("%s didn't take the request to quit", id))
		}
	}
	return errors.Join(errs...)
}
