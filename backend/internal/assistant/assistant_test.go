package assistant_test

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Heriel143/bank-system/backend/internal/assistant"
	"github.com/Heriel143/bank-system/backend/internal/assistant/assistantevents"
	"github.com/Heriel143/bank-system/backend/internal/auth"
	"github.com/Heriel143/bank-system/backend/internal/platform/apperr"
	"github.com/Heriel143/bank-system/backend/internal/platform/authn"
	"github.com/Heriel143/bank-system/backend/internal/platform/postgres"
	"github.com/Heriel143/bank-system/backend/internal/platform/testkit"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

var postgresURL string

func TestMain(m *testing.M) {
	testkit.Main(m, func(k *testkit.Kit) { postgresURL = k.Postgres("assistant") })
}

// fakeCore is core's API for one customer: GET paths and what they answer.
// Any other token is a stranger, and gets 401.
type fakeCore struct {
	mu    sync.Mutex
	token string
	data  map[string]map[string]any
	calls []string
}

func (f *fakeCore) Get(_ context.Context, token, path string, q url.Values) (map[string]any, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, path)
	if token != f.token {
		return nil, apperr.ErrUnauthenticated
	}
	d, ok := f.data[path]
	if !ok {
		return nil, apperr.ErrNotFound
	}
	return d, nil
}

func decode(s string) map[string]any {
	var m map[string]any
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		panic(err)
	}
	return m
}

type staffNames struct{}

func (staffNames) FullName(context.Context, string) (string, error) { return "Neema Mushi", nil }

type env struct {
	pool     *pgxpool.Pool
	svc      *assistant.Service
	model    *assistant.Scripted
	core     *fakeCore
	limits   *assistant.MemoryLimiter
	customer uuid.UUID
	token    string
}

func setup(t *testing.T) env {
	t.Helper()
	if testing.Short() {
		t.Skip("integration test")
	}
	ctx := context.Background()
	appURL := strings.Replace(postgresURL, "payments:payments", "assistant_app:assistant_app", 1)
	pool, err := postgres.NewPool(ctx, appURL, 5)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	customer := uuid.New()
	core := &fakeCore{token: "tok-" + customer.String(), data: map[string]map[string]any{
		"/v1/customers/me": decode(`{"first_name": "Baraka", "last_name": "Kweka"}`),
		"/v1/accounts":     decode(`{"accounts": [{"id": "A1", "account_number": "0010000000025", "balance": 1522129, "currency": "TZS", "status": "active"}]}`),
		"/v1/loans": decode(`{"loans": [{"id": "L1", "number": "LN0000001", "status": "active", "principal": 200000000, "instalment": 18336000,
			"next_due": {"due_date": "2027-01-04", "payment": 18336000}, "schedule": [{"number": 1}], "product": {"name": "Salary Loan"}}], "applications": []}`),
		"/v1/loans/L1": decode(`{"id": "L1", "number": "LN0000001", "status": "active", "instalment": 18336000, "schedule": [{"number": 1, "status": "paid", "payment": 18336000}], "product": {"name": "Salary Loan"}}`),
	}}
	model := assistant.NewScripted()
	limits := assistant.NewMemoryLimiter()
	svc := assistant.New(pool, model, core, staffNames{}, limits, nil)
	return env{pool: pool, svc: svc, model: model, core: core, limits: limits, customer: customer, token: core.token}
}

type event struct {
	Name string
	Data map[string]any
}

type recorder struct{ events []event }

func (r *recorder) sink(name string, data any) {
	b, _ := json.Marshal(data)
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	r.events = append(r.events, event{name, m})
}

func (r *recorder) names() []string {
	var out []string
	for _, e := range r.events {
		if len(out) == 0 || out[len(out)-1] != e.Name || (e.Name != "delta" && e.Name != "status") {
			out = append(out, e.Name)
		}
	}
	return out
}

func (r *recorder) last(name string) map[string]any {
	for i := len(r.events) - 1; i >= 0; i-- {
		if r.events[i].Name == name {
			return r.events[i].Data
		}
	}
	return nil
}

func (r *recorder) text() string {
	var b strings.Builder
	for _, e := range r.events {
		switch e.Name {
		case "delta":
			b.WriteString(e.Data["text"].(string))
		case "replace":
			b.Reset()
			b.WriteString(e.Data["text"].(string))
		}
	}
	return b.String()
}

func TestStartGreetsByName(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	v, err := e.svc.Start(ctx, e.customer, e.token, "sw")
	if err != nil {
		t.Fatal(err)
	}
	if v.Status != "assistant" || v.Locale != "sw" || len(v.Messages) != 1 {
		t.Fatalf("started = %+v", v)
	}
	if !strings.HasPrefix(v.Messages[0].Text, "Habari Baraka!") || !strings.Contains(v.Messages[0].Text, "Unahitaji nini?") {
		t.Errorf("greeting = %q", v.Messages[0].Text)
	}
	again, err := e.svc.Start(ctx, e.customer, e.token, "en")
	if err != nil || again.ID != v.ID || len(again.Messages) != 1 || again.Locale != "en" {
		t.Errorf("second start = %+v, %v: want the same chat, now in English", again, err)
	}
	if _, err := e.svc.Current(ctx, uuid.New()); !errors.Is(err, apperr.ErrNotFound) {
		t.Errorf("a stranger's current chat: %v", err)
	}
}

func TestAnswerWithToolsCardsAndButtons(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	v, _ := e.svc.Start(ctx, e.customer, e.token, "en")
	e.model.Add(
		assistant.Reply{ToolCalls: []assistant.ToolCall{{Name: "loans"}}},
		assistant.Reply{ToolCalls: []assistant.ToolCall{
			{Name: "show", Args: map[string]any{"kind": "loan", "id": "L1"}},
			{Name: "show", Args: map[string]any{"kind": "loan", "id": "L-somebody-else"}},
			{Name: "suggest", Args: map[string]any{"action": "open_loan", "id": "L1"}},
		}},
		assistant.Reply{Text: "That was the first instalment of your Salary Loan, TSh 183,360.00."},
	)
	var rec recorder
	if err := e.svc.Send(ctx, e.customer, e.token, v.ID, "Why was TSh 183,360 taken on 4 Dec?", "", rec.sink); err != nil {
		t.Fatal(err)
	}
	want := []string{"start", "status", "delta", "card", "action", "done"}
	if got := rec.names(); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("events = %v, want %v", got, want)
	}
	if got := rec.text(); got != "That was the first instalment of your Salary Loan, TSh 183,360.00." {
		t.Errorf("text = %q", got)
	}
	card := rec.last("card")
	if card["kind"] != "loan" || card["id"] != "L1" || card["data"].(map[string]any)["number"] != "LN0000001" {
		t.Errorf("card = %v: want core's own loan", card)
	}
	if a := rec.last("action"); a["kind"] != "open_loan" || a["target"] != "L1" {
		t.Errorf("action = %v", a)
	}
	// What the model read: money as the app writes it, and a refusal for the
	// loan it made up.
	seen := e.model.Seen[1]
	var loansResult, showResults string
	for _, tn := range seen {
		if tn.Role == "tool" && tn.ToolName == "loans" {
			loansResult = tn.Content
		}
	}
	for _, tn := range e.model.Seen[2] {
		if tn.Role == "tool" && tn.ToolName == "show" {
			showResults += tn.Content
		}
	}
	if !strings.Contains(loansResult, `"instalment":"TSh 183,360.00"`) || strings.Contains(loansResult, "schedule") {
		t.Errorf("loans, as the model read it: %s", loansResult)
	}
	if !strings.Contains(showResults, "L-somebody-else was looked up") {
		t.Errorf("show of a made-up loan: %s", showResults)
	}
	if seen[0].Role != "system" || !strings.Contains(seen[0].Content, "Baraka") {
		t.Errorf("first turn = %+v: want the system prompt, with the name", seen[0])
	}
	// Kept, with its cards and buttons.
	now, _ := e.svc.Current(ctx, e.customer)
	got := now.Messages[len(now.Messages)-1]
	if got.Role != "assistant" || len(got.Cards) != 1 || len(got.Actions) != 1 {
		t.Errorf("kept = %+v", got)
	}
	var trace []byte
	_ = e.pool.QueryRow(ctx, `SELECT trace FROM messages WHERE id = $1`, got.ID).Scan(&trace)
	if !bytes.Contains(trace, []byte(`"tool": "loans"`)) || !bytes.Contains(trace, []byte(assistant.PromptVersion)) {
		t.Errorf("trace = %s", trace)
	}
	// Every call to core was a read of the customer's own data.
	for _, c := range e.core.calls {
		if strings.Contains(c, "staff") || !strings.HasPrefix(c, "/v1/") {
			t.Errorf("core call %s", c)
		}
	}
}

func TestSecretsNeverReachTheModel(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	v, _ := e.svc.Start(ctx, e.customer, e.token, "en")
	var rec recorder
	if err := e.svc.Send(ctx, e.customer, e.token, v.ID, "my PIN is 4821, is that why my card was declined?", "", rec.sink); err != nil {
		t.Fatal(err)
	}
	if len(e.model.Seen) != 0 {
		t.Errorf("the model was asked: %+v", e.model.Seen)
	}
	if !strings.Contains(rec.text(), "never share your PIN") {
		t.Errorf("reply = %q", rec.text())
	}
	var stored int
	_ = e.pool.QueryRow(ctx, `SELECT count(*) FROM messages WHERE conversation_id = $1 AND text LIKE '%4821%'`, v.ID).Scan(&stored)
	var redacted string
	_ = e.pool.QueryRow(ctx, `SELECT text FROM messages WHERE conversation_id = $1 AND role = 'customer'`, v.ID).Scan(&redacted)
	if stored != 0 || !strings.Contains(redacted, "[PIN]") {
		t.Errorf("stored %d messages with the PIN; customer's message kept as %q", stored, redacted)
	}
}

func TestUnsafeReplyIsReplaced(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	v, _ := e.svc.Start(ctx, e.customer, e.token, "en")
	e.model.Add(assistant.Reply{Text: "To check, please send me your PIN and CVV."})
	var rec recorder
	if err := e.svc.Send(ctx, e.customer, e.token, v.ID, "is my card OK?", "", rec.sink); err != nil {
		t.Fatal(err)
	}
	if rec.last("replace") == nil || strings.Contains(rec.text(), "send me your PIN") {
		t.Errorf("the unsafe reply stood: %q", rec.text())
	}
}

func TestModelDown(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	v, _ := e.svc.Start(ctx, e.customer, e.token, "en")
	e.model.Down = true
	var rec recorder
	if err := e.svc.Send(ctx, e.customer, e.token, v.ID, "hello", "", rec.sink); err != nil {
		t.Fatal(err)
	}
	if got := rec.last("error"); got["code"] != "model_unavailable" {
		t.Errorf("events = %v", rec.events)
	}
	now, _ := e.svc.Current(ctx, e.customer)
	if now.Model != "unavailable" {
		t.Errorf("model = %q", now.Model)
	}
}

func TestRateLimitAndResend(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	e.svc.MsgLimit = 2
	v, _ := e.svc.Start(ctx, e.customer, e.token, "en")
	e.model.Add(assistant.Reply{Text: "First answer."})
	var a, b recorder
	if err := e.svc.Send(ctx, e.customer, e.token, v.ID, "hi", "key-1", a.sink); err != nil {
		t.Fatal(err)
	}
	// The same message again, after a dropped connection: answered once.
	if err := e.svc.Send(ctx, e.customer, e.token, v.ID, "hi", "key-1", b.sink); err != nil {
		t.Fatal(err)
	}
	if len(e.model.Seen) != 1 || b.text() != "First answer." {
		t.Errorf("resend: model asked %d times, answer %q", len(e.model.Seen), b.text())
	}
	e.model.Add(assistant.Reply{Text: "Second."})
	if err := e.svc.Send(ctx, e.customer, e.token, v.ID, "and?", "", (&recorder{}).sink); err != nil {
		t.Fatal(err)
	}
	err := e.svc.Send(ctx, e.customer, e.token, v.ID, "and again?", "", (&recorder{}).sink)
	if err == nil || !strings.Contains(err.Error(), "too many messages") {
		t.Errorf("third message in the window: %v", err)
	}
}

func TestSomeoneElsesChat(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	v, _ := e.svc.Start(ctx, e.customer, e.token, "en")
	if err := e.svc.Send(ctx, uuid.New(), "other", v.ID, "hi", "", (&recorder{}).sink); !errors.Is(err, apperr.ErrNotFound) {
		t.Errorf("send to someone else's chat: %v", err)
	}
	if _, err := e.svc.AskPerson(ctx, uuid.New(), v.ID, ""); !errors.Is(err, apperr.ErrNotFound) {
		t.Errorf("ask a person on someone else's chat: %v", err)
	}
}

func outbox(t *testing.T, pool *pgxpool.Pool) []string {
	t.Helper()
	// The app role can't read the outbox's payloads back... it can: it wrote them.
	rows, err := pool.Query(context.Background(), `SELECT subject FROM outbox ORDER BY seq`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		_ = rows.Scan(&s)
		out = append(out, s)
	}
	return out
}

func TestHandoffToAPerson(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	v, _ := e.svc.Start(ctx, e.customer, e.token, "en")
	e.model.Add(assistant.Reply{Text: "I can't see that payment."})
	_ = e.svc.Send(ctx, e.customer, e.token, v.ID, "Someone took TSh 50,000 I don't know", "", (&recorder{}).sink)

	v, err := e.svc.AskPerson(ctx, e.customer, v.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if v.Status != "with_person" || v.Case == nil || v.Case.Status != "open" {
		t.Fatalf("after asking = %+v", v)
	}
	if last := v.Messages[len(v.Messages)-1]; last.Role != "system" || !strings.Contains(last.Text, "in the queue") {
		t.Errorf("last message = %+v", last)
	}
	if again, err := e.svc.AskPerson(ctx, e.customer, v.ID, ""); err != nil || again.Case.ID != v.Case.ID {
		t.Errorf("asking twice: %v, %+v", err, again.Case)
	}

	// With a person on the chat, the model isn't asked.
	asked := len(e.model.Seen)
	var rec recorder
	if err := e.svc.Send(ctx, e.customer, e.token, v.ID, "It was on 20 Dec", "", rec.sink); err != nil {
		t.Fatal(err)
	}
	if len(e.model.Seen) != asked || rec.last("done")["to_person"] != true {
		t.Errorf("message to a person: model asked %d more times, done = %v", len(e.model.Seen)-asked, rec.last("done"))
	}

	cases, err := e.svc.Cases(ctx, "open", 10)
	if err != nil {
		t.Fatal(err)
	}
	var mine *assistant.StaffCase
	for i := range cases {
		if cases[i].ID == v.Case.ID {
			mine = &cases[i]
		}
	}
	if mine == nil || mine.Subject != "Someone took TSh 50,000 I don't know" {
		t.Fatalf("open cases = %+v", cases)
	}
	staff := authn.User{ID: uuid.New(), Roles: []string{authn.RoleBranchManager}}
	full, err := e.svc.Case(ctx, staff, v.Case.ID)
	if err != nil || len(full.Messages) < 4 {
		t.Fatalf("case = %+v, %v", full, err)
	}
	replied, err := e.svc.Reply(ctx, staff, "staff-token", v.Case.ID, "Hello Baraka, that was a TIPS transfer you sent to M-Pesa. Neema")
	if err != nil || replied.Status != "answered" {
		t.Fatalf("reply: %+v, %v", replied, err)
	}
	now, _ := e.svc.Current(ctx, e.customer)
	last := now.Messages[len(now.Messages)-1]
	if last.Role != "staff" || last.StaffName != "Neema" {
		t.Errorf("staff message = %+v", last)
	}
	// The customer writes back: the case is open again.
	_ = e.svc.Send(ctx, e.customer, e.token, v.ID, "Thank you", "", (&recorder{}).sink)
	if now, _ := e.svc.Current(ctx, e.customer); now.Case.Status != "open" {
		t.Errorf("after the customer's answer, case = %+v", now.Case)
	}
	closed, err := e.svc.CloseCase(ctx, staff, v.Case.ID)
	if err != nil || closed.Status != "closed" || closed.ClosedBy != staff.ID.String() {
		t.Fatalf("close: %+v, %v", closed, err)
	}
	if now, _ := e.svc.Current(ctx, e.customer); now.Status != "assistant" || now.Case != nil {
		t.Errorf("after closing, chat = %s, case %+v", now.Status, now.Case)
	}
	if _, err := e.svc.Reply(ctx, staff, "staff-token", v.Case.ID, "one more"); !errors.Is(err, apperr.ErrConflict) {
		t.Errorf("reply to a closed case: %v", err)
	}

	subjects := strings.Join(outbox(t, e.pool), ",")
	for _, typ := range []string{assistantevents.CaseOpened, assistantevents.Replied} {
		if !strings.Contains(subjects, assistantevents.Subject(typ)) {
			t.Errorf("no %s in the outbox: %s", typ, subjects)
		}
	}
}

func TestHTTP(t *testing.T) {
	e := setup(t)
	pub, key, _ := ed25519.GenerateKey(nil)
	signer := auth.NewSigner(key, time.Minute)
	mux := http.NewServeMux()
	assistant.NewHandler(e.svc, authn.NewVerifier(pub, authn.Audience), authn.NewVerifier(pub, authn.StaffAudience)).Register(mux)
	tok, _ := signer.Issue(e.customer, time.Now())
	e.core.token = tok // core trusts the same token the assistant was sent
	do := func(method, path, token, body string, hdr ...string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+token)
		if body != "" {
			r.Header.Set("Content-Type", "application/json")
		}
		for i := 0; i+1 < len(hdr); i += 2 {
			r.Header.Set(hdr[i], hdr[i+1])
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w
	}
	w := do("POST", "/v1/assistant/conversations", tok, `{"locale":"en"}`)
	if w.Code != 200 {
		t.Fatalf("start: %d %s", w.Code, w.Body)
	}
	var conv assistant.ConversationView
	_ = json.Unmarshal(w.Body.Bytes(), &conv)

	e.model.Add(assistant.Reply{ToolCalls: []assistant.ToolCall{{Name: "accounts"}}}, assistant.Reply{Text: "Your balance is TSh 15,221.29."})
	w = do("POST", "/v1/assistant/conversations/"+conv.ID.String()+"/messages", tok, `{"text":"What's my balance?"}`, "Idempotency-Key", "k1")
	if w.Code != 200 || w.Header().Get("Content-Type") != "text/event-stream" {
		t.Fatalf("send: %d %s %s", w.Code, w.Header(), w.Body)
	}
	var names []string
	sc := bufio.NewScanner(w.Body)
	for sc.Scan() {
		if n, ok := strings.CutPrefix(sc.Text(), "event: "); ok {
			names = append(names, n)
		}
	}
	if len(names) < 3 || names[0] != "start" || names[1] != "status" || names[len(names)-1] != "done" {
		t.Errorf("events = %v", names)
	}
	if w := do("POST", "/v1/assistant/conversations/"+conv.ID.String()+"/messages", tok, `{"text":""}`); w.Code != 422 {
		t.Errorf("empty message: %d %s", w.Code, w.Body)
	}
	if w := do("POST", "/v1/assistant/conversations/"+conv.ID.String()+"/messages", "nope", `{"text":"hi"}`); w.Code != 401 {
		t.Errorf("no token: %d", w.Code)
	}

	teller, _ := signer.IssueStaff(uuid.New(), nil, time.Now(), authn.RoleTeller)
	manager, _ := signer.IssueStaff(uuid.New(), nil, time.Now(), authn.RoleBranchManager)
	if w := do("GET", "/v1/staff/support/cases", teller, ""); w.Code != 403 {
		t.Errorf("a teller reads the queue: %d", w.Code)
	}
	if w := do("GET", "/v1/staff/support/cases", tok, ""); w.Code != 401 {
		t.Errorf("a customer reads the queue: %d", w.Code)
	}
	if w := do("GET", "/v1/staff/support/cases?status=open", manager, ""); w.Code != 200 {
		t.Errorf("a manager reads the queue: %d %s", w.Code, w.Body)
	}
	if w := do("GET", "/v1/staff/support/cases?status=lost", manager, ""); w.Code != 422 {
		t.Errorf("a bad status: %d", w.Code)
	}
}
