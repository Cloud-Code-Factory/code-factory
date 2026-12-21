package relay

import (
	"errors"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/cloud"
)

// Only an ERR answer is the contract's error, with its code; any other answer (an HTTP server's, say) is a plain one.
func TestRefusal(t *testing.T) {
	var e *cloud.Error
	if err := refusal("ERR no_relay The account doesn't include the relay."); !errors.As(err, &e) || e.Code != "no_relay" ||
		e.Message != "The account doesn't include the relay." {
		t.Errorf("ERR: %#v", err)
	}
	if err := refusal("ERR expired"); !errors.As(err, &e) || e.Code != "expired" || e.Message == "" {
		t.Errorf("ERR without a message: %#v", err)
	}
	if err := refusal("HTTP/1.1 400 Bad Request"); err == nil || errors.As(err, &e) {
		t.Errorf("an HTTP answer: %#v", err)
	}
}
