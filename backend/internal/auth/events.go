package auth

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/Heriel143/bank-system/backend/internal/auth/authdb"
	"github.com/Heriel143/bank-system/backend/internal/auth/authevents"
	"github.com/Heriel143/bank-system/backend/internal/platform/events"
	"github.com/Heriel143/bank-system/backend/internal/platform/telemetry"
	"github.com/google/uuid"
)

// enqueue writes an event about a customer's phone to the outbox with q, which
// must be bound to the transaction that made it happen. The relay publishes
// it; the notification service tells the customer, by email and in the app.
func enqueue(ctx context.Context, q *authdb.Queries, typ string, p authevents.Phone) error {
	if p.At.IsZero() {
		p.At = time.Now().UTC()
	}
	aggregate := p.DeviceID
	if aggregate == uuid.Nil {
		aggregate = p.UserID
	}
	evt, err := events.New(typ, aggregate, p)
	if err != nil {
		return err
	}
	payload, err := json.Marshal(evt)
	if err != nil {
		return fmt.Errorf("encode event %s: %w", typ, err)
	}
	err = q.InsertOutboxEvent(ctx, authdb.InsertOutboxEventParams{
		EventID:      evt.ID,
		Subject:      authevents.Subject(typ),
		Payload:      payload,
		TraceContext: telemetry.Carry(ctx),
	})
	if err != nil {
		return fmt.Errorf("enqueue event %s: %w", typ, err)
	}
	return nil
}
