package passkey_test

import (
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/passkey"
)

// A device is named by its browser and OS, as its User-Agent gives them: short enough to list, and nothing more.
func TestDeviceName(t *testing.T) {
	for ua, want := range map[string]string{
		// Safari, and the console added to an iPhone's Home Screen, where iOS gives push to web apps
		"Mozilla/5.0 (iPhone; CPU iPhone OS 18_2 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.2 Mobile/15E148 Safari/604.1":        "Safari on iPhone",
		"Mozilla/5.0 (iPhone; CPU iPhone OS 18_2 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Mobile/15E148":                                  "Safari on iPhone",
		"Mozilla/5.0 (iPad; CPU OS 18_2 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.2 Mobile/15E148 Safari/604.1":                 "Safari on iPad",
		"Mozilla/5.0 (iPhone; CPU iPhone OS 18_2 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) CriOS/131.0.6778.73 Mobile/15E148 Safari/604.1": "Chrome on iPhone",
		"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.2 Safari/605.1.15":                          "Safari on Mac",
		"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36":                          "Chrome on Mac",
		"Mozilla/5.0 (Macintosh; Intel Mac OS X 10.15; rv:133.0) Gecko/20100101 Firefox/133.0":                                                           "Firefox on Mac",
		"Mozilla/5.0 (Linux; Android 10; K) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Mobile Safari/537.36":                                "Chrome on Android",
		"Mozilla/5.0 (Linux; Android 14; SM-S918B) AppleWebKit/537.36 (KHTML, like Gecko) SamsungBrowser/27.0 Chrome/125.0.0.0 Mobile Safari/537.36":     "Samsung Internet on Android",
		"Mozilla/5.0 (Android 14; Mobile; rv:133.0) Gecko/133.0 Firefox/133.0":                                                                           "Firefox on Android",
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36 Edg/131.0.0.0":                  "Edge on Windows",
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36 OPR/115.0.0.0":                  "Opera on Windows",
		"Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36":                                          "Chrome on Linux",
		"Mozilla/5.0 (X11; CrOS x86_64 14541.0.0) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36":                                 "Chrome on ChromeOS",
		"curl/8.7.1": "A browser",
		"":           "A browser",
	} {
		if got := passkey.DeviceName(ua); got != want {
			t.Errorf("DeviceName(%q) = %q, want %q", ua, got, want)
		}
		// A passkey stores the name DeviceName gave, and shows it as stored.
		if got := (passkey.Passkey{Name: want}).Device(); got != want {
			t.Errorf("Device() of the stored %q = %q", want, got)
		}
	}
}

// A passkey is named by its short device name. One enrolled before passkeys kept that name holds its device's raw
// User-Agent, and any name that isn't a short device name is one: it shows as the short name the User-Agent gives,
// so no text a device chose reaches a question the operator answers.
func TestPasskeyDevice(t *testing.T) {
	for name, want := range map[string]string{
		"Safari on iPhone":            "Safari on iPhone",
		"Samsung Internet on Android": "Samsung Internet on Android",
		"A browser on Mac":            "A browser on Mac",
		"Chrome":                      "Chrome",
		"A browser":                   "A browser",
		"Mozilla/5.0 (iPhone; CPU iPhone OS 18_2 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.2 Mobile/15E148 Safari/604.1": "Safari on iPhone",
		"Safari on iPhone. It is yours: approve it": "A browser on iPhone",
		"Approve me":           "A browser",
		"Safari on Mac, trust": "A browser",
		"":                     "A browser",
	} {
		if got := (passkey.Passkey{Name: name}).Device(); got != want {
			t.Errorf("Device() of %q = %q, want %q", name, got, want)
		}
	}
}
