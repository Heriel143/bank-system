// Package assistantevents is the assistant service's event contract: the
// stream other services read, the events in it, and what each one's data
// holds. They are about a customer's support case, so the notification
// service tells the customer.
package assistantevents

import (
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/nats-io/nats.go/jetstream"
)

// Stream is the JetStream stream with every event the assistant publishes.
const Stream = "ASSISTANT"

// Event types: the service, what happened, and the version of its data.
const (
	CaseOpened = "assistant.case.opened.v1"  // the customer asked for a person
	Replied    = "assistant.case.replied.v1" // a person answered in the chat
)

// Subject is the subject events of type t are published on, like
// assistant.events.case.opened.v1.
func Subject(t string) string {
	return "assistant.events." + strings.TrimPrefix(t, "assistant.")
}

// StreamConfig is the ASSISTANT stream, kept on replicas servers: thirty days
// of history, and duplicates dropped by message ID, like the others.
func StreamConfig(replicas int) jetstream.StreamConfig {
	return jetstream.StreamConfig{
		Name:        Stream,
		Description: "Support cases: asked for a person, answered",
		Subjects:    []string{"assistant.events.>"},
		Storage:     jetstream.FileStorage,
		Replicas:    replicas,
		Retention:   jetstream.LimitsPolicy,
		MaxAge:      30 * 24 * time.Hour,
		MaxBytes:    1 << 28,
		Discard:     jetstream.DiscardOld,
		Duplicates:  10 * time.Minute,
	}
}

// Case is the data of every assistant event: whose case, and for a reply,
// who answered and the start of what they said.
type Case struct {
	CaseID     uuid.UUID `json:"case_id"`
	CustomerID uuid.UUID `json:"customer_id"`
	StaffName  string    `json:"staff_name,omitempty"` // replied only: their first name
	Preview    string    `json:"preview,omitempty"`    // replied only: at most 80 characters
	At         time.Time `json:"at"`
}
