// Package authn checks who sent a request. The auth service issues access
// tokens: JWTs signed with its Ed25519 private key. Any service can verify
// them with the public key alone, without calling the auth service.
package authn

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/Heriel143/bank-system/backend/internal/platform/apperr"
	"github.com/Heriel143/bank-system/backend/internal/platform/httpx"
	"github.com/Heriel143/bank-system/backend/internal/platform/logging"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

// Who issues access tokens, and who they're for. A token for another issuer
// or audience is refused, even with a valid signature. Customers and staff
// get tokens for different audiences, so a customer's token never opens a
// staff route, and a staff member's never opens a customer's.
const (
	Issuer        = "payments-auth"
	Audience      = "payments-api" // customers
	StaffAudience = "bank-staff"   // bank employees

	// ConfirmAudience is for confirm tokens: a customer typed their PIN, or
	// used their fingerprint, to move money just now. Core wants one on every
	// payment, beside the access token. They last two minutes.
	ConfirmAudience = "payments-confirm"
)

// How a customer confirmed: the amr claim of a confirm token.
const (
	MethodPIN       = "pin"
	MethodBiometric = "biometric"
	MethodPassword  = "password" // scripts, in development only, as with signing in
)

// Staff roles: what a bank employee may do. The auth service's staff table
// holds the same list in a check constraint.
const (
	RoleAdmin         = "admin"          // manages staff and branches
	RoleBranchManager = "branch_manager" // runs a branch: suspends and reactivates customers
	RoleTeller        = "teller"         // cash in, cash out
	RoleKYCOfficer    = "kyc_officer"    // reviews customers' identity documents
	RoleLoanOfficer   = "loan_officer"   // loans, from Phase 4
	RoleReviewer      = "reviewer"       // reviews risky transfers
)

// StaffRoles lists every staff role.
var StaffRoles = []string{RoleAdmin, RoleBranchManager, RoleTeller, RoleKYCOfficer, RoleLoanOfficer, RoleReviewer}

// Errors a client sees. Both are a 401.
var (
	ErrMissingToken = fmt.Errorf("%w: missing bearer token", apperr.ErrUnauthenticated)
	ErrInvalidToken = fmt.Errorf("%w: invalid or expired access token", apperr.ErrUnauthenticated)
)

// KeyID names a public key: the start of its SHA-256. Tokens carry it in their
// header, so after a key rotation, a verifier knows which key signed them.
func KeyID(key ed25519.PublicKey) string {
	sum := sha256.Sum256(key)
	return base64.RawURLEncoding.EncodeToString(sum[:8])
}

// Verifier checks access tokens.
type Verifier struct {
	key    ed25519.PublicKey
	keyID  string
	parser *jwt.Parser
}

// NewVerifier returns a Verifier for tokens signed with key's private half,
// and issued for audience: Audience for customers, StaffAudience for staff.
func NewVerifier(key ed25519.PublicKey, audience string) *Verifier {
	return &Verifier{
		key:   key,
		keyID: KeyID(key),
		parser: jwt.NewParser(
			// Only EdDSA. The token's header names its algorithm, and a
			// verifier that believes it can be tricked into accepting none.
			jwt.WithValidMethods([]string{jwt.SigningMethodEdDSA.Alg()}),
			jwt.WithIssuer(Issuer),
			jwt.WithAudience(audience),
			jwt.WithExpirationRequired(),
			jwt.WithIssuedAt(),
			jwt.WithLeeway(30*time.Second), // clocks on different servers drift
		),
	}
}

// Claims are what an access token says: the registered claims and, for
// staff, their roles and their branch.
type Claims struct {
	jwt.RegisteredClaims
	Roles    []string `json:"roles,omitempty"`
	BranchID string   `json:"branch_id,omitempty"`
	// Confirm tokens only: the phone, and how the customer confirmed.
	DeviceID string   `json:"device_id,omitempty"`
	AMR      []string `json:"amr,omitempty"`
}

// A Confirmation is what a confirm token says: who confirmed, on which phone,
// how, and the token's own ID and expiry, so that it's used only once.
type Confirmation struct {
	UserID    uuid.UUID
	DeviceID  string
	Method    string
	ID        string
	ExpiresAt time.Time
}

// VerifyConfirm checks a confirm token. v must be for ConfirmAudience.
func (v *Verifier) VerifyConfirm(token string) (Confirmation, error) {
	claims, err := v.parse(token)
	if err != nil {
		return Confirmation{}, err
	}
	id, err := uuid.Parse(claims.Subject)
	if err != nil || claims.ID == "" || len(claims.AMR) != 1 || claims.ExpiresAt == nil {
		return Confirmation{}, fmt.Errorf("%w: not a confirm token", ErrInvalidToken)
	}
	return Confirmation{UserID: id, DeviceID: claims.DeviceID, Method: claims.AMR[0],
		ID: claims.ID, ExpiresAt: claims.ExpiresAt.Time}, nil
}

// parse checks token's signature and registered claims, and returns them.
func (v *Verifier) parse(token string) (Claims, error) {
	var claims Claims
	_, err := v.parser.ParseWithClaims(token, &claims, func(t *jwt.Token) (any, error) {
		if kid, _ := t.Header["kid"].(string); kid != v.keyID {
			return nil, fmt.Errorf("unknown key ID %q", kid)
		}
		return v.key, nil
	})
	if err != nil {
		return Claims{}, fmt.Errorf("%w: %w", ErrInvalidToken, err)
	}
	return claims, nil
}

// A User is who an access token was issued to: a customer, or a member of
// staff, depending on the Verifier's audience.
type User struct {
	ID       uuid.UUID
	Roles    []string   // staff only: what they may do, like kyc_officer
	BranchID *uuid.UUID // staff only: their branch; nil for head office
}

// Verify checks token's signature and claims, and returns the user it was
// issued to. Any problem is an ErrInvalidToken, with the details.
func (v *Verifier) Verify(token string) (User, error) {
	claims, err := v.parse(token)
	if err != nil {
		return User{}, err
	}
	id, err := uuid.Parse(claims.Subject)
	if err != nil {
		return User{}, fmt.Errorf("%w: subject %q is not a user ID", ErrInvalidToken, claims.Subject)
	}
	user := User{ID: id, Roles: claims.Roles}
	if claims.BranchID != "" {
		branch, err := uuid.Parse(claims.BranchID)
		if err != nil {
			return User{}, fmt.Errorf("%w: branch %q is not an ID", ErrInvalidToken, claims.BranchID)
		}
		user.BranchID = &branch
	}
	return user, nil
}

type userKey struct{}

// Require is middleware that only lets requests with a valid access token
// through, sent as Authorization: Bearer <token>. Handlers behind it get the
// caller's ID from UserID.
func (v *Verifier) Require(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := bearer(r.Header.Get("Authorization"))
		if token == "" {
			w.Header().Set("WWW-Authenticate", "Bearer")
			httpx.Error(w, r, ErrMissingToken)
			return
		}
		user, err := v.Verify(token)
		if err != nil {
			// The client only learns that the token is no good. The log says why.
			slog.InfoContext(r.Context(), "access token refused", "err", err)
			w.Header().Set("WWW-Authenticate", `Bearer error="invalid_token"`)
			httpx.Error(w, r, ErrInvalidToken)
			return
		}
		next.ServeHTTP(w, r.WithContext(withUser(r.Context(), user)))
	})
}

// RequireRole is middleware, behind Require, that only lets users with role
// through. Anyone else gets a 403.
func RequireRole(role string) httpx.Middleware {
	return RequireAnyRole(role)
}

// RequireAnyRole is middleware, behind Require, that only lets users with at
// least one of roles through. Anyone else gets a 403.
func RequireAnyRole(roles ...string) httpx.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			user, _ := FromContext(r.Context())
			if !HasAnyRole(user, roles...) {
				httpx.Error(w, r, fmt.Errorf("%w: only a %s may do this",
					apperr.ErrForbidden, strings.Join(roles, " or ")))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// HasAnyRole reports whether user has at least one of roles.
func HasAnyRole(user User, roles ...string) bool {
	return slices.ContainsFunc(roles, func(role string) bool {
		return slices.Contains(user.Roles, role)
	})
}

// bearer returns the token in an Authorization value, "Bearer <token>", or "".
func bearer(value string) string {
	scheme, token, _ := strings.Cut(value, " ")
	if !strings.EqualFold(scheme, "Bearer") {
		return ""
	}
	return token
}

// withUser returns a copy of ctx that carries the caller, for UserID and
// RequireRole, and their ID for every line logged with it.
func withUser(ctx context.Context, user User) context.Context {
	ctx = context.WithValue(ctx, userKey{}, user)
	return logging.With(ctx, slog.String("user_id", user.ID.String()))
}

// UserID returns the ID of the user who sent the request, as Require stored
// it in ctx.
func UserID(ctx context.Context) (uuid.UUID, bool) {
	user, ok := FromContext(ctx)
	return user.ID, ok
}

// FromContext returns the user who sent the request, with their roles and
// branch, as Require stored them in ctx.
func FromContext(ctx context.Context) (User, bool) {
	user, ok := ctx.Value(userKey{}).(User)
	return user, ok
}

// ReadPublicKey reads an Ed25519 public key from a PEM file, in the PKIX
// format that openssl pkey -pubout writes.
func ReadPublicKey(path string) (ed25519.PublicKey, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	block, _ := pem.Decode(data)
	if block == nil || block.Type != "PUBLIC KEY" {
		return nil, fmt.Errorf("%s: no PEM public key", path)
	}
	key, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	ed, ok := key.(ed25519.PublicKey)
	if !ok {
		return nil, fmt.Errorf("%s: a %T, not an Ed25519 key", path, key)
	}
	return ed, nil
}
