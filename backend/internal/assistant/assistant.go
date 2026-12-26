// Package assistant is the BOT Assistant: a support chat in the app, answered
// by an open-source model that runs on the bank's own machine. It reads the
// customer's data through core's API with the customer's own token, so it
// sees what the app shows and nothing more; it never changes anything. When
// it can't help, or the customer asks, a person takes over the chat.
package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Heriel143/bank-system/backend/internal/assistant/assistantdb"
	"github.com/Heriel143/bank-system/backend/internal/platform/apperr"
	"github.com/Heriel143/bank-system/backend/internal/platform/httpx"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Limits on one answer: how many rounds of tools, and how long in all.
const (
	maxRounds  = 6
	turnBudget = 60 * time.Second
	historyLen = 12
)

var (
	ErrBusy             = httpx.NewError(http.StatusTooManyRequests, "assistant_busy", "too many messages: try again in a few minutes")
	ErrReplying         = apperr.NewConflict("reply_in_progress", "the assistant is still answering the last message")
	ErrClosed           = apperr.NewConflict("conversation_closed", "this chat is closed: start a new one")
	errModelUnavailable = httpx.NewError(http.StatusServiceUnavailable, "model_unavailable", "the assistant is resting: talk to a person instead")
)

// Limiter counts and locks, across replicas: Redis, or memory in tests.
type Limiter interface {
	// Allow counts one more for key, and says whether it's within limit per window.
	Allow(ctx context.Context, key string, limit int, window time.Duration) (bool, error)
	// Lock takes key for ttl, or says it's taken. unlock lets it go early.
	Lock(ctx context.Context, key string, ttl time.Duration) (unlock func(), ok bool, err error)
}

// StaffNames finds a member of staff's name from their own token.
type StaffNames interface {
	FullName(ctx context.Context, staffToken string) (string, error)
}

// Service runs the chats.
type Service struct {
	pool      *pgxpool.Pool
	q         *assistantdb.Queries
	model     Provider
	core      Core
	staff     StaffNames
	limits    Limiter
	log       *slog.Logger
	now       func() time.Time
	MsgLimit  int // messages per customer per MsgWindow
	MsgWindow time.Duration
}

// New returns the service.
func New(pool *pgxpool.Pool, model Provider, core Core, staff StaffNames, limits Limiter, log *slog.Logger) *Service {
	if log == nil {
		log = slog.Default()
	}
	return &Service{
		pool: pool, q: assistantdb.New(pool), model: model, core: core, staff: staff, limits: limits, log: log,
		now: time.Now, MsgLimit: 20, MsgWindow: 10 * time.Minute,
	}
}

// WithClock sets the service's clock, for tests.
func (s *Service) WithClock(now func() time.Time) *Service { s.now = now; return s }

// A MessageView is one message, as the app shows it.
type MessageView struct {
	ID        uuid.UUID `json:"id"`
	Role      string    `json:"role"`
	Text      string    `json:"text"`
	Cards     []Card    `json:"cards"`
	Actions   []Action  `json:"actions"`
	StaffName string    `json:"staff_name,omitempty"`
	At        time.Time `json:"at"`
}

// A CaseView is a support case, as the customer sees it.
type CaseView struct {
	ID       uuid.UUID `json:"id"`
	Status   string    `json:"status"`
	OpenedAt time.Time `json:"opened_at"`
}

// A ConversationView is the whole chat.
type ConversationView struct {
	ID       uuid.UUID     `json:"id"`
	Status   string        `json:"status"`
	Locale   string        `json:"locale"`
	Model    string        `json:"model"` // ready or unavailable
	Messages []MessageView `json:"messages"`
	Case     *CaseView     `json:"case"`
}

func toMessage(m assistantdb.Message) MessageView {
	v := MessageView{ID: m.ID, Role: m.Role, Text: m.Text, StaffName: firstName(m.StaffName), At: m.CreatedAt, Cards: []Card{}, Actions: []Action{}}
	_ = json.Unmarshal(m.Cards, &v.Cards)
	_ = json.Unmarshal(m.Actions, &v.Actions)
	return v
}

func firstName(full string) string {
	if f := strings.Fields(full); len(f) > 0 {
		return f[0]
	}
	return ""
}

func locale(l string) string {
	if l == "sw" {
		return "sw"
	}
	return "en"
}

var greeting = map[string]string{
	"en": "Habari %s! I can check payments, explain charges, help with your card or find your loan schedule. What do you need?",
	"sw": "Habari %s! Ninaweza kuangalia malipo, kueleza makato, kukusaidia na kadi yako au kupata ratiba ya mkopo wako. Unahitaji nini?",
}

// Start returns the customer's open chat, or starts one with a greeting. The
// greeting is a template, not the model: it's the same every time.
func (s *Service) Start(ctx context.Context, customer uuid.UUID, token, loc string) (ConversationView, error) {
	loc = locale(loc)
	c, err := s.q.OpenConversation(ctx, customer)
	switch {
	case err == nil:
		if c.Locale != loc {
			_ = s.q.SetConversationLocale(ctx, assistantdb.SetConversationLocaleParams{ID: c.ID, Locale: loc})
		}
		return s.view(ctx, customer, c.ID)
	case !errors.Is(err, pgx.ErrNoRows):
		return ConversationView{}, err
	}
	name := "rafiki"
	if me, err := s.core.Get(ctx, token, "/v1/customers/me", nil); err == nil {
		if f, _ := me["first_name"].(string); firstName(f) != "" {
			name = firstName(f)
		}
	}
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		c, err := q.CreateConversation(ctx, assistantdb.CreateConversationParams{ID: uuid.New(), CustomerID: customer, Locale: loc})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil // started at the same moment, elsewhere
		}
		if err != nil {
			return err
		}
		_, err = q.InsertMessage(ctx, assistantdb.InsertMessageParams{
			ID: uuid.New(), ConversationID: c.ID, Role: "assistant", Text: fmt.Sprintf(greeting[loc], name),
			Cards: []byte("[]"), Actions: []byte("[]"),
		})
		return err
	})
	if err != nil {
		return ConversationView{}, err
	}
	c, err = s.q.OpenConversation(ctx, customer)
	if err != nil {
		return ConversationView{}, err
	}
	return s.view(ctx, customer, c.ID)
}

// Current is the customer's open chat, or ErrNotFound if there is none.
func (s *Service) Current(ctx context.Context, customer uuid.UUID) (ConversationView, error) {
	c, err := s.q.OpenConversation(ctx, customer)
	if errors.Is(err, pgx.ErrNoRows) {
		return ConversationView{}, apperr.ErrNotFound
	}
	if err != nil {
		return ConversationView{}, err
	}
	return s.view(ctx, customer, c.ID)
}

func (s *Service) view(ctx context.Context, customer, id uuid.UUID) (ConversationView, error) {
	c, err := s.mine(ctx, customer, id)
	if err != nil {
		return ConversationView{}, err
	}
	msgs, err := s.q.Messages(ctx, id)
	if err != nil {
		return ConversationView{}, err
	}
	v := ConversationView{ID: c.ID, Status: c.Status, Locale: c.Locale, Model: "ready", Messages: make([]MessageView, 0, len(msgs))}
	for _, m := range msgs {
		v.Messages = append(v.Messages, toMessage(m))
	}
	if cs, err := s.q.OpenCase(ctx, id); err == nil {
		v.Case = &CaseView{ID: cs.ID, Status: cs.Status, OpenedAt: cs.OpenedAt}
	}
	rctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if s.model.Ready(rctx) != nil {
		v.Model = "unavailable"
	}
	return v, nil
}

// mine is the conversation, if it's customer's: someone else's is not found.
func (s *Service) mine(ctx context.Context, customer, id uuid.UUID) (assistantdb.Conversation, error) {
	c, err := s.q.GetConversation(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && c.CustomerID != customer) {
		return assistantdb.Conversation{}, apperr.ErrNotFound
	}
	return c, err
}

// A Sink receives an answer as it's made: the HTTP handler turns each call
// into a server-sent event.
type Sink func(event string, data any)

// Send adds the customer's message to the chat and answers it, telling sink
// as the answer comes: status, delta, card, action, replace, done. With a
// person on the chat, the message goes to them and the model isn't asked.
// key is the Idempotency-Key: the same message sent again is answered once.
func (s *Service) Send(ctx context.Context, customer uuid.UUID, token string, id uuid.UUID, text, key string, sink Sink) error {
	text = strings.TrimSpace(text)
	if text == "" {
		return apperr.FieldError("text", "required", "say something")
	}
	if len([]rune(text)) > 1000 {
		return apperr.FieldError("text", "too_long", "keep it under 1,000 characters")
	}
	c, err := s.mine(ctx, customer, id)
	if err != nil {
		return err
	}
	if c.Status == "closed" {
		return ErrClosed
	}
	if key != "" {
		if m, err := s.q.MessageByClientKey(ctx, assistantdb.MessageByClientKeyParams{ConversationID: id, ClientKey: pgtype.Text{String: key, Valid: true}}); err == nil {
			return s.replay(ctx, m, sink)
		}
	}
	ok, err := s.limits.Allow(ctx, "assistant:msgs:"+customer.String(), s.MsgLimit, s.MsgWindow)
	if err != nil {
		return err
	}
	if !ok {
		return ErrBusy
	}
	unlock, ok, err := s.limits.Lock(ctx, "assistant:reply:"+id.String(), turnBudget+10*time.Second)
	if err != nil {
		return err
	}
	if !ok {
		return ErrReplying
	}
	defer unlock()

	r := redact(text)
	loc := c.Locale
	clientKey := pgtype.Text{String: key, Valid: key != ""}
	if c.Status == "with_person" {
		return s.toPerson(ctx, c, r.Text, clientKey, sink)
	}
	asked, err := s.q.InsertMessage(ctx, assistantdb.InsertMessageParams{
		ID: uuid.New(), ConversationID: id, Role: "customer", Text: r.Text,
		Cards: []byte("[]"), Actions: []byte("[]"), ClientKey: clientKey,
	})
	if err != nil {
		return err
	}
	// The customer's message, as kept: redacted. It also starts the stream at
	// once, so nothing between here and the app waits on the model.
	sink("start", map[string]any{"message": toMessage(asked)})
	if r.Secret {
		// The model never sees it: a fixed warning answers.
		return s.answer(ctx, id, secretWarning[loc], nil, nil, map[string]any{"secret": true}, sink, true)
	}
	return s.think(ctx, c, customer, token, asked, sink)
}

// think runs the model on the chat, with tools, until it answers in words.
func (s *Service) think(ctx context.Context, c assistantdb.Conversation, customer uuid.UUID, token string, asked assistantdb.Message, sink Sink) error {
	ctx, cancel := context.WithTimeout(ctx, turnBudget)
	defer cancel()
	loc := c.Locale
	t := newTurn(s.core, token, loc, func(st string) { sink("status", map[string]string{"text": st}) })
	turns, err := s.history(ctx, c, customer, token, asked.ID)
	if err != nil {
		return err
	}
	turns = append(turns, Turn{Role: "user", Content: asked.Text})
	byName := map[string]tool{}
	defs := make([]Tool, 0)
	for _, tl := range tools() {
		byName[tl.Name] = tl
		defs = append(defs, tl.Tool)
	}
	started := s.now()
	// What the message plainly asks about, looked up first: the model answers
	// from the data instead of guessing, or saying it will look.
	if calls, _ := lookups(asked.Text); len(calls) > 0 {
		turns = append(turns, Turn{Role: "assistant", ToolCalls: calls})
		for _, c := range calls {
			turns = append(turns, s.call(ctx, t, byName, c))
		}
		// One card: its detail too, with its declines and their reasons.
		if cards := t.seen["card"]; len(cards) == 1 && slices.ContainsFunc(calls, func(c ToolCall) bool { return c.Name == "cards" }) {
			for id := range cards {
				c := ToolCall{Name: "card", Args: map[string]any{"id": id}}
				turns = append(turns, Turn{Role: "assistant", ToolCalls: []ToolCall{c}}, s.call(ctx, t, byName, c))
			}
		}
	}
	var text string
	var streamed strings.Builder
	for round := 0; ; round++ {
		if round == maxRounds {
			text = fallback(loc)
			if len(t.actions) > 0 {
				text = tapBelow[loc] // it got as far as the button
			}
			break
		}
		reply, err := s.model.Chat(ctx, turns, defs, func(d string) {
			streamed.WriteString(d)
			sink("delta", map[string]string{"text": d})
		})
		if err != nil {
			s.log.Warn("model", "err", err, "conversation", c.ID)
			sink("error", map[string]string{"code": "model_unavailable"})
			return nil
		}
		if len(reply.ToolCalls) == 0 {
			text = strings.TrimSpace(reply.Text)
			break
		}
		turns = append(turns, Turn{Role: "assistant", Content: reply.Text, ToolCalls: reply.ToolCalls})
		for _, call := range reply.ToolCalls {
			turns = append(turns, s.call(ctx, t, byName, call))
		}
	}
	if text == "" {
		text = fallback(loc)
	}
	text = t.tidy(ctx, asked.Text, text)
	safe, ok := checkReply(text, loc)
	if !ok {
		s.log.Warn("unsafe reply replaced", "conversation", c.ID)
	}
	trace := map[string]any{"prompt": PromptVersion, "steps": t.trace, "ms": s.now().Sub(started).Milliseconds(), "safe": ok}
	if !ok {
		trace["replaced"] = redact(text).Text // what the check caught, secrets hidden
	}
	// The words streamed may not be the answer: text before a tool call, or a
	// reply the check replaced. Then the app is sent the answer whole.
	return s.answer(ctx, c.ID, safe, t.cards, t.actions, trace, sink, strings.TrimSpace(streamed.String()) != safe)
}

// call runs one tool the model asked for, and returns its result as the
// model's next turn. A failure is the result too: the model says so.
func (s *Service) call(ctx context.Context, t *turn, byName map[string]tool, call ToolCall) Turn {
	start := s.now()
	step := traceStep{Tool: call.Name, Args: call.Args}
	tl, ok := byName[call.Name]
	var out any
	var err error
	if !ok {
		err = fmt.Errorf("there is no tool %q", call.Name)
	} else {
		if st := tl.status[t.locale]; st != "" {
			t.status(st)
		}
		args := call.Args
		if args == nil {
			args = map[string]any{}
		}
		out, err = tl.run(ctx, t, args)
	}
	step.Millis = s.now().Sub(start).Milliseconds()
	if err != nil {
		step.Error = err.Error()
		out = map[string]any{"error": err.Error()}
	}
	t.trace = append(t.trace, step)
	b, _ := json.Marshal(forModel(out))
	return Turn{Role: "tool", ToolName: call.Name, Content: string(b)}
}

// history is the chat so far as the model reads it: its rules, then the last
// few messages. A person's reply is the bank speaking, so it's the
// assistant's turn, marked.
func (s *Service) history(ctx context.Context, c assistantdb.Conversation, customer uuid.UUID, token string, skip uuid.UUID) ([]Turn, error) {
	name := "the customer"
	if me, err := s.core.Get(ctx, token, "/v1/customers/me", nil); err == nil {
		if f, _ := me["first_name"].(string); firstName(f) != "" {
			name = firstName(f)
		}
	}
	recent, err := s.q.RecentMessages(ctx, assistantdb.RecentMessagesParams{ConversationID: c.ID, Limit: historyLen + 1})
	if err != nil {
		return nil, err
	}
	turns := []Turn{{Role: "system", Content: systemPrompt(name, c.Locale, s.now())}}
	for i := len(recent) - 1; i >= 0; i-- {
		m := recent[i]
		if m.ID == skip {
			continue
		}
		switch m.Role {
		case "customer":
			turns = append(turns, Turn{Role: "user", Content: m.Text})
		case "assistant":
			turns = append(turns, Turn{Role: "assistant", Content: m.Text})
		case "staff":
			turns = append(turns, Turn{Role: "assistant", Content: "(" + firstName(m.StaffName) + " from Kilele Bank's support team wrote:) " + m.Text})
		}
	}
	return turns, nil
}

// answer keeps the assistant's reply and tells sink: the text (whole, if it
// wasn't streamed, or replaced), then cards, buttons and done.
func (s *Service) answer(ctx context.Context, id uuid.UUID, text string, cards []Card, actions []Action, trace map[string]any, sink Sink, whole bool) error {
	if cards == nil {
		cards = []Card{}
	}
	if actions == nil {
		actions = []Action{}
	}
	cb, _ := json.Marshal(cards)
	ab, _ := json.Marshal(actions)
	tb, _ := json.Marshal(trace)
	// Kept even if the customer left mid-answer: they'll see it next time.
	m, err := s.q.InsertMessage(context.WithoutCancel(ctx), assistantdb.InsertMessageParams{
		ID: uuid.New(), ConversationID: id, Role: "assistant", Text: text, Cards: cb, Actions: ab, Trace: tb,
	})
	if err != nil {
		return err
	}
	_ = s.q.TouchConversation(context.WithoutCancel(ctx), id)
	if whole {
		sink("replace", map[string]string{"text": text})
	}
	for _, c := range cards {
		sink("card", c)
	}
	for _, a := range actions {
		sink("action", a)
	}
	sink("done", map[string]any{"message": toMessage(m)})
	return nil
}

// replay answers a message sent again with what was answered the first time.
func (s *Service) replay(ctx context.Context, asked assistantdb.Message, sink Sink) error {
	m, err := s.q.ReplyAfter(ctx, assistantdb.ReplyAfterParams{ConversationID: asked.ConversationID, CreatedAt: asked.CreatedAt, ID: asked.ID})
	if errors.Is(err, pgx.ErrNoRows) {
		sink("done", map[string]any{"message": toMessage(asked)})
		return nil
	}
	if err != nil {
		return err
	}
	v := toMessage(m)
	sink("replace", map[string]string{"text": v.Text})
	for _, c := range v.Cards {
		sink("card", c)
	}
	for _, a := range v.Actions {
		sink("action", a)
	}
	sink("done", map[string]any{"message": v})
	return nil
}

// Retention drops tool traces after 30 days, and closed chats after 90.
func (s *Service) Retention(ctx context.Context) error {
	now := s.now()
	traces, err := s.q.DropOldTraces(ctx, now.Add(-30*24*time.Hour))
	if err != nil {
		return err
	}
	chats, err := s.q.DropClosedConversations(ctx, pgtype.Timestamptz{Time: now.Add(-90 * 24 * time.Hour), Valid: true})
	if err != nil {
		return err
	}
	s.log.Info("assistant retention", "traces_dropped", traces, "chats_dropped", chats)
	return nil
}

// MemoryLimiter is a Limiter for one process: tests, and the scripted demo.
type MemoryLimiter struct {
	mu     sync.Mutex
	counts map[string][]time.Time
	locks  map[string]time.Time
	Now    func() time.Time
}

func NewMemoryLimiter() *MemoryLimiter {
	return &MemoryLimiter{counts: map[string][]time.Time{}, locks: map[string]time.Time{}, Now: time.Now}
}

func (m *MemoryLimiter) Allow(_ context.Context, key string, limit int, window time.Duration) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.Now()
	kept := m.counts[key][:0]
	for _, t := range m.counts[key] {
		if now.Sub(t) < window {
			kept = append(kept, t)
		}
	}
	if len(kept) >= limit {
		m.counts[key] = kept
		return false, nil
	}
	m.counts[key] = append(kept, now)
	return true, nil
}

func (m *MemoryLimiter) Lock(_ context.Context, key string, ttl time.Duration) (func(), bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if until, ok := m.locks[key]; ok && m.Now().Before(until) {
		return nil, false, nil
	}
	m.locks[key] = m.Now().Add(ttl)
	return func() {
		m.mu.Lock()
		delete(m.locks, key)
		m.mu.Unlock()
	}, true, nil
}
