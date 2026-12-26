package core

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"

	"github.com/Heriel143/bank-system/backend/internal/core/coredb"
	"github.com/Heriel143/bank-system/backend/internal/core/coreevents"
	"github.com/Heriel143/bank-system/backend/internal/platform/apperr"
	"github.com/Heriel143/bank-system/backend/internal/platform/audit"
	"github.com/Heriel143/bank-system/backend/internal/platform/authn"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Loans: a customer applies, a loan officer recommends, someone else
// approves, and the bank disburses the money into the customer's account.
// What the customer owes lives in the ledger, in the loan's own asset
// account: the principal, and the interest and penalties charged and not
// yet paid. Every movement of it is a loan posting: a row here first, then
// a posting in the ledger under the row's ID, retried like cash.

// An application's status.
const (
	AppSubmitted   = "submitted"
	AppRecommended = "recommended"
	AppDeclined    = "declined" // by the loan officer
	AppApproved    = "approved"
	AppRejected    = "rejected" // by the approver
	AppDisbursed   = "disbursed"
	AppCancelled   = "cancelled" // by the customer
)

// A loan's status.
const (
	LoanDisbursing = "disbursing"
	LoanActive     = "active"
	LoanClosed     = "closed"
	LoanWrittenOff = "written_off"
	LoanFailed     = "failed"
)

// Kinds of loan posting.
const (
	LoanPostDisbursement = "disbursement"
	LoanPostInterest     = "interest"
	LoanPostPenalty      = "penalty"
	LoanPostRepayment    = "repayment"
	LoanPostProvision    = "provision"
	LoanPostWriteOff     = "write_off"
)

// Where a repayment came from.
const (
	RepaySystem = "system" // not a repayment: the bank's own charges
	RepayAuto   = "auto"   // collected on the due date
	RepayApp    = "app"    // the customer paid in the app
	RepayBranch = "branch" // cash at a teller's counter
)

// AffordabilityPercent is how much of a customer's monthly income may go to
// loan instalments, theirs and the new one, before the officer is warned.
const AffordabilityPercent = 40

// Errors clients see.
var (
	ErrLoanProductNotFound = fmt.Errorf("loan product %w", apperr.ErrNotFound)
	ErrApplicationNotFound = fmt.Errorf("loan application %w", apperr.ErrNotFound)
	ErrLoanNotFound        = fmt.Errorf("loan %w", apperr.ErrNotFound)
	ErrRecommenderApproves = apperr.NewRule("recommender_cannot_approve",
		"someone other than the officer who recommended this loan must approve it")
	ErrAboveApprovalLimit = apperr.NewRule("above_approval_limit",
		"this loan is above the product's approval limit: only a branch manager may approve it")
	ErrNotLoanCurrency  = apperr.NewRule("repayment_account_currency", "loans are repaid from an account in the loan's currency")
	ErrLoanNotActive    = apperr.NewRule("loan_not_active", "this loan isn't active")
	ErrLoanBusy         = apperr.NewRule("loan_busy", "a payment on this loan is still being posted: try again in a moment")
	ErrRepaymentKeyUsed = apperr.NewConflict("idempotency_key_reused", "this idempotency key was used for a different repayment")
	ErrNothingOwed      = apperr.NewRule("nothing_owed", "nothing is owed on this loan")
	ErrMoreThanOwed     = apperr.NewRule("more_than_owed", "this is more than the loan's payoff amount")
)

// errWrongStatus is an application that isn't where this step needs it.
func errWrongStatus(status, step string) error {
	return &apperr.RuleError{Code: "invalid_application_status", Message: "an application that is " + status + " can't be " + step}
}

// LoanNumber is how a loan is known to people: LN and its sequence.
func LoanNumber(seq int64) string { return fmt.Sprintf("LN%07d", seq) }

// ApplicationNumber is how an application is known: LA and its sequence.
func ApplicationNumber(seq int64) string { return fmt.Sprintf("LA%07d", seq) }

// bpsOf is a share of amount, in basis points, rounded half up.
func bpsOf(amount int64, bps int32) int64 {
	if amount <= 0 || bps <= 0 {
		return 0
	}
	return roundRat(big.NewRat(amount*int64(bps), 10_000))
}

// LoanProduct is a kind of loan, as the API shows it.
type LoanProduct struct {
	ID               uuid.UUID `json:"id"`
	Code             string    `json:"code"`
	Name             string    `json:"name"`
	Currency         string    `json:"currency"`
	AnnualRateBps    int32     `json:"annual_rate_bps"`
	MinAmount        int64     `json:"min_amount"`
	MaxAmount        int64     `json:"max_amount"`
	MinTermMonths    int32     `json:"min_term_months"`
	MaxTermMonths    int32     `json:"max_term_months"`
	ProcessingFeeBps int32     `json:"processing_fee_bps"`
	PenaltyBps       int32     `json:"penalty_bps"` // a month, on what's overdue
	GraceDays        int32     `json:"grace_days"`
	ApprovalLimit    int64     `json:"approval_limit"`
}

func toLoanProduct(p coredb.LoanProduct) LoanProduct {
	return LoanProduct{
		ID: p.ID, Code: p.Code, Name: p.Name, Currency: p.Currency, AnnualRateBps: p.AnnualRateBps,
		MinAmount: p.MinAmount, MaxAmount: p.MaxAmount, MinTermMonths: p.MinTermMonths, MaxTermMonths: p.MaxTermMonths,
		ProcessingFeeBps: p.ProcessingFeeBps, PenaltyBps: p.PenaltyBps, GraceDays: p.GraceDays, ApprovalLimit: p.ApprovalLimit,
	}
}

// LoanProducts returns the loans the bank offers.
func (s *Service) LoanProducts(ctx context.Context) ([]LoanProduct, error) {
	rows, err := s.q.ListLoanProducts(ctx)
	if err != nil {
		return nil, fmt.Errorf("loan products: %w", err)
	}
	list := make([]LoanProduct, len(rows))
	for i, r := range rows {
		list[i] = toLoanProduct(r)
	}
	return list, nil
}

func (s *Service) loanProduct(ctx context.Context, id uuid.UUID) (coredb.LoanProduct, error) {
	p, err := s.q.GetLoanProduct(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && p.Status != "active") {
		return coredb.LoanProduct{}, ErrLoanProductNotFound
	}
	if err != nil {
		return coredb.LoanProduct{}, fmt.Errorf("get loan product: %w", err)
	}
	return p, nil
}

// Quote is what a loan would cost: the schedule, from a month after today.
type Quote struct {
	Product       LoanProduct           `json:"product"`
	Amount        int64                 `json:"amount"`
	TermMonths    int                   `json:"term_months"`
	Instalment    int64                 `json:"instalment"`
	TotalInterest int64                 `json:"total_interest"`
	TotalRepaid   int64                 `json:"total_repaid"`
	Fee           int64                 `json:"fee"`           // taken from the money disbursed
	NetDisbursed  int64                 `json:"net_disbursed"` // what reaches the account
	Schedule      []ScheduledInstalment `json:"schedule"`
}

func checkLoanTerms(p coredb.LoanProduct, amount int64, term int) error {
	var v apperr.ValidationError
	if amount < p.MinAmount || amount > p.MaxAmount {
		v.AddCode("amount", "out_of_range", fmt.Sprintf("must be between %d and %d, in minor units", p.MinAmount, p.MaxAmount))
	}
	if term < int(p.MinTermMonths) || term > int(p.MaxTermMonths) {
		v.AddCode("term_months", "out_of_range", fmt.Sprintf("must be between %d and %d", p.MinTermMonths, p.MaxTermMonths))
	}
	return v.Err()
}

func quote(p coredb.LoanProduct, amount int64, term int, today time.Time) Quote {
	sched := Schedule(amount, p.AnnualRateBps, term, AddMonths(today, 1))
	q := Quote{
		Product: toLoanProduct(p), Amount: amount, TermMonths: term, Schedule: sched,
		Fee: bpsOf(amount, p.ProcessingFeeBps),
	}
	if len(sched) > 0 {
		q.Instalment = sched[0].Payment
	}
	for _, l := range sched {
		q.TotalInterest += l.Interest
	}
	q.TotalRepaid = amount + q.TotalInterest
	q.NetDisbursed = amount - q.Fee
	return q
}

// QuoteLoan says what borrowing amount over term months of a product would
// cost, if it were disbursed today.
func (s *Service) QuoteLoan(ctx context.Context, productID uuid.UUID, amount int64, term int) (Quote, error) {
	p, err := s.loanProduct(ctx, productID)
	if err != nil {
		return Quote{}, err
	}
	if err := checkLoanTerms(p, amount, term); err != nil {
		return Quote{}, err
	}
	return quote(p, amount, term, BusinessDate(s.Now())), nil
}

// LoanRequest is what a customer, or an officer for them, applies with.
type LoanRequest struct {
	ProductID          uuid.UUID
	Amount             int64
	TermMonths         int
	Purpose            string
	MonthlyIncome      int64
	RepaymentAccountID uuid.UUID
}

// LoanApplication is an application, as the API shows it.
type LoanApplication struct {
	ID                  uuid.UUID   `json:"id"`
	Number              string      `json:"number"`
	CustomerID          uuid.UUID   `json:"customer_id"`
	CustomerName        string      `json:"customer_name,omitempty"`   // for staff
	CustomerNumber      string      `json:"customer_number,omitempty"` // for staff
	Product             LoanProduct `json:"product"`
	BranchID            uuid.UUID   `json:"branch_id"`
	Amount              int64       `json:"amount"`
	TermMonths          int32       `json:"term_months"`
	Purpose             string      `json:"purpose"`
	MonthlyIncome       int64       `json:"monthly_income"`
	RepaymentAccountID  uuid.UUID   `json:"repayment_account_id"`
	Channel             string      `json:"channel"`
	Instalment          int64       `json:"instalment"`
	ExistingInstalments int64       `json:"existing_instalments"`
	Affordable          bool        `json:"affordable"`
	Status              string      `json:"status"`
	RecommendedBy       *uuid.UUID  `json:"recommended_by,omitempty"`
	RecommendReason     string      `json:"recommend_reason,omitempty"`
	RecommendedAt       *time.Time  `json:"recommended_at,omitempty"`
	DecidedBy           *uuid.UUID  `json:"decided_by,omitempty"`
	DecisionReason      string      `json:"decision_reason,omitempty"`
	DecidedAt           *time.Time  `json:"decided_at,omitempty"`
	LoanID              *uuid.UUID  `json:"loan_id,omitempty"` // once disbursed
	CreatedAt           time.Time   `json:"created_at"`
}

func toApplication(a coredb.LoanApplication, p coredb.LoanProduct) LoanApplication {
	return LoanApplication{
		ID: a.ID, Number: ApplicationNumber(a.Seq), CustomerID: a.CustomerID, Product: toLoanProduct(p),
		BranchID: a.BranchID, Amount: a.Amount, TermMonths: a.TermMonths, Purpose: a.Purpose,
		MonthlyIncome: a.MonthlyIncome, RepaymentAccountID: a.RepaymentAccountID, Channel: a.Channel,
		Instalment: a.Instalment, ExistingInstalments: a.ExistingInstalments, Affordable: a.Affordable,
		Status: a.Status, RecommendedBy: a.RecommendedBy, RecommendReason: a.RecommendReason,
		RecommendedAt: a.RecommendedAt, DecidedBy: a.DecidedBy, DecisionReason: a.DecisionReason,
		DecidedAt: a.DecidedAt, CreatedAt: a.CreatedAt,
	}
}

// application returns an application as the API shows it, with its loan.
func (s *Service) application(ctx context.Context, q *coredb.Queries, a coredb.LoanApplication) (LoanApplication, error) {
	p, err := q.GetLoanProduct(ctx, a.ProductID)
	if err != nil {
		return LoanApplication{}, fmt.Errorf("get loan product: %w", err)
	}
	out := toApplication(a, p)
	if a.Status == AppDisbursed {
		if l, err := q.GetLoanByApplication(ctx, a.ID); err == nil {
			out.LoanID = &l.ID
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return LoanApplication{}, fmt.Errorf("get loan: %w", err)
		}
	}
	return out, nil
}

// ApplyForLoan is a customer applying in the app.
func (s *Service) ApplyForLoan(ctx context.Context, userID uuid.UUID, r LoanRequest) (LoanApplication, error) {
	c, err := s.q.GetCustomerByUser(ctx, userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return LoanApplication{}, ErrCustomerNotFound
	}
	if err != nil {
		return LoanApplication{}, fmt.Errorf("get customer: %w", err)
	}
	return s.apply(ctx, c.ID, userID, "app", r, nil)
}

// ApplyForCustomer is a loan officer keying in an application at the branch.
func (s *Service) ApplyForCustomer(ctx context.Context, officer authn.User, customerID uuid.UUID, r LoanRequest) (LoanApplication, error) {
	return s.apply(ctx, customerID, officer.ID, "branch", r, &officer)
}

func (s *Service) apply(
	ctx context.Context, customerID, by uuid.UUID, channel string, r LoanRequest, staff *authn.User,
) (LoanApplication, error) {
	r.Purpose = strings.TrimSpace(r.Purpose)
	var v apperr.ValidationError
	if r.Purpose == "" || len([]rune(r.Purpose)) > 300 {
		v.AddCode("purpose", "required", "is required, and at most 300 characters long")
	}
	if r.MonthlyIncome <= 0 {
		v.AddCode("monthly_income", "invalid", "must be more than zero, in minor units")
	}
	if err := v.Err(); err != nil {
		return LoanApplication{}, err
	}
	p, err := s.loanProduct(ctx, r.ProductID)
	if err != nil {
		return LoanApplication{}, err
	}
	if err := checkLoanTerms(p, r.Amount, r.TermMonths); err != nil {
		return LoanApplication{}, err
	}
	var app coredb.LoanApplication
	err = s.inTx(ctx, func(tx pgx.Tx, q *coredb.Queries) error {
		var c coredb.Customer
		var err error
		if staff != nil {
			c, err = s.lockForStaff(ctx, q, *staff, customerID)
		} else {
			c, err = q.GetCustomerForUpdate(ctx, customerID)
		}
		if err != nil {
			return err
		}
		if c.Status != StatusActive {
			return &apperr.RuleError{Code: "customer_not_active", Message: "the customer must pass KYC before borrowing"}
		}
		if err := s.checkRepaymentAccount(ctx, q, c.ID, r.RepaymentAccountID, p.Currency); err != nil {
			return err
		}
		existing, err := q.ExistingInstalments(ctx, c.ID)
		if err != nil {
			return fmt.Errorf("existing instalments: %w", err)
		}
		instalment := Instalment(r.Amount, p.AnnualRateBps, r.TermMonths)
		affordable := (instalment+existing)*100 <= r.MonthlyIncome*AffordabilityPercent
		app, err = q.InsertLoanApplication(ctx, coredb.InsertLoanApplicationParams{
			CustomerID: c.ID, ProductID: p.ID, BranchID: c.HomeBranchID, Amount: r.Amount,
			TermMonths: int32(r.TermMonths), Purpose: r.Purpose, MonthlyIncome: r.MonthlyIncome,
			RepaymentAccountID: r.RepaymentAccountID, Channel: channel, CreatedBy: by,
			Instalment: instalment, ExistingInstalments: existing, Affordable: affordable,
		})
		if err != nil {
			return fmt.Errorf("insert application: %w", err)
		}
		if err := audit.Record(ctx, tx, audit.Event{
			Actor: by.String(), Action: "loan.apply", Target: app.ID.String(),
			Details: map[string]any{"customer_id": c.ID, "product": p.Code, "amount": r.Amount,
				"term_months": r.TermMonths, "channel": channel, "affordable": affordable},
		}); err != nil {
			return err
		}
		return s.applicationEvent(ctx, q, coreevents.LoanApplied, app, p, c, "")
	})
	if err != nil {
		return LoanApplication{}, err
	}
	return toApplication(app, p), nil
}

// checkRepaymentAccount says whether account is the customer's, active, and
// in the loan's currency.
func (s *Service) checkRepaymentAccount(ctx context.Context, q *coredb.Queries, customer, account uuid.UUID, currency string) error {
	a, err := q.GetAccount(ctx, account)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && a.CustomerID != customer) {
		return apperr.FieldError("repayment_account_id", "not_found", "the customer has no such account")
	}
	if err != nil {
		return fmt.Errorf("get account: %w", err)
	}
	if a.Currency != currency {
		return ErrNotLoanCurrency
	}
	if a.Status != AccountActive {
		return ErrAccountNotActive
	}
	return nil
}

// applicationEvent tells the customer about their application.
func (s *Service) applicationEvent(
	ctx context.Context, q *coredb.Queries, typ string, a coredb.LoanApplication, p coredb.LoanProduct,
	c coredb.Customer, reason string,
) error {
	return enqueue(ctx, q, typ, a.ID, coreevents.Loan{
		ID: a.ID, Number: ApplicationNumber(a.Seq), UserID: c.UserID, FirstName: c.FirstName,
		ProductName: p.Name, Currency: p.Currency, Amount: a.Amount, Instalment: a.Instalment, Reason: reason,
	})
}

// MyLoans is a customer's applications and loans.
type MyLoans struct {
	Applications []LoanApplication `json:"applications"`
	Loans        []Loan            `json:"loans"`
}

// MyLoanList returns a customer's applications, and their loans in brief.
func (s *Service) MyLoanList(ctx context.Context, userID uuid.UUID) (MyLoans, error) {
	c, err := s.MyProfile(ctx, userID)
	if err != nil {
		return MyLoans{}, err
	}
	apps, err := s.q.CustomerLoanApplications(ctx, c.ID)
	if err != nil {
		return MyLoans{}, fmt.Errorf("applications: %w", err)
	}
	out := MyLoans{Applications: make([]LoanApplication, 0, len(apps)), Loans: []Loan{}}
	for _, a := range apps {
		v, err := s.application(ctx, s.q, a)
		if err != nil {
			return MyLoans{}, err
		}
		out.Applications = append(out.Applications, v)
	}
	loans, err := s.q.CustomerLoans(ctx, c.ID)
	if err != nil {
		return MyLoans{}, fmt.Errorf("loans: %w", err)
	}
	for _, l := range loans {
		v, err := s.loanView(ctx, l, false)
		if err != nil {
			return MyLoans{}, err
		}
		out.Loans = append(out.Loans, v)
	}
	return out, nil
}

// CancelMyApplication withdraws a customer's application before it's approved.
func (s *Service) CancelMyApplication(ctx context.Context, userID, id uuid.UUID) (LoanApplication, error) {
	var out LoanApplication
	err := s.inTx(ctx, func(tx pgx.Tx, q *coredb.Queries) error {
		c, err := s.lockMine(ctx, q, userID)
		if err != nil {
			return err
		}
		a, err := q.GetLoanApplicationForUpdate(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && a.CustomerID != c.ID) {
			return ErrApplicationNotFound
		}
		if err != nil {
			return fmt.Errorf("lock application: %w", err)
		}
		if a.Status != AppSubmitted && a.Status != AppRecommended {
			return errWrongStatus(a.Status, "cancelled")
		}
		if a, err = q.SetLoanApplicationStatus(ctx, coredb.SetLoanApplicationStatusParams{ID: id, Status: AppCancelled}); err != nil {
			return fmt.Errorf("cancel application: %w", err)
		}
		if err := audit.Record(ctx, tx, audit.Event{Actor: userID.String(), Action: "loan.cancel", Target: id.String()}); err != nil {
			return err
		}
		out, err = s.application(ctx, q, a)
		return err
	})
	return out, err
}

// LoanApplications returns the applications staff may see, by status.
func (s *Service) LoanApplications(ctx context.Context, staff authn.User, status string) ([]LoanApplication, error) {
	p := coredb.ListLoanApplicationsParams{BranchID: staff.BranchID}
	if status != "" {
		p.Status = &status
	}
	rows, err := s.q.ListLoanApplications(ctx, p)
	if err != nil {
		return nil, fmt.Errorf("list applications: %w", err)
	}
	products := map[uuid.UUID]coredb.LoanProduct{}
	list := make([]LoanApplication, len(rows))
	for i, r := range rows {
		prod, ok := products[r.ProductID]
		if !ok {
			if prod, err = s.q.GetLoanProduct(ctx, r.ProductID); err != nil {
				return nil, fmt.Errorf("get loan product: %w", err)
			}
			products[r.ProductID] = prod
		}
		list[i] = toApplication(coredb.LoanApplication{
			ID: r.ID, Seq: r.Seq, CustomerID: r.CustomerID, ProductID: r.ProductID, BranchID: r.BranchID,
			Amount: r.Amount, TermMonths: r.TermMonths, Purpose: r.Purpose, MonthlyIncome: r.MonthlyIncome,
			RepaymentAccountID: r.RepaymentAccountID, Channel: r.Channel, CreatedBy: r.CreatedBy,
			Instalment: r.Instalment, ExistingInstalments: r.ExistingInstalments, Affordable: r.Affordable,
			Status: r.Status, RecommendedBy: r.RecommendedBy, RecommendReason: r.RecommendReason,
			RecommendedAt: r.RecommendedAt, DecidedBy: r.DecidedBy, DecisionReason: r.DecisionReason,
			DecidedAt: r.DecidedAt, CreatedAt: r.CreatedAt,
		}, prod)
		list[i].CustomerName = r.FirstName + " " + r.LastName
		list[i].CustomerNumber = r.CustomerNumber
	}
	return list, nil
}

// LoanApplicationForStaff returns one application, if staff may see it.
func (s *Service) LoanApplicationForStaff(ctx context.Context, staff authn.User, id uuid.UUID) (LoanApplication, error) {
	a, err := s.q.GetLoanApplication(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !canSee(staff, a.BranchID)) {
		return LoanApplication{}, ErrApplicationNotFound
	}
	if err != nil {
		return LoanApplication{}, fmt.Errorf("get application: %w", err)
	}
	out, err := s.application(ctx, s.q, a)
	if err != nil {
		return LoanApplication{}, err
	}
	out.CustomerName, out.CustomerNumber, err = s.customerLabel(ctx, a.CustomerID)
	return out, err
}

// customerLabel is the name and number staff see a customer by.
func (s *Service) customerLabel(ctx context.Context, id uuid.UUID) (name, number string, err error) {
	c, err := s.q.GetCustomer(ctx, id)
	if err != nil {
		return "", "", fmt.Errorf("get customer: %w", err)
	}
	return c.FirstName + " " + c.LastName, c.CustomerNumber, nil
}

// CustomerLoanApplications returns a customer's applications, for staff.
func (s *Service) CustomerLoansForStaff(ctx context.Context, staff authn.User, customerID uuid.UUID) (MyLoans, error) {
	c, err := s.CustomerForStaff(ctx, staff, customerID)
	if err != nil {
		return MyLoans{}, err
	}
	return s.MyLoanList(ctx, c.UserID)
}

func checkReason(reason string, required bool) (string, error) {
	reason = strings.TrimSpace(reason)
	if (required && reason == "") || len([]rune(reason)) > 500 {
		var v apperr.ValidationError
		if required {
			v.AddCode("reason", "required", "is required, and at most 500 characters long")
		} else {
			v.AddCode("reason", "too_long", "must be at most 500 characters long")
		}
		return "", v.Err()
	}
	return reason, nil
}

// review moves an application along, under its lock, if staff may: check
// says whether they may, and change makes the move.
func (s *Service) review(
	ctx context.Context, staff authn.User, id uuid.UUID, action string, reason string,
	change func(q *coredb.Queries, a coredb.LoanApplication, p coredb.LoanProduct) (coredb.LoanApplication, error),
) (LoanApplication, error) {
	var out LoanApplication
	err := s.inTx(ctx, func(tx pgx.Tx, q *coredb.Queries) error {
		a, err := q.GetLoanApplicationForUpdate(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && !canSee(staff, a.BranchID)) {
			return ErrApplicationNotFound
		}
		if err != nil {
			return fmt.Errorf("lock application: %w", err)
		}
		p, err := q.GetLoanProduct(ctx, a.ProductID)
		if err != nil {
			return fmt.Errorf("get loan product: %w", err)
		}
		if a, err = change(q, a, p); err != nil {
			return err
		}
		if err := audit.Record(ctx, tx, audit.Event{
			Actor: staff.ID.String(), Action: "loan." + action, Target: id.String(),
			Details: map[string]any{"amount": a.Amount, "status": a.Status, "reason": reason},
		}); err != nil {
			return err
		}
		c, err := q.GetCustomer(ctx, a.CustomerID)
		if err != nil {
			return fmt.Errorf("get customer: %w", err)
		}
		switch a.Status {
		case AppApproved:
			err = s.applicationEvent(ctx, q, coreevents.LoanApproved, a, p, c, "")
		case AppDeclined, AppRejected:
			err = s.applicationEvent(ctx, q, coreevents.LoanDeclined, a, p, c, reason)
		}
		if err != nil {
			return err
		}
		out, err = s.application(ctx, q, a)
		return err
	})
	if err != nil {
		return LoanApplication{}, err
	}
	out.CustomerName, out.CustomerNumber, err = s.customerLabel(ctx, out.CustomerID)
	return out, err
}

// RecommendLoan is a loan officer, having assessed an application,
// recommending it for approval.
func (s *Service) RecommendLoan(ctx context.Context, officer authn.User, id uuid.UUID, reason string) (LoanApplication, error) {
	reason, err := checkReason(reason, false)
	if err != nil {
		return LoanApplication{}, err
	}
	return s.review(ctx, officer, id, "recommend", reason,
		func(q *coredb.Queries, a coredb.LoanApplication, _ coredb.LoanProduct) (coredb.LoanApplication, error) {
			if a.Status != AppSubmitted {
				return a, errWrongStatus(a.Status, "recommended")
			}
			return q.RecommendLoanApplication(ctx, coredb.RecommendLoanApplicationParams{
				ID: a.ID, Status: AppRecommended, RecommendedBy: &officer.ID, RecommendReason: reason,
			})
		})
}

// DeclineLoan is a loan officer turning an application down, for a reason
// the customer is told.
func (s *Service) DeclineLoan(ctx context.Context, officer authn.User, id uuid.UUID, reason string) (LoanApplication, error) {
	reason, err := checkReason(reason, true)
	if err != nil {
		return LoanApplication{}, err
	}
	return s.review(ctx, officer, id, "decline", reason,
		func(q *coredb.Queries, a coredb.LoanApplication, _ coredb.LoanProduct) (coredb.LoanApplication, error) {
			if a.Status != AppSubmitted {
				return a, errWrongStatus(a.Status, "declined")
			}
			return q.RecommendLoanApplication(ctx, coredb.RecommendLoanApplicationParams{
				ID: a.ID, Status: AppDeclined, RecommendedBy: &officer.ID, RecommendReason: reason,
			})
		})
}

// mayDecide says whether staff may approve or reject a recommended
// application: never the officer who recommended it; at or under the
// product's limit, another loan officer or a branch manager; above it, only
// a branch manager.
func mayDecide(staff authn.User, a coredb.LoanApplication, p coredb.LoanProduct) error {
	if a.RecommendedBy != nil && *a.RecommendedBy == staff.ID {
		return ErrRecommenderApproves
	}
	if a.Amount > p.ApprovalLimit && !authn.HasAnyRole(staff, authn.RoleBranchManager) {
		return ErrAboveApprovalLimit
	}
	if !authn.HasAnyRole(staff, authn.RoleLoanOfficer, authn.RoleBranchManager) {
		return fmt.Errorf("%w: only loan officers and branch managers decide loans", apperr.ErrForbidden)
	}
	return nil
}

// ApproveLoan approves a recommended application, for staff who may: see
// mayDecide. The customer must still be active, and the account still open.
func (s *Service) ApproveLoan(ctx context.Context, staff authn.User, id uuid.UUID, reason string) (LoanApplication, error) {
	reason, err := checkReason(reason, false)
	if err != nil {
		return LoanApplication{}, err
	}
	return s.review(ctx, staff, id, "approve", reason,
		func(q *coredb.Queries, a coredb.LoanApplication, p coredb.LoanProduct) (coredb.LoanApplication, error) {
			if a.Status != AppRecommended {
				return a, errWrongStatus(a.Status, "approved")
			}
			if err := mayDecide(staff, a, p); err != nil {
				return a, err
			}
			if c, err := q.GetCustomer(ctx, a.CustomerID); err != nil {
				return a, fmt.Errorf("get customer: %w", err)
			} else if c.Status != StatusActive {
				return a, &apperr.RuleError{Code: "customer_not_active", Message: "the customer is " + c.Status}
			}
			if err := s.checkRepaymentAccount(ctx, q, a.CustomerID, a.RepaymentAccountID, p.Currency); err != nil {
				return a, err
			}
			return q.DecideLoanApplication(ctx, coredb.DecideLoanApplicationParams{
				ID: a.ID, Status: AppApproved, DecidedBy: &staff.ID, DecisionReason: reason,
			})
		})
}

// RejectLoan turns down a recommended application, for staff who may
// approve it, and for a reason the customer is told.
func (s *Service) RejectLoan(ctx context.Context, staff authn.User, id uuid.UUID, reason string) (LoanApplication, error) {
	reason, err := checkReason(reason, true)
	if err != nil {
		return LoanApplication{}, err
	}
	return s.review(ctx, staff, id, "reject", reason,
		func(q *coredb.Queries, a coredb.LoanApplication, p coredb.LoanProduct) (coredb.LoanApplication, error) {
			if a.Status != AppRecommended {
				return a, errWrongStatus(a.Status, "rejected")
			}
			if err := mayDecide(staff, a, p); err != nil {
				return a, err
			}
			return q.DecideLoanApplication(ctx, coredb.DecideLoanApplicationParams{
				ID: a.ID, Status: AppRejected, DecidedBy: &staff.ID, DecisionReason: reason,
			})
		})
}

// DisburseLoan pays an approved loan into the customer's account, less its
// processing fee, and sets its schedule: the first instalment due a month
// from today.
func (s *Service) DisburseLoan(ctx context.Context, staff authn.User, id uuid.UUID) (Loan, error) {
	app, err := s.LoanApplicationForStaff(ctx, staff, id)
	if err != nil {
		return Loan{}, err
	}
	if app.Status != AppApproved {
		return Loan{}, errWrongStatus(app.Status, "disbursed")
	}
	loanID := uuid.New()
	ledgerID, err := s.ledger.OpenBookAccount(ctx, BookAsset, "loan:"+loanID.String(), app.Product.Currency)
	if err != nil {
		return Loan{}, err
	}
	var lp coredb.LoanPosting
	err = s.inTx(ctx, func(tx pgx.Tx, q *coredb.Queries) error {
		a, err := q.GetLoanApplicationForUpdate(ctx, id)
		if err != nil {
			return fmt.Errorf("lock application: %w", err)
		}
		if a.Status != AppApproved {
			return errWrongStatus(a.Status, "disbursed")
		}
		p, err := q.GetLoanProduct(ctx, a.ProductID)
		if err != nil {
			return fmt.Errorf("get loan product: %w", err)
		}
		if err := s.checkRepaymentAccount(ctx, q, a.CustomerID, a.RepaymentAccountID, p.Currency); err != nil {
			return err
		}
		today := BusinessDate(s.Now())
		sched := Schedule(a.Amount, p.AnnualRateBps, int(a.TermMonths), AddMonths(today, 1))
		l, err := q.InsertLoan(ctx, coredb.InsertLoanParams{
			ID: loanID, ApplicationID: a.ID, CustomerID: a.CustomerID, BranchID: a.BranchID, ProductID: p.ID,
			Principal: a.Amount, Fee: bpsOf(a.Amount, p.ProcessingFeeBps), AnnualRateBps: p.AnnualRateBps,
			TermMonths: a.TermMonths, Instalment: sched[0].Payment, RepaymentAccountID: a.RepaymentAccountID,
			LedgerAccountID: ledgerID,
		})
		if err != nil {
			return fmt.Errorf("insert loan: %w", err)
		}
		for _, line := range sched {
			if err := q.InsertInstalment(ctx, coredb.InsertInstalmentParams{
				LoanID: l.ID, Number: int32(line.Number), DueDate: line.DueDate, Principal: line.Principal,
				Interest: line.Interest,
			}); err != nil {
				return fmt.Errorf("insert instalment: %w", err)
			}
		}
		if lp, err = q.InsertLoanPosting(ctx, coredb.InsertLoanPostingParams{
			LoanID: &l.ID, Kind: LoanPostDisbursement, Amount: l.Principal, Source: RepaySystem,
			Allocation: []byte("{}"), CreatedBy: &staff.ID,
		}); err != nil {
			return fmt.Errorf("insert disbursement: %w", err)
		}
		if _, err := q.SetLoanApplicationStatus(ctx, coredb.SetLoanApplicationStatusParams{ID: a.ID, Status: AppDisbursed}); err != nil {
			return fmt.Errorf("mark disbursed: %w", err)
		}
		return audit.Record(ctx, tx, audit.Event{
			Actor: staff.ID.String(), Action: "loan.disburse", Target: l.ID.String(),
			Details: map[string]any{"application_id": a.ID, "principal": l.Principal, "fee": l.Fee},
		})
	})
	if err != nil {
		return Loan{}, err
	}
	if _, err := s.postLoan(ctx, lp); err != nil {
		return Loan{}, err
	}
	return s.LoanForStaff(ctx, staff, loanID)
}

// Loan is a loan, as the API shows it: where it stands, and its schedule.
type Loan struct {
	ID                 uuid.UUID        `json:"id"`
	Number             string           `json:"number"`
	ApplicationID      uuid.UUID        `json:"application_id"`
	CustomerID         uuid.UUID        `json:"customer_id"`
	CustomerName       string           `json:"customer_name,omitempty"`   // for staff
	CustomerNumber     string           `json:"customer_number,omitempty"` // for staff
	BranchID           uuid.UUID        `json:"branch_id"`
	Product            LoanProduct      `json:"product"`
	Principal          int64            `json:"principal"`
	Fee                int64            `json:"fee"`
	AnnualRateBps      int32            `json:"annual_rate_bps"`
	TermMonths         int32            `json:"term_months"`
	Instalment         int64            `json:"instalment"`
	RepaymentAccountID uuid.UUID        `json:"repayment_account_id"`
	Status             string           `json:"status"`
	DaysInArrears      int32            `json:"days_in_arrears"`
	Classification     string           `json:"classification"`
	Outstanding        int64            `json:"outstanding"`           // what the ledger says is owed now
	PrincipalLeft      int64            `json:"principal_outstanding"` // of the principal
	Overdue            int64            `json:"overdue"`               // charged and unpaid
	NextDue            *InstalmentLine  `json:"next_due,omitempty"`
	Schedule           []InstalmentLine `json:"schedule,omitempty"`
	Postings           []LoanPosting    `json:"postings,omitempty"` // with the detail
	DisbursedAt        *time.Time       `json:"disbursed_at,omitempty"`
	ClosedAt           *time.Time       `json:"closed_at,omitempty"`
	WriteOffProposedBy *uuid.UUID       `json:"write_off_proposed_by,omitempty"`
	WrittenOffAt       *time.Time       `json:"written_off_at,omitempty"`
}

// InstalmentLine is one line of a loan's schedule, with what's been paid of it.
type InstalmentLine struct {
	Number        int32  `json:"number"`
	DueDate       string `json:"due_date"` // YYYY-MM-DD
	Principal     int64  `json:"principal"`
	Interest      int64  `json:"interest"`
	Penalty       int64  `json:"penalty"`
	Payment       int64  `json:"payment"` // all three
	PaidPrincipal int64  `json:"paid_principal"`
	PaidInterest  int64  `json:"paid_interest"`
	PaidPenalty   int64  `json:"paid_penalty"`
	Owed          int64  `json:"owed"`   // still unpaid
	Status        string `json:"status"` // due, overdue or paid
}

// LoanPosting is a movement of a loan's money, as the API shows it.
type LoanPosting struct {
	ID            uuid.UUID  `json:"id"`
	Kind          string     `json:"kind"`
	Amount        int64      `json:"amount"`
	Source        string     `json:"source"`
	Instalment    *int32     `json:"instalment,omitempty"`
	Status        string     `json:"status"`
	FailureReason string     `json:"failure_reason,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
	PostedAt      *time.Time `json:"posted_at,omitempty"`
}

func toInstalment(i coredb.LoanInstalment, today time.Time) InstalmentLine {
	out := InstalmentLine{
		Number: i.Number, DueDate: i.DueDate.Format(time.DateOnly), Principal: i.Principal, Interest: i.Interest,
		Penalty: i.Penalty, Payment: i.Principal + i.Interest + i.Penalty, PaidPrincipal: i.PaidPrincipal,
		PaidInterest: i.PaidInterest, PaidPenalty: i.PaidPenalty, Status: i.Status,
	}
	out.Owed = out.Payment - i.PaidPrincipal - i.PaidInterest - i.PaidPenalty
	if i.Status == "due" && i.DueDate.Before(today) {
		out.Status = "overdue"
	}
	return out
}

// loanView describes a loan; detail adds its schedule and postings.
func (s *Service) loanView(ctx context.Context, l coredb.Loan, detail bool) (Loan, error) {
	p, err := s.q.GetLoanProduct(ctx, l.ProductID)
	if err != nil {
		return Loan{}, fmt.Errorf("get loan product: %w", err)
	}
	out := Loan{
		ID: l.ID, Number: LoanNumber(l.Seq), ApplicationID: l.ApplicationID, CustomerID: l.CustomerID,
		BranchID: l.BranchID, Product: toLoanProduct(p), Principal: l.Principal, Fee: l.Fee,
		AnnualRateBps: l.AnnualRateBps, TermMonths: l.TermMonths, Instalment: l.Instalment,
		RepaymentAccountID: l.RepaymentAccountID, Status: l.Status, DaysInArrears: l.DaysInArrears,
		Classification: l.Classification, DisbursedAt: l.DisbursedAt, ClosedAt: l.ClosedAt,
		WriteOffProposedBy: l.WriteoffProposedBy, WrittenOffAt: l.WrittenOffAt,
	}
	b, err := s.ledger.Balances(ctx, l.LedgerAccountID)
	if err != nil {
		return Loan{}, err
	}
	out.Outstanding = b[l.LedgerAccountID]
	rows, err := s.q.LoanInstalments(ctx, l.ID)
	if err != nil {
		return Loan{}, fmt.Errorf("instalments: %w", err)
	}
	today := BusinessDate(s.Now())
	for _, r := range rows {
		i := toInstalment(r, today)
		out.PrincipalLeft += r.Principal - r.PaidPrincipal
		if r.InterestCharged && r.Status == "due" && l.Status == LoanActive {
			out.Overdue += i.Owed // a written-off loan owes the books nothing
		}
		if out.NextDue == nil && r.Status == "due" && l.Status == LoanActive {
			next := i
			out.NextDue = &next
		}
		if detail {
			out.Schedule = append(out.Schedule, i)
		}
	}
	if l.Status == LoanWrittenOff {
		out.PrincipalLeft = 0 // the books have let it go
	}
	if detail {
		posts, err := s.q.LoanPostings(ctx, &l.ID)
		if err != nil {
			return Loan{}, fmt.Errorf("loan postings: %w", err)
		}
		out.Postings = make([]LoanPosting, len(posts))
		for i, lp := range posts {
			out.Postings[i] = LoanPosting{ID: lp.ID, Kind: lp.Kind, Amount: lp.Amount, Source: lp.Source,
				Status: lp.Status, FailureReason: lp.FailureReason, CreatedAt: lp.CreatedAt, PostedAt: lp.PostedAt}
			if lp.InstalmentNumber.Valid {
				n := lp.InstalmentNumber.Int32
				out.Postings[i].Instalment = &n
			}
		}
	}
	return out, nil
}

// myLoan returns one of the user's loans; anyone else's doesn't exist.
func (s *Service) myLoan(ctx context.Context, userID, id uuid.UUID) (coredb.Loan, error) {
	c, err := s.MyProfile(ctx, userID)
	if err != nil {
		return coredb.Loan{}, err
	}
	l, err := s.q.GetLoan(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && (l.CustomerID != c.ID || l.Status == LoanFailed)) {
		return coredb.Loan{}, ErrLoanNotFound
	}
	if err != nil {
		return coredb.Loan{}, fmt.Errorf("get loan: %w", err)
	}
	return l, nil
}

// MyLoan returns one of a customer's loans, with its schedule.
func (s *Service) MyLoan(ctx context.Context, userID, id uuid.UUID) (Loan, error) {
	l, err := s.myLoan(ctx, userID, id)
	if err != nil {
		return Loan{}, err
	}
	return s.loanView(ctx, l, true)
}

// staffLoan returns a loan, if staff may see it.
func (s *Service) staffLoan(ctx context.Context, staff authn.User, id uuid.UUID) (coredb.Loan, error) {
	l, err := s.q.GetLoan(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !canSee(staff, l.BranchID)) {
		return coredb.Loan{}, ErrLoanNotFound
	}
	if err != nil {
		return coredb.Loan{}, fmt.Errorf("get loan: %w", err)
	}
	return l, nil
}

// LoanForStaff returns a loan with its schedule and postings, for staff
// who may see it.
func (s *Service) LoanForStaff(ctx context.Context, staff authn.User, id uuid.UUID) (Loan, error) {
	l, err := s.staffLoan(ctx, staff, id)
	if err != nil {
		return Loan{}, err
	}
	out, err := s.loanView(ctx, l, true)
	if err != nil {
		return Loan{}, err
	}
	out.CustomerName, out.CustomerNumber, err = s.customerLabel(ctx, l.CustomerID)
	return out, err
}

// LoanFilter narrows the loan book. Every field is optional.
type LoanFilter struct {
	Status         string
	Classification string
	BranchID       *uuid.UUID // head office only: branch staff see their own
}

// Loans returns the loan book staff may see.
func (s *Service) Loans(ctx context.Context, staff authn.User, f LoanFilter) ([]Loan, error) {
	p := coredb.ListLoansParams{BranchID: f.BranchID}
	if staff.BranchID != nil {
		p.BranchID = staff.BranchID
	}
	if f.Status != "" {
		p.Status = &f.Status
	}
	if f.Classification != "" {
		p.Classification = &f.Classification
	}
	rows, err := s.q.ListLoans(ctx, p)
	if err != nil {
		return nil, fmt.Errorf("list loans: %w", err)
	}
	list := make([]Loan, len(rows))
	for i, r := range rows {
		v, err := s.loanView(ctx, coredb.Loan{
			ID: r.ID, Seq: r.Seq, ApplicationID: r.ApplicationID, CustomerID: r.CustomerID, BranchID: r.BranchID,
			ProductID: r.ProductID, Principal: r.Principal, Fee: r.Fee, AnnualRateBps: r.AnnualRateBps,
			TermMonths: r.TermMonths, Instalment: r.Instalment, RepaymentAccountID: r.RepaymentAccountID,
			LedgerAccountID: r.LedgerAccountID, Status: r.Status, DaysInArrears: r.DaysInArrears,
			Classification: r.Classification, DisbursedAt: r.DisbursedAt, ClosedAt: r.ClosedAt,
			WriteoffProposedBy: r.WriteoffProposedBy, WrittenOffBy: r.WrittenOffBy, WrittenOffAt: r.WrittenOffAt,
			CreatedAt: r.CreatedAt,
		}, false)
		if err != nil {
			return nil, err
		}
		v.CustomerName, v.CustomerNumber = r.FirstName+" "+r.LastName, r.CustomerNumber
		list[i] = v
	}
	return list, nil
}
