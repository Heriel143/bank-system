package auth

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"net/mail"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Heriel143/bank-system/backend/internal/auth/authdb"
	"github.com/Heriel143/bank-system/backend/internal/platform/apperr"
	"github.com/Heriel143/bank-system/backend/internal/platform/audit"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Staff roles: what a bank employee may do. The staff table's check
// constraint holds the same list.
const (
	RoleAdmin         = "admin"          // manages staff and branches
	RoleBranchManager = "branch_manager" // runs a branch: suspends customers, approves tellers' work
	RoleTeller        = "teller"         // cash in, cash out
	RoleKYCOfficer    = "kyc_officer"    // reviews customers' identity documents
	RoleLoanOfficer   = "loan_officer"   // loans, from Phase 4
	RoleReviewer      = "reviewer"       // reviews risky transfers
)

// StaffRoles lists every staff role.
var StaffRoles = []string{RoleAdmin, RoleBranchManager, RoleTeller, RoleKYCOfficer, RoleLoanOfficer, RoleReviewer}

// A staff member's status.
const (
	StaffActive   = "active"
	StaffDisabled = "disabled"
)

// Errors staff clients see.
var (
	ErrStaffNotFound          = fmt.Errorf("staff member %w", apperr.ErrNotFound)
	ErrStaffEmailTaken        = fmt.Errorf("%w: a staff member already has this email", apperr.ErrConflict)
	ErrStaffDisabled          = fmt.Errorf("%w: this staff account is disabled", apperr.ErrForbidden)
	ErrPasswordChangeRequired = apperr.NewRule("password_change_required",
		"change your temporary password before you sign in")
	ErrSelfLockout = apperr.NewRule("self_lockout",
		"you can't disable yourself, or take away your own admin role")
)

// Staff is a bank employee. Like User, it never carries the password hash.
type Staff struct {
	ID                 uuid.UUID  `json:"id"`
	Email              string     `json:"email"`
	FullName           string     `json:"full_name"`
	Roles              []string   `json:"roles"`
	BranchID           *uuid.UUID `json:"branch_id"` // nil: head office
	Status             string     `json:"status"`
	MustChangePassword bool       `json:"must_change_password"`
	CreatedAt          time.Time  `json:"created_at"`
	UpdatedAt          time.Time  `json:"updated_at"`
}

func toStaff(s authdb.Staff) Staff {
	return Staff{
		ID:                 s.ID,
		Email:              s.Email,
		FullName:           s.FullName,
		Roles:              s.Roles,
		BranchID:           s.BranchID,
		Status:             s.Status,
		MustChangePassword: s.MustChangePassword,
		CreatedAt:          s.CreatedAt,
		UpdatedAt:          s.UpdatedAt,
	}
}

// NewStaff is what an admin fills in to add a staff member.
type NewStaff struct {
	Email    string
	FullName string
	Roles    []string
	BranchID *uuid.UUID // nil: head office
}

// StaffUpdate is a change to a staff member. Zero fields stay as they are.
type StaffUpdate struct {
	Roles     []string   // nil: unchanged
	SetBranch bool       // true: BranchID replaces the branch, even with nil
	BranchID  *uuid.UUID // nil: head office
	Status    string     // "": unchanged
}

// CreateStaff adds a staff member, for the admin actor. They get a temporary
// password, returned once, to hand over in person; they must change it
// before they can sign in.
func (s *Service) CreateStaff(ctx context.Context, actor uuid.UUID, n NewStaff) (Staff, string, error) {
	n.Email, n.FullName = strings.TrimSpace(n.Email), strings.TrimSpace(n.FullName)
	var v apperr.ValidationError
	validateEmail(&v, n.Email)
	validateFullName(&v, n.FullName)
	validateRoles(&v, n.Roles)
	if err := v.Err(); err != nil {
		return Staff{}, "", err
	}
	temporary := rand.Text() // 26 random characters: 130 bits
	st, err := s.createStaff(ctx, actor.String(), n, temporary, true)
	if err != nil {
		return Staff{}, "", err
	}
	return st, temporary, nil
}

// CreateAdmin adds the first admin, from the command line: the one staff
// member nobody else can create. Their password is the one given.
func (s *Service) CreateAdmin(ctx context.Context, email, fullName, password string) (Staff, error) {
	email, fullName = strings.TrimSpace(email), strings.TrimSpace(fullName)
	var v apperr.ValidationError
	validateEmail(&v, email)
	validateFullName(&v, fullName)
	validatePassword(&v, "password", password)
	if err := v.Err(); err != nil {
		return Staff{}, err
	}
	return s.createStaff(ctx, "bootstrap",
		NewStaff{Email: email, FullName: fullName, Roles: []string{RoleAdmin}}, password, false)
}

func (s *Service) createStaff(
	ctx context.Context, actor string, n NewStaff, password string, mustChange bool,
) (Staff, error) {
	hash, err := HashPassword(ctx, password)
	if err != nil {
		return Staff{}, err
	}
	var created authdb.Staff
	err = s.inTx(ctx, func(tx pgx.Tx, q *authdb.Queries) error {
		created, err = q.CreateStaff(ctx, authdb.CreateStaffParams{
			Email:              n.Email,
			PasswordHash:       hash,
			FullName:           n.FullName,
			Roles:              n.Roles,
			BranchID:           n.BranchID,
			MustChangePassword: mustChange,
		})
		if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok && pgErr.Code == "23505" {
			return ErrStaffEmailTaken // unique_violation
		}
		if err != nil {
			return fmt.Errorf("create staff: %w", err)
		}
		return audit.Record(ctx, tx, audit.Event{
			Actor:  actor,
			Action: "staff.create",
			Target: created.ID.String(),
			Details: map[string]any{
				"email": created.Email, "roles": created.Roles, "branch_id": created.BranchID,
			},
		})
	})
	if err != nil {
		return Staff{}, err
	}
	return toStaff(created), nil
}

// StaffLogin checks a staff member's email and password, and starts a
// session. Like Login, a wrong password and an unknown email look the same.
func (s *Service) StaffLogin(ctx context.Context, email, password string) (Tokens, error) {
	st, err := s.checkStaffPassword(ctx, email, password)
	if err != nil {
		return Tokens{}, err
	}
	if st.MustChangePassword {
		return Tokens{}, ErrPasswordChangeRequired
	}
	return s.issueStaff(ctx, s.q, st.ID, uuid.New(), nil)
}

// checkStaffPassword returns the active staff member with this email and
// password.
func (s *Service) checkStaffPassword(ctx context.Context, email, password string) (authdb.Staff, error) {
	st, err := s.q.GetStaffByEmail(ctx, strings.TrimSpace(email))
	if errors.Is(err, pgx.ErrNoRows) {
		// Hash anyway, so this takes as long as a wrong password does.
		VerifyPassword(ctx, password, s.dummyHash)
		return authdb.Staff{}, ErrInvalidCredentials
	}
	if err != nil {
		return authdb.Staff{}, fmt.Errorf("get staff: %w", err)
	}
	ok, err := VerifyPassword(ctx, password, st.PasswordHash)
	if err != nil {
		return authdb.Staff{}, err
	}
	if !ok {
		return authdb.Staff{}, ErrInvalidCredentials
	}
	// Only someone who knows the password learns that the account is disabled.
	if st.Status != StaffActive {
		return authdb.Staff{}, ErrStaffDisabled
	}
	return st, nil
}

// issueStaff makes a new pair of tokens for a staff member. Their roles,
// branch and status are read every time: a change reaches the next access
// token, fifteen minutes later at most, and a disabled account gets none.
func (s *Service) issueStaff(
	ctx context.Context, q *authdb.Queries, staffID, family uuid.UUID, parent *uuid.UUID,
) (Tokens, error) {
	st, err := q.GetStaff(ctx, staffID)
	if err != nil {
		return Tokens{}, fmt.Errorf("get staff: %w", err)
	}
	if st.Status != StaffActive || st.MustChangePassword {
		return Tokens{}, ErrInvalidRefreshToken
	}
	now := time.Now()
	access, err := s.signer.IssueStaff(st.ID, st.BranchID, now, st.Roles...)
	if err != nil {
		return Tokens{}, err
	}
	refresh := newRefreshToken()
	err = q.CreateStaffRefreshToken(ctx, authdb.CreateStaffRefreshTokenParams{
		StaffID:   st.ID,
		TokenHash: hashToken(refresh),
		FamilyID:  family,
		ParentID:  parent,
		ExpiresAt: now.Add(s.refreshTTL),
	})
	if err != nil {
		return Tokens{}, fmt.Errorf("store staff refresh token: %w", err)
	}
	return Tokens{Access: access, ExpiresIn: s.signer.ttl, Refresh: refresh}, nil
}

// StaffRefresh is Refresh, for staff: each refresh token works once, and a
// reused one revokes its whole family.
func (s *Service) StaffRefresh(ctx context.Context, token string) (Tokens, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Tokens{}, fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback(ctx)
	q := s.q.WithTx(tx)

	old, err := q.GetStaffRefreshTokenForUpdate(ctx, hashToken(token))
	if errors.Is(err, pgx.ErrNoRows) {
		return Tokens{}, ErrInvalidRefreshToken
	}
	if err != nil {
		return Tokens{}, fmt.Errorf("get staff refresh token: %w", err)
	}

	switch {
	case old.RevokedAt.Valid || !old.ExpiresAt.After(time.Now()):
		return Tokens{}, ErrInvalidRefreshToken
	case old.RotatedAt.Valid:
		n, err := q.RevokeStaffFamily(ctx, old.FamilyID)
		if err != nil {
			return Tokens{}, fmt.Errorf("revoke staff family: %w", err)
		}
		if err := tx.Commit(ctx); err != nil {
			return Tokens{}, fmt.Errorf("commit: %w", err)
		}
		slog.WarnContext(ctx, "staff refresh token reused, family revoked",
			"staff_id", old.StaffID, "family_id", old.FamilyID, "revoked", n)
		return Tokens{}, ErrInvalidRefreshToken
	}

	if err := q.RotateStaffRefreshToken(ctx, old.ID); err != nil {
		return Tokens{}, fmt.Errorf("rotate staff refresh token: %w", err)
	}
	tokens, err := s.issueStaff(ctx, q, old.StaffID, old.FamilyID, &old.ID)
	if err != nil {
		return Tokens{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Tokens{}, fmt.Errorf("commit: %w", err)
	}
	return tokens, nil
}

// StaffLogout ends the session token belongs to.
func (s *Service) StaffLogout(ctx context.Context, token string) error {
	if _, err := s.q.RevokeStaffFamilyOf(ctx, hashToken(token)); err != nil {
		return fmt.Errorf("revoke staff family: %w", err)
	}
	return nil
}

// ChangeStaffPassword replaces a staff member's password, temporary or not,
// given the current one. Every session they had ends.
func (s *Service) ChangeStaffPassword(ctx context.Context, email, current, next string) error {
	var v apperr.ValidationError
	validatePassword(&v, "new_password", next)
	if next == current {
		v.Add("new_password", "must be different from the current password")
	}
	if err := v.Err(); err != nil {
		return err
	}
	st, err := s.checkStaffPassword(ctx, email, current)
	if err != nil {
		return err
	}
	hash, err := HashPassword(ctx, next)
	if err != nil {
		return err
	}
	return s.inTx(ctx, func(tx pgx.Tx, q *authdb.Queries) error {
		err := q.SetStaffPassword(ctx, authdb.SetStaffPasswordParams{
			ID: st.ID, PasswordHash: hash, MustChangePassword: false,
		})
		if err != nil {
			return fmt.Errorf("set staff password: %w", err)
		}
		if _, err := q.RevokeStaffSessions(ctx, st.ID); err != nil {
			return fmt.Errorf("revoke staff sessions: %w", err)
		}
		return audit.Record(ctx, tx, audit.Event{
			Actor: st.ID.String(), Action: "staff.password_change", Target: st.ID.String(),
		})
	})
}

// ResetStaffPassword gives a staff member a new temporary password, for the
// admin actor: for someone who forgot theirs. Their sessions end, and they
// must change it before they sign in again.
func (s *Service) ResetStaffPassword(ctx context.Context, actor, id uuid.UUID) (string, error) {
	temporary := rand.Text()
	hash, err := HashPassword(ctx, temporary)
	if err != nil {
		return "", err
	}
	err = s.inTx(ctx, func(tx pgx.Tx, q *authdb.Queries) error {
		if _, err := q.GetStaffForUpdate(ctx, id); errors.Is(err, pgx.ErrNoRows) {
			return ErrStaffNotFound
		} else if err != nil {
			return fmt.Errorf("get staff: %w", err)
		}
		err := q.SetStaffPassword(ctx, authdb.SetStaffPasswordParams{
			ID: id, PasswordHash: hash, MustChangePassword: true,
		})
		if err != nil {
			return fmt.Errorf("set staff password: %w", err)
		}
		if _, err := q.RevokeStaffSessions(ctx, id); err != nil {
			return fmt.Errorf("revoke staff sessions: %w", err)
		}
		return audit.Record(ctx, tx, audit.Event{
			Actor: actor.String(), Action: "staff.password_reset", Target: id.String(),
		})
	})
	if err != nil {
		return "", err
	}
	return temporary, nil
}

// GetStaff returns the staff member with the given ID.
func (s *Service) GetStaff(ctx context.Context, id uuid.UUID) (Staff, error) {
	st, err := s.q.GetStaff(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return Staff{}, ErrStaffNotFound
	}
	if err != nil {
		return Staff{}, fmt.Errorf("get staff: %w", err)
	}
	return toStaff(st), nil
}

// ListStaff returns every staff member, by name.
func (s *Service) ListStaff(ctx context.Context) ([]Staff, error) {
	rows, err := s.q.ListStaff(ctx)
	if err != nil {
		return nil, fmt.Errorf("list staff: %w", err)
	}
	list := make([]Staff, len(rows))
	for i, r := range rows {
		list[i] = toStaff(r)
	}
	return list, nil
}

// UpdateStaff changes a staff member's roles, branch or status, for the
// admin actor. Disabling someone ends their sessions at once; other changes
// reach their next access token.
func (s *Service) UpdateStaff(ctx context.Context, actor, id uuid.UUID, u StaffUpdate) (Staff, error) {
	var v apperr.ValidationError
	if u.Roles != nil {
		validateRoles(&v, u.Roles)
	}
	if u.Status != "" && u.Status != StaffActive && u.Status != StaffDisabled {
		v.Add("status", "must be active or disabled")
	}
	if err := v.Err(); err != nil {
		return Staff{}, err
	}

	var updated authdb.Staff
	err := s.inTx(ctx, func(tx pgx.Tx, q *authdb.Queries) error {
		before, err := q.GetStaffForUpdate(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrStaffNotFound
		}
		if err != nil {
			return fmt.Errorf("get staff: %w", err)
		}
		params := authdb.UpdateStaffParams{
			ID: id, Roles: before.Roles, BranchID: before.BranchID, Status: before.Status,
		}
		if u.Roles != nil {
			params.Roles = u.Roles
		}
		if u.SetBranch {
			params.BranchID = u.BranchID
		}
		if u.Status != "" {
			params.Status = u.Status
		}
		// Admins can't lock themselves out: another admin must do it.
		if actor == id && (params.Status != StaffActive || !slices.Contains(params.Roles, RoleAdmin)) {
			return ErrSelfLockout
		}
		updated, err = q.UpdateStaff(ctx, params)
		if err != nil {
			return fmt.Errorf("update staff: %w", err)
		}
		if updated.Status == StaffDisabled && before.Status != StaffDisabled {
			if _, err := q.RevokeStaffSessions(ctx, id); err != nil {
				return fmt.Errorf("revoke staff sessions: %w", err)
			}
		}
		return audit.Record(ctx, tx, audit.Event{
			Actor:  actor.String(),
			Action: "staff.update",
			Target: id.String(),
			Details: map[string]any{
				"before": map[string]any{"roles": before.Roles, "branch_id": before.BranchID, "status": before.Status},
				"after":  map[string]any{"roles": updated.Roles, "branch_id": updated.BranchID, "status": updated.Status},
			},
		})
	})
	if err != nil {
		return Staff{}, err
	}
	return toStaff(updated), nil
}

// inTx runs fn in a transaction, and commits if it returns nil.
func (s *Service) inTx(ctx context.Context, fn func(pgx.Tx, *authdb.Queries) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback(ctx)
	if err := fn(tx, s.q.WithTx(tx)); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}

func validateEmail(v *apperr.ValidationError, email string) {
	if addr, err := mail.ParseAddress(email); err != nil || addr.Address != email || len(email) > 254 {
		v.Add("email", "must be an email address, like alice@example.com")
	}
}

func validateFullName(v *apperr.ValidationError, name string) {
	if n := utf8.RuneCountInString(name); n < 1 || n > 200 {
		v.Add("full_name", "must be 1 to 200 characters long")
	}
}

func validatePassword(v *apperr.ValidationError, field, password string) {
	// Length is what makes a password strong. No rules about digits or symbols.
	if n := utf8.RuneCountInString(password); n < 12 || n > 128 {
		v.Add(field, "must be 12 to 128 characters long")
	}
}

func validateRoles(v *apperr.ValidationError, roles []string) {
	if len(roles) == 0 {
		v.Add("roles", "must have at least one role")
		return
	}
	for _, r := range roles {
		if !slices.Contains(StaffRoles, r) {
			v.Add("roles", fmt.Sprintf("%q is not a role: use %s", r, strings.Join(StaffRoles, ", ")))
			return
		}
	}
	if len(slices.Compact(slices.Sorted(slices.Values(roles)))) != len(roles) {
		v.Add("roles", "must not repeat a role")
	}
}
