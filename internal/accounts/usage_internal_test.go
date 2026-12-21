package accounts

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A window in a usage file reported more than statusline.CarryOver before the file was saved doesn't count toward
// the cap, as a file an older code-factory saved, or a worker's taken in whole, can still hold one. A window
// without its own time is taken as reported when the file was saved.
func TestReadUsageLeavesOutAWindowReportedLongBeforeTheFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "default.json")
	if err := os.WriteFile(path, []byte(`{"windows":{"seven_day":{"used_percentage":71,"resets_at":4102444900,"at":1000},`+
		`"five_hour":{"used_percentage":3,"resets_at":4102444800}},"at":9000}`), 0o600); err != nil {
		t.Fatal(err)
	}
	got, noCap := readUsage(path, time.Unix(9100, 0))
	if noCap || len(got) != 1 || got[0].Name != "five_hour" || got[0].UsedPercentage != 3 || !got[0].At.Equal(time.Unix(9000, 0)) {
		t.Errorf("windows %+v, no cap %v", got, noCap)
	}
}
