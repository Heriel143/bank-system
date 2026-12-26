// Package rails plays the world outside the bank, for development and
// demos: other banks and phone wallets on TIPS, government bills on GePG,
// and the billers (power, water, TV, airtime, schools, insurance and
// merchants). Nothing here is real. The bank's own side, its customers'
// money, stays in core: core asks here who an account belongs to, and
// tells us when it has paid.
//
// Every payment in carries the bank's own reference. The same reference
// again gets the same answer, accepted or refused, so the bank can retry a
// payment whose answer it lost without paying twice.
package rails

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"math/rand/v2"
	"regexp"
	"strings"
	"time"

	"github.com/Heriel143/bank-system/backend/internal/platform/apperr"
	"github.com/Heriel143/bank-system/backend/internal/rails/railsdb"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Refusals: the rail said no, for good. The bank gives the money back.
var (
	ErrNotFound      = fmt.Errorf("account %w", apperr.ErrNotFound)
	ErrBillNotFound  = fmt.Errorf("bill %w", apperr.ErrNotFound)
	ErrNoInstitution = apperr.FieldError("institution", "unknown_institution", "no bank or wallet on TIPS has this code")
	ErrNoBiller      = fmt.Errorf("biller %w", apperr.ErrNotFound)
	ErrBadAccount    = apperr.FieldError("account", "invalid_account", "isn't a valid account number or phone")
	ErrBadReference  = apperr.FieldError("reference", "invalid_reference", "isn't a valid reference for this biller")
	ErrBadAmount     = apperr.FieldError("amount", "invalid_amount", "is outside what this biller accepts")
	ErrRefReused     = apperr.NewConflict("ref_reused", "this reference was used for a different payment")
	ErrAccountClosed = apperr.NewRule("account_closed", "the receiving account is closed")
	ErrDeclined      = apperr.NewRule("declined", "the receiving side declined the payment")
	ErrBillPaid      = apperr.NewRule("bill_paid", "this bill is already paid")
	ErrBillExpired   = apperr.NewRule("bill_expired", "this bill's pay-by date has passed")
	ErrWrongAmount   = apperr.NewRule("wrong_amount", "this bill takes only its exact amount")
	ErrTooMuch       = apperr.NewRule("more_than_due", "this is more than the bill still asks for")
)

// The rails, as recorded in credits.
const (
	RailTIPS   = "tips"
	RailGePG   = "gepg"
	RailBiller = "biller"
)

// Service is the simulated outside world.
type Service struct {
	pool *pgxpool.Pool
	q    *railsdb.Queries
	now  func() time.Time
	// failRate is the share of payments the receiving side declines, decided
	// by the reference: to show the bank's refunds. 0 in tests.
	failRate float64
	// bank pays cash codes out: core. nil, and agents can't pay out.
	bank Redeemer
	// issuer answers for BOT cards: core. nil, and no shop can take one.
	issuer Issuer
}

// WithBank sets who agents ask before paying cash out.
func (s *Service) WithBank(b Redeemer) *Service {
	s.bank = b
	return s
}

// New returns a Service. failRate, between 0 and 1, is the share of TIPS
// and bill payments the other side declines.
func New(pool *pgxpool.Pool, failRate float64, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{pool: pool, q: railsdb.New(pool), now: now, failRate: failRate}
}

// eat is East Africa Time: when a bill's pay-by day ends.
var eat = func() *time.Location {
	loc, err := time.LoadLocation("Africa/Dar_es_Salaam")
	if err != nil {
		return time.FixedZone("EAT", 3*60*60)
	}
	return loc
}()

// Institution is a bank or wallet on TIPS.
type Institution struct {
	Code string `json:"code"`
	Kind string `json:"kind"` // bank or wallet
	Name string `json:"name"`
}

// Institutions lists the banks and wallets on TIPS.
func (s *Service) Institutions(ctx context.Context) ([]Institution, error) {
	rows, err := s.q.ListInstitutions(ctx)
	if err != nil {
		return nil, fmt.Errorf("institutions: %w", err)
	}
	out := make([]Institution, len(rows))
	for i, r := range rows {
		out[i] = Institution{Code: r.Code, Kind: r.Kind, Name: r.Name}
	}
	return out, nil
}

// Phone puts a Tanzanian mobile number in one form, 255XXXXXXXXX, from
// 07…, 7…, 255… or +255…; ok is false for anything else.
func Phone(s string) (string, bool) {
	s = strings.NewReplacer(" ", "", "-", "", "(", "", ")", "").Replace(strings.TrimSpace(s))
	s = strings.TrimPrefix(s, "+")
	switch {
	case strings.HasPrefix(s, "255"):
	case strings.HasPrefix(s, "0") && len(s) == 10:
		s = "255" + s[1:]
	case len(s) == 9:
		s = "255" + s
	}
	if !phoneRE.MatchString(s) {
		return "", false
	}
	return s, true
}

var (
	phoneRE   = regexp.MustCompile(`^255[67][0-9]{8}$`)
	accountRE = regexp.MustCompile(`^[0-9]{8,16}$`)
)

// account checks an account at an institution, and puts it in one form.
func account(kind, raw string) (string, error) {
	if kind == "wallet" {
		p, ok := Phone(raw)
		if !ok {
			return "", ErrBadAccount
		}
		return p, nil
	}
	a := strings.ReplaceAll(strings.TrimSpace(raw), " ", "")
	if !accountRE.MatchString(a) {
		return "", ErrBadAccount
	}
	return a, nil
}

// Lookup is TIPS's name check: who holds account at the institution.
func (s *Service) Lookup(ctx context.Context, institution, raw string) (name, acct string, err error) {
	inst, err := s.q.GetInstitution(ctx, institution)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && inst.Kind == "merchants") {
		return "", "", ErrNoInstitution
	}
	if err != nil {
		return "", "", fmt.Errorf("institution: %w", err)
	}
	if acct, err = account(inst.Kind, raw); err != nil {
		return "", "", err
	}
	name, err = s.holder(ctx, inst.Code, acct, personNames)
	return name, acct, err
}

// holder is who holds acct: the one on record, or a made-up name from its
// digits, the same every time. One ending in 000 doesn't exist.
func (s *Service) holder(ctx context.Context, institution, acct string, names func(uint64) string) (string, error) {
	if strings.HasSuffix(acct, "000") {
		return "", ErrNotFound
	}
	name, err := s.q.GetAccountName(ctx, railsdb.GetAccountNameParams{Institution: institution, Account: acct})
	if err == nil {
		return name, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return "", fmt.Errorf("account name: %w", err)
	}
	return names(hash(institution, acct)), nil
}

// Receipt is what a rail gives back for a payment it took.
type Receipt struct {
	Ref     string `json:"ref"`     // the bank's own reference
	Receipt string `json:"receipt"` // the rail's: a TIPS reference, a GePG receipt
	Token   string `json:"token,omitempty"`
	Name    string `json:"name,omitempty"` // who was paid
}

// prior answers a reference seen before: the same answer again.
func (s *Service) prior(ctx context.Context, q *railsdb.Queries, ref, rail, target, acct string, amount int64) (*Receipt, error) {
	c, err := q.GetCredit(ctx, ref)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("credit: %w", err)
	}
	if c.Rail != rail || c.Target != target || c.Account != acct || c.Amount != amount {
		return nil, ErrRefReused
	}
	if !c.Accepted {
		return nil, refusal(c.Reason)
	}
	return &Receipt{Ref: c.Ref, Receipt: c.Receipt, Token: c.Token}, nil
}

// refusal is the error a recorded reason stands for.
func refusal(reason string) error {
	for _, e := range []*apperr.RuleError{ErrAccountClosed, ErrDeclined, ErrBillPaid, ErrBillExpired, ErrWrongAmount, ErrTooMuch} {
		if e.Code == reason {
			return e
		}
	}
	return ErrDeclined
}

// record keeps the answer to a payment: accepted, or refused with reason.
func record(ctx context.Context, q *railsdb.Queries, c railsdb.InsertCreditParams) (*Receipt, error) {
	got, err := q.InsertCredit(ctx, c)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errSameRefRace
	}
	if err != nil {
		return nil, fmt.Errorf("record credit: %w", err)
	}
	if !got.Accepted {
		return nil, refusal(got.Reason)
	}
	return &Receipt{Ref: got.Ref, Receipt: got.Receipt, Token: got.Token}, nil
}

var errSameRefRace = errors.New("the same reference, twice at once")

// declines says whether the other side turns this payment down: an account
// ending 999 is closed, and failRate of the rest are declined, by reference.
func (s *Service) declines(ref, acct string) string {
	switch {
	case strings.HasSuffix(acct, "999"):
		return ErrAccountClosed.Code
	case s.failRate > 0 && float64(hash("fail", ref)%10000) < s.failRate*10000:
		return ErrDeclined.Code
	}
	return ""
}

// CreditTIPS takes a TIPS payment in, to an account at a bank or wallet.
func (s *Service) CreditTIPS(ctx context.Context, ref, institution, raw string, amount int64) (Receipt, error) {
	if amount <= 0 {
		return Receipt{}, apperr.FieldError("amount", "invalid_amount", "must be more than zero")
	}
	name, acct, err := s.Lookup(ctx, institution, raw)
	if err != nil {
		return Receipt{}, err
	}
	if p, err := s.prior(ctx, s.q, ref, RailTIPS, institution, acct, amount); p != nil || err != nil {
		if p != nil {
			p.Name = name
			return *p, nil
		}
		return Receipt{}, err
	}
	reason := s.declines(ref, acct)
	r, err := record(ctx, s.q, railsdb.InsertCreditParams{
		Ref: ref, Rail: RailTIPS, Target: institution, Account: acct, Amount: amount,
		Accepted: reason == "", Reason: reason, Receipt: receipt("TIPS", ref, 12),
	})
	if errors.Is(err, errSameRefRace) {
		return s.CreditTIPS(ctx, ref, institution, raw, amount)
	}
	if err != nil {
		return Receipt{}, err
	}
	r.Name = name
	return *r, nil
}

// Bill is a GePG bill, as a payer sees it.
type Bill struct {
	ControlNumber string    `json:"control_number"`
	Institution   string    `json:"institution"`
	Description   string    `json:"description"`
	Payer         string    `json:"payer"`
	Amount        int64     `json:"amount"`
	Paid          int64     `json:"paid"`
	Due           int64     `json:"due"` // what it still asks for
	Currency      string    `json:"currency"`
	PayType       string    `json:"pay_type"` // exact or partial
	PayBy         time.Time `json:"pay_by"`   // the date, at midnight UTC
	Status        string    `json:"status"`   // open, paid or expired
}

func (s *Service) toBill(b railsdb.GepgBill) Bill {
	payBy := b.DueDate.Time
	out := Bill{ControlNumber: b.ControlNumber, Institution: b.Institution, Description: b.Description,
		Payer: b.Payer, Amount: b.Amount, Paid: b.Paid, Due: b.Amount - b.Paid, Currency: b.Currency,
		PayType: b.PayType, PayBy: payBy, Status: "open"}
	today := s.now().In(eat)
	switch {
	case out.Due == 0:
		out.Status = "paid"
	case time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, time.UTC).After(payBy):
		out.Status = "expired"
	}
	return out
}

var controlRE = regexp.MustCompile(`^99[0-9]{10}$`)

// ControlNumber puts a control number in one form: its 12 digits.
func ControlNumber(s string) (string, bool) {
	s = strings.ReplaceAll(strings.TrimSpace(s), " ", "")
	return s, controlRE.MatchString(s)
}

// Bill looks up a GePG bill by its control number.
func (s *Service) Bill(ctx context.Context, control string) (Bill, error) {
	c, ok := ControlNumber(control)
	if !ok {
		return Bill{}, apperr.FieldError("control_number", "invalid_control_number", "must be 12 digits, starting with 99")
	}
	b, err := s.q.GetBill(ctx, c)
	if errors.Is(err, pgx.ErrNoRows) {
		return Bill{}, ErrBillNotFound
	}
	if err != nil {
		return Bill{}, fmt.Errorf("bill: %w", err)
	}
	return s.toBill(b), nil
}

// PayBill pays a GePG bill: all of it, or part of one that allows that.
func (s *Service) PayBill(ctx context.Context, ref, control string, amount int64) (Receipt, error) {
	c, ok := ControlNumber(control)
	if !ok {
		return Receipt{}, apperr.FieldError("control_number", "invalid_control_number", "must be 12 digits, starting with 99")
	}
	if amount <= 0 {
		return Receipt{}, apperr.FieldError("amount", "invalid_amount", "must be more than zero")
	}
	var out Receipt
	var refused error // a refusal, recorded: the transaction commits it
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		row, err := q.GetBillForUpdate(ctx, c)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrBillNotFound
		}
		if err != nil {
			return fmt.Errorf("lock bill: %w", err)
		}
		if p, err := s.prior(ctx, q, ref, RailGePG, c, "", amount); p != nil || err != nil {
			if p != nil {
				out = *p
				return nil
			}
			var rule *apperr.RuleError
			if errors.As(err, &rule) {
				refused = err
				return nil
			}
			return err
		}
		b := s.toBill(row)
		reason := ""
		switch {
		case b.Status == "paid":
			reason = ErrBillPaid.Code
		case b.Status == "expired":
			reason = ErrBillExpired.Code
		case b.PayType == "exact" && amount != b.Due:
			reason = ErrWrongAmount.Code
		case amount > b.Due:
			reason = ErrTooMuch.Code
		default:
			reason = s.declines(ref, "")
		}
		r, err := record(ctx, q, railsdb.InsertCreditParams{
			Ref: ref, Rail: RailGePG, Target: c, Amount: amount,
			Accepted: reason == "", Reason: reason, Receipt: receipt("EC", ref, 10),
		})
		if reason != "" && err != nil && !errors.Is(err, errSameRefRace) {
			refused = err // recorded: commit it, then say so
			return nil
		}
		if err != nil {
			return err
		}
		if err := q.AddBillPayment(ctx, railsdb.AddBillPaymentParams{Amount: amount, ControlNumber: c}); err != nil {
			return fmt.Errorf("pay bill: %w", err)
		}
		r.Name = b.Institution
		out = *r
		return nil
	})
	switch {
	case errors.Is(err, errSameRefRace):
		return s.PayBill(ctx, ref, control, amount)
	case err != nil:
		return Receipt{}, err
	case refused != nil:
		return Receipt{}, refused
	}
	return out, nil
}

// date is a calendar day, for Postgres: t's date in East Africa.
func date(t time.Time) pgtype.Date {
	d := t.In(eat)
	return pgtype.Date{Time: time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, time.UTC), Valid: true}
}

// NewBill issues a GePG bill: for the dev page, and for demos.
type NewBill struct {
	Institution string    `json:"institution"`
	Description string    `json:"description"`
	Payer       string    `json:"payer"`
	Amount      int64     `json:"amount"`
	PayType     string    `json:"pay_type"`
	PayBy       time.Time `json:"pay_by"`
}

// IssueBill makes a new bill, with a new control number.
func (s *Service) IssueBill(ctx context.Context, n NewBill) (Bill, error) {
	var v apperr.ValidationError
	n.Institution, n.Description, n.Payer = strings.TrimSpace(n.Institution), strings.TrimSpace(n.Description), strings.TrimSpace(n.Payer)
	if n.Institution == "" {
		v.Add("institution", "is required")
	}
	if n.Description == "" {
		v.Add("description", "is required")
	}
	if n.Payer == "" {
		v.Add("payer", "is required")
	}
	if n.Amount <= 0 {
		v.Add("amount", "must be more than zero, in minor units")
	}
	if n.PayType == "" {
		n.PayType = "exact"
	}
	if n.PayType != "exact" && n.PayType != "partial" {
		v.Add("pay_type", "must be exact or partial")
	}
	if n.PayBy.IsZero() {
		n.PayBy = s.now().In(eat).AddDate(0, 0, 30)
	}
	if err := v.Err(); err != nil {
		return Bill{}, err
	}
	for range 5 {
		control := fmt.Sprintf("99%010d", rand.Uint64N(10_000_000_000))
		b, err := s.q.InsertBill(ctx, railsdb.InsertBillParams{
			ControlNumber: control, Institution: n.Institution, Description: n.Description, Payer: n.Payer,
			Amount: n.Amount, PayType: n.PayType, DueDate: date(n.PayBy),
		})
		if err == nil {
			return s.toBill(b), nil
		}
		if !strings.Contains(err.Error(), "gepg_bills_pkey") {
			return Bill{}, fmt.Errorf("insert bill: %w", err)
		}
	}
	return Bill{}, errors.New("no free control number")
}

// RecentBills is the dev page's list.
func (s *Service) RecentBills(ctx context.Context) ([]Bill, error) {
	rows, err := s.q.ListRecentBills(ctx)
	if err != nil {
		return nil, fmt.Errorf("recent bills: %w", err)
	}
	out := make([]Bill, len(rows))
	for i, b := range rows {
		out[i] = s.toBill(b)
	}
	return out, nil
}

// Biller is a company a customer pays by reference.
type Biller struct {
	Code       string `json:"code"`
	Category   string `json:"category"`
	Name       string `json:"name"`
	RefLabel   string `json:"ref_label"`
	RefLabelSw string `json:"ref_label_sw"`
	RefPattern string `json:"ref_pattern"`
	MinAmount  int64  `json:"min_amount"`
	MaxAmount  int64  `json:"max_amount"`
	GivesToken bool   `json:"gives_token"`
}

func toBiller(b railsdb.Biller) Biller {
	return Biller{Code: b.Code, Category: b.Category, Name: b.Name, RefLabel: b.RefLabel, RefLabelSw: b.RefLabelSw,
		RefPattern: b.RefPattern, MinAmount: b.MinAmount, MaxAmount: b.MaxAmount, GivesToken: b.GivesToken}
}

// Billers lists them, in the order the app shows them.
func (s *Service) Billers(ctx context.Context) ([]Biller, error) {
	rows, err := s.q.ListBillers(ctx)
	if err != nil {
		return nil, fmt.Errorf("billers: %w", err)
	}
	out := make([]Biller, len(rows))
	for i, b := range rows {
		out[i] = toBiller(b)
	}
	return out, nil
}

func (s *Service) biller(ctx context.Context, code string) (railsdb.Biller, error) {
	b, err := s.q.GetBiller(ctx, code)
	if errors.Is(err, pgx.ErrNoRows) {
		return b, ErrNoBiller
	}
	if err != nil {
		return b, fmt.Errorf("biller: %w", err)
	}
	return b, nil
}

// reference checks a reference against a biller's pattern; phones, for
// airtime, in any of their usual forms.
func reference(b railsdb.Biller, raw string) (string, error) {
	ref := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(raw), " ", ""))
	if b.Category == "airtime" {
		p, ok := Phone(raw)
		if !ok {
			return "", ErrBadReference
		}
		ref = p
	}
	re, err := regexp.Compile(b.RefPattern)
	if err != nil || !re.MatchString(ref) {
		return "", ErrBadReference
	}
	return ref, nil
}

// LookupBiller is the name behind a reference: the meter's owner, the
// student, the shop.
func (s *Service) LookupBiller(ctx context.Context, code, raw string) (name, ref string, err error) {
	b, err := s.biller(ctx, code)
	if err != nil {
		return "", "", err
	}
	if ref, err = reference(b, raw); err != nil {
		return "", "", err
	}
	names := personNames
	if b.Category == "merchant" {
		names = shopNames
	}
	name, err = s.holder(ctx, b.Code, ref, names)
	return name, ref, err
}

// PayBiller pays a biller. LUKU answers with a token for the meter.
func (s *Service) PayBiller(ctx context.Context, ref, code, raw string, amount int64) (Receipt, error) {
	b, err := s.biller(ctx, code)
	if err != nil {
		return Receipt{}, err
	}
	name, reference, err := s.LookupBiller(ctx, code, raw)
	if err != nil {
		return Receipt{}, err
	}
	if amount < b.MinAmount || amount > b.MaxAmount {
		return Receipt{}, ErrBadAmount
	}
	if p, err := s.prior(ctx, s.q, ref, RailBiller, b.Code, reference, amount); p != nil || err != nil {
		if p != nil {
			p.Name = name
			return *p, nil
		}
		return Receipt{}, err
	}
	token := ""
	if b.GivesToken {
		token = digits(hash("token", ref), 20)
	}
	reason := s.declines(ref, reference)
	r, err := record(ctx, s.q, railsdb.InsertCreditParams{
		Ref: ref, Rail: RailBiller, Target: b.Code, Account: reference, Amount: amount,
		Accepted: reason == "", Reason: reason, Receipt: receipt(b.Code[:min(4, len(b.Code))], ref, 10), Token: token,
	})
	if errors.Is(err, errSameRefRace) {
		return s.PayBiller(ctx, ref, code, raw, amount)
	}
	if err != nil {
		return Receipt{}, err
	}
	r.Name = name
	return *r, nil
}

// Totals is what each rail took in, accepted: the bank's settlement
// accounts should hold the same.
func (s *Service) Totals(ctx context.Context) (map[string]int64, error) {
	rows, err := s.q.CreditTotals(ctx)
	if err != nil {
		return nil, fmt.Errorf("totals: %w", err)
	}
	out := map[string]int64{RailTIPS: 0, RailGePG: 0, RailBiller: 0}
	for _, r := range rows {
		out[r.Rail] = r.Total
	}
	// Cash the other way: agents paid it out, and the bank owes it them.
	if out["cash"], err = s.q.PayoutTotal(ctx); err != nil {
		return nil, fmt.Errorf("payout total: %w", err)
	}
	return out, nil
}

// hash is a stable number from strings: made-up names, receipts and tokens
// come out the same for the same input, every time.
func hash(parts ...string) uint64 {
	h := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return binary.BigEndian.Uint64(h[:8])
}

// receipt is a rail's receipt number for a payment: a prefix and n digits.
func receipt(prefix, ref string, n int) string {
	return prefix + digits(hash("receipt", prefix, ref), n)
}

// digits is n decimal digits from h, and more hashing if it runs out.
func digits(h uint64, n int) string {
	var b strings.Builder
	for b.Len() < n {
		fmt.Fprintf(&b, "%d", h)
		h = hash(fmt.Sprint(h))
	}
	return b.String()[:n]
}

var (
	firstNames = []string{"Neema", "Juma", "Rehema", "Daudi", "Zawadi", "Upendo", "Faraja", "Salma", "Peter", "Halima",
		"Baraka", "Imani", "Mussa", "Asha", "Joseph", "Mwanaidi", "Elia", "Saida", "Godfrey", "Agnes"}
	lastNames = []string{"Lyimo", "Hassan", "Mushi", "Massawe", "Kimaro", "Mrema", "Ngowi", "Abdallah", "Kisanga", "Saidi",
		"Mwakyusa", "Swai", "Temba", "Mollel", "Shirima", "Komba", "Njau", "Mbwambo", "Urassa", "Mfinanga"}
	shops = []string{"Duka la", "Kibanda cha", "Genge la", "Mgahawa wa", "Saluni ya"}
)

func personNames(h uint64) string {
	return firstNames[h%uint64(len(firstNames))] + " " + lastNames[(h/97)%uint64(len(lastNames))]
}

func shopNames(h uint64) string {
	return shops[h%uint64(len(shops))] + " " + firstNames[(h/31)%uint64(len(firstNames))]
}
