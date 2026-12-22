package config

import "testing"

// Code Factory Cloud has an address when the config names one, or when the default is no longer the placeholder.
func TestCloudAvailable(t *testing.T) {
	const real = "https://cloud.example.net"
	for _, tc := range []struct {
		name, configured, def string
		want                  bool
	}{
		{"no address", "", placeholderCloudAddress, false},
		{"the config's", real, placeholderCloudAddress, true},
		{"a real default", "", real, true},
		{"both", real, real, true},
	} {
		if got := (Relay{CloudAddress: tc.configured}).cloudAvailable(tc.def); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}
