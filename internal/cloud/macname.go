package cloud

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"time"
)

// macNameTimeout bounds reading the computer name, so a sign-in, and the console showing the name, never wait on it.
const macNameTimeout = 2 * time.Second

// MacName is what this Mac is called: its name in System Settings › General › About, or its hostname when that can't
// be read or is empty; "" with neither. It asks nothing of Code Factory Cloud. Client.MacName is this, in the app and
// the CLI. The name can hold a person's name: it goes in the sign-in request and to the Mac's own console, and never
// in the log (LogText) or to a remote device.
func MacName(ctx context.Context) string {
	return NameFrom(computerName, os.Hostname)(ctx)
}

// NameFrom is MacName reading the computer name and the hostname with these.
func NameFrom(computerName func(context.Context) (string, error), hostname func() (string, error)) func(context.Context) string {
	return func(ctx context.Context) string {
		ctx, cancel := context.WithTimeout(ctx, macNameTimeout)
		defer cancel()
		if name, err := computerName(ctx); err == nil && strings.TrimSpace(name) != "" {
			return strings.TrimSpace(name)
		}
		name, err := hostname()
		if err != nil {
			return ""
		}
		return strings.TrimSpace(name)
	}
}

func computerName(ctx context.Context) (string, error) {
	cmd := exec.CommandContext(ctx, "scutil", "--get", "ComputerName")
	cmd.WaitDelay = 100 * time.Millisecond
	out, err := cmd.Output()
	return string(out), err
}

// LogText is err as the log has it: the relay's hostname_in_use message names another of the operator's Macs, and a
// Mac's name is never logged.
func LogText(err error) string {
	text := err.Error()
	var e *Error
	if errors.As(err, &e) && e.Code == CodeHostnameInUse && e.Message != "" {
		text = strings.ReplaceAll(text, e.Message, "The relay hostname is in use by another Mac signed in to the account.")
	}
	return text
}
