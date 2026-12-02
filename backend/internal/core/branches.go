package core

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Heriel143/bank-system/backend/internal/core/coredb"
	"github.com/Heriel143/bank-system/backend/internal/platform/apperr"
	"github.com/Heriel143/bank-system/backend/internal/platform/audit"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// The branches the bank opens with: their IDs are fixed by the first migration.
var (
	MainBranchID   = uuid.MustParse("b7a2c3d4-0001-4a00-8000-000000000001")
	SecondBranchID = uuid.MustParse("b7a2c3d4-0002-4a00-8000-000000000002")
)

// A branch's status.
const (
	BranchOpen   = "open"
	BranchClosed = "closed"
)

// Errors clients see.
var (
	ErrBranchNotFound  = fmt.Errorf("branch %w", apperr.ErrNotFound)
	ErrBranchCodeTaken = fmt.Errorf("%w: another branch has this code", apperr.ErrConflict)
	ErrBranchClosed    = apperr.NewRule("branch_closed", "this branch is closed: choose another")
)

// Branch is a branch, as the API shows it.
type Branch struct {
	ID        uuid.UUID `json:"id"`
	Code      string    `json:"code"`
	Name      string    `json:"name"`
	Region    string    `json:"region"`
	District  string    `json:"district"`
	Address   string    `json:"address"`
	Phone     string    `json:"phone"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func toBranch(b coredb.Branch) Branch {
	return Branch{
		ID: b.ID, Code: b.Code, Name: b.Name, Region: b.Region, District: b.District,
		Address: b.Address, Phone: b.Phone, Status: b.Status, CreatedAt: b.CreatedAt, UpdatedAt: b.UpdatedAt,
	}
}

// BranchDetails is what an admin fills in about a branch.
type BranchDetails struct {
	Name     string `json:"name"`
	Region   string `json:"region"`
	District string `json:"district"`
	Address  string `json:"address"`
	Phone    string `json:"phone"` // a Tanzanian number, or empty
}

var (
	branchCode = regexp.MustCompile(`^[A-Z0-9]{2,10}$`)
	tzPhone    = regexp.MustCompile(`^\+255[0-9]{9}$`)
)

func (d *BranchDetails) normalize() {
	for _, f := range []*string{&d.Name, &d.Region, &d.District, &d.Address} {
		*f = strings.Join(strings.Fields(*f), " ")
	}
	if d.Phone != "" {
		d.Phone = NormalizePhone(d.Phone)
	}
}

func (d *BranchDetails) validate(v *apperr.ValidationError) {
	if n := utf8.RuneCountInString(d.Name); n < 1 || n > 100 {
		v.Add("name", "must be 1 to 100 characters long")
	}
	for field, value := range map[string]string{"region": d.Region, "district": d.District} {
		if utf8.RuneCountInString(value) > 100 {
			v.Add(field, "must be at most 100 characters long")
		}
	}
	if utf8.RuneCountInString(d.Address) > 300 {
		v.Add("address", "must be at most 300 characters long")
	}
	if d.Phone != "" && !tzPhone.MatchString(d.Phone) {
		v.Add("phone", "must be a Tanzanian phone number, like +255 22 211 0000")
	}
}

// Branches returns the branches, by code: only open ones, if openOnly.
func (s *Service) Branches(ctx context.Context, openOnly bool) ([]Branch, error) {
	list := s.q.ListBranches
	if openOnly {
		list = s.q.ListOpenBranches
	}
	rows, err := list(ctx)
	if err != nil {
		return nil, fmt.Errorf("list branches: %w", err)
	}
	branches := make([]Branch, len(rows))
	for i, r := range rows {
		branches[i] = toBranch(r)
	}
	return branches, nil
}

// CreateBranch opens a branch, for the admin actor.
func (s *Service) CreateBranch(ctx context.Context, actor uuid.UUID, code string, d BranchDetails) (Branch, error) {
	code = strings.ToUpper(strings.TrimSpace(code))
	d.normalize()
	var v apperr.ValidationError
	if !branchCode.MatchString(code) {
		v.Add("code", "must be 2 to 10 capital letters or digits, like DSM2")
	}
	d.validate(&v)
	if err := v.Err(); err != nil {
		return Branch{}, err
	}
	var created coredb.Branch
	err := s.inTx(ctx, func(tx pgx.Tx, q *coredb.Queries) error {
		var err error
		created, err = q.CreateBranch(ctx, coredb.CreateBranchParams{
			Code: code, Name: d.Name, Region: d.Region, District: d.District, Address: d.Address, Phone: d.Phone,
		})
		if uniqueViolation(err) == "branches_code_key" {
			return ErrBranchCodeTaken
		}
		if err != nil {
			return fmt.Errorf("create branch: %w", err)
		}
		return audit.Record(ctx, tx, audit.Event{
			Actor: actor.String(), Action: "branch.create", Target: created.ID.String(),
			Details: map[string]any{"code": code, "name": d.Name},
		})
	})
	if err != nil {
		return Branch{}, err
	}
	return toBranch(created), nil
}

// UpdateBranch replaces a branch's details, and opens or closes it, for the
// admin actor. A branch's code never changes: it's printed on things.
func (s *Service) UpdateBranch(
	ctx context.Context, actor, id uuid.UUID, d BranchDetails, status string,
) (Branch, error) {
	d.normalize()
	var v apperr.ValidationError
	d.validate(&v)
	if status != BranchOpen && status != BranchClosed {
		v.Add("status", "must be open or closed")
	}
	if err := v.Err(); err != nil {
		return Branch{}, err
	}
	var updated coredb.Branch
	err := s.inTx(ctx, func(tx pgx.Tx, q *coredb.Queries) error {
		before, err := q.GetBranchForUpdate(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrBranchNotFound
		}
		if err != nil {
			return fmt.Errorf("get branch: %w", err)
		}
		updated, err = q.UpdateBranch(ctx, coredb.UpdateBranchParams{
			ID: id, Name: d.Name, Region: d.Region, District: d.District,
			Address: d.Address, Phone: d.Phone, Status: status,
		})
		if err != nil {
			return fmt.Errorf("update branch: %w", err)
		}
		return audit.Record(ctx, tx, audit.Event{
			Actor: actor.String(), Action: "branch.update", Target: id.String(),
			Details: map[string]any{"before": toBranch(before), "after": toBranch(updated)},
		})
	})
	if err != nil {
		return Branch{}, err
	}
	return toBranch(updated), nil
}

// checkBranchOpen says whether id is a branch a customer may choose.
func (s *Service) checkBranchOpen(ctx context.Context, q *coredb.Queries, id uuid.UUID) error {
	b, err := q.GetBranch(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrBranchNotFound
	}
	if err != nil {
		return fmt.Errorf("get branch: %w", err)
	}
	if b.Status != BranchOpen {
		return ErrBranchClosed
	}
	return nil
}
