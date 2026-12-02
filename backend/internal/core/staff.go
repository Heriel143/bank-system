package core

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/Heriel143/bank-system/backend/internal/core/coredb"
	"github.com/Heriel143/bank-system/backend/internal/platform/apperr"
	"github.com/Heriel143/bank-system/backend/internal/platform/audit"
	"github.com/Heriel143/bank-system/backend/internal/platform/authn"
	"github.com/Heriel143/bank-system/backend/internal/platform/page"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Page sizes for staff lists.
const (
	DefaultPageSize = 25
	MaxPageSize     = 100
)

// ErrOtherBranch is branch staff asking for another branch's customers.
var ErrOtherBranch = fmt.Errorf("%w: you can only see your own branch's customers", apperr.ErrForbidden)

// canSee says whether staff may see a customer of branch. Head office staff,
// with no branch, see every branch.
func canSee(staff authn.User, branch uuid.UUID) bool {
	return staff.BranchID == nil || *staff.BranchID == branch
}

// CustomerFilter narrows a staff list of customers. Every field is optional.
type CustomerFilter struct {
	Status   string
	BranchID *uuid.UUID
	Query    string // a customer number, phone or NIDA number, or part of a name
	Cursor   string
	Limit    int
}

// CustomerPage is one page of customers, oldest first. NextCursor fetches
// the page after it, and is empty on the last page.
type CustomerPage struct {
	Customers  []Customer `json:"customers"`
	NextCursor string     `json:"next_cursor,omitempty"`
}

// ListCustomers returns a page of the customers staff may see.
func (s *Service) ListCustomers(ctx context.Context, staff authn.User, f CustomerFilter) (CustomerPage, error) {
	var v apperr.ValidationError
	if f.Limit == 0 {
		f.Limit = DefaultPageSize
	}
	if f.Limit < 1 || f.Limit > MaxPageSize {
		v.Add("limit", fmt.Sprintf("must be between 1 and %d", MaxPageSize))
	}
	if f.Status != "" && !slices.Contains(Statuses, f.Status) {
		v.Add("status", "must be one of "+strings.Join(Statuses, ", "))
	}
	after, err := page.Decode(f.Cursor)
	if err != nil {
		v.Add("cursor", "invalid cursor")
	}
	if err := v.Err(); err != nil {
		return CustomerPage{}, err
	}
	// Branch staff see their own branch, whatever they ask for.
	if staff.BranchID != nil {
		if f.BranchID != nil && *f.BranchID != *staff.BranchID {
			return CustomerPage{}, ErrOtherBranch
		}
		f.BranchID = staff.BranchID
	}

	params := coredb.ListCustomersParams{BranchID: f.BranchID, After: after, PageSize: int32(f.Limit + 1)}
	if f.Status != "" {
		params.Status = &f.Status
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		phone := NormalizePhone(q)
		pattern := escapeLike(q)
		params.Q, params.NamePattern = &q, &pattern
		if tzMobile.MatchString(phone) {
			params.Q = &phone
		}
	}
	rows, err := s.q.ListCustomers(ctx, params)
	if err != nil {
		return CustomerPage{}, fmt.Errorf("list customers: %w", err)
	}
	// One row more than the page holds says there's another page.
	result := CustomerPage{Customers: make([]Customer, 0, min(len(rows), f.Limit))}
	for i, r := range rows {
		if i == f.Limit {
			result.NextCursor = page.Encode(rows[i-1].Seq)
			break
		}
		result.Customers = append(result.Customers, toCustomer(r))
	}
	return result, nil
}

// escapeLike makes s match itself in a LIKE pattern: % and _ are just text.
func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// CustomerView is everything staff see about one customer.
type CustomerView struct {
	Customer  Customer   `json:"customer"`
	Documents []Document `json:"documents"`
	Reviews   []Review   `json:"reviews"`
}

// CustomerForStaff returns a customer, if staff may see them. Another
// branch's customer doesn't exist, as far as branch staff can tell.
func (s *Service) CustomerForStaff(ctx context.Context, staff authn.User, id uuid.UUID) (Customer, error) {
	c, err := s.q.GetCustomer(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !canSee(staff, c.HomeBranchID)) {
		return Customer{}, ErrCustomerNotFound
	}
	if err != nil {
		return Customer{}, fmt.Errorf("get customer: %w", err)
	}
	return toCustomer(c), nil
}

// CustomerView returns a customer with their documents and KYC decisions.
func (s *Service) CustomerView(ctx context.Context, staff authn.User, id uuid.UUID) (CustomerView, error) {
	c, err := s.CustomerForStaff(ctx, staff, id)
	if err != nil {
		return CustomerView{}, err
	}
	docs, err := s.documents(ctx, id)
	if err != nil {
		return CustomerView{}, err
	}
	rows, err := s.q.ListReviews(ctx, id)
	if err != nil {
		return CustomerView{}, fmt.Errorf("list reviews: %w", err)
	}
	reviews := make([]Review, len(rows))
	for i, r := range rows {
		reviews[i] = toReview(r)
	}
	return CustomerView{Customer: c, Documents: docs, Reviews: reviews}, nil
}

// lockForStaff locks a customer's row in q's transaction, if staff may see them.
func (s *Service) lockForStaff(
	ctx context.Context, q *coredb.Queries, staff authn.User, id uuid.UUID,
) (coredb.Customer, error) {
	c, err := q.GetCustomerForUpdate(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !canSee(staff, c.HomeBranchID)) {
		return coredb.Customer{}, ErrCustomerNotFound
	}
	if err != nil {
		return coredb.Customer{}, fmt.Errorf("lock customer: %w", err)
	}
	return c, nil
}

// Suspend freezes an active customer, for a reason that goes on the record.
func (s *Service) Suspend(ctx context.Context, staff authn.User, id uuid.UUID, reason string) (Customer, error) {
	return s.changeStatus(ctx, staff, id, actionSuspend, reason)
}

// Reactivate unfreezes a suspended customer.
func (s *Service) Reactivate(ctx context.Context, staff authn.User, id uuid.UUID, reason string) (Customer, error) {
	return s.changeStatus(ctx, staff, id, actionReactivate, reason)
}

func (s *Service) changeStatus(
	ctx context.Context, staff authn.User, id uuid.UUID, a action, reason string,
) (Customer, error) {
	reason = strings.TrimSpace(reason)
	var v apperr.ValidationError
	if reason == "" {
		v.Add("reason", "is required: say why")
	} else if len([]rune(reason)) > maxReasonRunes {
		v.Add("reason", fmt.Sprintf("must be at most %d characters long", maxReasonRunes))
	}
	if err := v.Err(); err != nil {
		return Customer{}, err
	}
	var updated coredb.Customer
	err := s.inTx(ctx, func(tx pgx.Tx, q *coredb.Queries) error {
		c, err := s.lockForStaff(ctx, q, staff, id)
		if err != nil {
			return err
		}
		to, err := next(c.Status, a)
		if err != nil {
			return err
		}
		updated, err = q.SetCustomerStatus(ctx, coredb.SetCustomerStatusParams{ID: c.ID, Status: to})
		if err != nil {
			return fmt.Errorf("set status: %w", err)
		}
		return audit.Record(ctx, tx, audit.Event{
			Actor: staff.ID.String(), Action: "customer." + string(a), Target: c.ID.String(),
			Details: map[string]any{"reason": reason, "from": c.Status, "to": to, "branch_id": staff.BranchID},
		})
	})
	if err != nil {
		return Customer{}, err
	}
	return toCustomer(updated), nil
}
