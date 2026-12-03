package auth_test

import (
	"crypto/ed25519"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Heriel143/bank-system/backend/internal/auth"
	"github.com/Heriel143/bank-system/backend/internal/platform/apperr"
	"github.com/Heriel143/bank-system/backend/internal/platform/authn"
	"github.com/Heriel143/bank-system/backend/internal/platform/postgres"
	"github.com/google/uuid"
)

// staffEnv is a Service connected as auth_app, the role the service runs as,
// so the tests also prove its grants are enough, and verifiers for both
// audiences.
type staffEnv struct {
	svc      *auth.Service
	customer *authn.Verifier
	staff    *authn.Verifier
}

func newStaffEnv(t *testing.T) staffEnv {
	t.Helper()
	if testing.Short() {
		t.Skip("integration test")
	}
	u, err := url.Parse(postgresURL)
	if err != nil {
		t.Fatal(err)
	}
	u.User = url.UserPassword("auth_app", "auth_app")
	pool, err := postgres.NewPool(t.Context(), u.String(), 4)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(pool.Close)
	pub, key, _ := ed25519.GenerateKey(nil)
	return staffEnv{
		svc:      auth.NewService(pool, auth.NewSigner(key, 15*time.Minute), 24*time.Hour),
		customer: authn.NewVerifier(pub, authn.Audience),
		staff:    authn.NewVerifier(pub, authn.StaffAudience),
	}
}

func newEmail() string { return uuid.NewString() + "@bank.test" }

// newAdmin creates an admin, and returns them.
func (e staffEnv) newAdmin(t *testing.T) auth.Staff {
	t.Helper()
	admin, err := e.svc.CreateAdmin(t.Context(), newEmail(), "Asha Admin", password)
	if err != nil {
		t.Fatalf("create admin: %v", err)
	}
	return admin
}

// newStaff creates a staff member with roles, who has already changed their
// temporary password to password, and returns them.
func (e staffEnv) newStaff(t *testing.T, admin auth.Staff, branch *uuid.UUID, roles ...string) auth.Staff {
	t.Helper()
	st, temporary, err := e.svc.CreateStaff(t.Context(), admin.ID, auth.NewStaff{
		Email: newEmail(), FullName: "Juma Staff", Roles: roles, BranchID: branch,
	})
	if err != nil {
		t.Fatalf("create staff: %v", err)
	}
	if err := e.svc.ChangeStaffPassword(t.Context(), st.Email, temporary, password); err != nil {
		t.Fatalf("change password: %v", err)
	}
	return st
}

func TestStaffSignIn(t *testing.T) {
	t.Parallel()
	e := newStaffEnv(t)
	admin := e.newAdmin(t)
	branch := uuid.New()

	st, temporary, err := e.svc.CreateStaff(t.Context(), admin.ID, auth.NewStaff{
		Email: newEmail(), FullName: "Neema Officer", Roles: []string{auth.RoleKYCOfficer}, BranchID: &branch,
	})
	if err != nil {
		t.Fatalf("create staff: %v", err)
	}
	if !st.MustChangePassword || len(temporary) < 12 {
		t.Fatalf("new staff: must change = %v, temporary password %d long", st.MustChangePassword, len(temporary))
	}

	// A temporary password signs nobody in: it must be changed first.
	if _, err := e.svc.StaffLogin(t.Context(), st.Email, temporary); !errors.Is(err, auth.ErrPasswordChangeRequired) {
		t.Fatalf("login with temporary password: err = %v, want ErrPasswordChangeRequired", err)
	}
	err = e.svc.ChangeStaffPassword(t.Context(), st.Email, temporary, temporary)
	if _, ok := errors.AsType[*apperr.ValidationError](err); !ok {
		t.Fatalf("same password again: err = %v, want a validation error", err)
	}
	if err := e.svc.ChangeStaffPassword(t.Context(), st.Email, temporary, password); err != nil {
		t.Fatalf("change password: %v", err)
	}

	tokens, err := e.svc.StaffLogin(t.Context(), st.Email, password)
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	user, err := e.staff.Verify(tokens.Access)
	if err != nil {
		t.Fatalf("staff verifier: %v", err)
	}
	if user.ID != st.ID || !slices.Equal(user.Roles, []string{auth.RoleKYCOfficer}) ||
		user.BranchID == nil || *user.BranchID != branch {
		t.Errorf("token says %+v, want %s, kyc_officer, branch %s", user, st.ID, branch)
	}
	// A staff token is no customer's token.
	if _, err := e.customer.Verify(tokens.Access); err == nil {
		t.Error("customer verifier accepted a staff token")
	}

	// Refresh tokens rotate, and a reused one ends the session.
	next, err := e.svc.StaffRefresh(t.Context(), tokens.Refresh)
	if err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if _, err := e.svc.StaffRefresh(t.Context(), tokens.Refresh); !errors.Is(err, auth.ErrInvalidRefreshToken) {
		t.Errorf("reused refresh token: err = %v, want ErrInvalidRefreshToken", err)
	}
	if _, err := e.svc.StaffRefresh(t.Context(), next.Refresh); !errors.Is(err, auth.ErrInvalidRefreshToken) {
		t.Errorf("after reuse, the family is revoked: err = %v, want ErrInvalidRefreshToken", err)
	}

	// Head office staff have no branch in their token.
	if user, _ := e.staff.Verify(must(e.svc.StaffLogin(t.Context(), admin.Email, password)).Access); user.BranchID != nil {
		t.Errorf("admin's branch = %v, want none", user.BranchID)
	}
}

func TestCustomerTokenIsNotStaff(t *testing.T) {
	t.Parallel()
	e := newStaffEnv(t)
	email := newEmail()
	if _, err := e.svc.Register(t.Context(), email, password); err != nil {
		t.Fatal(err)
	}
	tokens, err := e.svc.Login(t.Context(), email, password)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.staff.Verify(tokens.Access); err == nil {
		t.Error("staff verifier accepted a customer's token")
	}
	// And a customer's email and password don't sign in as staff.
	if _, err := e.svc.StaffLogin(t.Context(), email, password); !errors.Is(err, auth.ErrInvalidCredentials) {
		t.Errorf("customer as staff: err = %v, want ErrInvalidCredentials", err)
	}
}

func TestDisableStaff(t *testing.T) {
	t.Parallel()
	e := newStaffEnv(t)
	admin := e.newAdmin(t)
	teller := e.newStaff(t, admin, nil, auth.RoleTeller)
	tokens, err := e.svc.StaffLogin(t.Context(), teller.Email, password)
	if err != nil {
		t.Fatal(err)
	}

	st, err := e.svc.UpdateStaff(t.Context(), admin.ID, teller.ID, auth.StaffUpdate{Status: auth.StaffDisabled})
	if err != nil || st.Status != auth.StaffDisabled {
		t.Fatalf("disable: %+v, %v", st, err)
	}
	if _, err := e.svc.StaffLogin(t.Context(), teller.Email, password); !errors.Is(err, auth.ErrStaffDisabled) {
		t.Errorf("login when disabled: err = %v, want ErrStaffDisabled", err)
	}
	if _, err := e.svc.StaffRefresh(t.Context(), tokens.Refresh); !errors.Is(err, auth.ErrInvalidRefreshToken) {
		t.Errorf("refresh when disabled: err = %v, want ErrInvalidRefreshToken", err)
	}
	// A wrong password still says only that.
	if _, err := e.svc.StaffLogin(t.Context(), teller.Email, "not "+password); !errors.Is(err, auth.ErrInvalidCredentials) {
		t.Errorf("wrong password when disabled: err = %v, want ErrInvalidCredentials", err)
	}
}

func TestUpdateStaff(t *testing.T) {
	t.Parallel()
	e := newStaffEnv(t)
	admin := e.newAdmin(t)
	teller := e.newStaff(t, admin, nil, auth.RoleTeller)
	branch := uuid.New()

	// A change of role and branch reaches the next token.
	_, err := e.svc.UpdateStaff(t.Context(), admin.ID, teller.ID, auth.StaffUpdate{
		Roles: []string{auth.RoleTeller, auth.RoleBranchManager}, SetBranch: true, BranchID: &branch,
	})
	if err != nil {
		t.Fatal(err)
	}
	user, _ := e.staff.Verify(must(e.svc.StaffLogin(t.Context(), teller.Email, password)).Access)
	if !authn.HasAnyRole(user, auth.RoleBranchManager) || user.BranchID == nil || *user.BranchID != branch {
		t.Errorf("after update, token says %+v", user)
	}
	// Back to head office: an explicit nil branch.
	st, err := e.svc.UpdateStaff(t.Context(), admin.ID, teller.ID, auth.StaffUpdate{SetBranch: true})
	if err != nil || st.BranchID != nil {
		t.Errorf("to head office: %+v, %v", st, err)
	}

	tests := []struct {
		name   string
		target uuid.UUID
		update auth.StaffUpdate
		err    error
	}{
		{"disable yourself", admin.ID, auth.StaffUpdate{Status: auth.StaffDisabled}, auth.ErrSelfLockout},
		{"drop your own admin role", admin.ID, auth.StaffUpdate{Roles: []string{auth.RoleTeller}}, auth.ErrSelfLockout},
		{"nobody", uuid.New(), auth.StaffUpdate{Status: auth.StaffDisabled}, auth.ErrStaffNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := e.svc.UpdateStaff(t.Context(), admin.ID, tt.target, tt.update); !errors.Is(err, tt.err) {
				t.Errorf("err = %v, want %v", err, tt.err)
			}
		})
	}
}

func TestCreateStaffValidation(t *testing.T) {
	t.Parallel()
	e := newStaffEnv(t)
	admin := e.newAdmin(t)
	tests := []struct {
		name  string
		staff auth.NewStaff
		field string
	}{
		{"no roles", auth.NewStaff{Email: newEmail(), FullName: "A", Roles: nil}, "roles"},
		{"unknown role", auth.NewStaff{Email: newEmail(), FullName: "A", Roles: []string{"janitor"}}, "roles"},
		{"repeated role", auth.NewStaff{Email: newEmail(), FullName: "A", Roles: []string{"teller", "teller"}}, "roles"},
		{"bad email", auth.NewStaff{Email: "juma", FullName: "A", Roles: []string{"teller"}}, "email"},
		{"no name", auth.NewStaff{Email: newEmail(), FullName: " ", Roles: []string{"teller"}}, "full_name"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, _, err := e.svc.CreateStaff(t.Context(), admin.ID, tt.staff)
			v, ok := errors.AsType[*apperr.ValidationError](err)
			if !ok || v.Fields[tt.field] == "" {
				t.Errorf("err = %v, want a problem with %s", err, tt.field)
			}
		})
	}
	// An email is unique, without regard to case.
	_, _, err := e.svc.CreateStaff(t.Context(), admin.ID, auth.NewStaff{
		Email: strings.ToUpper(admin.Email), FullName: "Copy", Roles: []string{auth.RoleTeller},
	})
	if !errors.Is(err, auth.ErrStaffEmailTaken) {
		t.Errorf("duplicate email: err = %v, want ErrStaffEmailTaken", err)
	}
}

func TestStaffRoutes(t *testing.T) {
	t.Parallel()
	e := newStaffEnv(t)
	admin := e.newAdmin(t)
	teller := e.newStaff(t, admin, nil, auth.RoleTeller)
	customer := newEmail()
	if _, err := e.svc.Register(t.Context(), customer, password); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	auth.NewHandler(e.svc, e.customer, e.staff).Register(mux)

	tokens := map[string]string{
		"admin":    must(e.svc.StaffLogin(t.Context(), admin.Email, password)).Access,
		"teller":   must(e.svc.StaffLogin(t.Context(), teller.Email, password)).Access,
		"customer": must(e.svc.Login(t.Context(), customer, password)).Access,
	}
	tests := []struct {
		who, method, path string
		want              int
	}{
		{"admin", "GET", "/v1/staff/users", http.StatusOK},
		{"teller", "GET", "/v1/staff/users", http.StatusForbidden},
		{"customer", "GET", "/v1/staff/users", http.StatusUnauthorized},
		{"teller", "GET", "/v1/staff/auth/me", http.StatusOK},
		{"teller", "GET", "/v1/staff/directory", http.StatusOK},
		{"customer", "GET", "/v1/staff/directory", http.StatusUnauthorized},
		{"customer", "GET", "/v1/staff/auth/me", http.StatusUnauthorized},
		{"teller", "GET", "/v1/auth/me", http.StatusUnauthorized},
		{"teller", "POST", "/v1/staff/users/" + teller.ID.String() + "/reset-password", http.StatusForbidden},
	}
	for _, tt := range tests {
		t.Run(tt.who+" "+tt.method+" "+tt.path, func(t *testing.T) {
			r := httptest.NewRequest(tt.method, tt.path, nil)
			r.Header.Set("Authorization", "Bearer "+tokens[tt.who])
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, r)
			if w.Code != tt.want {
				t.Errorf("status = %d, want %d: %s", w.Code, tt.want, w.Body)
			}
		})
	}
}

func TestStaffDirectory(t *testing.T) {
	t.Parallel()
	e := newStaffEnv(t)
	admin := e.newAdmin(t)
	teller := e.newStaff(t, admin, nil, auth.RoleTeller)
	mux := http.NewServeMux()
	auth.NewHandler(e.svc, e.customer, e.staff).Register(mux)

	r := httptest.NewRequest("GET", "/v1/staff/directory", nil)
	r.Header.Set("Authorization", "Bearer "+must(e.svc.StaffLogin(t.Context(), teller.Email, password)).Access)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", w.Code, w.Body)
	}
	// Names and IDs only: a teller doesn't learn emails or roles.
	body := w.Body.String()
	if !strings.Contains(body, admin.FullName) || !strings.Contains(body, admin.ID.String()) {
		t.Errorf("directory lacks the admin: %s", body)
	}
	for _, leak := range []string{admin.Email, "roles", "email"} {
		if strings.Contains(body, leak) {
			t.Errorf("directory shows %q: %s", leak, body)
		}
	}
}

// must returns v, and panics on err: for setup that can't fail in a test
// that got this far.
func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}
