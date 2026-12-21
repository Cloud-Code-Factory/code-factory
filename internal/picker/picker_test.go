package picker

import (
	"context"
	"testing"
)

// An unknown kind is refused before anything runs, never shown with another kind's prompt.
func TestChooseFolderRefusesAnUnknownKind(t *testing.T) {
	_, err := OSAScript{Bin: "/nonexistent/osascript"}.ChooseFolder(context.Background(), Kind("photos"), "")
	if err == nil || err.Error() != "no folder picker of kind photos" {
		t.Fatalf("err %v, want the unknown kind refused", err)
	}
}
