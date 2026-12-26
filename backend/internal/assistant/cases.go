package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Heriel143/bank-system/backend/internal/assistant/assistantdb"
	"github.com/Heriel143/bank-system/backend/internal/assistant/assistantevents"
	"github.com/Heriel143/bank-system/backend/internal/platform/apperr"
	"github.com/Heriel143/bank-system/backend/internal/platform/audit"
	"github.com/Heriel143/bank-system/backend/internal/platform/authn"
	"github.com/Heriel143/bank-system/backend/internal/platform/events"
	"github.com/Heriel143/bank-system/backend/internal/platform/telemetry"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

var (
	ErrCaseClosed = apperr.NewConflict("case_closed", "this case is closed")
	ErrNoCase     = apperr.NewConflict("no_case", "nobody has been asked to answer this chat")
)

var (
	queued = map[string]string{
		"en": "You're in the queue. A person from Kilele Bank will reply here, usually within a working day. You can keep writing: they'll read it all.",
		"sw": "Uko kwenye foleni. Mtu wa Kilele Bank atajibu hapa, kwa kawaida ndani ya siku moja ya kazi. Unaweza kuendelea kuandika: watasoma yote.",
	}
	backToBot = map[string]string{
		"en": "You're back with BOT Assistant. Tap Person any time to reach someone again.",
		"sw": "Umerudi kwa Msaidizi wa BOT. Gusa Mtu wakati wowote kumfikia mtu tena.",
	}
	closedByStaff = map[string]string{
		"en": "Kilele Bank closed this case. You're back with BOT Assistant: tap Person any time to reach someone again.",
		"sw": "Kilele Bank imefunga suala hili. Umerudi kwa Msaidizi wa BOT: gusa Mtu wakati wowote kumfikia mtu tena.",
	}
)

// AskPerson hands the chat to a person: a support case opens, and the model
// stops answering until it's closed. Asking twice is the same as once.
func (s *Service) AskPerson(ctx context.Context, customer, id uuid.UUID, note string) (ConversationView, error) {
	note = strings.TrimSpace(note)
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		c, err := q.GetConversationForUpdate(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && c.CustomerID != customer) {
			return apperr.ErrNotFound
		}
		if err != nil {
			return err
		}
		switch c.Status {
		case "closed":
			return ErrClosed
		case "with_person":
			return nil
		}
		subject := note
		if subject == "" {
			subject = lastCustomerText(ctx, q, id)
		}
		if subject == "" {
			subject = "Asked for a person"
		}
		cs, err := q.CreateCase(ctx, assistantdb.CreateCaseParams{ID: uuid.New(), ConversationID: id, CustomerID: customer, Subject: clip(subject, 120)})
		if err != nil {
			return err
		}
		if note != "" {
			if _, err := q.InsertMessage(ctx, assistantdb.InsertMessageParams{
				ID: uuid.New(), ConversationID: id, Role: "customer", Text: redact(note).Text, Cards: []byte("[]"), Actions: []byte("[]"),
			}); err != nil {
				return err
			}
		}
		if _, err := q.SetConversationStatus(ctx, assistantdb.SetConversationStatusParams{ID: id, Status: "with_person"}); err != nil {
			return err
		}
		if err := system(ctx, q, id, queued[c.Locale]); err != nil {
			return err
		}
		return s.enqueue(ctx, q, assistantevents.CaseOpened, assistantevents.Case{CaseID: cs.ID, CustomerID: customer})
	})
	if err != nil {
		return ConversationView{}, err
	}
	return s.view(ctx, customer, id)
}

// EndPerson gives the chat back to the assistant: the customer closes the case.
func (s *Service) EndPerson(ctx context.Context, customer, id uuid.UUID) (ConversationView, error) {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		c, err := q.GetConversationForUpdate(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && c.CustomerID != customer) {
			return apperr.ErrNotFound
		}
		if err != nil {
			return err
		}
		if c.Status != "with_person" {
			return nil
		}
		return s.backToAssistant(ctx, q, c, "customer", backToBot[c.Locale])
	})
	if err != nil {
		return ConversationView{}, err
	}
	return s.view(ctx, customer, id)
}

// Close ends the customer's chat: the next one starts afresh.
func (s *Service) Close(ctx context.Context, customer, id uuid.UUID) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		c, err := q.GetConversationForUpdate(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && c.CustomerID != customer) {
			return apperr.ErrNotFound
		}
		if err != nil {
			return err
		}
		if c.Status == "closed" {
			return nil
		}
		if cs, err := q.OpenCase(ctx, id); err == nil {
			if _, err := q.SetCaseStatus(ctx, assistantdb.SetCaseStatusParams{ID: cs.ID, Status: "closed", ClosedBy: pgtype.Text{String: "customer", Valid: true}}); err != nil {
				return err
			}
		}
		_, err = q.SetConversationStatus(ctx, assistantdb.SetConversationStatusParams{ID: id, Status: "closed"})
		return err
	})
}

func (s *Service) backToAssistant(ctx context.Context, q *assistantdb.Queries, c assistantdb.Conversation, by, say string) error {
	if cs, err := q.OpenCase(ctx, c.ID); err == nil {
		if _, err := q.SetCaseStatus(ctx, assistantdb.SetCaseStatusParams{ID: cs.ID, Status: "closed", ClosedBy: pgtype.Text{String: by, Valid: true}}); err != nil {
			return err
		}
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if _, err := q.SetConversationStatus(ctx, assistantdb.SetConversationStatusParams{ID: c.ID, Status: "assistant"}); err != nil {
		return err
	}
	return system(ctx, q, c.ID, say)
}

// toPerson keeps a message for the person on the case. An answered case is
// open again: the customer has more to say.
func (s *Service) toPerson(ctx context.Context, c assistantdb.Conversation, text string, key pgtype.Text, sink Sink) error {
	var m assistantdb.Message
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		var err error
		m, err = q.InsertMessage(ctx, assistantdb.InsertMessageParams{
			ID: uuid.New(), ConversationID: c.ID, Role: "customer", Text: text, Cards: []byte("[]"), Actions: []byte("[]"), ClientKey: key,
		})
		if err != nil {
			return err
		}
		if cs, err := q.OpenCase(ctx, c.ID); err == nil && cs.Status == "answered" {
			if _, err := q.SetCaseStatus(ctx, assistantdb.SetCaseStatusParams{ID: cs.ID, Status: "open"}); err != nil {
				return err
			}
		}
		return q.TouchConversation(ctx, c.ID)
	})
	if err != nil {
		return err
	}
	sink("start", map[string]any{"message": toMessage(m)})
	sink("done", map[string]any{"message": toMessage(m), "to_person": true})
	return nil
}

func system(ctx context.Context, q *assistantdb.Queries, id uuid.UUID, text string) error {
	_, err := q.InsertMessage(ctx, assistantdb.InsertMessageParams{
		ID: uuid.New(), ConversationID: id, Role: "system", Text: text, Cards: []byte("[]"), Actions: []byte("[]"),
	})
	return err
}

func lastCustomerText(ctx context.Context, q *assistantdb.Queries, id uuid.UUID) string {
	recent, err := q.RecentMessages(ctx, assistantdb.RecentMessagesParams{ConversationID: id, Limit: 20})
	if err != nil {
		return ""
	}
	for _, m := range recent {
		if m.Role == "customer" {
			return m.Text
		}
	}
	return ""
}

func clip(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= n {
		return string(r)
	}
	return strings.TrimSpace(string(r[:n-1])) + "…"
}

// enqueue writes an event to the outbox with q, in the transaction that made
// it happen. The relay publishes it; the notification service tells the
// customer, in the app.
func (s *Service) enqueue(ctx context.Context, q *assistantdb.Queries, typ string, data assistantevents.Case) error {
	if data.At.IsZero() {
		data.At = s.now().UTC()
	}
	evt, err := events.New(typ, data.CaseID, data)
	if err != nil {
		return err
	}
	payload, err := json.Marshal(evt)
	if err != nil {
		return fmt.Errorf("encode event %s: %w", typ, err)
	}
	return q.InsertOutboxEvent(ctx, assistantdb.InsertOutboxEventParams{
		EventID: evt.ID, Subject: assistantevents.Subject(typ), Payload: payload, TraceContext: telemetry.Carry(ctx),
	})
}

// StaffCase is a support case, as staff see it.
type StaffCase struct {
	ID             uuid.UUID     `json:"id"`
	ConversationID uuid.UUID     `json:"conversation_id"`
	CustomerID     uuid.UUID     `json:"customer_id"`
	Status         string        `json:"status"`
	Subject        string        `json:"subject"`
	OpenedAt       time.Time     `json:"opened_at"`
	UpdatedAt      time.Time     `json:"updated_at"`
	ClosedAt       *time.Time    `json:"closed_at"`
	ClosedBy       string        `json:"closed_by,omitempty"`
	Locale         string        `json:"locale,omitempty"`
	Messages       []MessageView `json:"messages,omitempty"` // the case only: the whole chat
}

func toStaffCase(c assistantdb.SupportCase) StaffCase {
	v := StaffCase{ID: c.ID, ConversationID: c.ConversationID, CustomerID: c.CustomerID, Status: c.Status, Subject: c.Subject,
		OpenedAt: c.OpenedAt, UpdatedAt: c.UpdatedAt, ClosedBy: c.ClosedBy.String}
	if c.ClosedAt.Valid {
		t := c.ClosedAt.Time
		v.ClosedAt = &t
	}
	return v
}

// Cases is the support queue: waiting ones first, then answered, then closed.
func (s *Service) Cases(ctx context.Context, status string, limit int) ([]StaffCase, error) {
	switch status {
	case "", "open", "answered", "closed":
	default:
		return nil, apperr.FieldError("status", "invalid", "must be open, answered or closed")
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.q.ListCases(ctx, assistantdb.ListCasesParams{Limit: int32(limit), Status: pgtype.Text{String: status, Valid: status != ""}})
	if err != nil {
		return nil, err
	}
	out := make([]StaffCase, 0, len(rows))
	for _, r := range rows {
		out = append(out, toStaffCase(r))
	}
	return out, nil
}

// Case is one case with its whole chat. Reading a customer's chat is
// audited: who read it, and when.
func (s *Service) Case(ctx context.Context, staff authn.User, id uuid.UUID) (StaffCase, error) {
	cs, err := s.q.GetCase(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return StaffCase{}, apperr.ErrNotFound
	}
	if err != nil {
		return StaffCase{}, err
	}
	v := toStaffCase(cs)
	c, err := s.q.GetConversation(ctx, cs.ConversationID)
	if err != nil {
		return StaffCase{}, err
	}
	v.Locale = c.Locale
	msgs, err := s.q.Messages(ctx, cs.ConversationID)
	if err != nil {
		return StaffCase{}, err
	}
	v.Messages = make([]MessageView, 0, len(msgs))
	for _, m := range msgs {
		v.Messages = append(v.Messages, toMessage(m))
	}
	err = audit.Record(ctx, s.pool, audit.Event{Actor: staff.ID.String(), Action: "support.case_read", Target: id.String()})
	return v, err
}

// Reply is a person answering the case: it lands in the customer's chat,
// signed with their first name, and the customer gets a note.
func (s *Service) Reply(ctx context.Context, staff authn.User, staffToken string, id uuid.UUID, text string) (StaffCase, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return StaffCase{}, apperr.FieldError("text", "required", "write a reply")
	}
	if len([]rune(text)) > 2000 {
		return StaffCase{}, apperr.FieldError("text", "too_long", "keep it under 2,000 characters")
	}
	name, err := s.staff.FullName(ctx, staffToken)
	if err != nil {
		return StaffCase{}, fmt.Errorf("staff name: %w", err)
	}
	var out assistantdb.SupportCase
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		cs, err := q.GetCaseForUpdate(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.ErrNotFound
		}
		if err != nil {
			return err
		}
		if cs.Status == "closed" {
			return ErrCaseClosed
		}
		staffID := staff.ID
		if _, err := q.InsertMessage(ctx, assistantdb.InsertMessageParams{
			ID: uuid.New(), ConversationID: cs.ConversationID, Role: "staff", Text: text,
			Cards: []byte("[]"), Actions: []byte("[]"), StaffID: &staffID, StaffName: name,
		}); err != nil {
			return err
		}
		if out, err = q.SetCaseStatus(ctx, assistantdb.SetCaseStatusParams{ID: id, Status: "answered"}); err != nil {
			return err
		}
		if err := q.TouchConversation(ctx, cs.ConversationID); err != nil {
			return err
		}
		if err := s.enqueue(ctx, q, assistantevents.Replied, assistantevents.Case{
			CaseID: id, CustomerID: cs.CustomerID, StaffName: firstName(name), Preview: clip(text, 80),
		}); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Event{Actor: staff.ID.String(), Action: "support.reply", Target: id.String(), Details: map[string]any{"chars": len([]rune(text))}})
	})
	if err != nil {
		return StaffCase{}, err
	}
	return toStaffCase(out), nil
}

// CloseCase is staff closing a case: the chat goes back to the assistant.
func (s *Service) CloseCase(ctx context.Context, staff authn.User, id uuid.UUID) (StaffCase, error) {
	var out assistantdb.SupportCase
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		cs, err := q.GetCaseForUpdate(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.ErrNotFound
		}
		if err != nil {
			return err
		}
		if cs.Status == "closed" {
			out = cs
			return nil
		}
		c, err := q.GetConversationForUpdate(ctx, cs.ConversationID)
		if err != nil {
			return err
		}
		if err := s.backToAssistant(ctx, q, c, staff.ID.String(), closedByStaff[c.Locale]); err != nil {
			return err
		}
		if out, err = q.GetCase(ctx, id); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Event{Actor: staff.ID.String(), Action: "support.close", Target: id.String()})
	})
	return toStaffCase(out), err
}
