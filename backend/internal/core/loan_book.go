package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/Heriel143/bank-system/backend/internal/core/coredb"
	"github.com/Heriel143/bank-system/backend/internal/platform/apperr"
	"github.com/Heriel143/bank-system/backend/internal/platform/audit"
	"github.com/Heriel143/bank-system/backend/internal/platform/authn"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// The loan book: what the bank is owed, by class; the allowance it keeps
// against the loans that won't be repaid, set at each month-end; and the
// loans it gives up on.

// Errors clients see.
var (
	ErrNotLoss         = apperr.NewRule("not_loss", "only a loan classed as loss can be written off")
	ErrNoProposal      = apperr.NewRule("no_write_off_proposal", "a branch manager must propose the write-off first")
	ErrOwnProposal     = apperr.NewRule("own_proposal", "someone other than the manager who proposed it must confirm a write-off")
	ErrAlreadyProposed = apperr.NewRule("already_proposed", "this write-off is already proposed")
)

// ClassBook is one class of the loan book.
type ClassBook struct {
	Classification string `json:"classification"`
	Loans          int    `json:"loans"`
	Outstanding    int64  `json:"outstanding"`
	ProvisionBps   int32  `json:"provision_bps"`
	Provision      int64  `json:"provision"` // what the class's rate sets aside
}

// Portfolio is the loan book of a branch, or of the bank.
type Portfolio struct {
	BranchID       *uuid.UUID  `json:"branch_id,omitempty"`
	Classes        []ClassBook `json:"classes"`
	Loans          int         `json:"loans"`
	Outstanding    int64       `json:"outstanding"`
	Provision      int64       `json:"provision"`                 // required now
	PAR30          int64       `json:"par30"`                     // outstanding on loans more than 30 days behind
	PAR30Bps       int32       `json:"par30_bps"`                 // as a share of the book
	Allowance      *int64      `json:"allowance,omitempty"`       // the bank's, in the books: head office only
	ProvisionedFor string      `json:"provisioned_for,omitempty"` // the last month-end's period
}

// portfolio sums active loans by class, as the ledger has them now.
func (s *Service) portfolio(ctx context.Context, branch *uuid.UUID) (Portfolio, error) {
	classes, err := s.q.LoanClasses(ctx)
	if err != nil {
		return Portfolio{}, fmt.Errorf("loan classes: %w", err)
	}
	loans, err := s.q.PortfolioLoans(ctx, branch)
	if err != nil {
		return Portfolio{}, fmt.Errorf("portfolio loans: %w", err)
	}
	ids := make([]uuid.UUID, len(loans))
	for i, l := range loans {
		ids[i] = l.LedgerAccountID
	}
	balances := map[uuid.UUID]int64{}
	if len(ids) > 0 {
		if balances, err = s.ledger.Balances(ctx, ids...); err != nil {
			return Portfolio{}, err
		}
	}
	p := Portfolio{BranchID: branch, Classes: make([]ClassBook, len(classes))}
	index := map[string]int{}
	for i, c := range classes {
		p.Classes[i] = ClassBook{Classification: c.Classification, ProvisionBps: c.ProvisionBps}
		index[c.Classification] = i
	}
	for _, l := range loans {
		b := balances[l.LedgerAccountID]
		c := &p.Classes[index[l.Classification]]
		c.Loans++
		c.Outstanding += b
		p.Loans++
		p.Outstanding += b
		if l.DaysInArrears > 30 {
			p.PAR30 += b
		}
	}
	for i := range p.Classes {
		p.Classes[i].Provision = bpsOf(p.Classes[i].Outstanding, p.Classes[i].ProvisionBps)
		p.Provision += p.Classes[i].Provision
	}
	if p.Outstanding > 0 {
		p.PAR30Bps = int32(p.PAR30 * 10_000 / p.Outstanding)
	}
	return p, nil
}

// LoanPortfolio is the loan book staff may see: their branch's, or the
// bank's from head office, with the allowance in the books.
func (s *Service) LoanPortfolio(ctx context.Context, staff authn.User, branch *uuid.UUID) (Portfolio, error) {
	if staff.BranchID != nil {
		branch = staff.BranchID
	}
	p, err := s.portfolio(ctx, branch)
	if err != nil {
		return Portfolio{}, err
	}
	if rows, err := s.q.LoanProvisions(ctx); err != nil {
		return Portfolio{}, fmt.Errorf("loan provisions: %w", err)
	} else if len(rows) > 0 {
		p.ProvisionedFor = rows[0].Period.Format("2006-01")
	}
	if branch == nil {
		allowance, err := s.bookAccount(ctx, BookLiability, "loan_loss_allowance", "TZS")
		if err != nil {
			return Portfolio{}, err
		}
		b, err := s.ledger.Balances(ctx, allowance)
		if err != nil {
			return Portfolio{}, err
		}
		a := b[allowance]
		p.Allowance = &a
	}
	return p, nil
}

// ProvisionSummary is what a month-end's provisioning did.
type ProvisionSummary struct {
	Period      string `json:"period"`
	Loans       int    `json:"loans"`
	Outstanding int64  `json:"outstanding"`
	Required    int64  `json:"required"`
	Before      int64  `json:"allowance_before"`
	Change      int64  `json:"change"` // up, or down when negative
	AlreadyDone bool   `json:"already_done,omitempty"`
}

// ProvisionLoans sets the loan loss allowance for the month starting at
// period: what each class's rate requires of the book now, less what the
// allowance holds, posted to provision expense, or released from it. Once
// a month, with the month's snapshot by class.
func (s *Service) ProvisionLoans(ctx context.Context, period time.Time) (ProvisionSummary, error) {
	period = MonthStart(period)
	sum := ProvisionSummary{Period: period.Format("2006-01")}
	p, err := s.portfolio(ctx, nil)
	if err != nil {
		return sum, err
	}
	allowance, err := s.bookAccount(ctx, BookLiability, "loan_loss_allowance", "TZS")
	if err != nil {
		return sum, err
	}
	b, err := s.ledger.Balances(ctx, allowance)
	if err != nil {
		return sum, err
	}
	sum.Loans, sum.Outstanding, sum.Required, sum.Before = p.Loans, p.Outstanding, p.Provision, b[allowance]
	sum.Change = sum.Required - sum.Before
	var lp coredb.LoanPosting
	err = s.inTx(ctx, func(_ pgx.Tx, q *coredb.Queries) error {
		for i, c := range p.Classes {
			n, err := q.InsertLoanProvision(ctx, coredb.InsertLoanProvisionParams{
				Period: period, Classification: c.Classification, Loans: int32(c.Loans), Outstanding: c.Outstanding,
				ProvisionBps: c.ProvisionBps, Provision: c.Provision,
			})
			if err != nil {
				return fmt.Errorf("insert provision: %w", err)
			}
			if n == 0 && i == 0 {
				sum.AlreadyDone = true
				return nil
			}
		}
		if sum.Change == 0 {
			return nil
		}
		alloc := allocation{Direction: "up"}
		if sum.Change < 0 {
			alloc.Direction = "down"
		}
		body, _ := json.Marshal(alloc) // a plain struct always encodes
		lp, err = q.InsertLoanPosting(ctx, coredb.InsertLoanPostingParams{
			Kind: LoanPostProvision, Amount: max(sum.Change, -sum.Change), Source: RepaySystem,
			Period: pgtype.Date{Time: period, Valid: true}, Allocation: body,
		})
		if err != nil {
			return fmt.Errorf("insert provision posting: %w", err)
		}
		return nil
	})
	if err != nil || sum.AlreadyDone {
		sum.Change = 0
		return sum, err
	}
	if lp.ID != uuid.Nil {
		if _, err := s.postLoan(ctx, lp); err != nil {
			return sum, err
		}
	}
	return sum, nil
}

// ProposeWriteOff is a branch manager proposing to write off a loan classed
// as loss, for an admin to confirm.
func (s *Service) ProposeWriteOff(ctx context.Context, manager authn.User, id uuid.UUID, reason string) (Loan, error) {
	if !authn.HasAnyRole(manager, authn.RoleBranchManager) {
		return Loan{}, fmt.Errorf("%w: only a branch manager proposes a write-off", apperr.ErrForbidden)
	}
	reason, err := checkReason(reason, true)
	if err != nil {
		return Loan{}, err
	}
	err = s.inTx(ctx, func(tx pgx.Tx, q *coredb.Queries) error {
		l, err := q.GetLoanForUpdate(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && !canSee(manager, l.BranchID)) {
			return ErrLoanNotFound
		}
		if err != nil {
			return fmt.Errorf("lock loan: %w", err)
		}
		switch {
		case l.Status != LoanActive:
			return ErrLoanNotActive
		case l.Classification != ClassLoss:
			return ErrNotLoss
		case l.WriteoffProposedBy != nil:
			return ErrAlreadyProposed
		}
		if _, err := q.ProposeWriteOff(ctx, coredb.ProposeWriteOffParams{ID: id, WriteoffProposedBy: &manager.ID}); err != nil {
			return fmt.Errorf("propose write-off: %w", err)
		}
		return audit.Record(ctx, tx, audit.Event{
			Actor: manager.ID.String(), Action: "loan.write_off.propose", Target: id.String(),
			Details: map[string]any{"reason": reason, "days_in_arrears": l.DaysInArrears},
		})
	})
	if err != nil {
		return Loan{}, err
	}
	return s.LoanForStaff(ctx, manager, id)
}

// ConfirmWriteOff is an admin, not the manager who proposed it, writing a
// loan off: what's still owed comes out of the loan loss allowance.
func (s *Service) ConfirmWriteOff(ctx context.Context, admin authn.User, id uuid.UUID) (Loan, error) {
	if !authn.HasAnyRole(admin, authn.RoleAdmin) {
		return Loan{}, fmt.Errorf("%w: only an admin confirms a write-off", apperr.ErrForbidden)
	}
	l, err := s.staffLoan(ctx, admin, id)
	if err != nil {
		return Loan{}, err
	}
	b, err := s.ledger.Balances(ctx, l.LedgerAccountID)
	if err != nil {
		return Loan{}, err
	}
	var lp coredb.LoanPosting
	err = s.inTx(ctx, func(tx pgx.Tx, q *coredb.Queries) error {
		l, err := q.GetLoanForUpdate(ctx, id)
		if err != nil {
			return fmt.Errorf("lock loan: %w", err)
		}
		switch {
		case l.Status != LoanActive:
			return ErrLoanNotActive
		case l.Classification != ClassLoss:
			return ErrNotLoss
		case l.WriteoffProposedBy == nil:
			return ErrNoProposal
		case *l.WriteoffProposedBy == admin.ID:
			return ErrOwnProposal
		}
		if n, err := q.LoanPostingsInFlight(ctx, &l.ID); err != nil {
			return fmt.Errorf("in flight: %w", err)
		} else if n > 0 {
			return ErrLoanBusy
		}
		if lp, err = q.InsertLoanPosting(ctx, coredb.InsertLoanPostingParams{
			LoanID: &l.ID, Kind: LoanPostWriteOff, Amount: b[l.LedgerAccountID], Source: RepaySystem,
			Allocation: []byte("{}"), CreatedBy: &admin.ID,
		}); err != nil {
			return fmt.Errorf("insert write-off: %w", err)
		}
		return audit.Record(ctx, tx, audit.Event{
			Actor: admin.ID.String(), Action: "loan.write_off.confirm", Target: id.String(),
			Details: map[string]any{"amount": b[l.LedgerAccountID], "proposed_by": l.WriteoffProposedBy},
		})
	})
	if err != nil {
		return Loan{}, err
	}
	if _, err := s.postLoan(ctx, lp); err != nil {
		return Loan{}, err
	}
	return s.LoanForStaff(ctx, admin, id)
}
