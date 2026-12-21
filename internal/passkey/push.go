package passkey

import (
	"bytes"
	"encoding/json"
	"fmt"
	"time"
)

// PushSubscription is a browser's web push subscription (the Push API's PushSubscription): where the push service
// takes a device's messages, and the keys they are encrypted to (RFC 8291), base64url as the browser gives them.
type PushSubscription struct {
	Endpoint string `json:"endpoint"`
	P256dh   string `json:"p256dh"`
	Auth     string `json:"auth"`
	// Device is the device's short name (DeviceName), and Added when it turned push notifications on: what this
	// machine's console lists. Neither is kept for a subscription made before they were.
	Device string    `json:"device,omitempty"`
	Added  time.Time `json:"added,omitzero"`
}

// PushSubscriptions are a passkey's devices' subscriptions, one per endpoint: a synced passkey (iCloud Keychain, say)
// signs in on several devices, and each turns its own notifications on and off.
type PushSubscriptions []PushSubscription

// UnmarshalJSON takes the list, or the one subscription a passkey kept before it could have several.
func (p *PushSubscriptions) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if bytes.HasPrefix(b, []byte("{")) {
		var one PushSubscription
		if err := json.Unmarshal(b, &one); err != nil {
			return err
		}
		*p = PushSubscriptions{one}
		return nil
	}
	var list []PushSubscription
	if err := json.Unmarshal(b, &list); err != nil {
		return err
	}
	*p = list
	return nil
}

// without is the subscriptions but endpoint's.
func (p PushSubscriptions) without(endpoint string) PushSubscriptions {
	var out PushSubscriptions
	for _, s := range p {
		if s.Endpoint != endpoint {
			out = append(out, s)
		}
	}
	return out
}

// PushDevice is a device that gets push notifications, and the passkey it turned them on through.
type PushDevice struct {
	Passkey      string
	Subscription PushSubscription
}

// maxPush is the most subscriptions a passkey keeps: a synced passkey signs in on a handful of devices, and a session
// posting endpoint after endpoint mustn't grow the passkeys file, and each notification's sends, without end.
const maxPush = 10

// SetPush turns on push notifications for the device whose subscription sub is, through the passkey id: in place of
// the one it had under its endpoint, and taken from any other passkey it was under, so it gets each push once. Past
// maxPush, the passkey's oldest subscription goes.
func (s *Store) SetPush(id string, sub PushSubscription) error {
	return s.update(func(d *data) error {
		found := false
		for i := range d.Passkeys {
			p := &d.Passkeys[i]
			p.Push = p.Push.without(sub.Endpoint)
			if p.ID == id {
				p.Push = append(p.Push, sub)
				if n := len(p.Push); n > maxPush {
					p.Push = append(PushSubscriptions(nil), p.Push[n-maxPush:]...)
				}
				found = true
			}
		}
		if !found {
			return fmt.Errorf("%w: %s", ErrNoPasskey, id)
		}
		return nil
	})
}

// DropPush removes the passkey id's subscription whose endpoint is endpoint: its device turned notifications off, or
// the push service said it is gone. The passkey's other devices keep theirs.
func (s *Store) DropPush(id, endpoint string) error {
	return s.update(func(d *data) error {
		for i := range d.Passkeys {
			if p := &d.Passkeys[i]; p.ID == id {
				p.Push = p.Push.without(endpoint)
			}
		}
		return nil
	})
}

// HasPush is whether the device with the subscription endpoint gets push notifications through the passkey id.
func (s *Store) HasPush(id, endpoint string) bool {
	if endpoint == "" {
		return false
	}
	d, err := s.read()
	if err != nil {
		return false
	}
	for _, p := range d.Passkeys {
		if p.ID != id {
			continue
		}
		for _, sub := range p.Push {
			if sub.Endpoint == endpoint {
				return true
			}
		}
	}
	return false
}

// PushDevices are the devices that get push notifications: every subscription of the passkeys that sign in on
// hostname. None while hostname is "" (the Internet level is off).
func (s *Store) PushDevices(hostname string) []PushDevice {
	if hostname == "" {
		return nil
	}
	d, err := s.read()
	if err != nil {
		return nil
	}
	var out []PushDevice
	for _, p := range d.Passkeys {
		if !p.usable(hostname) {
			continue
		}
		for _, sub := range p.Push {
			out = append(out, PushDevice{Passkey: p.ID, Subscription: sub})
		}
	}
	return out
}
