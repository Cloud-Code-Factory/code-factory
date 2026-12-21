package push

import "testing"

// AllowHostForTest lets Send post to host, a test's fake push service, until the test ends. Only tests can reach
// it: no setting or API call adds a host to the push services.
func AllowHostForTest(t testing.TB, host string) {
	t.Helper()
	testHosts.Store(host, true)
	t.Cleanup(func() { testHosts.Delete(host) })
}
