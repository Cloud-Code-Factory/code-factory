package passkey

import (
	"slices"
	"strings"
	"sync"
)

// DeviceName is a short name for the device whose browser sent the User-Agent ua, such as "Safari on iPhone": its
// browser and its OS, as far as ua says them, and nothing more. "A browser" when it says neither.
func DeviceName(ua string) string {
	os := deviceOS(ua)
	return deviceLabel(deviceBrowser(ua, os), os)
}

// deviceLabel is the short name of a device by its browser and its OS, either "" when the User-Agent didn't say it.
func deviceLabel(browser, os string) string {
	switch {
	case browser != "" && os != "":
		return browser + " on " + os
	case browser != "":
		return browser
	case os != "":
		return "A browser on " + os
	}
	return "A browser"
}

type token struct{ token, name string }

// deviceOSes are the OSes a User-Agent names, by the token that names each.
var deviceOSes = []token{
	{"iPhone", "iPhone"}, {"iPad", "iPad"}, {"Android", "Android"}, {"CrOS", "ChromeOS"},
	{"Windows", "Windows"}, {"Macintosh", "Mac"}, {"Linux", "Linux"},
}

// deviceBrowsers are the browsers a User-Agent names: tokens of the browsers built on another come first (Edge's and
// Opera's carry Chrome's, Chrome's carries Safari's).
var deviceBrowsers = []token{
	{"Edg", "Edge"}, {"OPR/", "Opera"}, {"SamsungBrowser/", "Samsung Internet"}, {"Firefox/", "Firefox"},
	{"FxiOS/", "Firefox"}, {"CriOS/", "Chrome"}, {"Chrome/", "Chrome"}, {"Safari/", "Safari"},
}

func deviceOS(ua string) string {
	for _, o := range deviceOSes {
		if strings.Contains(ua, o.token) {
			return o.name
		}
	}
	return ""
}

// deviceBrowser is the browser ua names, os its device's OS.
func deviceBrowser(ua, os string) string {
	for _, b := range deviceBrowsers {
		if strings.Contains(ua, b.token) {
			return b.name
		}
	}
	// A web app on an iPhone's or iPad's Home Screen, where iOS gives push, says no browser: it is Safari's.
	if (os == "iPhone" || os == "iPad") && strings.Contains(ua, "AppleWebKit/") {
		return "Safari"
	}
	return ""
}

// Device is p's short device name, such as "Safari on iPhone", as the approval questions, the menu bar and the CLI
// show it. A passkey enrolled before passkeys kept that name holds its device's raw User-Agent instead, and any name
// DeviceName can't give is taken for one: the short name it gives stands in, so no text a device chose is shown.
func (p Passkey) Device() string {
	if deviceLabels()[p.Name] {
		return p.Name
	}
	return DeviceName(p.Name)
}

// deviceLabels are every name DeviceName can give, made as it makes them, so the two can't drift apart.
var deviceLabels = sync.OnceValue(func() map[string]bool {
	labels := map[string]bool{}
	for _, b := range append(slices.Clone(deviceBrowsers), token{}) {
		for _, o := range append(slices.Clone(deviceOSes), token{}) {
			labels[deviceLabel(b.name, o.name)] = true
		}
	}
	return labels
})
