// Package authevents is the auth service's event contract: the stream other
// services read, the events in it, and what each event's data holds. They are
// about a customer's security, so the notification service tells them.
package authevents

import (
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/nats-io/nats.go/jetstream"
)

// Stream is the JetStream stream with every event the auth service publishes.
const Stream = "AUTH"

// Event types: the service, what happened, and the version of its data.
const (
	PhoneTrusted   = "auth.phone.trusted.v1"   // a phone can now sign in with the PIN
	PhoneUntrusted = "auth.phone.untrusted.v1" // a phone can't any more: wrong PINs, mostly
	PINReset       = "auth.pin.reset.v1"       // a new PIN, after an SMS code; other phones signed out
	PINChanged     = "auth.pin.changed.v1"     // a new PIN, typed after the old one
	BiometricOn    = "auth.biometric.on.v1"    // fingerprint sign-in on, on one phone
)

// Subject is the subject events of type t are published on, like
// auth.events.phone.trusted.v1.
func Subject(t string) string {
	return "auth.events." + strings.TrimPrefix(t, "auth.")
}

// StreamConfig is the AUTH stream, kept on replicas servers: thirty days of
// history, and duplicates dropped by message ID, like the others.
func StreamConfig(replicas int) jetstream.StreamConfig {
	return jetstream.StreamConfig{
		Name:        Stream,
		Description: "Phones, PINs and sign-in methods",
		Subjects:    []string{"auth.events.>"},
		Storage:     jetstream.FileStorage,
		Replicas:    replicas,
		Retention:   jetstream.LimitsPolicy,
		MaxAge:      30 * 24 * time.Hour,
		MaxBytes:    1 << 28,
		Discard:     jetstream.DiscardOld,
		Duplicates:  10 * time.Minute,
	}
}

// Phone is the data of every auth event: whose phone, which, and why.
type Phone struct {
	UserID     uuid.UUID `json:"user_id"`
	DeviceID   uuid.UUID `json:"device_id"`
	DeviceName string    `json:"device_name"`      // like "Pixel 7", as the app named it
	Reason     string    `json:"reason,omitempty"` // untrusted only: wrong_pins or expired
	At         time.Time `json:"at"`
}
