package core_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/Heriel143/bank-system/backend/internal/core"
	"github.com/Heriel143/bank-system/backend/internal/platform/authn"
)

func TestIdentify(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	branch := e.newBranch(t)
	c := e.active(t, branch.ID)
	a, err := e.svc.OpenMyAccount(t.Context(), c.UserID, e.product(t, "SAV-TZS").ID)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	local := "0" + strings.TrimPrefix(c.Phone, "+255") // 07XXXXXXXX
	spaced := c.Phone[:4] + " " + c.Phone[4:7] + " " + c.Phone[7:10] + " " + c.Phone[10:]

	// The name in any case and spacing, the phone in any of its usual forms.
	for _, tt := range []struct{ name, account, phone string }{
		{"Neema Mushi", a.AccountNumber, c.Phone},
		{"  neema   MUSHI ", a.AccountNumber, local},
		{"Neema Mushi", " " + a.AccountNumber + " ", spaced},
	} {
		id, err := e.svc.Identify(t.Context(), tt.name, tt.account, tt.phone)
		if err != nil || id.UserID != c.UserID || id.Phone != c.Phone || id.FirstName != "Neema" {
			t.Errorf("%v: %+v, %v", tt, id, err)
		}
	}
	// Any one detail wrong, and nobody matches.
	other := e.active(t, branch.ID)
	for _, tt := range []struct{ name, account, phone string }{
		{"Neema Juma", a.AccountNumber, c.Phone},
		{"Neema", a.AccountNumber, c.Phone},
		{"Neema Mushi", a.AccountNumber, other.Phone},
		{"Neema Mushi", "0000000000000", c.Phone},
		{"", "", ""},
	} {
		if _, err := e.svc.Identify(t.Context(), tt.name, tt.account, tt.phone); !errors.Is(err, core.ErrNoMatch) {
			t.Errorf("%v: err = %v, want ErrNoMatch", tt, err)
		}
	}
	// A suspended customer can't trust a new phone.
	if _, err := e.svc.Suspend(t.Context(), atBranch(branch.ID, authn.RoleBranchManager), c.ID, "fraud check"); err != nil {
		t.Fatalf("suspend: %v", err)
	}
	if _, err := e.svc.Identify(t.Context(), "Neema Mushi", a.AccountNumber, c.Phone); !errors.Is(err, core.ErrNoMatch) {
		t.Errorf("suspended: err = %v, want ErrNoMatch", err)
	}
}
